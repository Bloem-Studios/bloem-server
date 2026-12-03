package apiv2

import (
	"net/http"
	"testing"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
)

// A playback source whose storage is unavailable is its own retryable v2
// problem, not the 503 status default, and keeps its Retry-After.
func TestPlaybackSourceUnavailableProblem(t *testing.T) {
	problem := playbackProblem(&handlers.PlaybackOperationError{
		Status: http.StatusServiceUnavailable, Code: handlers.PlaybackCodeSourceUnavailable, Message: "Source media is temporarily unavailable", RetryAfter: 5,
	})
	if problem.Status != http.StatusServiceUnavailable || problem.Type != TypePlaybackSourceUnavailable.URI() {
		t.Fatalf("problem = %+v, want %s", problem, TypePlaybackSourceUnavailable.URI())
	}
	if got := problem.GetHeaders().Get("Retry-After"); got != "5" {
		t.Fatalf("Retry-After = %q, want 5", got)
	}
	if TypeForStatus(http.StatusServiceUnavailable) != TypeDependencyUnavailable {
		t.Fatalf("503 default = %+v, want dependency_unavailable", TypeForStatus(http.StatusServiceUnavailable))
	}

	fonts := playbackSubtitleFontProblem(&handlers.APIError{Status: http.StatusServiceUnavailable, Code: handlers.PlaybackCodeSourceUnavailable, Message: "Source media is temporarily unavailable", RetryAfter: 5})
	if fonts.Type != TypePlaybackSourceUnavailable.URI() {
		t.Fatalf("subtitle fonts problem = %+v, want %s", fonts, TypePlaybackSourceUnavailable.URI())
	}
}
