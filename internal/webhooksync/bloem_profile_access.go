package webhooksync

import (
	"context"
	"fmt"

	"github.com/Silo-Server/silo-server/internal/historyimport"
)

// SetProfileAccess installs how a delivery learns what its mapped profile may
// open. A match outside that scope is logged exactly as an ID the catalog
// lacks: unmatched, with no item or title in the event log and no watch state
// written. Without it every catalog item can match. Security fix from the
// 2026-12-09 audit; Silo has the same gap for library-limited profiles
// (upstream candidate).
func (s *Service) SetProfileAccess(resolve historyimport.ProfileAccessFunc) {
	if s != nil {
		s.profileAccess = resolve
	}
}

// scopeMatch keeps match when the profile may open it. Otherwise the record
// matches again through a matcher that sees only what the profile may open,
// so a fallback ID can still find an item it can open.
func (s *Service) scopeMatch(ctx context.Context, userID int, profileID string, record historyimport.Record, match *historyimport.Match) (*historyimport.Match, error) {
	if s.profileAccess == nil {
		return match, nil
	}
	access, err := s.profileAccess(ctx, userID, profileID)
	if err != nil {
		return nil, fmt.Errorf("resolve the profile's access: %w", err)
	}
	if access == nil {
		return match, nil
	}
	open, err := access(ctx, []string{match.MediaItemID})
	if err != nil {
		return nil, fmt.Errorf("check the profile's access: %w", err)
	}
	if open[match.MediaItemID] {
		return match, nil
	}
	scoped, _, err := s.matcher.ScopedTo(access).Match(ctx, record)
	return scoped, err
}
