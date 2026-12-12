package handlers

import (
	"errors"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/streamtoken"
)

// New HLS plans carry the signed recipe as the {st} path segment of Silo's
// path-reference routes rather than in the st query parameter. The control
// mint rebuilds a lost session from that token too, as it does from the query
// form.
func TestBloemControlMintRebuildsFromAPathReferencePlan(t *testing.T) {
	f, sessionID := newControlRebuildFixture(t)
	token, err := streamtoken.Sign(f.apiDirectCard(sessionID).ToClaims(), controlRebuildSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	f.saveLiveAttempt(t, sessionID, "plan:current", streamtoken.HLSReferencePath(sessionID, token)+"/master.m3u8")
	if _, err := f.manager.GetSession(sessionID); !errors.Is(err, playback.ErrSessionNotFound) {
		t.Fatalf("precondition: this process must not hold the session, err = %v", err)
	}
	if _, _, err := f.socket.Mint(f.authority.ctx, f.authority.identity, sessionID, controlInstallation); err != nil {
		t.Fatalf("mint for a live session with a path-reference plan: %v", err)
	}
	if _, err := f.manager.GetSession(sessionID); err != nil {
		t.Fatalf("the mint did not rebuild the session from the path-reference token: %v", err)
	}
}
