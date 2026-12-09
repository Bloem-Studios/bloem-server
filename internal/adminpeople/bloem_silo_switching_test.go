package adminpeople

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// On a switchable database stock Silo may serve next, and it reads only
// users.enabled and its own sessions. A suspension from the People page or a
// bulk job must reach both, or the suspended person signs in to Silo again.
func TestPeopleSuspensionReachesSiloWhileSwitching(t *testing.T) {
	f := newAuthorityFixture(t)
	if _, err := f.pool.Exec(f.ctx, `UPDATE public.bloem_silo_switching SET enabled = true WHERE singleton`); err != nil {
		t.Fatal(err)
	}
	enabled := func(id int) bool {
		t.Helper()
		var on bool
		if err := f.pool.QueryRow(f.ctx, `SELECT enabled FROM users WHERE id=$1`, id).Scan(&on); err != nil {
			t.Fatal(err)
		}
		return on
	}
	session := uuid.NewString()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO auth_sessions (id, user_id, expires_at) VALUES ($1, $2, $3)`, session, f.memberID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	if _, err := f.service.UpdateMembership(f.ctx, f.orgA, f.ownerID, f.memberID, f.revision(t, f.memberID), tenancy.MembershipSuspended); err != nil {
		t.Fatalf("suspend member: %v", err)
	}
	var revoked bool
	if err := f.pool.QueryRow(f.ctx, `SELECT revoked_at IS NOT NULL FROM auth_sessions WHERE id=$1`, session).Scan(&revoked); err != nil {
		t.Fatal(err)
	}
	if enabled(f.memberID) || !revoked {
		t.Fatalf("suspended member: enabled=%v session revoked=%v; stock Silo would let them in", enabled(f.memberID), revoked)
	}
	if _, err := f.service.UpdateMembership(f.ctx, f.orgA, f.ownerID, f.memberID, f.revision(t, f.memberID), tenancy.MembershipActive); err != nil {
		t.Fatalf("reactivate member: %v", err)
	}
	if !enabled(f.memberID) {
		t.Fatal("reactivating the member left the account switched off")
	}

	selection, err := f.service.CreateSelection(f.ctx, f.orgA, Filter{Query: "member@example.test", Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithMutationActor(f.ctx, MutationActor{AccountID: f.adminID, Authority: AuthorityOrganizationAdmin})
	queued, err := f.service.EnqueueBulk(ctx, f.orgA, f.adminID, BulkAction{SelectionToken: selection.Token, Kind: BulkSuspendMemberships})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.ProcessBulkJob(ctx, f.orgA, queued.JobID); err != nil {
		t.Fatal(err)
	}
	f.assertMembershipStatusAndRevision(t, f.orgA, f.memberID, "suspended", f.revision(t, f.memberID))
	if enabled(f.memberID) {
		t.Fatal("a bulk suspension left the account enabled, so stock Silo lets them sign in")
	}
}
