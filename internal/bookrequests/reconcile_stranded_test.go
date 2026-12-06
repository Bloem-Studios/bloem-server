package bookrequests

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestIsStrandedDispatch(t *testing.T) {
	t.Parallel()

	active := map[string]struct{}{"bsr_live_1": {}, "ri_live_2": {}}
	cases := []struct {
		name           string
		activeIDs      map[string]struct{}
		integrationID  string
		providerStatus string
		failureCount   int
		maxFailures    int
		want           bool
	}{
		{"active integration failed stays untouched", active, "bsr_live_1", "failed", 5, 5, false},
		{"active integration exhausted stays untouched", active, "ri_live_2", "unknown", 5, 5, false},
		{"retired integration with failed status is stranded", active, "ri_retired_old", "failed", 0, 5, true},
		{"retired integration with failed status mixed case is stranded", active, "ri_retired_old", " FAILED ", 1, 5, true},
		{"retired integration at max failures is stranded", active, "ri_retired_old", "unknown", 5, 5, true},
		{"retired integration above max failures is stranded", active, "ri_retired_old", "unknown", 8, 5, true},
		{"absent integration id failed is stranded", active, "", "failed", 5, 5, true},
		{"retired integration queued non-failed stays untouched", active, "ri_retired_old", "queued", 0, 5, false},
		{"retired integration downloading non-failed stays untouched", active, "ri_retired_old", "downloading", 2, 5, false},
		{"retired integration review stays untouched", active, "ri_retired_old", "review", 0, 5, false},
		{"retired integration completed stays untouched", active, "ri_retired_old", "completed", 0, 5, false},
		{"retired integration below max failures stays untouched", active, "ri_retired_old", "unknown", 4, 5, false},
		{"empty active set refuses reassignment", map[string]struct{}{}, "ri_retired_old", "failed", 5, 5, false},
		{"nil active set refuses reassignment", nil, "ri_retired_old", "failed", 5, 5, false},
		{"zero maxFailures does not mark zero failures as exhausted", active, "ri_retired_old", "unknown", 0, 0, false},
		{"zero maxFailures still flags explicit failed status", active, "ri_retired_old", "failed", 0, 0, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := IsStrandedDispatch(tc.activeIDs, tc.integrationID, tc.providerStatus, tc.failureCount, tc.maxFailures)
			if got != tc.want {
				t.Fatalf("IsStrandedDispatch(%v, %q, %q, %d, %d) = %v, want %v",
					tc.activeIDs, tc.integrationID, tc.providerStatus, tc.failureCount, tc.maxFailures, got, tc.want)
			}
		})
	}
}

func TestIsStrandedReassignGuards(t *testing.T) {
	t.Parallel()

	orgID := uuid.New()
	triggered := 0
	svc := NewService(nil, nil)
	svc.SetReconcileTrigger(func() { triggered++ })

	// Empty or whitespace-only active integration list refuses reassignment safely.
	count, err := svc.ReassignStrandedFailed(t.Context(), orgID, "book", nil)
	if err != nil || count != 0 {
		t.Fatalf("empty active list: got (%d, %v), want (0, nil)", count, err)
	}
	count, err = svc.ReassignStrandedFailed(t.Context(), orgID, "audiobook", []string{"", "   "})
	if err != nil || count != 0 {
		t.Fatalf("blank active list: got (%d, %v), want (0, nil)", count, err)
	}
	if triggered != 0 {
		t.Fatalf("reconcile trigger must not fire when active set is empty, got %d", triggered)
	}

	// Invalid orgID, unsupported mediaType, and nil pool fail cleanly.
	if _, err = svc.ReassignStrandedFailed(t.Context(), uuid.Nil, "book", []string{"bsr_1"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil orgID: got %v, want ErrInvalid", err)
	}
	if _, err = svc.ReassignStrandedFailed(t.Context(), orgID, "movie", []string{"bsr_1"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid mediaType: got %v, want ErrInvalid", err)
	}
	if _, err = svc.ReassignStrandedFailed(t.Context(), orgID, "book", []string{"bsr_1"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil pool: got %v, want ErrInvalid", err)
	}
	if triggered != 0 {
		t.Fatalf("reconcile trigger must not fire on error, got %d", triggered)
	}
}
