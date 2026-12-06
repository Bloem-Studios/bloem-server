package bookrequests

import "github.com/google/uuid"

// BookRequestEvent is a secret-free state transition notice emitted after a
// book request is created or updated.
type BookRequestEvent struct {
	RequestID      string `json:"request_id"`
	OrganizationID string `json:"organization_id"`
	MediaType      string `json:"media_type"`
	Status         string `json:"status"`
	Outcome        string `json:"outcome"`
	Fulfilment     string `json:"fulfilment"`
	UserID         int    `json:"user_id"`
	ProfileID      string `json:"profile_id"`
	Revision       int    `json:"revision"`
}

// BookRequestEventObserver receives secret-free book request state transitions.
type BookRequestEventObserver func(BookRequestEvent)

// SetEventObserver registers a callback notified after book request state
// transitions commit. Passing nil clears the observer.
func (s *Service) SetEventObserver(fn BookRequestEventObserver) {
	if s == nil {
		return
	}
	s.eventMu.Lock()
	s.eventObserver = fn
	s.eventMu.Unlock()
}

func (s *Service) emitEvent(req Request) {
	if s == nil {
		return
	}
	s.eventMu.RLock()
	observer := s.eventObserver
	s.eventMu.RUnlock()
	if observer == nil {
		return
	}
	var orgID string
	if req.OrganizationID != uuid.Nil {
		orgID = req.OrganizationID.String()
	}
	observer(BookRequestEvent{
		RequestID:      req.ID,
		OrganizationID: orgID,
		MediaType:      req.MediaType,
		Status:         req.Status,
		Outcome:        req.Outcome,
		Fulfilment:     req.Fulfilment,
		UserID:         req.RequestedByUserID,
		ProfileID:      req.RequestedByProfileID,
		Revision:       int(req.Revision),
	})
}
