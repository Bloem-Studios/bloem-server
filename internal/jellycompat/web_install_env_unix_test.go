//go:build unix

package jellycompat

import (
	"context"
	"testing"
)

// git and npm run code from the Jellyfin Web checkout (lifecycle scripts,
// build plugins). They must not see the server's secrets, only what the
// install needs.
func TestWebInstallCommandRunnerKeepsServerSecretsOut(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:secret@db/silo")
	t.Setenv("SECRET_KEY", "server-secret")
	t.Setenv("PATH", "/usr/bin:/bin")
	run := webInstallCommandRunner(t.TempDir(), "")
	script := `test -z "$DATABASE_URL" && test -z "$SECRET_KEY" && test -n "$PATH" && test -n "$npm_config_cache" && test -n "$NODE_OPTIONS"`
	if err := run(context.Background(), "", []string{"/bin/sh", "-c", script}, ""); err != nil {
		t.Fatalf("install command saw the wrong environment: %v", err)
	}
}
