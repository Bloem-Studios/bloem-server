package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	AdminContextTokenLifetime = 15 * time.Minute
	adminContextKeyDomain     = "bloem:admin-context:v1"
)

var ErrInvalidAdminContext = errors.New("invalid administrative context")

type AdminScope string

const (
	AdminScopePlatform     AdminScope = "platform"
	AdminScopeOrganization AdminScope = "organization"
)

// AdminContextClaims bind an administrative request to either the Platform or
// one exact organization membership. They are intentionally independent of
// the account-session JWT claims used by legacy routes.
type AdminContextClaims struct {
	AccountID            int
	AccountIncarnationID uuid.UUID
	Scope                AdminScope
	OrganizationID       uuid.UUID
	MembershipID         uuid.UUID
	PolicyRevision       int64
	SecurityRevision     int64
	EffectiveAuthority   string
	ExpiresAt            time.Time
	// SessionID is the login session the context was exchanged from. The
	// context lives no longer than that session: revoking it ends the context
	// on its next request instead of when the token expires.
	SessionID string
	// SupportAccessID names the break-glass support access an organization
	// pass was opened under (bloem_support_access). Such a pass has no
	// membership: its holder is a platform administrator who is not a member
	// of the organization. uuid.Nil for every ordinary pass.
	SupportAccessID uuid.UUID
}

type AdminContextTokenService interface {
	Mint(AdminContextClaims) (string, error)
	Parse(string) (AdminContextClaims, error)
}

type adminContextTokenService struct {
	signingKey []byte
}

type adminContextJWTClaims struct {
	AccountID            int        `json:"account_id"`
	AccountIncarnationID string     `json:"account_incarnation_id,omitempty"`
	Scope                AdminScope `json:"scope"`
	OrganizationID       string     `json:"organization_id,omitempty"`
	MembershipID         string     `json:"membership_id,omitempty"`
	PolicyRevision       int64      `json:"policy_revision,omitempty"`
	SecurityRevision     int64      `json:"security_revision,omitempty"`
	EffectiveAuthority   string     `json:"effective_authority,omitempty"`
	SessionID            string     `json:"session_id,omitempty"`
	SupportAccessID      string     `json:"support_access_id,omitempty"`
	TokenType            string     `json:"token_type"`
	jwt.RegisteredClaims
}

// DeriveAdminContextSigningKey derives a domain-separated HS256 signing key
// for administrative context tokens from the base JWT secret using HMAC-SHA256.
// Rotating the base JWT secret still invalidates all administrative context
// tokens, while preventing cross-domain token confusion with account JWTs.
func DeriveAdminContextSigningKey(secret []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(adminContextKeyDomain))
	return mac.Sum(nil)
}

// NewAdminContextTokenService constructs a signed token service with a fixed,
// maximum 15-minute lifetime using a domain-separated key derived from secret.
// Rotating the account JWT secret also invalidates context sessions.
func NewAdminContextTokenService(secret string) AdminContextTokenService {
	return &adminContextTokenService{signingKey: DeriveAdminContextSigningKey([]byte(secret))}
}

func (s *adminContextTokenService) Mint(claims AdminContextClaims) (string, error) {
	if claims.Scope == AdminScopeOrganization && claims.EffectiveAuthority == "" {
		claims.EffectiveAuthority = "organization_admin"
	}
	if err := validateAdminContextClaims(claims); err != nil {
		return "", err
	}

	now := time.Now().UTC()
	expiresAt := now.Add(AdminContextTokenLifetime)
	if !claims.ExpiresAt.IsZero() && claims.ExpiresAt.Before(expiresAt) {
		expiresAt = claims.ExpiresAt.UTC()
	}
	if !expiresAt.After(now) {
		return "", fmt.Errorf("%w: expiry must be in the future", ErrInvalidAdminContext)
	}

	jwtClaims := adminContextJWTClaims{
		AccountID:          claims.AccountID,
		Scope:              claims.Scope,
		PolicyRevision:     claims.PolicyRevision,
		SecurityRevision:   claims.SecurityRevision,
		EffectiveAuthority: claims.EffectiveAuthority,
		SessionID:          claims.SessionID,
		TokenType:          "admin_context",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(now),
		},
	}
	if claims.AccountIncarnationID != uuid.Nil {
		jwtClaims.AccountIncarnationID = claims.AccountIncarnationID.String()
	}
	if claims.Scope == AdminScopeOrganization {
		jwtClaims.OrganizationID = claims.OrganizationID.String()
		if claims.SupportAccessID == uuid.Nil {
			jwtClaims.MembershipID = claims.MembershipID.String()
		} else {
			jwtClaims.SupportAccessID = claims.SupportAccessID.String()
		}
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwtClaims).SignedString(s.signingKey)
	if err != nil {
		return "", fmt.Errorf("sign administrative context: %w", err)
	}
	return token, nil
}

func (s *adminContextTokenService) Parse(tokenStr string) (AdminContextClaims, error) {
	if tokenStr == "" {
		return AdminContextClaims{}, ErrInvalidAdminContext
	}
	jwtClaims := &adminContextJWTClaims{}
	token, err := jwt.ParseWithClaims(tokenStr, jwtClaims, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return s.signingKey, nil
	}, jwt.WithIssuedAt())
	if err != nil || !token.Valid || jwtClaims.TokenType != "admin_context" || jwtClaims.ExpiresAt == nil || jwtClaims.IssuedAt == nil {
		return AdminContextClaims{}, fmt.Errorf("%w: token validation failed", ErrInvalidAdminContext)
	}
	issuedAt := jwtClaims.IssuedAt.UTC()
	expiresAt := jwtClaims.ExpiresAt.UTC()
	if !issuedAt.Before(expiresAt) || expiresAt.Sub(issuedAt) > AdminContextTokenLifetime {
		return AdminContextClaims{}, fmt.Errorf("%w: invalid token lifetime", ErrInvalidAdminContext)
	}

	claims := AdminContextClaims{
		AccountID:          jwtClaims.AccountID,
		Scope:              jwtClaims.Scope,
		PolicyRevision:     jwtClaims.PolicyRevision,
		SecurityRevision:   jwtClaims.SecurityRevision,
		EffectiveAuthority: jwtClaims.EffectiveAuthority,
		ExpiresAt:          expiresAt,
		SessionID:          jwtClaims.SessionID,
	}
	if jwtClaims.AccountIncarnationID != "" {
		claims.AccountIncarnationID, err = uuid.Parse(jwtClaims.AccountIncarnationID)
		if err != nil || claims.AccountIncarnationID == uuid.Nil {
			return AdminContextClaims{}, fmt.Errorf("%w: account incarnation id", ErrInvalidAdminContext)
		}
	}
	if claims.Scope != AdminScopeOrganization && jwtClaims.SupportAccessID != "" {
		return AdminContextClaims{}, fmt.Errorf("%w: support access id outside organization scope", ErrInvalidAdminContext)
	}
	if claims.Scope == AdminScopeOrganization {
		var parseErr error
		claims.OrganizationID, parseErr = uuid.Parse(jwtClaims.OrganizationID)
		if parseErr != nil {
			return AdminContextClaims{}, fmt.Errorf("%w: organization id", ErrInvalidAdminContext)
		}
		if jwtClaims.SupportAccessID != "" {
			claims.SupportAccessID, parseErr = uuid.Parse(jwtClaims.SupportAccessID)
			if parseErr != nil || claims.SupportAccessID == uuid.Nil || jwtClaims.MembershipID != "" {
				return AdminContextClaims{}, fmt.Errorf("%w: support access id", ErrInvalidAdminContext)
			}
		} else {
			claims.MembershipID, parseErr = uuid.Parse(jwtClaims.MembershipID)
			if parseErr != nil {
				return AdminContextClaims{}, fmt.Errorf("%w: membership id", ErrInvalidAdminContext)
			}
		}
	}
	if err := validateAdminContextClaims(claims); err != nil {
		return AdminContextClaims{}, err
	}
	return claims, nil
}

func validateAdminContextClaims(claims AdminContextClaims) error {
	if claims.AccountID <= 0 {
		return fmt.Errorf("%w: account id", ErrInvalidAdminContext)
	}
	if claims.AccountIncarnationID == uuid.Nil {
		return fmt.Errorf("%w: account incarnation id", ErrInvalidAdminContext)
	}
	switch claims.Scope {
	case AdminScopePlatform:
		if claims.OrganizationID != uuid.Nil || claims.MembershipID != uuid.Nil || claims.SupportAccessID != uuid.Nil || claims.PolicyRevision != 0 || claims.SecurityRevision != 0 || claims.EffectiveAuthority != "" {
			return fmt.Errorf("%w: platform scope cannot carry organization authority", ErrInvalidAdminContext)
		}
	case AdminScopeOrganization:
		if claims.SupportAccessID != uuid.Nil {
			// Break-glass support access: a platform administrator who is not a
			// member. No membership, no security revision, and nothing but the
			// platform authority it was opened with.
			if claims.OrganizationID == uuid.Nil || claims.MembershipID != uuid.Nil || claims.SecurityRevision != 0 || claims.PolicyRevision <= 0 || claims.EffectiveAuthority != "platform_admin" {
				return fmt.Errorf("%w: incomplete support access authority", ErrInvalidAdminContext)
			}
			return nil
		}
		if claims.OrganizationID == uuid.Nil || claims.MembershipID == uuid.Nil || claims.PolicyRevision <= 0 || claims.SecurityRevision <= 0 || (claims.EffectiveAuthority != "organization_admin" && claims.EffectiveAuthority != "platform_admin") {
			return fmt.Errorf("%w: incomplete organization authority", ErrInvalidAdminContext)
		}
	default:
		return fmt.Errorf("%w: scope", ErrInvalidAdminContext)
	}
	return nil
}

// PlatformAdminAuthorizer checks the durable account authority that grants
// Platform scope. It is kept separate from organization membership authority.
type PlatformAdminAuthorizer interface {
	IsPlatformAdmin(context.Context, int) (bool, error)
}

type platformAdminAccountStore interface {
	GetByID(context.Context, int) (*models.User, error)
}

type platformAdminAuthorizer struct {
	accounts platformAdminAccountStore
}

func NewPlatformAdminAuthorizer(accounts platformAdminAccountStore) PlatformAdminAuthorizer {
	return &platformAdminAuthorizer{accounts: accounts}
}

// IsDatabasePlatformAdminAuthorizer reports whether authorizer is the standard
// PostgreSQL-backed PlatformAdminAuthorizer wrapping *UserRepository.
func IsDatabasePlatformAdminAuthorizer(authorizer PlatformAdminAuthorizer) bool {
	pa, ok := authorizer.(*platformAdminAuthorizer)
	if !ok || pa == nil {
		return false
	}
	_, isDBRepo := pa.accounts.(*UserRepository)
	return isDBRepo
}

func (a *platformAdminAuthorizer) IsPlatformAdmin(ctx context.Context, accountID int) (bool, error) {
	if a == nil || a.accounts == nil || accountID <= 0 {
		return false, ErrInvalidAdminContext
	}
	account, err := a.accounts.GetByID(ctx, accountID)
	if IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return account != nil && account.Enabled && account.Role == "admin", nil
}
