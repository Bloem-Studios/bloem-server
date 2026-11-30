package apiv2

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/tenancy"
)

type fakeIssueReporting map[uuid.UUID]bool

func (f fakeIssueReporting) Enabled(_ context.Context, id uuid.UUID) (bool, error) {
	if id == failingIssueOrganization {
		return false, errors.New("database down")
	}
	enabled, ok := f[id]
	return enabled || !ok, nil
}

var failingIssueOrganization = uuid.MustParse("00000000-0000-0000-0000-0000000000ff")

// runIssueGate runs the gate for operation id as a viewer of organization
// org (uuid.Nil: no tenant on the request) and reports whether it answered.
func runIssueGate(t *testing.T, deps Dependencies, id string, org uuid.UUID) (bool, *httptest.ResponseRecorder) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/v2/issues", nil)
	if org != uuid.Nil {
		r = r.WithContext(tenancy.WithContext(r.Context(), tenancy.Context{OrganizationID: org}))
	}
	w := httptest.NewRecorder()
	return bloemIssueReportingGate(deps, humachi.NewContext(&huma.Operation{OperationID: id}, r, w)), w
}

func TestBloemIssueReportingGate(t *testing.T) {
	off, on := uuid.New(), uuid.New()
	deps := Dependencies{}
	deps.IssueReporting = fakeIssueReporting{off: false, on: true}

	t.Run("status of a switched-off organization says disabled", func(t *testing.T) {
		answered, w := runIssueGate(t, deps, "getIssueStatus", off)
		if !answered || w.Code != http.StatusOK {
			t.Fatalf("answered=%v code=%d, want the gate to answer 200", answered, w.Code)
		}
		var status IssueFeatureStatus
		if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		if status.State != StateDisabled || status.Allowed == nil || *status.Allowed {
			t.Fatalf("status = %+v, want disabled and not allowed", status)
		}
	})

	for _, op := range []string{"createIssueReport", "addIssueReportComment", "reopenIssueReport"} {
		t.Run(op+" is refused for a switched-off organization", func(t *testing.T) {
			answered, w := runIssueGate(t, deps, op, off)
			if !answered || w.Code != TypeCapabilityDisabled.Status {
				t.Fatalf("answered=%v code=%d, want %d", answered, w.Code, TypeCapabilityDisabled.Status)
			}
		})
	}

	// Silo answers these itself: reading, resolving or withdrawing one's own
	// report, organizations left on or never set, and requests with no tenant.
	for _, c := range []struct {
		name, op string
		org      uuid.UUID
	}{
		{"own reports stay readable", "listIssueReports", off},
		{"a report can still be withdrawn", "withdrawIssueReport", off},
		{"a report can still be resolved", "resolveIssueReport", off},
		{"an organization left on reports", "createIssueReport", on},
		{"an organization never set reports", "createIssueReport", uuid.New()},
		{"a request without a tenant follows Silo", "createIssueReport", uuid.Nil},
		{"other operations are untouched", "getWatchTrickplay", off},
	} {
		t.Run(c.name, func(t *testing.T) {
			if answered, w := runIssueGate(t, deps, c.op, c.org); answered {
				t.Fatalf("gate answered %d, want Silo's handler to run", w.Code)
			}
		})
	}

	t.Run("without the switch wired Silo decides", func(t *testing.T) {
		if answered, _ := runIssueGate(t, Dependencies{}, "createIssueReport", off); answered {
			t.Fatal("gate answered without a store")
		}
	})

	t.Run("a failed read fails closed", func(t *testing.T) {
		answered, w := runIssueGate(t, deps, "createIssueReport", failingIssueOrganization)
		if !answered || w.Code != http.StatusInternalServerError {
			t.Fatalf("answered=%v code=%d, want 500", answered, w.Code)
		}
	})
}
