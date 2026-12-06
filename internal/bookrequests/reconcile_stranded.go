package bookrequests

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// IsStrandedDispatch reports whether a dispatch row is failed or retry-exhausted
// against a retired or absent integration while at least one active replacement
// integration exists.
func IsStrandedDispatch(activeIntegrationIDs map[string]struct{}, integrationID, providerStatus string, failureCount, maxFailures int) bool {
	if len(activeIntegrationIDs) == 0 {
		return false
	}
	if _, active := activeIntegrationIDs[integrationID]; active {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(providerStatus), "failed") {
		return true
	}
	return maxFailures > 0 && failureCount >= maxFailures
}

func activeIntegrationSet(ids []string) map[string]struct{} {
	out := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id != "" {
			out[id] = struct{}{}
		}
	}
	return out
}

func maxFailuresForMediaType(mediaType string) (int, bool) {
	switch mediaType {
	case "book":
		return ebookMaxFailures, true
	case "audiobook":
		return audiobookMaxFailures, true
	default:
		return 0, false
	}
}

type strandedCandidate struct {
	requestID      string
	integrationID  string
	providerStatus string
	failureCount   int
}

// ReassignStrandedFailed finds approved, active book or audiobook requests in
// orgID whose failed or retry-exhausted dispatch points at an integration ID
// absent from activeIntegrationIDs, clears the retired dispatch state (and any
// cascading acquisition state) so no retired descriptor, failure count, or
// lease blocks re-dispatch, resets the request fulfilment to awaiting_fulfilment,
// and triggers an immediate reconciliation pass onto the live integration.
//
// When activeIntegrationIDs contains no non-empty IDs, reassignment is refused
// and (0, nil) is returned without mutating state.
func (s *Service) ReassignStrandedFailed(ctx context.Context, orgID uuid.UUID, mediaType string, activeIntegrationIDs []string) (int, error) {
	if orgID == uuid.Nil {
		return 0, ErrInvalid
	}
	maxFailures, ok := maxFailuresForMediaType(mediaType)
	if !ok {
		return 0, ErrInvalid
	}
	activeSet := activeIntegrationSet(activeIntegrationIDs)
	if len(activeSet) == 0 {
		return 0, nil
	}
	if s == nil || s.pool == nil {
		return 0, ErrInvalid
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	candidates, err := loadStrandedCandidatesTx(ctx, tx, orgID, mediaType)
	if err != nil {
		return 0, err
	}

	strandedIDs := filterStrandedRequestIDs(candidates, activeSet, maxFailures)
	if len(strandedIDs) == 0 {
		return 0, tx.Commit(ctx)
	}

	// Remove the retired dispatch row (cascading bloem_audiobook_request_acquisitions)
	// so claimEbook/claimAudiobook immediately selects and freezes the live
	// replacement integration without carrying over the retired backend's
	// descriptor, failure count, status, or lease.
	if _, err = tx.Exec(ctx, `DELETE FROM bloem_ebook_request_dispatches WHERE request_id = ANY($1::uuid[])`, strandedIDs); err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, `UPDATE bloem_book_requests
 SET fulfilment = 'awaiting_fulfilment', outcome_reason = '', revision = revision + 1, updated_at = now()
 WHERE id = ANY($1::uuid[]) AND organization_id = $2 AND media_type = $3 AND outcome = 'active' AND status = 'approved'`, strandedIDs, orgID, mediaType); err != nil {
		return 0, err
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, err
	}

	s.triggerReconcile()
	return len(strandedIDs), nil
}

func loadStrandedCandidatesTx(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, mediaType string) ([]strandedCandidate, error) {
	rows, err := tx.Query(ctx, `SELECT d.request_id::text, d.integration_id, d.provider_status, d.failure_count
 FROM bloem_ebook_request_dispatches d
 JOIN bloem_book_requests r ON r.id = d.request_id
 WHERE r.organization_id = $1
   AND r.media_type = $2
   AND r.outcome = 'active'
   AND r.status = 'approved'
   AND (d.lease_until IS NULL OR d.lease_until <= now())
 FOR UPDATE OF d, r SKIP LOCKED`, orgID, mediaType)
	if err != nil {
		return nil, err
	}
	var out []strandedCandidate
	for rows.Next() {
		var c strandedCandidate
		if err = rows.Scan(&c.requestID, &c.integrationID, &c.providerStatus, &c.failureCount); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	return out, nil
}

func filterStrandedRequestIDs(candidates []strandedCandidate, activeSet map[string]struct{}, maxFailures int) []string {
	var stranded []string
	for _, c := range candidates {
		if IsStrandedDispatch(activeSet, c.integrationID, c.providerStatus, c.failureCount, maxFailures) {
			stranded = append(stranded, c.requestID)
		}
	}
	return stranded
}
