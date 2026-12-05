package promotions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/Silo-Server/silo-server/internal/notifications"
	"github.com/Silo-Server/silo-server/internal/sections/recipes"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

// DefaultHomePosition is where the synthetic `promoted` home section lands
// when no active promotion carries a placement.home_position hint.
const DefaultHomePosition = 1

// Viewer identifies the profile a delivery is evaluated for. LibraryIDs nil
// means the profile's library access is unrestricted.
type Viewer struct {
	UserID     int    `json:"user_id"`
	ProfileID  string `json:"profile_id"`
	LibraryIDs []int  `json:"library_ids"`
}

// Query selects cards for one surface. ContentID (detail / pre_playback)
// lets promotions with placement.content_ids restrict themselves to items.
type Query struct {
	Surface   string `json:"surface"`
	ContentID string `json:"content_id"`
	Viewer    Viewer `json:"viewer"`
}

// Service is the promotions store: admin CRUD plus per-profile delivery
// (window + organization scope + targeting + dismissals).
type Service struct {
	pool      *pgxpool.Pool
	clock     recipes.Clock
	stores    userstore.UserStoreProvider
	evaluator Evaluator
}

// NewService constructs the service. clock nil means the real clock (tests
// inject a deterministic Clock); stores nil disables dismissal filtering.
func NewService(pool *pgxpool.Pool, clock recipes.Clock, stores userstore.UserStoreProvider) *Service {
	return NewServiceWithEvaluator(pool, clock, stores, Engine{})
}

// NewServiceWithEvaluator injects the presentation evaluator. A nil evaluator
// fails closed for delivery; admin CRUD continues to use the host repository.
func NewServiceWithEvaluator(pool *pgxpool.Pool, clock recipes.Clock, stores userstore.UserStoreProvider, evaluator Evaluator) *Service {
	if clock == nil {
		clock = recipes.RealClock{}
	}
	return &Service{pool: pool, clock: clock, stores: stores, evaluator: evaluator}
}

// Now exposes the evaluation instant (the injected clock).
func (s *Service) Now() time.Time { return s.clock.Now().UTC() }

const promoColumns = `id, organization_id, surfaces, placement, kicker, headline, subtitle, image_url, image_width, image_height,
	deeplink, cta, priority, starts_at, ends_at, targeting, dismissible, created_by, created_at, updated_at`

func scanPromotion(row pgx.Row) (*Promotion, error) {
	var (
		p         Promotion
		placement []byte
		cta       []byte
		targeting []byte
		createdBy *int
	)
	if err := row.Scan(&p.ID, &p.OrganizationID, &p.Surfaces, &placement, &p.Kicker, &p.Headline, &p.Subtitle, &p.ImageURL,
		&p.ImageWidth, &p.ImageHeight, &p.Deeplink, &cta, &p.Priority, &p.StartsAt, &p.EndsAt, &targeting, &p.Dismissible,
		&createdBy, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if len(placement) > 0 {
		if err := json.Unmarshal(placement, &p.Placement); err != nil {
			return nil, fmt.Errorf("promotions: decode placement for %s: %w", p.ID, err)
		}
	}
	if len(cta) > 0 {
		var c CTA
		if err := json.Unmarshal(cta, &c); err != nil {
			return nil, fmt.Errorf("promotions: decode cta for %s: %w", p.ID, err)
		}
		p.CTA = &c
	}
	if len(targeting) > 0 {
		if err := json.Unmarshal(targeting, &p.Targeting); err != nil {
			return nil, fmt.Errorf("promotions: decode targeting for %s: %w", p.ID, err)
		}
	}
	if p.Targeting.Audience == "" {
		p.Targeting.Audience = notifications.AudienceAll
	}
	if createdBy != nil {
		p.CreatedBy = *createdBy
	}
	if p.Surfaces == nil {
		p.Surfaces = []string{}
	}
	p.StartsAt, p.EndsAt = p.StartsAt.UTC(), p.EndsAt.UTC()
	return &p, nil
}

func (s *Service) queryPromotions(ctx context.Context, sql string, args ...any) ([]Promotion, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Promotion, 0, 8)
	for rows.Next() {
		p, err := scanPromotion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func encode(n Normalized) (placement, cta, targeting []byte) {
	placement, _ = json.Marshal(n.Placement)
	if n.CTA != nil {
		cta, _ = json.Marshal(n.CTA)
	}
	targeting, _ = json.Marshal(n.Targeting)
	return placement, cta, targeting
}

// Create validates and stores a promotion authored by createdBy.
func (s *Service) Create(ctx context.Context, createdBy int, in Input) (*Promotion, error) {
	n, err := Normalize(in)
	if err != nil {
		return nil, err
	}
	placement, cta, targeting := encode(n)
	row := s.pool.QueryRow(ctx, `
		INSERT INTO promotions (id, organization_id, surfaces, placement, kicker, headline, subtitle, image_url, image_width, image_height,
			deeplink, cta, priority, starts_at, ends_at, targeting, dismissible, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
		RETURNING `+promoColumns,
		ulid.Make().String(), n.OrganizationID, n.Surfaces, placement, n.Kicker, n.Headline, n.Subtitle, n.ImageURL, n.ImageWidth, n.ImageHeight,
		n.Deeplink, cta, n.Priority, n.StartsAt, n.EndsAt, targeting, n.Dismissible, createdBy)
	p, err := scanPromotion(row)
	if err != nil {
		return nil, wrapWriteError("create", err)
	}
	return p, nil
}

// Update replaces every editable field (full-body PUT semantics).
func (s *Service) Update(ctx context.Context, id string, in Input) (*Promotion, error) {
	n, err := Normalize(in)
	if err != nil {
		return nil, err
	}
	placement, cta, targeting := encode(n)
	row := s.pool.QueryRow(ctx, `
		UPDATE promotions
		SET organization_id = $2, surfaces = $3, placement = $4, kicker = $5, headline = $6, subtitle = $7, image_url = $8,
			image_width = $9, image_height = $10, deeplink = $11, cta = $12, priority = $13, starts_at = $14, ends_at = $15,
			targeting = $16, dismissible = $17, updated_at = now()
		WHERE id = $1
		RETURNING `+promoColumns,
		id, n.OrganizationID, n.Surfaces, placement, n.Kicker, n.Headline, n.Subtitle, n.ImageURL, n.ImageWidth, n.ImageHeight,
		n.Deeplink, cta, n.Priority, n.StartsAt, n.EndsAt, targeting, n.Dismissible)
	p, err := scanPromotion(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, wrapWriteError("update", err)
	}
	return p, nil
}

// Delete removes a promotion; unknown ids return ErrNotFound.
func (s *Service) Delete(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM promotions WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("promotions: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Get returns one promotion by id.
func (s *Service) Get(ctx context.Context, id string) (*Promotion, error) {
	p, err := scanPromotion(s.pool.QueryRow(ctx, `SELECT `+promoColumns+` FROM promotions WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("promotions: get: %w", err)
	}
	return p, nil
}

// List returns every promotion (admin view): highest priority first, then
// soonest window.
func (s *Service) List(ctx context.Context) ([]Promotion, error) {
	return s.queryPromotions(ctx, `SELECT `+promoColumns+` FROM promotions ORDER BY priority DESC, starts_at, id`)
}

// Active returns the cards to deliver for q: promotions whose window
// contains now, that list the surface, are deployment-wide or belong to one
// of the viewer's active organizations, whose targeting matches the viewer,
// that are not restricted to other content ids, and that the profile has
// not dismissed. Highest priority first.
func (s *Service) Active(ctx context.Context, q Query) ([]Card, error) {
	result, err := s.activeDelivery(ctx, q)
	return result.Cards, err
}

// ActiveHome returns home cards and the first selected card's placement.
func (s *Service) ActiveHome(ctx context.Context, viewer Viewer) ([]Card, int, error) {
	result, err := s.activeDelivery(ctx, Query{Surface: SurfaceHome, Viewer: viewer})
	return result.Cards, result.HomePosition, err
}

func (s *Service) activeDelivery(ctx context.Context, q Query) (DeliveryResult, error) {
	result, err := s.evaluateDelivery(ctx, q)
	if err != nil {
		// A presentation evaluator failure must not take down home/item/playback.
		// Host repository/authority errors retain their existing behavior.
		var evaluatorErr *deliveryEvaluatorError
		if errors.As(err, &evaluatorErr) && ctx.Err() == nil {
			slog.ErrorContext(ctx, "promotions: evaluation", "component", "promotions", "error", err)
			return DeliveryResult{Cards: []Card{}, HomePosition: DefaultHomePosition}, nil
		}
	}
	if err == nil && result.Cards == nil {
		result.Cards = []Card{}
	}
	return result, err
}

type deliveryEvaluatorError struct{ error }

func (e *deliveryEvaluatorError) Unwrap() error { return e.error }

// ErrEvaluatorResponse reports an evaluator selection outside the candidates
// the host supplied.
var ErrEvaluatorResponse = errors.New("promotions: invalid evaluator response")

// validateOrder accepts a subset of allowed in allowed's order.
func validateOrder(selected, allowed []string) error {
	next := 0
	for _, id := range selected {
		for next < len(allowed) && allowed[next] != id {
			next++
		}
		if next == len(allowed) {
			return fmt.Errorf("%w: unknown, duplicate, or out-of-order id %q", ErrEvaluatorResponse, id)
		}
		next++
	}
	return nil
}

func (s *Service) evaluateDelivery(ctx context.Context, q Query) (DeliveryResult, error) {
	empty := DeliveryResult{HomePosition: DefaultHomePosition}

	if !IsSurface(q.Surface) {
		return empty, invalid("surface must be one of home, detail, pre_playback, in_playback")
	}
	if q.Surface == SurfaceInPlayback {
		if q.ContentID == "" {
			return empty, invalid("content_id is required for in_playback")
		}
		// Unknown profile classification must never deliver an overlay.
		if s.stores == nil || q.Viewer.ProfileID == "" {
			return empty, nil
		}
		store, err := s.stores.ForUser(ctx, q.Viewer.UserID)
		if err != nil {
			return empty, err
		}
		if store == nil {
			return empty, nil
		}
		profile, err := store.GetProfile(ctx, q.Viewer.ProfileID)
		if err != nil {
			return empty, err
		}
		if profile == nil || profile.IsChild {
			return empty, nil
		}
	}
	// Conservative retrieval avoids decoding inactive history and bounds the
	// facts given to the evaluator, which makes the final selection.
	now := s.Now()
	promos, err := s.queryPromotions(ctx, `
		SELECT `+promoColumns+` FROM promotions
		WHERE $1 = ANY(surfaces) AND starts_at <= $2 AND $2 < ends_at
		  AND (organization_id IS NULL OR organization_id IN (
		        SELECT m.organization_id
		        FROM organization_memberships m
		        JOIN organizations o ON o.id = m.organization_id
		        WHERE m.account_id = $3 AND m.status = 'active' AND o.status = 'active'))
		ORDER BY priority DESC, starts_at, id`, q.Surface, now, q.Viewer.UserID)
	if err != nil {
		return empty, fmt.Errorf("promotions: active: %w", err)
	}
	if len(promos) == 0 {
		return empty, nil
	}

	if s.evaluator == nil {
		return empty, &deliveryEvaluatorError{errors.New("promotions: evaluator unavailable")}
	}
	dismissed := s.dismissed(ctx, q.Viewer, q.Surface)
	dismissedIDs := make([]string, 0, len(promos))
	// Only current scoped candidates can be affected by dismissal facts.
	// Iterating repository order also keeps the process payload deterministic.
	for _, p := range promos {
		if _, ok := dismissed[p.ID]; ok {
			dismissedIDs = append(dismissedIDs, p.ID)
		}
	}
	candidates, err := s.evaluator.Candidates(ctx, CandidateInput{Promotions: promos, Query: q, Now: now, DismissedIDs: dismissedIDs})
	if err != nil {
		return empty, &deliveryEvaluatorError{err}
	}
	allIDs := make([]string, len(promos))
	for i, p := range promos {
		allIDs[i] = p.ID
	}
	if err := validateOrder(candidates.IDs, allIDs); err != nil {
		return empty, &deliveryEvaluatorError{err}
	}
	selected := make(map[string]bool, len(candidates.IDs))
	for _, id := range candidates.IDs {
		selected[id] = true
	}
	kept := make([]Promotion, 0, len(candidates.IDs))
	var role string
	var roleLoaded bool
	var orgs map[string]bool
	for _, p := range promos {
		if !selected[p.ID] {
			continue
		}
		switch p.Targeting.Audience {
		case notifications.AudienceRole:
			if !roleLoaded {
				role, err = s.viewerRole(ctx, q.Viewer.UserID)
				roleLoaded = true
				if err != nil {
					return empty, err
				}
			}
		case notifications.AudienceOrganization:
			if orgs == nil {
				orgs, err = s.viewerOrganizations(ctx, q.Viewer.UserID)
				if err != nil {
					return empty, err
				}
			}
		}
		kept = append(kept, p)
	}
	result, err := s.evaluator.Deliver(ctx, DeliveryInput{Promotions: kept, Viewer: q.Viewer, Role: role, Organizations: orgs})
	if err != nil {
		return empty, &deliveryEvaluatorError{err}
	}
	return result, nil
}

func (s *Service) viewerOrganizations(ctx context.Context, userID int) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT m.organization_id::text
		FROM organization_memberships m
		JOIN organizations o ON o.id = m.organization_id
		WHERE m.account_id = $1 AND m.status = 'active' AND o.status = 'active'`, userID)
	if err != nil {
		return nil, fmt.Errorf("promotions: viewer organizations: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("promotions: viewer organizations: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (s *Service) viewerRole(ctx context.Context, userID int) (string, error) {
	var role *string
	err := s.pool.QueryRow(ctx, `SELECT role FROM users WHERE id = $1`, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("promotions: viewer role: %w", err)
	}
	if role == nil {
		return "", nil
	}
	return *role, nil
}

// Dismiss records that the profile does not want promotion id on surface
// again. It writes the per-profile home dismissal store under
// DismissalSurface(surface), which delivery reads back through dismissed.
// Repeating it refreshes the stamp.
func (s *Service) Dismiss(ctx context.Context, v Viewer, surface, id string) error {
	if !IsSurface(surface) {
		return invalid("surface must be one of home, detail, pre_playback, in_playback")
	}
	if id == "" || len(id) > maxDismissedIDLen {
		return invalid("promotion id must be 1 to %d bytes", maxDismissedIDLen)
	}
	if s.stores == nil || v.UserID <= 0 || v.ProfileID == "" {
		return ErrDismissalUnavailable
	}
	if s.pool != nil {
		p, err := s.Get(ctx, id)
		if err != nil {
			return err
		}
		if !p.Dismissible {
			return invalid("promotion is not dismissible")
		}
	}
	store, err := s.stores.ForUser(ctx, v.UserID)
	if err != nil {
		return fmt.Errorf("promotions: user store: %w", err)
	}
	if store == nil {
		return ErrDismissalUnavailable
	}
	return store.UpsertHomeDismissal(ctx, userstore.HomeItemDismissal{
		ProfileID:   v.ProfileID,
		Surface:     DismissalSurface(surface),
		MediaItemID: id,
		DismissedAt: s.Now().Format(time.RFC3339),
	})
}

// maxDismissedIDLen bounds a dismissed promotion id; ids are ULIDs.
const maxDismissedIDLen = 64

// ErrDismissalUnavailable means no per-profile store can hold a dismissal.
var ErrDismissalUnavailable = errors.New("promotions: dismissals unavailable")

// dismissed lists the promotion ids the profile dismissed on the surface.
// Store failures degrade to "nothing dismissed" (logged), never to an error.
func (s *Service) dismissed(ctx context.Context, v Viewer, surface string) map[string]struct{} {
	out := map[string]struct{}{}
	if s.stores == nil || v.UserID <= 0 || v.ProfileID == "" {
		return out
	}
	store, err := s.stores.ForUser(ctx, v.UserID)
	if err != nil || store == nil {
		slog.ErrorContext(ctx, "promotions: user store", "component", "promotions", "error", err)
		return out
	}
	rows, err := store.ListHomeDismissals(ctx, v.ProfileID, DismissalSurface(surface))
	if err != nil {
		slog.ErrorContext(ctx, "promotions: listing dismissals", "component", "promotions", "error", err)
		return out
	}
	for _, d := range rows {
		out[d.MediaItemID] = struct{}{}
	}
	return out
}

// wrapWriteError maps a foreign-key violation on organization_id to a
// validation error, everything else to an internal error.
func wrapWriteError(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return invalid("organization_id does not exist")
	}
	return fmt.Errorf("promotions: %s: %w", op, err)
}
