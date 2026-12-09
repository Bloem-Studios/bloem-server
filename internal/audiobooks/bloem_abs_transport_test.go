package audiobooks

import (
	"context"
	"testing"

	"github.com/Silo-Server/silo-server/internal/access"
)

type fixedScopeResolver struct{ scope access.Scope }

func (f fixedScopeResolver) Resolve(context.Context, access.ResolveInput) (access.Scope, error) {
	return f.scope, nil
}

// The ABS filter carries the scope's playback and download policy, so the ABS
// byte routes can refuse a browse-only principal while it still browses.
func TestResolveABSAccessCarriesBloemTransportDenials(t *testing.T) {
	browseOnly := NewABSAccessResolver(nil, nil, fixedScopeResolver{access.Scope{AllowedLibraryIDs: []int{7}}})
	filter, err := browseOnly.ResolveABSAccess(context.Background(), "42", "p1")
	if err != nil {
		t.Fatal(err)
	}
	if !filter.PlaybackDenied || !filter.DownloadDenied {
		t.Fatalf("browse-only filter = %+v, want playback and download denied", filter.BloemTransportDenials)
	}
	if len(filter.AllowedLibraryIDs) != 1 || filter.AllowedLibraryIDs[0] != 7 {
		t.Fatalf("library scope = %v, want [7]", filter.AllowedLibraryIDs)
	}

	member := NewABSAccessResolver(nil, nil, fixedScopeResolver{access.Scope{PlaybackAllowed: true, DownloadAllowed: true}})
	filter, err = member.ResolveABSAccess(context.Background(), "42", "p1")
	if err != nil {
		t.Fatal(err)
	}
	if filter.PlaybackDenied || filter.DownloadDenied {
		t.Fatalf("member filter = %+v, want nothing denied", filter.BloemTransportDenials)
	}
}
