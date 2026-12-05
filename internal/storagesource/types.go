// Package storagesource persists Bloem native storage discovery. Journal entries
// are staging data, not indexed catalog items or authorization grants.
package storagesource

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrCheckpointRestart  = errors.New("storage directory restarted in full")
	ErrSourceBusy         = errors.New("storage source has an active scan")
	ErrStaleLease         = errors.New("storage scan lease is stale")
	ErrSourceUnavailable  = errors.New("storage source unavailable")
	ErrReferenceConflict  = errors.New("storage catalog reference conflicts")
	ErrCheckpointConflict = errors.New("storage discovery checkpoint conflicts")
	ErrSourceInUse        = errors.New("storage source already backs a library")
	ErrSelectionOverlap   = errors.New("storage selection overlaps another library")
)

type SourceConfig struct {
	Key uuid.UUID
	// Key is the retained resource UUID; OwnerID survives installation removal.
	OwnerID               uuid.UUID
	InstallationID        *int64
	PluginID              string
	ProviderSourceID      string
	RootEntryID           string
	ConfigurationRevision int64
	Enabled               bool
}

// Location is a library's storage location: the source its files come from.
type Location struct {
	ID, SourceKey     uuid.UUID
	FolderID          int
	SelectionRevision int64
	// FallbackScoped marks a location owned by bloem.fallback_roots whose
	// files use ScopedCatalogLocation ("bloem-storage:<locationID>/<sha256>").
	FallbackScoped bool
}
type PersistedRef struct {
	LocationID                     uuid.UUID
	EntryID, Revision, LogicalPath string
}
type Lease struct {
	RunID, SourceKey             uuid.UUID
	LocationID                   uuid.UUID
	SelectionRevision            int64
	ConfigurationRevision, Epoch int64
	Owner                        string
	// TTL is the claim's duration. Each committed page renews the claim by
	// it; zero leaves renewal to Renew alone.
	TTL time.Duration
	// CarryUnchanged marks a source whose change feed covers its directories'
	// contents, so an incremental listing's unreported child directories are
	// kept without being listed (see carryUnchangedTx). It is not persisted.
	CarryUnchanged bool
}
type Checkpoint struct {
	DirectoryID, Cursor string
	Complete            bool
}
type Repository struct {
	pool *pgxpool.Pool
	// completionBudget replaces completionLeaseBudget when set, for tests.
	completionBudget time.Duration
}

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func validText(s string, max int, required bool) bool {
	return (!required || s != "") && len(s) <= max && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}
