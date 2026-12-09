package api

import (
	"errors"
	"testing"
)

// Without a viewer resolver an import or webhook delivery cannot learn what
// its profile may open, so it matches nothing rather than everything.
func TestImportProfileAccessFailsClosedWithoutResolver(t *testing.T) {
	access, err := bloemImportProfileAccess(nil, nil)(t.Context(), 1, "profile")
	if !errors.Is(err, errImportScopeUnavailable) || access != nil {
		t.Fatalf("access = %v, err = %v; want the scope reported unavailable", access != nil, err)
	}
}
