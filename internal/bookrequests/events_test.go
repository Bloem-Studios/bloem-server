package bookrequests

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

func TestBookRequestEventEmitDeliversExpectedFields(t *testing.T) {
	t.Parallel()

	orgID := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	svc := NewService(nil, nil)

	var got []BookRequestEvent
	svc.SetEventObserver(func(ev BookRequestEvent) {
		got = append(got, ev)
	})

	svc.emitEvent(Request{
		ID:                   "req-42",
		OrganizationID:       orgID,
		MediaType:            "audiobook",
		Title:                "Private Title",
		Author:               "Private Author",
		Note:                 "Private Note",
		Status:               "approved",
		Outcome:              "active",
		OutcomeReason:        "Private Reason",
		Fulfilment:           "retrying",
		RequestedByUserID:    7,
		RequestedByProfileID: "profile-a",
		Revision:             3,
	})

	if len(got) != 1 {
		t.Fatalf("expected 1 event, got %d", len(got))
	}
	want := BookRequestEvent{
		RequestID:      "req-42",
		OrganizationID: orgID.String(),
		MediaType:      "audiobook",
		Status:         "approved",
		Outcome:        "active",
		Fulfilment:     "retrying",
		UserID:         7,
		ProfileID:      "profile-a",
		Revision:       3,
	}
	if got[0] != want {
		t.Fatalf("event = %+v, want %+v", got[0], want)
	}

	svc.emitEvent(Request{ID: "req-nil-org", MediaType: "book"})
	if len(got) != 2 {
		t.Fatalf("expected 2 events, got %d", len(got))
	}
	if got[1].OrganizationID != "" {
		t.Fatalf("expected empty OrganizationID for uuid.Nil, got %q", got[1].OrganizationID)
	}

	svc.SetEventObserver(nil)
	svc.emitEvent(Request{ID: "req-after-clear"})
	if len(got) != 2 {
		t.Fatalf("expected no events after clearing observer, got %d", len(got))
	}
}

func TestBookRequestEventNilSafe(t *testing.T) {
	t.Parallel()

	var nilSvc *Service
	nilSvc.SetEventObserver(func(BookRequestEvent) {
		t.Fatal("nil service must not invoke event observer")
	})
	nilSvc.emitEvent(Request{ID: "req-nil"})

	svc := NewService(nil, nil)
	svc.emitEvent(Request{ID: "req-no-observer"})
}

func TestBookRequestEventConcurrentRace(t *testing.T) {
	t.Parallel()

	svc := NewService(nil, nil)
	var count atomic.Int64
	observer := func(BookRequestEvent) {
		count.Add(1)
	}
	svc.SetEventObserver(observer)

	req := Request{
		ID:                   "req-race",
		OrganizationID:       uuid.New(),
		MediaType:            "book",
		Status:               "pending",
		Outcome:              "active",
		RequestedByUserID:    9,
		RequestedByProfileID: "profile-race",
		Revision:             1,
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				if idx%2 == 0 {
					svc.SetEventObserver(observer)
				} else {
					svc.emitEvent(req)
				}
			}
		}(i)
	}
	wg.Wait()

	if count.Load() == 0 {
		t.Fatal("expected concurrent emitEvent calls to deliver events")
	}
}
