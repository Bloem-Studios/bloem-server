package permissioncatalog

import (
	"slices"
	"testing"
)

func TestAssignableIncludesAccessAdultInStableOrder(t *testing.T) {
	want := []string{AccessAdult, MarkerEdit, MetadataCuration, WatchLiveTV}
	got := Assignable()
	if !slices.Equal(got, want) {
		t.Fatalf("Assignable() = %v, want %v", got, want)
	}
	if !IsAssignable(AccessAdult) {
		t.Fatalf("IsAssignable(%q) = false, want true", AccessAdult)
	}
	if AccessAdult != "access_adult" {
		t.Fatalf("AccessAdult = %q, want %q", AccessAdult, "access_adult")
	}
	if IsAssignable("unknown_permission") {
		t.Fatal("IsAssignable(unknown_permission) = true, want false")
	}

	// Mutating the returned slice must not mutate the canonical catalog.
	got[0] = "tampered"
	if !slices.Equal(Assignable(), want) {
		t.Fatalf("Assignable() mutated after caller edit: %v", Assignable())
	}
}
