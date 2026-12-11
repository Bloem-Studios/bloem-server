package requests

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/tenancy"
)

type tenantHomeRowsStore struct {
	*fakeStore
	byOrg map[uuid.UUID][]*Request
}

func (s *tenantHomeRowsStore) ListAdminInOrganization(_ context.Context, orgID uuid.UUID, filter ListFilter) ([]*Request, error) {
	var out []*Request
	for _, req := range s.byOrg[orgID] {
		if filter.RequestedByUserID > 0 && req.RequestedByUserID != filter.RequestedByUserID {
			continue
		}
		if filter.RequestedByProfileID != "" && req.RequestedByProfileID != filter.RequestedByProfileID {
			continue
		}
		out = append(out, req)
	}
	return out, nil
}

func TestTenantRequestedTitlesScopesHomeRowsToOrganization(t *testing.T) {
	orgA := uuid.New()
	orgB := uuid.New()
	now := time.Now().UTC()

	reqA := &Request{
		ID:                   "req-a",
		MediaType:            MediaTypeMovie,
		TMDBID:               101,
		Outcome:              OutcomeActive,
		Status:               StatusCompleted,
		RequestedByUserID:    1,
		RequestedByProfileID: "p-a",
		CreatedAt:            now,
	}
	reqB := &Request{
		ID:                   "req-b",
		MediaType:            MediaTypeMovie,
		TMDBID:               202,
		Outcome:              OutcomeActive,
		Status:               StatusCompleted,
		RequestedByUserID:    2,
		RequestedByProfileID: "p-b",
		CreatedAt:            now,
	}

	base := newFakeStore()
	base.requests[reqA.ID] = reqA
	base.requests[reqB.ID] = reqB
	store := &tenantHomeRowsStore{
		fakeStore: base,
		byOrg: map[uuid.UUID][]*Request{
			orgA: {reqA},
			orgB: {reqB},
		},
	}
	presence := &fakePresence{
		available: map[MediaType]map[int]bool{
			MediaTypeMovie: {101: true, 202: true},
		},
	}

	svc := NewService(store, &fakeTMDBClient{}, presence)
	reader := TenantRequestedTitles(svc)

	ctxA := tenancy.WithContext(context.Background(), tenancy.Context{OrganizationID: orgA, AccountID: 1})
	idsA, err := reader.AvailableRequestedContentIDs(ctxA, 0, "")
	if err != nil {
		t.Fatalf("org A AvailableRequestedContentIDs: %v", err)
	}
	wantA := []string{fakePresenceContentID(MediaTypeMovie, 101)}
	if !slices.Equal(idsA, wantA) {
		t.Fatalf("org A recently requested = %v, want %v", idsA, wantA)
	}

	ctxB := tenancy.WithContext(context.Background(), tenancy.Context{OrganizationID: orgB, AccountID: 2})
	idsB, err := reader.AvailableRequestedContentIDs(ctxB, 0, "")
	if err != nil {
		t.Fatalf("org B AvailableRequestedContentIDs: %v", err)
	}
	wantB := []string{fakePresenceContentID(MediaTypeMovie, 202)}
	if !slices.Equal(idsB, wantB) {
		t.Fatalf("org B recently requested = %v, want %v", idsB, wantB)
	}
}
