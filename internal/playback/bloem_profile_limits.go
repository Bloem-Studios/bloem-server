package playback

import "context"

// ProfileSessionLimitProvider receives the validated active playback profile.
type ProfileSessionLimitProvider func(context.Context, int, string) (SessionLimits, error)

type limitProfileKey struct{}

// WithLimitProfile attaches profileID to ctx so Silo's account-shaped limit
// helpers (limitsForUser, CheckTranscodingAllowed) resolve the active profile's
// organization group without widening Silo's signatures.
func WithLimitProfile(ctx context.Context, profileID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, limitProfileKey{}, profileID)
}

func limitProfileFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	profileID, _ := ctx.Value(limitProfileKey{}).(string)
	return profileID
}

func (m *SessionManager) SetProfileLimitProvider(provider ProfileSessionLimitProvider) {
	if provider == nil {
		m.SetLimitProvider(nil)
		return
	}
	m.SetLimitProvider(func(ctx context.Context, userID int) (SessionLimits, error) {
		return provider(ctx, userID, limitProfileFromContext(ctx))
	})
}

func (m *SessionManager) limitsForProfile(ctx context.Context, userID int, profileID string) (SessionLimits, error) {
	return m.limitsForUser(WithLimitProfile(ctx, profileID), userID)
}
