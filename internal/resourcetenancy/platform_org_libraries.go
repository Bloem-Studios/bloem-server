package resourcetenancy

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// ErrNotPlatformLibrary reports that a media folder exists but belongs to an
// organization rather than the platform, so it cannot be granted or revoked
// as a platform library entitlement.
var ErrNotPlatformLibrary = errors.New("library is not platform-owned")

// PlatformLibraryGrant describes one platform-owned media folder and whether
// an organization currently holds an active entitlement to it.
type PlatformLibraryGrant struct {
	FolderID    int64               `json:"folder_id"`
	Name        string              `json:"name"`
	Type        string              `json:"type"`
	Granted     bool                `json:"granted"`
	Entitlement *LibraryEntitlement `json:"entitlement,omitempty"`
}

// PlatformLibraryGrantResult reports the outcome of granting a platform
// library to an organization, together with the organization's policy revision.
type PlatformLibraryGrantResult struct {
	Library        PlatformLibraryGrant `json:"library"`
	PolicyRevision int64                `json:"policy_revision"`
}

// PlatformLibraryRevokeResult reports the outcome of revoking a platform
// library from an organization, including pruned references and the
// organization's resulting policy revision.
type PlatformLibraryRevokeResult struct {
	FolderID           int64 `json:"folder_id"`
	Revoked            bool  `json:"revoked"`
	AccessGroupsPruned int64 `json:"access_groups_pruned"`
	UsersPruned        int64 `json:"users_pruned"`
	InvitationsPruned  int64 `json:"invitations_pruned"`
	PolicyRevision     int64 `json:"policy_revision"`
}

type platformLibraryQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// ListPlatformLibrariesForOrganization returns every platform-owned media
// folder alongside whether organizationID currently holds a live entitlement
// to it. Private organization-owned libraries are never returned.
func (s *Store) ListPlatformLibrariesForOrganization(ctx context.Context, organizationID uuid.UUID) ([]PlatformLibraryGrant, error) {
	if s == nil || s.pool == nil {
		return nil, ErrResourceUnavailable
	}
	if organizationID == uuid.Nil {
		return nil, tenancy.ErrOrganizationNotFound
	}
	return listPlatformLibrariesForOrganization(ctx, s.pool, organizationID)
}

func listPlatformLibrariesForOrganization(ctx context.Context, querier platformLibraryQuerier, organizationID uuid.UUID) ([]PlatformLibraryGrant, error) {
	var exists bool
	if err := querier.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM organizations WHERE id = $1)`, organizationID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("%w: check organization: %w", ErrResourceUnavailable, err)
	}
	if !exists {
		return nil, tenancy.ErrOrganizationNotFound
	}

	rows, err := querier.Query(ctx, `
		SELECT f.id, f.name, f.type,
		       e.id, e.organization_id, e.status, e.security_revision
		FROM media_folders f
		JOIN resource_owners ro ON ro.id = f.owner_id
		LEFT JOIN organization_entitlements e
		  ON e.organization_id = $1
		 AND e.media_folder_id = f.id
		 AND e.root_owner_id = ro.id
		 AND e.root_kind = 'media_folder'
		 AND e.status IN ('active', 'suspended')
		WHERE ro.kind = 'platform'
		ORDER BY lower(f.name), f.id`, organizationID)
	if err != nil {
		return nil, fmt.Errorf("%w: list platform libraries for organization: %w", ErrResourceUnavailable, err)
	}
	defer rows.Close()

	items := make([]PlatformLibraryGrant, 0)
	for rows.Next() {
		var (
			item                      PlatformLibraryGrant
			entitlementID             *uuid.UUID
			entitlementOrganizationID *uuid.UUID
			status                    *EntitlementStatus
			revision                  *int64
		)
		if err := rows.Scan(
			&item.FolderID, &item.Name, &item.Type,
			&entitlementID, &entitlementOrganizationID, &status, &revision,
		); err != nil {
			return nil, fmt.Errorf("%w: scan platform library grant: %w", ErrResourceUnavailable, err)
		}
		if entitlementID != nil && entitlementOrganizationID != nil && status != nil && revision != nil {
			item.Entitlement = &LibraryEntitlement{
				ID:               *entitlementID,
				OrganizationID:   *entitlementOrganizationID,
				Status:           *status,
				SecurityRevision: *revision,
			}
			item.Granted = *status == EntitlementActive
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: iterate platform libraries for organization: %w", ErrResourceUnavailable, err)
	}
	return items, nil
}

// GrantPlatformLibrary idempotently grants a platform-owned media folder to
// organizationID. If the organization already holds an active entitlement, it
// returns the existing entitlement without modifying revisions. If an existing
// entitlement is suspended, it reactivates it. Organization-owned private
// libraries are refused with ErrNotPlatformLibrary.
func (s *Store) GrantPlatformLibrary(ctx context.Context, organizationID uuid.UUID, folderID int64, actor Actor) (result PlatformLibraryGrantResult, err error) {
	if s == nil || s.pool == nil {
		return PlatformLibraryGrantResult{}, ErrResourceUnavailable
	}
	if organizationID == uuid.Nil {
		return PlatformLibraryGrantResult{}, tenancy.ErrOrganizationNotFound
	}
	if folderID <= 0 {
		return PlatformLibraryGrantResult{}, ErrInvalidRoot
	}
	accountID, service, err := normalizeActor(actor)
	if err != nil {
		return PlatformLibraryGrantResult{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PlatformLibraryGrantResult{}, fmt.Errorf("%w: begin platform library grant: %w", ErrResourceUnavailable, err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
		}
	}()

	result, err = grantPlatformLibraryInTx(ctx, tx, organizationID, folderID, accountID, service)
	if err != nil {
		return PlatformLibraryGrantResult{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return PlatformLibraryGrantResult{}, fmt.Errorf("%w: commit platform library grant: %w", ErrResourceUnavailable, err)
	}
	return result, nil
}

func grantPlatformLibraryInTx(ctx context.Context, tx pgx.Tx, organizationID uuid.UUID, folderID int64, accountID *int, service *string) (PlatformLibraryGrantResult, error) {
	policyRevision, folderName, folderType, rootOwnerID, err := lockOrganizationAndPlatformFolder(ctx, tx, organizationID, folderID, "grant")
	if err != nil {
		return PlatformLibraryGrantResult{}, err
	}

	var existing LibraryEntitlement
	err = tx.QueryRow(ctx, `
		SELECT id, organization_id, status, security_revision
		FROM organization_entitlements
		WHERE organization_id = $1
		  AND media_folder_id = $2
		  AND root_kind = 'media_folder'
		  AND status IN ('active', 'suspended')
		FOR UPDATE`, organizationID, folderID).Scan(&existing.ID, &existing.OrganizationID, &existing.Status, &existing.SecurityRevision)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return PlatformLibraryGrantResult{}, fmt.Errorf("%w: load existing library entitlement: %w", ErrResourceUnavailable, err)
	}

	var entitlement LibraryEntitlement
	switch {
	case err == nil && existing.Status == EntitlementActive:
		// Idempotent: already granted and active. Ensure the additive
		// bloem_organization_libraries mirror stays populated without bumping
		// policy_revision.
		if err := upsertOrganizationLibraryGrant(ctx, tx, organizationID, folderID, accountID, false); err != nil {
			return PlatformLibraryGrantResult{}, err
		}
		return PlatformLibraryGrantResult{
			Library: PlatformLibraryGrant{
				FolderID:    folderID,
				Name:        folderName,
				Type:        folderType,
				Granted:     true,
				Entitlement: &existing,
			},
			PolicyRevision: policyRevision,
		}, nil

	case err == nil && existing.Status == EntitlementSuspended:
		if err := tx.QueryRow(ctx, `
			UPDATE organization_entitlements
			SET status = 'active',
			    security_revision = security_revision + 1,
			    updated_at = now()
			WHERE id = $1
			RETURNING id, organization_id, status, security_revision`, existing.ID).Scan(
			&entitlement.ID, &entitlement.OrganizationID, &entitlement.Status, &entitlement.SecurityRevision,
		); err != nil {
			return PlatformLibraryGrantResult{}, fmt.Errorf("%w: reactivate library entitlement: %w", ErrResourceUnavailable, err)
		}

	default:
		if err := tx.QueryRow(ctx, `
			INSERT INTO organization_entitlements (
				organization_id, entitlement_kind, root_kind, root_owner_id,
				media_folder_id, status, granted_by_account_id, granted_by_service
			) VALUES ($1, 'library_access', 'media_folder', $2, $3, 'active', $4, $5)
			RETURNING id, organization_id, status, security_revision`,
			organizationID, rootOwnerID, folderID, accountID, service,
		).Scan(&entitlement.ID, &entitlement.OrganizationID, &entitlement.Status, &entitlement.SecurityRevision); err != nil {
			return PlatformLibraryGrantResult{}, fmt.Errorf("%w: insert library entitlement: %w", ErrResourceUnavailable, err)
		}
	}

	if err := upsertOrganizationLibraryGrant(ctx, tx, organizationID, folderID, accountID, true); err != nil {
		return PlatformLibraryGrantResult{}, err
	}
	policyRevision, err = bumpOrganizationPolicyRevision(ctx, tx, organizationID)
	if err != nil {
		return PlatformLibraryGrantResult{}, err
	}

	return PlatformLibraryGrantResult{
		Library: PlatformLibraryGrant{
			FolderID:    folderID,
			Name:        folderName,
			Type:        folderType,
			Granted:     true,
			Entitlement: &entitlement,
		},
		PolicyRevision: policyRevision,
	}, nil
}

// RevokePlatformLibrary idempotently revokes a platform-owned media folder
// entitlement from organizationID, prunes stale library_ids references in that
// organization's access groups, member overrides, invitations, and profile
// allowlists, and bumps the organization's policy_revision.
func (s *Store) RevokePlatformLibrary(ctx context.Context, organizationID uuid.UUID, folderID int64) (result PlatformLibraryRevokeResult, err error) {
	if s == nil || s.pool == nil {
		return PlatformLibraryRevokeResult{}, ErrResourceUnavailable
	}
	if organizationID == uuid.Nil {
		return PlatformLibraryRevokeResult{}, tenancy.ErrOrganizationNotFound
	}
	if folderID <= 0 {
		return PlatformLibraryRevokeResult{}, ErrInvalidRoot
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PlatformLibraryRevokeResult{}, fmt.Errorf("%w: begin platform library revoke: %w", ErrResourceUnavailable, err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
		}
	}()

	result, err = revokePlatformLibraryInTx(ctx, tx, organizationID, folderID)
	if err != nil {
		return PlatformLibraryRevokeResult{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return PlatformLibraryRevokeResult{}, fmt.Errorf("%w: commit platform library revoke: %w", ErrResourceUnavailable, err)
	}
	return result, nil
}

func revokePlatformLibraryInTx(
	ctx context.Context,
	tx pgx.Tx,
	organizationID uuid.UUID,
	folderID int64,
) (PlatformLibraryRevokeResult, error) {
	var policyRevision int64
	if err := tx.QueryRow(ctx, `
		SELECT policy_revision
		FROM organizations
		WHERE id = $1
		FOR UPDATE`, organizationID).Scan(&policyRevision); errors.Is(err, pgx.ErrNoRows) {
		return PlatformLibraryRevokeResult{}, tenancy.ErrOrganizationNotFound
	} else if err != nil {
		return PlatformLibraryRevokeResult{}, fmt.Errorf("%w: lock organization for library revoke: %w", ErrResourceUnavailable, err)
	}

	var ownerKind OwnerKind
	if err := tx.QueryRow(ctx, `
		SELECT ro.kind
		FROM media_folders f
		JOIN resource_owners ro ON ro.id = f.owner_id
		WHERE f.id = $1
		FOR KEY SHARE OF f`, folderID).Scan(&ownerKind); errors.Is(err, pgx.ErrNoRows) {
		return PlatformLibraryRevokeResult{}, ErrResourceHidden
	} else if err != nil {
		return PlatformLibraryRevokeResult{}, fmt.Errorf("%w: load folder for library revoke: %w", ErrResourceUnavailable, err)
	}
	if ownerKind != OwnerPlatform {
		return PlatformLibraryRevokeResult{}, ErrNotPlatformLibrary
	}

	tag, err := tx.Exec(ctx, `
		UPDATE organization_entitlements
		SET status = 'revoked',
		    revoked_at = now(),
		    security_revision = security_revision + 1,
		    updated_at = now()
		WHERE organization_id = $1
		  AND media_folder_id = $2
		  AND root_kind = 'media_folder'
		  AND status IN ('active', 'suspended')`, organizationID, folderID)
	if err != nil {
		return PlatformLibraryRevokeResult{}, fmt.Errorf("%w: revoke library entitlement: %w", ErrResourceUnavailable, err)
	}
	if err := deleteOrganizationLibraryGrant(ctx, tx, organizationID, folderID); err != nil {
		return PlatformLibraryRevokeResult{}, err
	}
	if tag.RowsAffected() == 0 {
		return PlatformLibraryRevokeResult{
			FolderID:       folderID,
			Revoked:        false,
			PolicyRevision: policyRevision,
		}, nil
	}

	groupsPruned, usersPruned, invitationsPruned, err := pruneRevokedLibraryReferences(ctx, tx, organizationID, folderID)
	if err != nil {
		return PlatformLibraryRevokeResult{}, err
	}
	policyRevision, err = bumpOrganizationPolicyRevision(ctx, tx, organizationID)
	if err != nil {
		return PlatformLibraryRevokeResult{}, err
	}

	return PlatformLibraryRevokeResult{
		FolderID:           folderID,
		Revoked:            true,
		AccessGroupsPruned: groupsPruned,
		UsersPruned:        usersPruned,
		InvitationsPruned:  invitationsPruned,
		PolicyRevision:     policyRevision,
	}, nil
}

func lockOrganizationAndPlatformFolder(
	ctx context.Context,
	tx pgx.Tx,
	organizationID uuid.UUID,
	folderID int64,
	op string,
) (policyRevision int64, folderName, folderType string, rootOwnerID uuid.UUID, err error) {
	if err = tx.QueryRow(ctx, `
		SELECT policy_revision
		FROM organizations
		WHERE id = $1
		FOR UPDATE`, organizationID).Scan(&policyRevision); errors.Is(err, pgx.ErrNoRows) {
		return 0, "", "", uuid.Nil, tenancy.ErrOrganizationNotFound
	} else if err != nil {
		return 0, "", "", uuid.Nil, fmt.Errorf("%w: lock organization for library %s: %w", ErrResourceUnavailable, op, err)
	}

	var ownerKind OwnerKind
	if err = tx.QueryRow(ctx, `
		SELECT f.name, f.type, ro.id, ro.kind
		FROM media_folders f
		JOIN resource_owners ro ON ro.id = f.owner_id
		WHERE f.id = $1
		FOR KEY SHARE OF f`, folderID).Scan(&folderName, &folderType, &rootOwnerID, &ownerKind); errors.Is(err, pgx.ErrNoRows) {
		return 0, "", "", uuid.Nil, ErrResourceHidden
	} else if err != nil {
		return 0, "", "", uuid.Nil, fmt.Errorf("%w: load folder for library %s: %w", ErrResourceUnavailable, op, err)
	}
	if ownerKind != OwnerPlatform {
		return 0, "", "", uuid.Nil, ErrNotPlatformLibrary
	}
	return policyRevision, folderName, folderType, rootOwnerID, nil
}

func bumpOrganizationPolicyRevision(ctx context.Context, tx pgx.Tx, organizationID uuid.UUID) (int64, error) {
	var policyRevision int64
	if err := tx.QueryRow(ctx, `
		UPDATE organizations
		SET policy_revision = policy_revision + 1, updated_at = now()
		WHERE id = $1
		RETURNING policy_revision`, organizationID).Scan(&policyRevision); err != nil {
		return 0, fmt.Errorf("%w: bump organization policy revision: %w", ErrResourceUnavailable, err)
	}
	return policyRevision, nil
}

func pruneRevokedLibraryReferences(
	ctx context.Context,
	tx pgx.Tx,
	organizationID uuid.UUID,
	folderID int64,
) (groupsPruned, usersPruned, invitationsPruned int64, err error) {
	// Prune explicit library_ids references scoped strictly to this
	// organization. array_remove turns a single-element list into '{}', never
	// NULL, so revocation never widens access to "all libraries".
	groupsTag, err := tx.Exec(ctx, `
		UPDATE access_groups
		SET library_ids = array_remove(library_ids, $2::integer),
		    updated_at = now()
		WHERE organization_id = $1
		  AND library_ids IS NOT NULL
		  AND $2::integer = ANY(library_ids)`, organizationID, folderID)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("%w: prune access group library references: %w", ErrResourceUnavailable, err)
	}

	usersTag, err := tx.Exec(ctx, `
		UPDATE users u
		SET library_ids = array_remove(u.library_ids, $2::integer),
		    updated_at = now()
		FROM organization_memberships m
		WHERE m.account_id = u.id
		  AND m.organization_id = $1
		  AND u.library_ids IS NOT NULL
		  AND $2::integer = ANY(u.library_ids)`, organizationID, folderID)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("%w: prune member library references: %w", ErrResourceUnavailable, err)
	}

	invitationsTag, err := tx.Exec(ctx, `
		UPDATE invitations
		SET library_ids = array_remove(library_ids, $2::integer),
		    updated_at = now()
		WHERE organization_id = $1
		  AND library_ids IS NOT NULL
		  AND $2::integer = ANY(library_ids)`, organizationID, folderID)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("%w: prune invitation library references: %w", ErrResourceUnavailable, err)
	}

	if _, err := tx.Exec(ctx, `
		DELETE FROM user_profile_allowed_libraries l
		USING user_profiles p
		WHERE l.user_id = p.user_id
		  AND l.profile_id = p.id
		  AND p.organization_id = $1
		  AND l.library_id = $2::integer`, organizationID, folderID); err != nil {
		return 0, 0, 0, fmt.Errorf("%w: prune profile library allowlists: %w", ErrResourceUnavailable, err)
	}
	return groupsTag.RowsAffected(), usersTag.RowsAffected(), invitationsTag.RowsAffected(), nil
}

func upsertOrganizationLibraryGrant(
	ctx context.Context,
	tx pgx.Tx,
	organizationID uuid.UUID,
	folderID int64,
	accountID *int,
	updateExisting bool,
) error {
	query := `
		INSERT INTO bloem_organization_libraries (
			organization_id, folder_id, granted_at, granted_by_account_id
		) VALUES ($1, $2, now(), $3)
		ON CONFLICT (organization_id, folder_id) DO NOTHING`
	if updateExisting {
		query = `
		INSERT INTO bloem_organization_libraries (
			organization_id, folder_id, granted_at, granted_by_account_id
		) VALUES ($1, $2, now(), $3)
		ON CONFLICT (organization_id, folder_id) DO UPDATE
		SET granted_at = EXCLUDED.granted_at,
		    granted_by_account_id = EXCLUDED.granted_by_account_id`
	}
	if _, err := tx.Exec(ctx, query, organizationID, folderID, accountID); err != nil {
		return fmt.Errorf("%w: dual-write organization library grant: %w", ErrResourceUnavailable, err)
	}
	return nil
}

func deleteOrganizationLibraryGrant(
	ctx context.Context,
	tx pgx.Tx,
	organizationID uuid.UUID,
	folderID int64,
) error {
	if _, err := tx.Exec(ctx, `
		DELETE FROM bloem_organization_libraries
		WHERE organization_id = $1 AND folder_id = $2`, organizationID, folderID); err != nil {
		return fmt.Errorf("%w: dual-delete organization library grant: %w", ErrResourceUnavailable, err)
	}
	return nil
}
