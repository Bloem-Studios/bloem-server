package api

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/bookcatalog"
	"github.com/Silo-Server/silo-server/internal/bookrequests"
	"github.com/Silo-Server/silo-server/internal/config"
	evt "github.com/Silo-Server/silo-server/internal/events"
	"github.com/Silo-Server/silo-server/internal/imagecache"
	"github.com/Silo-Server/silo-server/internal/nativestorage"
	"github.com/Silo-Server/silo-server/internal/notifications"
	"github.com/Silo-Server/silo-server/internal/plugins"
	"github.com/Silo-Server/silo-server/internal/requests"
	"github.com/Silo-Server/silo-server/internal/serversettings"
	"github.com/Silo-Server/silo-server/internal/storagesource"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// bloemBookRouterResolver routes request_router.v1 lookups to the native
// storage host when installationID belongs to an enabled native storage
// installation, and falls back to the ordinary plugin service otherwise.
type bloemBookRouterResolver struct {
	plugins *plugins.Service
	native  *nativestorage.Host
}

func (r bloemBookRouterResolver) RequestRouterClient(ctx context.Context, installationID int, capabilityID string) (requests.RouterClient, error) {
	if r.native != nil {
		client, err := r.native.RequestRouterClient(ctx, installationID, capabilityID)
		if err == nil {
			return client, nil
		}
		if !errors.Is(err, storagesource.ErrSourceUnavailable) || r.plugins == nil {
			return nil, err
		}
	}
	return PluginRequestRouterAdapter{Svc: r.plugins}.RequestRouterClient(ctx, installationID, capabilityID)
}

// BuildBloemBookRequestsService composes request backends before scheduled tasks start.
// Router construction may compose another stateless service over the same durable DB.
func BuildBloemBookRequestsService(deps Dependencies) *bookrequests.Service {
	if deps.DB == nil {
		return nil
	}
	var notifier bookrequests.Notifier
	if n := notifications.NewBookRequestNotifier(deps.Notifications); n != nil {
		notifier = n
	}
	service := bookrequests.NewService(deps.DB, notifier)
	if deps.TaskManager != nil {
		tasks := deps.TaskManager
		service.SetReconcileTrigger(func() {
			if _, err := tasks.StartTask("bloem_reconcile_book_requests"); err != nil {
				slog.Debug("book requests reconcile not started", "component", "api", "error", err)
			}
		})
	}
	if deps.LibraryScanQueue != nil {
		scans := deps.LibraryScanQueue
		service.SetLibraryScanTrigger(func(ctx context.Context, libraryID int) {
			scanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			if _, err := scans.EnqueueLibraryScan(scanCtx, libraryID, "book_request"); err != nil {
				slog.Debug("book request library scan not queued", "component", "api", "library_id", libraryID, "error", err)
			}
		})
	}
	if deps.EventsHub != nil {
		hub := deps.EventsHub
		service.SetEventObserver(func(event bookrequests.BookRequestEvent) {
			publishBookRequestEvent(hub, event)
		})
	}
	if (deps.PluginService != nil || deps.NativeStorage != nil) && deps.SecretCipher != nil {
		resolver := bloemBookRouterResolver{plugins: deps.PluginService, native: deps.NativeStorage}
		composeBloemBookFulfillmentWithNative(service, requests.NewRepository(deps.DB, deps.SecretCipher), resolver, deps.NativeStorage)
	}
	return service
}

func publishBookRequestEvent(hub *evt.Hub, event bookrequests.BookRequestEvent) {
	if hub == nil || event.UserID <= 0 || event.ProfileID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hub.PublishJSON(ctx, evt.ChannelUserState, "book_request.updated", event, evt.PublishOptions{
		UserID:    event.UserID,
		ProfileID: event.ProfileID,
	}); err != nil {
		slog.DebugContext(ctx, "book request event not published", "component", "api", "request_id", event.RequestID, "error", err)
	}
}

// composeBloemBookFulfillment attaches the ebook and audiobook acquisition
// adapters. Production resolves routers through the plugin service and native
// storage host; the cross-process acceptance resolves them from its plugin host.
func composeBloemBookFulfillment(service *bookrequests.Service, repository *requests.Repository, resolver requests.RouterClientResolver) {
	composeBloemBookFulfillmentWithNative(service, repository, resolver, nil)
}

func composeBloemBookFulfillmentWithNative(service *bookrequests.Service, repository *requests.Repository, resolver requests.RouterClientResolver, native *nativestorage.Host) {
	service.SetEbookFulfillment(bloemEbookRouter{integrations: repository, storage: service, native: native, resolver: resolver, validator: service})
	service.SetAudiobookFulfillment(bloemAudiobookRouter{integrations: repository, storage: service, resolver: resolver, validator: service})
}

func newBloemBookRequests(deps Dependencies) *handlers.BloemBookRequestsHandler {
	if deps.DB == nil {
		return nil
	}
	service := BuildBloemBookRequestsService(deps)
	var setup handlers.BloemEbookRequestSetup
	var audiobookSetup handlers.BloemAudiobookRequestSetup
	if (deps.PluginService != nil || deps.NativeStorage != nil) && deps.SecretCipher != nil {
		repository := requests.NewRepository(deps.DB, deps.SecretCipher)
		connections := requests.NewService(repository, nil, nil)
		connections.SetTenantScopeResolver(tenancy.NewStore(deps.DB))
		AttachRequestRouter(connections, deps.PluginService)
		platform := deps.PlatformAdminAuthorizer
		if platform == nil {
			platform = auth.NewPlatformAdminAuthorizer(auth.NewUserRepository(deps.DB))
		}
		router := requests.NewPluginRouterProvider(bloemBookRouterResolver{plugins: deps.PluginService, native: deps.NativeStorage})
		setup = bloemEbookSetup{pool: deps.DB, books: service, requests: connections, platform: platform, store: repository, router: router, native: deps.NativeStorage}
		audiobookSetup = bloemAudiobookSetup{pool: deps.DB, books: service, requests: connections, platform: platform, store: repository, router: router, native: deps.NativeStorage}
	}
	h := handlers.NewBloemBookRequestsHandler(service, tenancy.NewStore(deps.DB))
	h.SetEbookRequests(service)
	h.SetAudiobookAcquisition(service)
	h.SetAudiobookRequestSetup(audiobookSetup)
	h.SetEbookRequestSetup(setup)
	h.SetBookCatalogBrowser(newBloemBookCatalog(deps))
	// One fetcher bounds the cover downloads of every book route. The
	// catalog poster fetcher the v2 router builds is not reachable from here.
	h.SetCoverFetcher(imagecache.NewRemoteFetcher())
	return h
}

// bloemBookCatalogSettings reads the catalog's platform settings on every
// call, so an administrator's change takes effect at once. The enabled switch
// fails closed: a read error turns the catalog off, while a missing row means
// the default (on). The country falls back to its default.
type bloemBookCatalogSettings struct {
	get func(ctx context.Context, key string) (string, error)
}

func (s bloemBookCatalogSettings) BookCatalogEnabled(ctx context.Context) bool {
	value, err := s.get(ctx, config.BookCatalogEnabledSettingKey)
	if err != nil {
		slog.WarnContext(ctx, "book catalog setting unreadable; catalog off", "component", "api", "error", err)
		return false
	}
	return value == "" || value == "true"
}

func (s bloemBookCatalogSettings) BookCatalogCountry(ctx context.Context) string {
	value, err := s.get(ctx, config.BookCatalogCountrySettingKey)
	if err != nil || value == "" {
		return "us"
	}
	return value
}

// refuseCrossHostRedirect stops a redirect that leaves the original host or
// leaves https, so an outside source cannot send the server elsewhere.
func refuseCrossHostRedirect(req *http.Request, via []*http.Request) error {
	if len(via) == 0 {
		return nil
	}
	if req.URL.Scheme != "https" || req.URL.Host != via[0].URL.Host {
		return http.ErrUseLastResponse
	}
	return nil
}

// newBloemBookCatalogHTTPClient is dedicated to the outside book catalogs: its
// own transport (nothing shared is mutated), a few idle connections per host
// for the four hosts it talks to, and an overall cap above the 4 s per-source
// budget the service enforces.
func newBloemBookCatalogHTTPClient() *http.Client {
	return &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: refuseCrossHostRedirect,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          16,
			MaxIdleConnsPerHost:   4,
			MaxConnsPerHost:       8,
			IdleConnTimeout:       60 * time.Second,
			TLSHandshakeTimeout:   3 * time.Second,
			ResponseHeaderTimeout: 4 * time.Second,
		},
	}
}

func newBloemBookCatalog(deps Dependencies) *bookcatalog.Service {
	return bookcatalog.NewService(bookcatalog.Config{
		HTTP:     newBloemBookCatalogHTTPClient(),
		Redis:    deps.RedisClient,
		Settings: bloemBookCatalogSettings{get: serversettings.NewServerSettingsRepo(deps.DB).Get},
		Marks:    bookcatalog.NewMarkRepo(deps.DB),
		Popular:  bookcatalog.NewPopularRepo(deps.DB),
	})
}
func mountBloemBookRequests(r chi.Router, h *handlers.BloemBookRequestsHandler, client bloemClientSurface, system *handlers.BloemSystemHandler) {
	available := h != nil && client.auth != nil && client.tenant != nil && client.viewer != nil
	if system != nil {
		system.SetBookRequestsAvailable(available)
		system.SetEbookRequestsAvailable(available && h.EbookRequests() != nil)
		if available && h.HasBookCatalog() {
			system.SetBookCatalogReadiness(h.BookCatalogEnabled)
		}
	}
	if !available {
		return
	}
	r.Group(func(r chi.Router) {
		r.Use(client.auth.RequireAuth)
		r.Use(client.tenant.ResolveNative)
		if client.rateLimit != nil {
			r.Use(client.rateLimit.Handler)
		}
		r.Use(client.viewer.RequireViewerAccess)
		r.Use(apimw.RequireProfile)
		r.Get("/book-requests/capability", h.HandleCapability)
		r.Get("/book-requests/mine", h.HandleMine)
		r.Post("/book-requests", h.HandleCreate)
		r.Get("/book-requests/{id}", h.HandleGet)
		r.Get("/book-requests/{id}/cover", h.HandleCover)
		if h.HasBookCatalog() {
			r.Get("/book-catalog/search", h.HandleSearch)
			r.Get("/book-catalog/top", h.HandleTop)
			r.Post("/book-catalog/resolve", h.HandleResolve)
			r.Get("/book-catalog/covers/{key}", h.HandleCatalogCover)
		}
		r.Post("/book-requests/{id}/cancel", h.HandleCancel)
		if ebooks := h.EbookRequests(); ebooks != nil {
			r.Get("/ebook-requests/capability", ebooks.HandleCapability)
			r.Get("/ebook-requests/mine", ebooks.HandleMine)
			r.Post("/ebook-requests", ebooks.HandleCreate)
			r.Get("/ebook-requests/{id}", ebooks.HandleGet)
			r.Get("/ebook-requests/{id}/cover", ebooks.HandleCover)
			r.Post("/ebook-requests/{id}/cancel", ebooks.HandleCancel)
		}
	})
}
func mountBloemAdminBookRequests(r chi.Router, h *handlers.BloemBookRequestsHandler, system *handlers.BloemSystemHandler) {
	if h == nil {
		return
	}
	if system != nil {
		system.SetBookRequestConnectionAdminAvailable(h.ConnectionAdminAvailable())
	}
	r.Get("/organization/book-requests", h.HandleAdminList)
	r.Get("/organization/book-requests/{id}/cover", h.HandleAdminCover)
	r.Get("/organization/book-requests/acquisitions", h.HandleAudiobookAcquisitionList)
	r.Get("/organization/book-requests/{id}/acquisition", h.HandleAudiobookAcquisition)
	r.Post("/organization/book-requests/{id}/approve-candidate", h.HandleAudiobookCandidateApproval)
	r.Post("/organization/book-requests/{id}/accept-download", h.HandleAudiobookDownloadAcceptance)
	r.Post("/organization/book-requests/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
		chi.RouteContext(r.Context()).URLParams.Add("action", "retry")
		h.HandleAdminAction(w, r)
	})
	r.Get("/organization/audiobook-request-integrations", h.HandleAudiobookIntegrationList)
	r.Post("/organization/audiobook-request-integrations", h.HandleAudiobookIntegrationCreate)
	r.Put("/organization/audiobook-request-integrations/{id}", h.HandleAudiobookIntegrationUpdate)
	r.Put("/organization/audiobook-request-integrations/{id}/library", h.HandleAudiobookIntegrationLibrary)
	r.Post("/organization/audiobook-request-integrations/{id}/test", h.HandleAudiobookIntegrationTest)

	// Each route stays literal for contract and authority inventories.
	r.Post("/organization/book-requests/{id}/approve", func(w http.ResponseWriter, r *http.Request) {
		chi.RouteContext(r.Context()).URLParams.Add("action", "approve")
		h.HandleAdminAction(w, r)
	})
	r.Post("/organization/book-requests/{id}/decline", func(w http.ResponseWriter, r *http.Request) {
		chi.RouteContext(r.Context()).URLParams.Add("action", "decline")
		h.HandleAdminAction(w, r)
	})
	r.Post("/organization/book-requests/{id}/fulfil", func(w http.ResponseWriter, r *http.Request) { //nolint:misspell // Preserve the established route spelling.
		chi.RouteContext(r.Context()).URLParams.Add("action", "fulfil") //nolint:misspell // Match the established action identifier.
		h.HandleAdminAction(w, r)
	})
	if ebooks := h.EbookRequests(); ebooks != nil {
		r.Get("/organization/ebook-requests", ebooks.HandleAdminList)
		r.Get("/organization/ebook-requests/{id}/cover", ebooks.HandleAdminCover)
		r.Get("/organization/ebook-request-integrations", ebooks.HandleEbookIntegrationList)
		r.Post("/organization/ebook-request-integrations", ebooks.HandleEbookIntegrationCreate)
		r.Put("/organization/ebook-request-integrations/{id}/library", ebooks.HandleEbookIntegrationLibrary)
		r.Post("/organization/ebook-request-integrations/{id}/test", ebooks.HandleEbookIntegrationTest)
		r.Put("/organization/ebook-request-policy", ebooks.HandleEbookRequestPolicy)
		r.Post("/organization/ebook-requests/{id}/approve", func(w http.ResponseWriter, r *http.Request) {
			chi.RouteContext(r.Context()).URLParams.Add("action", "approve")
			ebooks.HandleAdminAction(w, r)
		})
		r.Post("/organization/ebook-requests/{id}/decline", func(w http.ResponseWriter, r *http.Request) {
			chi.RouteContext(r.Context()).URLParams.Add("action", "decline")
			ebooks.HandleAdminAction(w, r)
		})
		r.Post("/organization/ebook-requests/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
			chi.RouteContext(r.Context()).URLParams.Add("action", "retry")
			ebooks.HandleAdminAction(w, r)
		})
	}
}
