package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/auditmutation"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/database"
	"github.com/Silo-Server/silo-server/internal/entitlements"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/userstore/pgstore"
	"github.com/Silo-Server/silo-server/migrations"
)

// Absent leaves a policy field alone, null clears it, a value sets it.
func TestBloemPlatformAccountUpdateDecodesTriState(t *testing.T) {
	var req BloemPlatformAccountUpdateRequest
	if err := json.Unmarshal([]byte(`{"max_streams":3,"library_ids":null}`), &req); err != nil {
		t.Fatal(err)
	}
	if !req.MaxStreams.Set || req.MaxStreams.Value == nil || *req.MaxStreams.Value != 3 {
		t.Fatalf("max_streams = %+v, want set to 3", req.MaxStreams)
	}
	if !req.LibraryIDs.Set || req.LibraryIDs.Value != nil {
		t.Fatalf("library_ids = %+v, want set to null", req.LibraryIDs)
	}
	if req.MaxTranscodes.Set || req.DownloadAllowed.Set {
		t.Fatalf("absent fields were set: %+v %+v", req.MaxTranscodes, req.DownloadAllowed)
	}
}

func TestBloemPlatformAccountPlanFieldsComeTogether(t *testing.T) {
	h := &AdminHandler{}
	for _, tc := range []struct {
		key      string
		revision int64
		status   int
	}{
		{key: "standard", revision: 0, status: http.StatusBadRequest},
		{key: "", revision: 2, status: http.StatusBadRequest},
		{key: "standard", revision: -1, status: http.StatusBadRequest},
		// Both given, but this handler has no plan store.
		{key: " standard ", revision: 2, status: http.StatusServiceUnavailable},
	} {
		rec := httptest.NewRecorder()
		key := tc.key
		if _, ok := h.bloemPlatformPlanRequested(rec, &key, tc.revision); ok || rec.Code != tc.status {
			t.Fatalf("%q/%d: ok=%v status=%d, want %d", tc.key, tc.revision, ok, rec.Code, tc.status)
		}
	}
	rec := httptest.NewRecorder()
	key := ""
	if planned, ok := h.bloemPlatformPlanRequested(rec, &key, 0); planned || !ok {
		t.Fatal("no plan fields must mean no plan")
	}
}

func TestBloemPlatformAccountCreateRefusesABadBody(t *testing.T) {
	rec := httptest.NewRecorder()
	(&AdminHandler{}).HandleBloemPlatformAccountCreate(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
}

type stubPlatformRow struct {
	scan func(...any) error
}

func (r stubPlatformRow) Scan(dest ...any) error { return r.scan(dest...) }

type stubPlatformTx struct {
	pgx.Tx
	defaultOrgID uuid.UUID
	execSQLs     []string
	execErrOn    string
	execErr      error
	committed    bool
	rolledBack   bool
}

func (t *stubPlatformTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	if strings.Contains(sql, "FROM organizations WHERE is_default") {
		return stubPlatformRow{scan: func(dest ...any) error {
			*(dest[0].(*uuid.UUID)) = t.defaultOrgID
			return nil
		}}
	}
	return stubPlatformRow{scan: func(...any) error { return pgx.ErrNoRows }}
}

func (t *stubPlatformTx) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	t.execSQLs = append(t.execSQLs, sql)
	if t.execErrOn != "" && strings.Contains(sql, t.execErrOn) {
		return pgconn.CommandTag{}, t.execErr
	}
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func (t *stubPlatformTx) Commit(context.Context) error {
	t.committed = true
	return nil
}

func (t *stubPlatformTx) Rollback(context.Context) error {
	t.rolledBack = true
	return nil
}

type stubPlatformBeginner struct {
	tx *stubPlatformTx
}

func (b stubPlatformBeginner) Begin(context.Context) (pgx.Tx, error) { return b.tx, nil }

type stubPlatformAccountProvisioner struct {
	gotTx    pgx.Tx
	gotInput auth.CreateAccountInput
	user     *models.User
	err      error
}

func (p *stubPlatformAccountProvisioner) CreateAccountInTransaction(_ context.Context, tx pgx.Tx, input auth.CreateAccountInput) (*models.User, error) {
	p.gotTx = tx
	p.gotInput = input
	return p.user, p.err
}

type stubDirectEntitlementProvisioner struct {
	gotTx        pgx.Tx
	gotActorID   int
	gotAccountID int
	gotKey       string
	gotRevision  int64
	result       entitlements.ApplyResult
	err          error
}

func (s *stubDirectEntitlementProvisioner) ApplyDefaultAccountTemplate(context.Context, int, int, string, int64, bool) (entitlements.ApplyResult, error) {
	return s.result, s.err
}

func (s *stubDirectEntitlementProvisioner) ApplyDefaultAccountTemplateInTransaction(_ context.Context, tx pgx.Tx, actorID, accountID int, key string, revision int64, _ bool) (entitlements.ApplyResult, error) {
	s.gotTx = tx
	s.gotActorID = actorID
	s.gotAccountID = accountID
	s.gotKey = key
	s.gotRevision = revision
	return s.result, s.err
}

func TestBloemPlatformAccountCreateAtomicCommitSingleTx(t *testing.T) {
	tx := &stubPlatformTx{defaultOrgID: uuid.New()}
	prov := &stubPlatformAccountProvisioner{user: &models.User{ID: 77, Username: "alice", Email: "alice@example.com", Enabled: true}}
	direct := &stubDirectEntitlementProvisioner{result: entitlements.ApplyResult{
		AccountID: 77, TemplateKey: "standard", TemplateRevision: 3, GroupID: 19,
	}}
	h := &AdminHandler{}
	h.SetDirectEntitlements(direct)

	disabled := false
	req := BloemPlatformAccountCreateRequest{
		Username:                    "alice",
		Email:                       "alice@example.com",
		Enabled:                     &disabled,
		CreateDefaultProfile:        true,
		DefaultProfileName:          "Alice",
		EntitlementTemplateKey:      "standard",
		EntitlementTemplateRevision: 3,
	}
	input := auth.CreateAccountInput{
		User:           models.CreateUserInput{Username: "alice", Email: "alice@example.com", Role: models.RoleUser},
		DefaultProfile: auth.DefaultProfileOptions{Enabled: true, Name: "Alice"},
	}

	var auditedTx pgx.Tx
	var auditedUser *models.User
	id, applied, err := h.createBloemPlatformAccountInTx(
		context.Background(),
		stubPlatformBeginner{tx: tx},
		prov,
		5,
		input,
		req,
		true,
		func(_ context.Context, gotTx pgx.Tx, u *models.User) (*auditmutation.Entry, error) {
			auditedTx = gotTx
			auditedUser = u
			return nil, nil
		},
	)
	if err != nil {
		t.Fatalf("createBloemPlatformAccountInTx: %v", err)
	}
	if id != 77 || applied != 3 {
		t.Fatalf("got id=%d applied=%d, want 77/3", id, applied)
	}
	if !tx.committed {
		t.Fatal("transaction was not committed")
	}
	if prov.gotTx != tx || direct.gotTx != tx || auditedTx != tx {
		t.Fatal("account creation, plan application, and audit did not run on the same transaction")
	}
	if direct.gotActorID != 5 || direct.gotAccountID != 77 || direct.gotKey != "standard" || direct.gotRevision != 3 {
		t.Fatalf("direct apply args = actor:%d account:%d key:%q rev:%d", direct.gotActorID, direct.gotAccountID, direct.gotKey, direct.gotRevision)
	}
	if auditedUser == nil || auditedUser.Enabled || auditedUser.AccessGroupID == nil || *auditedUser.AccessGroupID != 19 {
		t.Fatalf("audited user state = %+v, want disabled and group 19", auditedUser)
	}
	var syncedProfile, disabledUser bool
	for _, sql := range tx.execSQLs {
		if strings.Contains(sql, "UPDATE user_profiles") {
			syncedProfile = true
		}
		if strings.Contains(sql, "UPDATE users SET enabled = false") {
			disabledUser = true
		}
	}
	if !syncedProfile || !disabledUser {
		t.Fatalf("expected profile group sync and disable update inside tx; execs=%v", tx.execSQLs)
	}
}

func TestBloemPlatformAccountCreateRollsBackOnPlanAssignmentFailure(t *testing.T) {
	cases := []struct {
		name       string
		planErr    error
		wantStatus int
	}{
		{name: "template not found", planErr: entitlements.ErrTemplateNotFound, wantStatus: http.StatusUnprocessableEntity},
		{name: "template unavailable", planErr: entitlements.ErrTemplateUnavailable, wantStatus: http.StatusUnprocessableEntity},
		{name: "unexpected db failure", planErr: errors.New("boom"), wantStatus: http.StatusInternalServerError},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tx := &stubPlatformTx{defaultOrgID: uuid.New()}
			prov := &stubPlatformAccountProvisioner{user: &models.User{ID: 88, Username: "bob", Email: "bob@example.com", Enabled: true}}
			direct := &stubDirectEntitlementProvisioner{err: tc.planErr}
			h := &AdminHandler{}
			h.SetDirectEntitlements(direct)

			auditCalled := false
			req := BloemPlatformAccountCreateRequest{
				Username:                    "bob",
				Email:                       "bob@example.com",
				CreateDefaultProfile:        true,
				EntitlementTemplateKey:      "missing-plan",
				EntitlementTemplateRevision: 9,
			}
			input := auth.CreateAccountInput{
				User:           models.CreateUserInput{Username: "bob", Email: "bob@example.com", Role: models.RoleUser},
				DefaultProfile: auth.DefaultProfileOptions{Enabled: true, Name: "bob"},
			}

			_, _, err := h.createBloemPlatformAccountInTx(
				context.Background(),
				stubPlatformBeginner{tx: tx},
				prov,
				1,
				input,
				req,
				true,
				func(context.Context, pgx.Tx, *models.User) (*auditmutation.Entry, error) {
					auditCalled = true
					return nil, nil
				},
			)
			var planErr bloemPlatformPlanError
			if !errors.As(err, &planErr) || !errors.Is(planErr.err, tc.planErr) {
				t.Fatalf("err = %v, want bloemPlatformPlanError wrapping %v", err, tc.planErr)
			}
			if tx.committed {
				t.Fatal("transaction committed despite plan assignment failure")
			}
			if !tx.rolledBack {
				t.Fatal("transaction was not rolled back on plan assignment failure")
			}
			if auditCalled {
				t.Fatal("audit record was written despite plan assignment failure")
			}
			rec := httptest.NewRecorder()
			writeBloemPlatformPlanError(rec, planErr.err)
			if rec.Code != tc.wantStatus {
				t.Fatalf("http status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}

func TestBloemPlatformAccountCreateRollsBackOnDisableUpdateFailure(t *testing.T) {
	tx := &stubPlatformTx{
		defaultOrgID: uuid.New(),
		execErrOn:    "UPDATE users SET enabled = false",
		execErr:      errors.New("disable failed"),
	}
	prov := &stubPlatformAccountProvisioner{user: &models.User{ID: 99, Username: "carol", Email: "carol@example.com", Enabled: true}}
	direct := &stubDirectEntitlementProvisioner{result: entitlements.ApplyResult{AccountID: 99, TemplateKey: "standard", TemplateRevision: 1, GroupID: 12}}
	h := &AdminHandler{}
	h.SetDirectEntitlements(direct)

	disabled := false
	req := BloemPlatformAccountCreateRequest{
		Username:                    "carol",
		Email:                       "carol@example.com",
		Enabled:                     &disabled,
		EntitlementTemplateKey:      "standard",
		EntitlementTemplateRevision: 1,
	}
	input := auth.CreateAccountInput{
		User: models.CreateUserInput{Username: "carol", Email: "carol@example.com", Role: models.RoleUser},
	}

	_, _, err := h.createBloemPlatformAccountInTx(context.Background(), stubPlatformBeginner{tx: tx}, prov, 1, input, req, true, nil)
	if err == nil {
		t.Fatal("expected error from disable update")
	}
	if tx.committed || !tx.rolledBack {
		t.Fatalf("committed=%v rolledBack=%v, want false/true", tx.committed, tx.rolledBack)
	}
}

func TestBloemPlatformAccountCreateRollsBackOrphanAccountOnPlanFailureDB(t *testing.T) {
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect test db: %v", err)
	}
	defer pool.Close()
	if err := database.RunMigrations(ctx, pool, migrations.FS, "sql"); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	userRepo := auth.NewUserRepository(pool)
	storeProvider := pgstore.NewPostgresProvider(pool)
	entitlementStore := entitlements.NewTemplateStore(pool)

	h := NewAdminHandler(userRepo, pool, storeProvider)
	h.AccessGroups = access.NewTenantGroupStore(pool)
	h.SetDirectEntitlements(entitlementStore)

	username := "orphan-check-" + uuid.NewString()[:8]
	email := username + "@example.com"
	body := `{"username":"` + username + `","email":"` + email + `","password":"LongEnoughPassword!123","create_default_profile":true,"entitlement_template_key":"nonexistent-plan","entitlement_template_revision":99}`
	rec := httptest.NewRecorder()
	h.HandleBloemPlatformAccountCreate(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d body = %s, want 422", rec.Code, rec.Body.String())
	}

	var userCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE username = $1`, username).Scan(&userCount); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if userCount != 0 {
		t.Fatalf("orphaned user count = %d, want 0", userCount)
	}
}
