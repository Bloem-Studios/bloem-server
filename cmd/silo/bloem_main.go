package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/adminpeople"
	"github.com/Silo-Server/silo-server/internal/ambience"
	"github.com/Silo-Server/silo-server/internal/api"
	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/apiv2"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/backup"
	"github.com/Silo-Server/silo-server/internal/blobstore"
	"github.com/Silo-Server/silo-server/internal/branding"
	"github.com/Silo-Server/silo-server/internal/cache"
	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/directconn"
	"github.com/Silo-Server/silo-server/internal/fallbackroots/silohandover"
	"github.com/Silo-Server/silo-server/internal/imagecache"
	"github.com/Silo-Server/silo-server/internal/lanadvert"
	"github.com/Silo-Server/silo-server/internal/livetv"
	"github.com/Silo-Server/silo-server/internal/metadata"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/nativestorage"
	"github.com/Silo-Server/silo-server/internal/nodeidentity"
	"github.com/Silo-Server/silo-server/internal/nodemetrics"
	"github.com/Silo-Server/silo-server/internal/pluginhost"
	"github.com/Silo-Server/silo-server/internal/policy"
	"github.com/Silo-Server/silo-server/internal/promotions"
	"github.com/Silo-Server/silo-server/internal/proxy"
	"github.com/Silo-Server/silo-server/internal/resourcetenancy"
	"github.com/Silo-Server/silo-server/internal/scanner"
	"github.com/Silo-Server/silo-server/internal/sections"
	"github.com/Silo-Server/silo-server/internal/sections/recipes"
	"github.com/Silo-Server/silo-server/internal/serveridentity"
	"github.com/Silo-Server/silo-server/internal/serversettings"
	"github.com/Silo-Server/silo-server/internal/storagesource"
	"github.com/Silo-Server/silo-server/internal/taskmanager"
	"github.com/Silo-Server/silo-server/internal/taskmanager/tasks"
	"github.com/Silo-Server/silo-server/internal/tenancy"
	"github.com/Silo-Server/silo-server/internal/worker"
)

// Bloem-owned declarations of package main, moved out of main.go so the Silo
// file carries only the call sites. See contracts/seams.txt.

// bloemJoinSharedWorkers fences and joins the reconciler and the heartbeat
// writer before Silo's shutdown saves watch time and removes this node's
// shared rows. It reports whether that removal may run: after a failed join a
// writer may still be running and recreate the rows, so main skips Silo's
// cleanup and leaves them for TTL cleanup.
func bloemJoinSharedWorkers(
	ctx context.Context,
	reconciler *worker.Reconciler,
	heartbeat *worker.HeartbeatWriter,
) bool {
	var reconcilerLifecycle reconcilerShutdown
	if reconciler != nil {
		reconcilerLifecycle = reconciler
	}
	var heartbeatLifecycle heartbeatShutdown
	if heartbeat != nil {
		heartbeatLifecycle = heartbeat
	}
	joined := joinSharedWorkers(ctx, reconcilerLifecycle, heartbeatLifecycle)
	if joined.reconcilerJoinErr != nil {
		slog.ErrorContext(ctx, "reconciler shutdown error; skipping shared ownership cleanup", "error", joined.reconcilerJoinErr)
	}
	if joined.heartbeatJoinErr != nil {
		slog.ErrorContext(ctx, "heartbeat shutdown error; skipping shared ownership cleanup", "error", joined.heartbeatJoinErr)
	}
	return joined.cleanupAllowed()
}

type reconcilerShutdown interface {
	Stop()
	StopAndWait(context.Context) error
}

type heartbeatShutdown interface {
	Stop()
	StopAndWait(context.Context) error
}

type sharedWorkerJoinResult struct {
	reconcilerJoinErr error
	heartbeatJoinErr  error
}

// cleanupAllowed reports whether both writers were joined.
func (r sharedWorkerJoinResult) cleanupAllowed() bool {
	return r.reconcilerJoinErr == nil && r.heartbeatJoinErr == nil
}

// joinSharedWorkers fences both writers before joining either one.
// Reconciliation is joined first because it can recreate a session row.
func joinSharedWorkers(
	ctx context.Context,
	reconciler reconcilerShutdown,
	heartbeat heartbeatShutdown,
) sharedWorkerJoinResult {
	if reconciler != nil {
		reconciler.Stop()
	}
	if heartbeat != nil {
		heartbeat.Stop()
	}

	var result sharedWorkerJoinResult
	if reconciler != nil {
		result.reconcilerJoinErr = reconciler.StopAndWait(ctx)
	}
	if heartbeat != nil {
		result.heartbeatJoinErr = heartbeat.StopAndWait(ctx)
	}
	return result
}

// tenancyOwnershipBootstrapper adapts tenancy.Store's ownership state return
// to the auth setup seam, which only needs to know whether activation worked.
type tenancyOwnershipBootstrapper struct {
	store *tenancy.Store
}

func (b tenancyOwnershipBootstrapper) ActivateInitialOwnership(ctx context.Context, accountID int) error {
	_, err := b.store.ActivateInitialOwnership(ctx, accountID)
	return err
}

// proxySourceAccess is proxy.SourceAccess's database-backed implementation.
// internal/proxy holds no database handle of its own (see proxy.NewServer) —
// this composes the same tenancy/resourcetenancy authorities the API's
// request-scoped tenant middleware uses, built here where the pool this
// process opened already exists, and wired in with proxy.Server.SetSourceAccess.
//
// A signed proxy artifact (stream token, media grant, download URL) names a
// media file, never its media_folder_id, so this is also where that file's
// current library is resolved before the organization entitlement check
// runs.
type proxySourceAccess struct {
	files     proxySourceFiles
	tenants   *tenancy.SubjectResolver
	resources proxySourceResources
}

// The narrow views of scanner.FileRepository, tenancy.Store and
// resourcetenancy.Store that proxySourceAccess reads through.
type proxySourceFiles interface {
	GetByID(ctx context.Context, id int) (*models.MediaFile, error)
}

type proxySourceTenantStore interface {
	OrganizationMembership(ctx context.Context, accountID int, organizationID *uuid.UUID) (tenancy.Organization, tenancy.Membership, error)
	tenancy.ProfileOrganizationResolver
}

type proxySourceResources interface {
	RequireAccess(ctx context.Context, tenant tenancy.Context, root resourcetenancy.RootRef) (resourcetenancy.Grant, error)
}

func (a proxySourceAccess) AllowMediaSource(ctx context.Context, accountID int, mediaFileID int) error {
	file, err := a.files.GetByID(ctx, mediaFileID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, scanner.ErrFileNotFound) {
			return proxy.ErrSourceHidden
		}
		return fmt.Errorf("%w: load media file: %w", proxy.ErrAuthorityUnavailable, err)
	}
	if file == nil {
		return proxy.ErrSourceHidden
	}
	// A proxy token carries no organization claim, so the account resolves
	// through the organization its membership is in, as a profile-less
	// subject does elsewhere; an account with no membership anywhere falls
	// back to the deployment's default organization.
	tenant, err := a.tenants.ResolveSubjectTenant(ctx, accountID, "")
	if err != nil {
		if errors.Is(err, tenancy.ErrTenantNotFoundOrHidden) || errors.Is(err, tenancy.ErrTenantSuspended) {
			return proxy.ErrSourceHidden
		}
		return fmt.Errorf("%w: resolve tenant: %w", proxy.ErrAuthorityUnavailable, err)
	}
	root := resourcetenancy.RootRef{Kind: resourcetenancy.RootMediaFolder, ID: int64(file.MediaFolderID)}
	if _, err := a.resources.RequireAccess(ctx, tenant, root); err != nil {
		if errors.Is(err, resourcetenancy.ErrResourceHidden) {
			return proxy.ErrSourceHidden
		}
		return fmt.Errorf("%w: require media folder access: %w", proxy.ErrAuthorityUnavailable, err)
	}
	// Recheck the current catalog location, not only the signed token path:
	// retained remote-artifact tokens may carry an empty MediaPath.
	if storagesource.IsNativeLocation(file.FilePath) {
		return proxy.ErrSourceHidden
	}
	return nil
}

type adminPeopleBackgroundWorker interface {
	Run(context.Context)
}

func startAdminPeopleBackgroundWorker(ctx context.Context, worker adminPeopleBackgroundWorker) {
	go worker.Run(ctx)
}

// bloemNodeURL returns the URL this node's heartbeat advertises: NODE_URL when
// the operator set it (a replica behind its own address, so Live TV ownership
// and cross-replica playback stops reach it), else Silo's derived URL.
func bloemNodeURL(derived string) string {
	if nodeURL := strings.TrimSpace(os.Getenv("NODE_URL")); nodeURL != "" {
		return nodeURL
	}
	return derived
}

// newTenantAwareViewerResolver turns on Bloem tenancy for a Silo viewer
// resolver and resolves each account's tenant for callers without a request
// tenant (background jobs).
func newTenantAwareViewerResolver(pool *pgxpool.Pool, viewer *policy.ViewerResolver) *policy.TenantViewerResolver {
	tenantStore := tenancy.NewStore(pool)
	return policy.NewTenantViewerResolver(
		viewer.WithBloemTenancy(resourcetenancy.NewStore(pool)),
		tenancy.NewSubjectResolver(tenancy.NewResolver(tenantStore), tenantStore),
	)
}

// withBloemViewerTenancy turns on Bloem tenancy, through
// newTenantAwareViewerResolver, for a scope resolver Silo's line just built
// with policy.NewViewerResolver, so a background caller (a watch-provider
// sync) reaches only its organization's libraries. Bloem's own line follows
// Silo's: v = withBloemViewerTenancy(v, pool). It panics on any other
// resolver, so the server never starts without tenancy.
func withBloemViewerTenancy(resolver scopeResolver, pool *pgxpool.Pool) *policy.TenantViewerResolver {
	viewer, ok := resolver.(*policy.ViewerResolver)
	if !ok {
		panic(fmt.Sprintf("silo: Bloem tenancy needs a *policy.ViewerResolver, got %T", resolver))
	}
	return newTenantAwareViewerResolver(pool, viewer)
}

// bloemWireCoreDependencies installs Bloem's API router dependencies on deps:
// admin-people (whose background worker it starts on ctx), administrative
// context tokens and the platform admin authorizer
// and the tenancy ownership/membership bootstrapper.
func bloemWireCoreDependencies(ctx context.Context, deps *api.Dependencies, pool *pgxpool.Pool, cfg *config.Config) {
	// One NativeNodeSources serves the router and the download preparer, so
	// both grant native files to core-access transcode nodes.
	deps.NativeNodeSources = &handlers.NativeNodeSources{}
	// Home watch-activity rails count only the viewer's organization's history.
	sections.RequireWatchHistoryTenant(true)
	adminPeopleService := adminpeople.NewService(pool, cfg.Auth.JWTSecret)
	adminPeopleWorker := adminpeople.NewWorker(adminPeopleService, adminpeople.WorkerOptions{})
	startAdminPeopleBackgroundWorker(ctx, adminPeopleWorker)

	deps.AdminPeopleService = adminPeopleService
	deps.AdminPeopleWorker = adminPeopleWorker
	deps.AdminContextTokens = auth.NewAdminContextTokenService(cfg.Auth.JWTSecret)
	if pool != nil {
		deps.PlatformAdminAuthorizer = auth.NewPlatformAdminAuthorizer(auth.NewUserRepository(pool))
		// Companion enrollment and revocable service trust, behind the
		// Compatibility Applications admin surface. Without a database the
		// adapter is nil and the surface stays unmounted rather than half
		// wired.
		deps.OwnershipBootstrapper = tenancyOwnershipBootstrapper{store: tenancy.NewStore(pool)}
		// Populate the process-wide fallback root registry before
		// ResumeAfterSilo, chapter thumbs, scan queue, or library monitor can
		// run, so early workers honor fallback hiding, mirroring, and skip rules.
		seedBloemFallbackRoots(ctx, pool)
		// Bloem serves this database again: give back the household logins
		// `silo silo-switching prepare` held while stock Silo served it, and
		// the fallback roots it withdrew.
		if released, err := tenancy.ResumeAfterSilo(ctx, pool, silohandover.New(pool, silohandover.Options{})); err != nil {
			slog.WarnContext(ctx, "resume after Silo failed", "component", "silo_switching", "logins_released", released, "error", err)
		} else if released > 0 {
			slog.InfoContext(ctx, "released household logins held for Silo", "component", "silo_switching", "logins", released)
		}
	}
}

// runBloemCommand runs a Bloem maintenance subcommand named by args[1] and
// reports whether it did; main returns when it has.
func runBloemCommand(args []string) bool {
	// Bloem's backups hold user data only; point-in-time recovery covers
	// the whole database (internal/backup/bloem_user_data_backup.go).
	backup.SetBloemUserDataOnly(true)
	if len(args) > 1 && args[1] == "silo-switching" {
		if err := runSiloSwitchingCommand(context.Background(), args[2:]); err != nil {
			log.Fatalf("silo-switching: %v", err)
		}
		return true
	}
	return false
}

// newProxySourceAccess builds the proxy's source-access authority. A signed
// recipe, media grant, or download URL names a source file; none of them
// preserve a library entitlement. The proxy rechecks it against current
// organization ownership before it serves (or relays) any media byte.
func newProxySourceAccess(pool *pgxpool.Pool) proxySourceAccess {
	return buildProxySourceAccess(scanner.NewFileRepository(pool), tenancy.NewStore(pool), resourcetenancy.NewStore(pool))
}

func buildProxySourceAccess(files proxySourceFiles, tenants proxySourceTenantStore, resources proxySourceResources) proxySourceAccess {
	return proxySourceAccess{
		files:     files,
		tenants:   tenancy.NewSubjectResolver(tenancy.NewResolver(tenants), tenants),
		resources: resources,
	}
}

// bloemWireServices builds the process-level services Bloem adds and installs
// them on deps: the host stats sampler, S-3 seasonal ambience, S-2
// promotions, and the shared Live TV service. It returns the Live TV service
// (nil without a database) so main can register its tasks and close it at shutdown.
func bloemWireServices(
	ctx context.Context,
	deps *api.Dependencies,
	pool *pgxpool.Pool,
	cfg *config.Config,
	nodeIdentity string,
	imageCacher *imagecache.Cacher,
) *livetv.Service {
	// Host CPU/memory/network sampling needs no database — it's a pure /proc
	// reader — so it's wired unconditionally. Start exits its background
	// goroutine on its own once ctx is canceled at shutdown.
	hostStatsSampler := nodemetrics.NewSampler(nodemetrics.Options{Interval: 2 * time.Second})
	hostStatsSampler.Start(ctx)
	deps.HostStatsSource = hostStatsSampler

	// S-3 seasonal ambience packs store their artwork in the catalog assets
	// store, like branding, so uploads work on local artwork storage as well
	// as S3 (on S3 the assets store is the public bucket, so existing keys
	// are unchanged). The public S3 client is the fallback only when no
	// assets store is configured. The nil-interface rule applies: never hand
	// the service a typed-nil store.
	var ambienceStore ambience.AssetStore
	if assets := blobstore.NewBucketAPI(deps.Blobs.Assets); assets != nil {
		ambienceStore = assets
	} else if deps.S3Public != nil {
		ambienceStore = deps.S3Public
	}
	if pool != nil {
		deps.Ambience = ambience.NewService(pool, recipes.RealClock{}, ambienceStore)
		// S-2 promotion cards: dismissals ride on the per-profile user store.
		deps.Promotions = promotions.NewService(pool, recipes.RealClock{}, deps.UserStoreProvider)
		// Storage trouble learned from playback failures: a failing library
		// root answers 503 until it recovers, then gets a rescan.
		startBloemStorageTrouble(ctx, deps)
		// Fallback roots: hidden second copies under extra library roots.
		startBloemFallbackRoots(ctx, deps, pool)
	}

	// Live TV is a single shared service used by the native API, guide sync,
	// DVR processing, and HLS playback.
	if deps.DB == nil {
		return nil
	}
	liveTVSvc := livetv.NewService(deps.DB)
	liveTVSvc.SetXtreamCipher(deps.SecretCipher)
	liveTVSvc.SetClusterOwner(nodeIdentity, nodeidentity.InstanceID())
	liveTVSettings := func(context.Context) livetv.TranscodeSettings {
		current := cfg
		if deps.LiveConfig != nil {
			if live := deps.LiveConfig(); live != nil {
				current = live
			}
		}
		return livetv.TranscodeSettings{
			HWAccel:       current.LiveTV.HWAccel,
			HWDecode:      current.LiveTV.HWDecode,
			EncoderPreset: current.LiveTV.EncoderPreset,
			FrameRateCap:  current.LiveTV.FrameRateCap,
			MaxResolution: current.LiveTV.MaxResolution,
			PlayMethod:    current.LiveTV.PlayMethod,
			MaxTranscodes: current.LiveTV.MaxTranscodes,
		}
	}
	liveTVSvc.SetPlaybackBridge(livetv.NewHLSBridge(livetv.HLSBridgeOptions{
		Root:       cfg.Playback.TranscodeDir,
		FFmpegPath: cfg.Playback.FFmpegPath,
		Settings:   liveTVSettings,
	}))
	dvrPath := cfg.LiveTV.DVRPath
	if dvrPath == "" {
		dvrPath = config.DefaultLiveTVDVRPath
	}
	liveTVSvc.SetRecorder(livetv.NewRecorder(liveTVSvc, dvrPath, cfg.Playback.FFmpegPath))
	if imageCacher != nil && deps.ImageResolver != nil {
		liveTVArtwork := livetv.NewArtworkCache(deps.DB, imageCacher, deps.ImageResolver)
		// Delete through the store the cacher writes to, so local
		// artwork storage is cleaned up too, not only S3.
		if deps.Blobs.Assets != nil {
			liveTVArtwork.SetObjectDeleter(deps.Blobs.Assets)
		}
		liveTVArtwork.SetEnabled(cfg.Metadata.CacheImages)
		liveTVSvc.SetArtworkCache(liveTVArtwork)
		if deps.OnConfigChange != nil {
			deps.OnConfigChange(func(_, updated *config.Config) {
				if updated != nil {
					liveTVArtwork.SetEnabled(updated.Metadata.CacheImages)
				}
			})
		}
	}
	deps.LiveTV = liveTVSvc
	return liveTVSvc
}

// bloemStartListeners starts Bloem's process-level network presence once the
// public port is serving: today the opt-in LAN advertisement
// (lan.advertisement_enabled), which publishes _bloem._tcp on the public port
// so clients on the same broadcast domain can discover this server. The id
// comes from the same resolver surface the identity endpoint answers from; if
// it cannot be resolved — or the host has no multicast-capable interface —
// the advertiser stays quiet rather than announcing something wrong. The
// returned advertiser (nil when not started) must be stopped first at
// shutdown, while its responder loop can still deliver the goodbye packets.
func bloemStartListeners(ctx context.Context, cfg *config.Config, publicServing bool, pool *pgxpool.Pool, brandingSvc *branding.Service) *lanadvert.Advertiser {
	if !cfg.LAN.AdvertisementEnabled || !publicServing {
		return nil
	}
	return lanadvert.Start(ctx, lanadvert.Config{
		Listen: cfg.Server.Listen,
		// The public listener is plain HTTP: TLS terminates at an operator's
		// reverse proxy, whose origin clients reach by manual entry. If this
		// process ever serves TLS itself, this must follow it.
		Scheme: lanadvert.SchemeHTTP,
		// The same row, read the same way, as the v2 listener's and the
		// identity endpoint's ServerIdentity: raw settings, so a SECRET_KEY
		// rotation cannot change who the server is.
		Identity: serveridentity.New(bloemIdentityStore(pool)),
		ServerName: func(ctx context.Context) string {
			if brandingSvc == nil {
				return branding.DefaultServerName
			}
			return brandingSvc.Load(ctx).ServerName
		},
	})
}

// bloemIdentityStore is the raw settings store the deployment identity reads,
// or nil without a database (serveridentity then answers ErrUnavailable).
func bloemIdentityStore(pool *pgxpool.Pool) serveridentity.Store {
	if pool == nil {
		return nil
	}
	return serversettings.NewServerSettingsRepo(pool)
}

// storageCovers is the artwork routes' reader for storage covers, or nil when
// no storage runtime is configured. A nil host must not become a non-nil
// interface.
func storageCovers(deps api.Dependencies) apiv2.StorageCoverService {
	if deps.NativeStorage == nil {
		return nil
	}
	return deps.NativeStorage
}

// storageCoverCacheTTL bounds how long a cover outlives its last write. The
// cache's own memory limit and LRU policy decide what stays sooner.
const storageCoverCacheTTL = 30 * 24 * time.Hour

// configureStorageCoverCache shares storage covers between requests and nodes
// through a dedicated Redis named by BLOEM_STORAGE_COVER_CACHE_URL. That Redis
// must have a memory limit and an LRU eviction policy; the server's main Redis
// must not be used. Without it covers are read from their source each time. An
// unreachable cache is logged and skipped: covers still work without it.
func configureStorageCoverCache(ctx context.Context, host *nativestorage.Host, url string) func() {
	if url == "" {
		return nil
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		slog.WarnContext(ctx, "storage cover cache disabled: invalid BLOEM_STORAGE_COVER_CACHE_URL", "component", "app", "error", err)
		return nil
	}
	// A cache that is down must cost a cover request milliseconds, not the
	// client's default multi-second dial and retries.
	opts.DialTimeout, opts.ReadTimeout, opts.WriteTimeout = 250*time.Millisecond, 500*time.Millisecond, 500*time.Millisecond
	opts.MaxRetries = -1
	client := redis.NewClient(opts)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		slog.WarnContext(ctx, "storage cover cache unreachable at startup; reads go to the source until it answers", "component", "app", "error", err)
	}
	host.SetCoverCache(nativestorage.NewRedisCoverCache(client, storageCoverCacheTTL))
	slog.InfoContext(ctx, "storage cover cache enabled", "component", "app")
	return func() { _ = client.Close() }
}

// bloemImageResolverSources are the image resolver sources Bloem registers
// beside the plugins' on every reload: storage covers, whose URLs are signed
// for the server artwork route.
var bloemImageResolverSources []metadata.PluginImageResolverSourceRegistration

func bloemImageSources(deps api.Dependencies) []metadata.PluginImageResolverSourceRegistration {
	if deps.Blobs.Assets == nil || deps.ArtworkSigner == nil {
		return nil
	}
	source := metadata.NewStorageCoverSource(deps.NativeStorage)
	return []metadata.PluginImageResolverSourceRegistration{metadata.StorageCoverRegistration(source)}
}

// bloemUserSessionsRevoker is Bloem's account session-revoked hook: the same
// work as Silo's OnUserSessionsRevoked (drop the account's compatibility
// sessions here, withdraw every direct-connection entry the account holds, then
// tell the other replicas), but a failed publish is returned, so Bloem's callers
// that must fail closed can. direct is nil when enrollment is unavailable.
func bloemUserSessionsRevoker(
	dropCompatSessions func(userID int),
	direct *directconn.Coordination,
	bus interface {
		Publish(ctx context.Context, channel string, event cache.Event) error
	},
) func(ctx context.Context, userID int) error {
	return func(ctx context.Context, userID int) error {
		dropCompatSessions(userID)
		if direct != nil {
			direct.RevokeAccount(ctx, userID)
		}
		if err := bus.Publish(ctx, cache.ChannelAdmin, cache.Event{Type: cache.EventUserSessionsRevoked, Payload: strconv.Itoa(userID)}); err != nil {
			return fmt.Errorf("publish session revocation: %w", err)
		}
		return nil
	}
}

// bloemWireSearchMirror wires the optional Meilisearch search mirror. It always replaces the
// event cleanup step with the mirror-aware one, which is Silo's own while no mirror row exists.
// Without SILO_MEILISEARCH_MIRROR_URL it does nothing else: no task, no lease, no metrics, no log
// line. A configuration with a problem logs one error and registers no task; the metrics still
// start so the state shows misconfigured. Nothing here ever stops Silo.
func bloemWireSearchMirror(ctx context.Context, taskMgr *taskmanager.TaskManager, pool *pgxpool.Pool, settings serversettings.SettingsStore,
	startup catalog.CatalogSearchSettings, indexer *catalog.CatalogSearchIndexer, steps []taskmanager.Task) []taskmanager.Task {
	for i, step := range steps {
		if step != nil && step.Key() == "cleanup_catalog_search_index_events" {
			steps[i] = tasks.NewCatalogSearchEventRetentionTask(catalog.NewSearchMirrorAwarePruner(pool))
		}
	}

	// cfg holds the mirror's API key: log only cfg.LogMessage() and cfg.RedactedURL().
	cfg := catalog.LoadSearchMirrorConfig(os.Getenv, os.ReadFile, startup.MeilisearchURL)
	catalog.SetSearchMirrorRuntime(cfg, nil)
	if !cfg.Configured {
		return steps
	}
	if cfg.Problem != "" {
		slog.ErrorContext(ctx, "search mirror misconfigured; it stays off until Silo restarts", "component", "catalog",
			"problem", string(cfg.Problem), "detail", cfg.LogMessage())
		bloemStartSearchMirrorMetrics(ctx, pool, cfg)
		return steps
	}
	if indexer == nil {
		slog.ErrorContext(ctx, "search mirror not started: no catalog search indexer", "component", "catalog")
		return steps
	}

	mirror, err := catalog.NewSearchMirror(pool, cfg, settings, startup, indexer, catalog.SearchMirrorOptions{
		StartTask: func(key string) error {
			_, err := taskMgr.StartTask(key)
			return err
		},
	})
	if err != nil {
		slog.ErrorContext(ctx, "search mirror not started", "component", "catalog", "error", err)
		return steps
	}
	taskMgr.Register(tasks.NewSyncCatalogSearchMirrorTask(mirror))
	taskMgr.Register(tasks.NewRebuildCatalogSearchMirrorTask(mirror))
	mirror.StartProcessLease(ctx)
	catalog.SetSearchMirrorRuntime(cfg, mirror)
	bloemStartSearchMirrorMetrics(ctx, pool, cfg)
	return steps
}

func bloemStartSearchMirrorMetrics(ctx context.Context, pool *pgxpool.Pool, cfg catalog.SearchMirrorConfig) {
	if err := catalog.StartSearchMirrorMetrics(ctx, pool, cfg); err != nil {
		slog.WarnContext(ctx, "search mirror metrics not started", "component", "catalog", "error", err)
	}
}

// bloemPluginLibrarySource bounds plugin RuntimeHost.ListLibraries(ctx, userID)
// to the account's active organization and its entitled libraries while keeping
// Silo's cmd/silo/plugin_libraries.go untouched.
type bloemPluginLibrarySource struct {
	inner     pluginhost.LibraryDataSource
	tenants   func(ctx context.Context, accountID int) (tenancy.Context, error)
	resources func(ctx context.Context, tenant tenancy.Context) ([]int, error)
}

func wrapBloemPluginLibrarySource(inner pluginhost.LibraryDataSource, pool *pgxpool.Pool) pluginhost.LibraryDataSource {
	if inner == nil || pool == nil {
		return inner
	}
	tenantStore := tenancy.NewStore(pool)
	subjectResolver := tenancy.NewSubjectResolver(tenancy.NewResolver(tenantStore), tenantStore)
	resourceStore := resourcetenancy.NewStore(pool)
	return bloemPluginLibrarySource{
		inner: inner,
		tenants: func(ctx context.Context, accountID int) (tenancy.Context, error) {
			return subjectResolver.ResolveSubjectTenant(ctx, accountID, "")
		},
		resources: func(ctx context.Context, tenant tenancy.Context) ([]int, error) {
			return resourceStore.AvailableMediaFolderIDs(ctx, tenant)
		},
	}
}

func (s bloemPluginLibrarySource) List(ctx context.Context, userID string) ([]pluginhost.LibraryRecord, error) {
	if userID == "" {
		return s.inner.List(ctx, "")
	}
	id, err := strconv.Atoi(userID)
	if err != nil || id <= 0 {
		return s.inner.List(ctx, userID)
	}
	tenant, err := s.tenants(ctx, id)
	if err != nil {
		if errors.Is(err, tenancy.ErrTenantNotFoundOrHidden) || errors.Is(err, tenancy.ErrTenantSuspended) {
			return nil, nil
		}
		return nil, fmt.Errorf("resolve user tenant for library listing: %w", err)
	}
	allowedIDs, err := s.resources(ctx, tenant)
	if err != nil {
		return nil, fmt.Errorf("resolve tenant libraries for user %d: %w", id, err)
	}
	allowed := make(map[string]struct{}, len(allowedIDs))
	for _, folderID := range allowedIDs {
		allowed[strconv.Itoa(folderID)] = struct{}{}
	}
	scopedCtx := access.RequireTenantPolicy(tenancy.WithContext(ctx, tenant))
	records, err := s.inner.List(scopedCtx, userID)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return records, nil
	}
	filtered := make([]pluginhost.LibraryRecord, 0, len(records))
	for _, rec := range records {
		if _, ok := allowed[rec.ID]; ok {
			filtered = append(filtered, rec)
		}
	}
	return filtered, nil
}
