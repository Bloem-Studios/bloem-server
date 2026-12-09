package api

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/preview"
	"github.com/Silo-Server/silo-server/internal/scanner"
	"github.com/Silo-Server/silo-server/internal/userstore/pgstore"
)

// The native client surface serves a preview guest the same narrowed scope
// /api/v2 does: a title above the preview maturity ceiling is not found there
// either.
func TestBloemClientSurfaceNarrowsPreviewScope(t *testing.T) {
	pool := newV1TenancyDatabase(t)
	ctx := t.Context()
	admin, err := auth.NewUserRepository(pool).Create(ctx, models.CreateUserInput{Username: "surface-admin", Email: "surface-admin@example.test", Password: "synthetic-password", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	previewAdmin := preview.NewAdmin(pool, bloemServerIdentity(Dependencies{DB: pool}))
	shared, err := previewAdmin.EnsureAccount(ctx, admin.ID, "garden-1")
	if err != nil {
		t.Fatal(err)
	}
	var profileID string
	if err := pool.QueryRow(ctx, `SELECT id FROM user_profiles WHERE user_id=$1 AND is_primary`, shared).Scan(&profileID); err != nil {
		t.Fatal(err)
	}
	var library int
	if err := pool.QueryRow(ctx, `INSERT INTO media_folders(type,name,enabled) VALUES('movies','surface-preview',true) RETURNING id`).Scan(&library); err != nil {
		t.Fatal(err)
	}
	for _, seed := range []struct {
		contentID, rating string
		age, fileID       int
	}{{"surface-pg", "PG", 8, 9200001}, {"surface-r", "R", 18, 9200002}} {
		if _, err := pool.Exec(ctx, `INSERT INTO media_items(content_id,type,title,content_rating,content_rating_age) VALUES($1,'movie',$1,$2,$3)`, seed.contentID, seed.rating, seed.age); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO media_item_libraries(content_id,media_folder_id) VALUES($1,$2)`, seed.contentID, library); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO media_files(id,content_id,media_folder_id,file_path,file_size,duration,container,resolution) VALUES($1,$2,$3,'/invented/'||$2||'.mp4',1048576,5400,'mp4','1080p')`, seed.fileID, seed.contentID, library); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := previewAdmin.SetLibraries(ctx, admin.ID, "garden-1", []int{library}); err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	if err := preview.NewStore(pool).Put(ctx, preview.Settings{Enabled: true, Host: "browse.example.test", Issuer: "garden-1", AccountID: shared,
		TicketPublicKeys: []ed25519.PublicKey{pub}, SessionTTL: 2 * time.Hour, IdleTTL: 20 * time.Minute, MaxConcurrent: 200,
		Brand: "Example", StorefrontURL: "https://store.example.test/streaming", LaunchURL: "https://store.example.test/preview/launch",
		MaturityCeiling: "PG"}); err != nil {
		t.Fatal(err)
	}
	bloemPreviewReader(Dependencies{DB: pool}).Invalidate()
	router := NewRouter(Dependencies{
		DB: pool, FolderRepo: catalog.NewFolderRepository(pool), FileRepo: scanner.NewFileRepository(pool),
		SessionMgr: playback.NewSessionManager(4, 2), UserStoreProvider: pgstore.NewPostgresProvider(pool),
		Config: &config.Config{Auth: config.AuthConfig{JWTSecret: "surface-preview-test-secret", AccessTokenExpiry: time.Hour, RefreshTokenExpiry: time.Hour}},
	})
	serverID, err := bloemServerIdentity(Dependencies{DB: pool}).Resolve(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ticket, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{"iss": "garden-1", "aud": serverID, "host": "browse.example.test",
		"jti": uuid.NewString()[:22], "iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "item": "movie:1"}).SignedString(priv)
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, path, bearer string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		r := httptest.NewRequest(method, path, &buf)
		r.Host = "browse.example.test"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Profile-Id", profileID)
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	exchange := do(http.MethodPost, "/api/bloem/v2/preview/sessions", "", map[string]string{"ticket": ticket})
	var session struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(exchange.Body.Bytes(), &session); exchange.Code != http.StatusCreated || err != nil || session.AccessToken == "" {
		t.Fatalf("exchange: %d %s", exchange.Code, exchange.Body)
	}
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/v2/catalog/items/surface-pg", http.StatusOK},
		{"/api/v2/catalog/items/surface-r", http.StatusNotFound},
		{"/api/bloem/v2/watch/items/surface-pg", http.StatusOK},
		{"/api/bloem/v2/watch/items/surface-r", http.StatusNotFound},
	} {
		if w := do(http.MethodGet, tc.path, session.AccessToken, nil); w.Code != tc.want {
			t.Errorf("guest GET %s = %d, want %d: %s", tc.path, w.Code, tc.want, w.Body)
		}
	}
}
