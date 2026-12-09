package audiobooks

import (
	"slices"
	"strconv"
	"testing"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/audiobooks/abs"
	"github.com/Silo-Server/silo-server/internal/catalog"
)

// A profile that requires an advisory age sees no audiobook (none carries
// one), so the ABS authors list must not name their authors either, although
// the precomputed author view, freshly refreshed, still counts them. Upstream
// candidate from the 2026-12-09 audit.
func TestABSAuthorsFollowRequiredAdvisoryAgeDB(t *testing.T) {
	f := seedABSItemsFixture(t)
	ctx := t.Context()
	store := f.store
	if err := store.RefreshAuthorCounts(ctx, 0); err != nil {
		t.Fatalf("refresh author view: %v", err)
	}
	author := strconv.FormatInt(f.authorID, 10)
	listed := func(limits access.MaturityLimits) bool {
		t.Helper()
		authors, _, err := store.ListLibraryAuthors(ctx, int64(f.folderID), 0, 0, "name", false, catalog.AccessFilter{MaturityLimits: limits})
		if err != nil {
			t.Fatalf("ListLibraryAuthors: %v", err)
		}
		return slices.ContainsFunc(authors, func(a abs.AuthorSummary) bool { return a.ID == author })
	}
	if !listed(access.MaturityLimits{}) {
		t.Fatal("author missing for a profile without limits")
	}
	if !listed(access.MaturityLimits{MaxAdvisoryAge: 13}) {
		t.Fatal("author missing under an advisory-age limit that does not require an age")
	}
	if listed(access.MaturityLimits{MaxAdvisoryAge: 13, RequireAdvisoryAge: true}) {
		t.Error("author listed for a profile that requires an advisory age and can see none of the books")
	}
}
