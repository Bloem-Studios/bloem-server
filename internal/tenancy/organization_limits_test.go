package tenancy

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type stubOrgLimitsRow struct {
	scan func(...any) error
}

func (r stubOrgLimitsRow) Scan(dest ...any) error { return r.scan(dest...) }

type stubOrgLimitsTx struct {
	pgx.Tx
	orgExists     bool
	orgID         uuid.UUID
	name          string
	status        OrganizationStatus
	reason        string
	ownerID       *int
	slots         int
	transcodes    int
	membersUsed   int
	lockQuery     string
	updatedStatus OrganizationStatus
	updatedReason string
	updatedSlots  int
	updatedTrans  int
}

func (t *stubOrgLimitsTx) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	switch {
	case strings.Contains(sql, "FROM organizations WHERE id = $1"):
		t.lockQuery = sql
		return stubOrgLimitsRow{scan: func(dest ...any) error {
			if !t.orgExists {
				return pgx.ErrNoRows
			}
			*(dest[0].(*uuid.UUID)) = t.orgID
			*(dest[1].(*string)) = t.name
			*(dest[2].(*string)) = ""
			*(dest[3].(*string)) = ""
			*(dest[4].(*int)) = t.slots
			*(dest[5].(*int)) = t.transcodes
			*(dest[6].(*OrganizationStatus)) = t.status
			*(dest[7].(*string)) = t.reason
			*(dest[8].(**int)) = t.ownerID
			*(dest[9].(*time.Time)) = now
			*(dest[10].(*time.Time)) = now
			return nil
		}}
	case strings.Contains(sql, "SELECT count(*) FROM organization_memberships"):
		return stubOrgLimitsRow{scan: func(dest ...any) error {
			*(dest[0].(*int)) = t.membersUsed
			return nil
		}}
	case strings.Contains(sql, "UPDATE organizations SET slots = $2"):
		t.updatedSlots = args[1].(int)
		t.updatedTrans = args[2].(int)
		t.updatedStatus = args[3].(OrganizationStatus)
		t.updatedReason = args[4].(string)
		return stubOrgLimitsRow{scan: func(dest ...any) error {
			*(dest[0].(*uuid.UUID)) = t.orgID
			*(dest[1].(*string)) = t.name
			*(dest[2].(*string)) = ""
			*(dest[3].(*string)) = ""
			*(dest[4].(*int)) = t.updatedSlots
			*(dest[5].(*int)) = t.updatedTrans
			*(dest[6].(*OrganizationStatus)) = t.updatedStatus
			*(dest[7].(*string)) = t.updatedReason
			*(dest[8].(**int)) = t.ownerID
			*(dest[9].(*time.Time)) = now
			*(dest[10].(*time.Time)) = now
			return nil
		}}
	default:
		return stubOrgLimitsRow{scan: func(...any) error { return pgx.ErrNoRows }}
	}
}

func TestUpdateOrganizationLimitsInTransactionUnit(t *testing.T) {
	ctx := context.Background()
	store := &Store{}
	owner := 7
	orgID := uuid.New()

	t.Run("updates limits on non-reseller UI-created organization without external_service_id filter", func(t *testing.T) {
		tx := &stubOrgLimitsTx{
			orgExists:   true,
			orgID:       orgID,
			name:        "Studio Org",
			status:      OrganizationActive,
			ownerID:     &owner,
			membersUsed: 2,
		}
		got, err := store.UpdateOrganizationLimitsInTransaction(ctx, tx, orgID, 10, 4)
		if err != nil {
			t.Fatalf("UpdateOrganizationLimitsInTransaction: %v", err)
		}
		if strings.Contains(tx.lockQuery, "external_service_id IS NOT NULL") {
			t.Fatalf("canonical org limits must not require external_service_id, got SQL: %s", tx.lockQuery)
		}
		if got.ID != orgID || got.Slots != 10 || got.Transcodes != 4 || got.SlotsUsed != 2 || got.Frozen {
			t.Fatalf("got = %+v", got)
		}
	})

	t.Run("downgrading below active members triggers quota freeze", func(t *testing.T) {
		tx := &stubOrgLimitsTx{
			orgExists:   true,
			orgID:       orgID,
			name:        "Studio Org",
			status:      OrganizationActive,
			ownerID:     &owner,
			membersUsed: 4,
		}
		got, err := store.UpdateOrganizationLimitsInTransaction(ctx, tx, orgID, 2, 1)
		if err != nil {
			t.Fatalf("UpdateOrganizationLimitsInTransaction: %v", err)
		}
		if !got.Frozen || got.FrozenReason != TenantFrozenReasonQuota {
			t.Fatalf("got = %+v, want quota-frozen", got)
		}
	})

	t.Run("rejects invalid limits and missing organization", func(t *testing.T) {
		tx := &stubOrgLimitsTx{orgExists: false}
		if _, err := store.UpdateOrganizationLimitsInTransaction(ctx, tx, orgID, 0, 1); !errors.Is(err, ErrTenantOrganizationInvalid) {
			t.Fatalf("slots=0 err = %v, want ErrTenantOrganizationInvalid", err)
		}
		if _, err := store.UpdateOrganizationLimitsInTransaction(ctx, tx, orgID, 2, -1); !errors.Is(err, ErrTenantOrganizationInvalid) {
			t.Fatalf("transcodes=-1 err = %v, want ErrTenantOrganizationInvalid", err)
		}
		if _, err := store.UpdateOrganizationLimitsInTransaction(ctx, tx, orgID, 2, 1); !errors.Is(err, ErrTenantOrganizationNotFound) {
			t.Fatalf("missing org err = %v, want ErrTenantOrganizationNotFound", err)
		}
	})
}
