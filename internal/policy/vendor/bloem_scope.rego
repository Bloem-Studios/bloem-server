package silo.scope

import rego.v1

# Bloem tenancy is opt-in on the viewer resolver. With a tenant present every
# scope is bounded by the tenant's libraries, so an otherwise unrestricted
# profile reports the tenant libraries it hid. scope.rego's library_decision
# takes this branch first.

bloem_tenant_library_decision(i) := result if {
	effective := effective_libraries(i)
	allowed := bloem_tenant_bounded_libraries(i, effective)
	result := {
		"unrestricted": false,
		"allowed_library_ids": subtract(allowed, disabled_ids(i)),
		"disabled_library_ids": [],
		"hidden_library_ids": intersect(allowed, disabled_ids(i)),
		"libraries_restricted": true,
	}
}

bloem_tenant_present(i) if {
	object.get(object.get(i, "tenant", {}), "present", false) == true
}

bloem_tenant_bounded_libraries(i, effective) := bloem_tenant_library_ids(i) if {
	effective.unrestricted
} else := intersect(bloem_tenant_library_ids(i), effective.allowed_library_ids)

bloem_tenant_library_ids(i) := unique_sorted(ids) if {
	ids := object.get(i, "tenant_library_ids", [])
	is_array(ids)
} else := []

# bloem_merged_allowed preserves Silo's fail-closed default when an override
# explicitly restricts libraries ({"unrestricted": false} without
# allowed_library_ids -> []), while letting a non-library override (such as
# {"max_playback_quality": "720p"}) keep a tenant-restricted base list.
bloem_merged_allowed(base, override, disabled) := subtract(intersect(base.allowed_library_ids, override.allowed_library_ids), disabled) if {
	"allowed_library_ids" in object.keys(override)
} else := [] if {
	"unrestricted" in object.keys(override)
} else := subtract(base.allowed_library_ids, disabled)

# bloem_hidden_candidates follows bloem_merged_allowed for a profile's hidden
# libraries: an override's library list narrows them, an explicit
# restriction without a list hides nothing, and any other override keeps them.
bloem_hidden_candidates(base, override) := intersect(own_hidden(base), override.allowed_library_ids) if {
	"allowed_library_ids" in object.keys(override)
} else := [] if {
	"unrestricted" in object.keys(override)
} else := unique_sorted(own_hidden(base))
