package adultbridge

// PermissionAccessAdult is the Tier 3 permission key required for adult bridge access.
const PermissionAccessAdult = "access_adult"

// Machine-readable deny reasons emitted by EvaluateAccess in strict tier order.
const (
	DenyPlatformDisabled        = "platform_disabled"
	DenyOrganizationNotEntitled = "organization_not_entitled"
	DenyPreviewForbidden        = "preview_forbidden"
	DenyPermissionDenied        = "permission_denied"
	DenyChildProfileForbidden   = "child_profile_forbidden"
	DenyMaturityLimitActive     = "maturity_limit_active"
	DenyPINRequired             = "pin_required"
	DenyPINVerificationRequired = "pin_verification_required"
	DenyProfileNotOptedIn       = "profile_not_opted_in"
	DenyAgeConfirmationRequired = "age_confirmation_required"
)

// AccessInput captures all 4 tiers of authority required to allow adult bridge access.
type AccessInput struct {
	// Tier 1: Platform-level bridge enablement.
	PlatformEnabled bool

	// Tier 2: Organization-level entitlement (default false).
	OrgEntitled bool

	// Tier 3: Account plan / access group authorization.
	HasAccessAdultPermission bool
	IsPreviewOrBrowseOnly    bool

	// Tier 4: Profile-level opt-in, maturity, and interactive PIN controls.
	ProfileOptedIn         bool
	AgeConfirmed           bool
	IsChildProfile         bool
	MaxContentRating       string
	MaxAdvisoryAge         int
	HasPIN                 bool
	InteractivePINVerified bool
}

// AccessDecision represents the result of EvaluateAccess.
type AccessDecision struct {
	Allowed    bool
	DenyReason string
}

// EvaluateAccess enforces the 4-tier default-deny gatekeeper in strict order.
func EvaluateAccess(in AccessInput) AccessDecision {
	if !in.PlatformEnabled {
		return deny(DenyPlatformDisabled)
	}
	if !in.OrgEntitled {
		return deny(DenyOrganizationNotEntitled)
	}
	if in.IsPreviewOrBrowseOnly {
		return deny(DenyPreviewForbidden)
	}
	if !in.HasAccessAdultPermission {
		return deny(DenyPermissionDenied)
	}
	return evaluateProfileTier(in)
}

func evaluateProfileTier(in AccessInput) AccessDecision {
	if in.IsChildProfile {
		return deny(DenyChildProfileForbidden)
	}
	if in.MaxContentRating != "" || in.MaxAdvisoryAge > 0 {
		return deny(DenyMaturityLimitActive)
	}
	if !in.HasPIN {
		return deny(DenyPINRequired)
	}
	if !in.InteractivePINVerified {
		return deny(DenyPINVerificationRequired)
	}
	if !in.ProfileOptedIn {
		return deny(DenyProfileNotOptedIn)
	}
	if !in.AgeConfirmed {
		return deny(DenyAgeConfirmationRequired)
	}
	return AccessDecision{Allowed: true}
}

func deny(reason string) AccessDecision {
	return AccessDecision{
		Allowed:    false,
		DenyReason: reason,
	}
}
