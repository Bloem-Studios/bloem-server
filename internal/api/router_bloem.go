package api

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/adminpeople"
	"github.com/Silo-Server/silo-server/internal/api/handlers"
	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/auth"
	"github.com/Silo-Server/silo-server/internal/bloemsource"
	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/entitlements"
	"github.com/Silo-Server/silo-server/internal/invitations"
	"github.com/Silo-Server/silo-server/internal/issuereporting"
	"github.com/Silo-Server/silo-server/internal/policy"
	"github.com/Silo-Server/silo-server/internal/resourcetenancy"
	"github.com/Silo-Server/silo-server/internal/supportaccess"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// mountBloem mounts the native Bloem API independently from Silo's own
// /api/v2. Organization listing is account-authenticated but occurs
// before a tenant is selected; future organization-bound routes must add
// tenantMW.RequireBloem.
//
// Independently is meant literally: everything mounted here is built from
// Dependencies inside this file rather than handed down from the v1 tree, so a
// native route can be added, changed or removed without touching the projection
// that upstream Silo clients depend on.
//
// searchProvider is threaded in explicitly rather than through Dependencies: the
// real *catalog.CatalogSearchService it comes from is itself built inside
// NewRouter from Dependencies plus local state (the settings store, the search
// index event repo), not received from the caller, so there is nothing for
// Dependencies to carry. May be nil, in which case Watch search returns no
// results (CatalogWatchReader.Search).
func mountBloem(r chi.Router, deps Dependencies, authMW *apimw.AuthMiddleware, tenantMW *apimw.TenantMiddleware, searchProvider catalog.CatalogSearchProvider, accountPolicyHandler *handlers.AdminHandler, liveTVAdmin func(http.Handler) http.Handler) {
	var store handlers.BloemOrganizationStore
	var membershipStore handlers.AdminContextSessionStore
	var resolver handlers.AdminContextSessionResolver
	var tenants *tenancy.Store
	if deps.DB != nil {
		tenants = tenancy.NewStore(deps.DB)
		store = tenants
		membershipStore = tenants
		resolver = tenancy.NewResolver(tenants)
	}
	_ = tenantMW // Administrative contexts always resolve natively, never through legacy middleware.

	tokens := deps.AdminContextTokens
	if tokens == nil && deps.Config != nil {
		tokens = auth.NewAdminContextTokenService(deps.Config.Auth.JWTSecret)
	}
	platform := deps.PlatformAdminAuthorizer
	if platform == nil && deps.DB != nil {
		platform = auth.NewPlatformAdminAuthorizer(auth.NewUserRepository(deps.DB))
	}
	var session *handlers.AdminContextSessionHandler
	var adminMW *apimw.AdminContextMiddleware
	var platformHandler *handlers.BloemAdminPlatformHandler
	var peopleHandler *handlers.BloemAdminPeopleHandler
	var supportHandler *handlers.BloemOrganizationSupportHandler
	var organizationHandler *handlers.BloemAdminOrganizationHandler
	var explainHandler *handlers.BloemPolicyExplainHandler
	var entitlementHandler *handlers.EntitlementTemplatesHandler
	if tokens != nil && resolver != nil && membershipStore != nil && platform != nil {
		session = handlers.NewAdminContextSessionHandler(tokens, resolver, membershipStore, platform)
		session.SetProfileStepUp(bloemAdminContextStepUp(deps))
		adminMW = apimw.NewAdminContextMiddleware(tokens, resolver, membershipStore, platform, authMW.LoginSessions())
		if deps.DB != nil {
			// Break-glass support access for the server Owner.
			supportStore := supportaccess.NewStore(deps.DB)
			session.SetSupportAccess(supportStore)
			adminMW.SetSupportAccess(supportAccessValidator{store: supportStore})
		}
	}
	if tenants != nil {
		verifier := auth.NewAccountCredentialVerifier(auth.NewUserRepository(deps.DB))
		platformHandler = handlers.NewBloemAdminPlatformHandler(tenants, verifier)
		platformHandler.SetIssueReporting(issuereporting.NewStore(deps.DB))
		organizationHandler = handlers.NewBloemAdminOrganizationHandler(
			tenants,
			access.NewTenantGroupStore(deps.DB),
			resourcetenancy.NewStore(deps.DB),
			invitations.NewRepository(deps.DB),
		)
		explainHandler = handlers.NewBloemPolicyExplainHandler(policy.NewDecisionRepository(deps.DB))
		var entitlementSecret []byte
		if deps.Config != nil {
			entitlementSecret = []byte(deps.Config.Auth.JWTSecret)
		}
		entitlementHandler = handlers.NewEntitlementTemplatesHandler(entitlements.NewTemplateStore(deps.DB), entitlementSecret)
		platformAdmins := deps.PlatformAdminAuthorizer
		if platformAdmins == nil {
			platformAdmins = auth.NewPlatformAdminAuthorizer(auth.NewUserRepository(deps.DB))
		}
		entitlementHandler.SetPlatformAdminAuthorizer(platformAdmins)
	}
	peopleService := deps.AdminPeopleService
	if peopleService == nil && deps.DB != nil && deps.Config != nil {
		peopleService = adminpeople.NewService(deps.DB, deps.Config.Auth.JWTSecret)
	}
	if peopleService != nil {
		peopleHandler = handlers.NewBloemAdminPeopleHandlerWithWake(peopleService, deps.AdminPeopleWorker)
		if deps.DB != nil {
			peopleHandler.SetCohortStore(entitlements.NewTemplateStore(deps.DB))
		}
		supportHandler = newBloemSupportHandler(deps, peopleService, accountPolicyHandler)
	}
	// Change signals for the organization pages (docs/design/bloem-org-live.md).
	// Revalidated by the same middleware the organization routes pass through.
	orgLive := newBloemOrganizationLive(deps, adminMW, accountPolicyHandler)
	// Compatibility Applications administration: platform-scoped lifecycle
	// state and controls for the removable compatibility applications. The
	// handler consumes the lifecycle service; it never writes application
	// tables and never touches Docker.

	system := handlers.NewBloemSystemHandler(store)
	if deps.NativeStorageManagement != nil {
		if audio, ok := deps.NativeStorageManagement.Capabilities.(interface{ NativeAudioReady(context.Context) bool }); ok {
			system.SetNativeAudioReadiness(audio.NativeAudioReady)
		}
	}
	system.SetPlaybackOverlaysAvailable(deps.Promotions != nil)
	var orgLibrariesHandler *handlers.BloemPlatformOrgLibrariesHandler
	if deps.DB != nil {
		orgLibrariesHandler = handlers.NewBloemPlatformOrgLibrariesHandler(resourcetenancy.NewStore(deps.DB))
	}
	adultBridgeHandler := newBloemAdultBridgeHandler(deps, tenants)
	mountBloemRoutes(r, system, session, authMW, adminMW,
		bloemRouteSurfaces{
			Preview:        bloemPreviewHandler(deps),
			PreviewAdmin:   bloemPreviewAdminHandler(deps),
			LibraryFigures: bloemLibraryFiguresHandler(deps),
			SearchMirror:   bloemSearchMirrorHandler(deps),
			UpgradePrompt:  bloemUpgradePromptHandler(deps),
			NewArrivals:    bloemNewArrivalsHandler(deps),
			Client:         newBloemClientSurface(deps, authMW, tenantMW, searchProvider, liveTVAdmin),
			Platform:       platformHandler, OrgLibraries: orgLibrariesHandler, AdultBridge: adultBridgeHandler,
			People: peopleHandler, Support: supportHandler, OrgLive: orgLive, Organization: organizationHandler,
			Explain:     explainHandler,
			Entitlement: entitlementHandler, AccountPolicy: accountPolicyHandler,
			Storefront: newBloemPlatformStorefrontHandlers(deps, accountPolicyHandler,
				handlers.NewAdminPromotionsHandler(deps.Promotions), handlers.NewAmbienceHandler(deps.Ambience)),
			SeasonalViewer:   handlers.NewBloemSeasonalViewerHandler(deps.Ambience, tenants),
			PromotionsViewer: bloemPromotionsViewerHandler(deps),
			NativeStorage:    deps.NativeStorageManagement,
			BookRequests:     newBloemBookRequests(deps),
			AdminPush:        bloemAdminPushHandler(deps),
			StreamInsights:   bloemStreamInsightsHandler(deps, accountPolicyHandler),
			SourceCode:       handlers.NewBloemSourceCodeHandler(bloemsource.FromEnv(nil)),
		})
}

// NativeAPIPrefix is shared with handlers that build self-referential links.
const NativeAPIPrefix = handlers.NativeAPIPrefix

// bloemRouteSurfaces lists optional route groups; nil handlers leave their routes unmounted.
type bloemRouteSurfaces struct {
	Preview          *handlers.BloemPreviewHandler
	PreviewAdmin     *handlers.BloemPreviewAdminHandler
	LibraryFigures   *handlers.BloemLibraryFiguresHandler
	SearchMirror     *handlers.BloemSearchMirrorHandler
	UpgradePrompt    *handlers.BloemUpgradePromptHandler
	NewArrivals      *handlers.BloemNewArrivalsHandler
	BookRequests     *handlers.BloemBookRequestsHandler
	Client           bloemClientSurface
	Platform         *handlers.BloemAdminPlatformHandler
	OrgLibraries     *handlers.BloemPlatformOrgLibrariesHandler
	AdultBridge      *handlers.BloemAdultBridgeHandler
	People           *handlers.BloemAdminPeopleHandler
	Support          *handlers.BloemOrganizationSupportHandler
	OrgLive          *handlers.BloemOrganizationLive
	Organization     *handlers.BloemAdminOrganizationHandler
	Explain          *handlers.BloemPolicyExplainHandler
	Entitlement      *handlers.EntitlementTemplatesHandler
	AccountPolicy    *handlers.AdminHandler
	Storefront       bloemPlatformStorefrontHandlers
	SeasonalViewer   *handlers.BloemSeasonalViewerHandler
	PromotionsViewer *handlers.PromotionsHandler
	NativeStorage    *handlers.BloemNativeStorageManagementHandler
	AdminPush        *handlers.BloemAdminPushHandler
	StreamInsights   *handlers.BloemStreamInsightsHandler
	SourceCode       *handlers.BloemSourceCodeHandler
}

// mountBloemRoutes assembles every native route inside one chi subtree.
func mountBloemRoutes(r chi.Router, system *handlers.BloemSystemHandler, session *handlers.AdminContextSessionHandler, authMW *apimw.AuthMiddleware, adminMW *apimw.AdminContextMiddleware, surfaces bloemRouteSurfaces) {
	platformHandler := surfaces.Platform
	peopleHandler := surfaces.People
	organizationHandler := surfaces.Organization
	explainHandler := surfaces.Explain
	entitlementHandler := surfaces.Entitlement
	accountPolicyHandler := surfaces.AccountPolicy
	client := surfaces.Client
	r.Route("/api/bloem/v2", func(r chi.Router) {
		r.Get("/capabilities", system.HandleCapabilities)
		mountBloemPreviewAdmin(r, surfaces.PreviewAdmin, authMW, adminMW)
		mountBloemLibraryFigures(r, surfaces.LibraryFigures, authMW, adminMW)
		mountBloemSearchMirror(r, surfaces.SearchMirror, authMW, adminMW)
		mountBloemUpgradePrompt(r, surfaces.UpgradePrompt, authMW, adminMW)
		mountBloemNewArrivals(r, surfaces.NewArrivals, authMW, adminMW)
		if surfaces.Preview != nil {
			// Public: a ticket or nothing authenticates these (bloem_preview_host.go).
			r.Post("/preview/sessions", surfaces.Preview.HandleCreateSession)
			r.Get("/preview/status", surfaces.Preview.HandleStatus)
			if authMW != nil {
				r.Group(func(r chi.Router) { r.Use(authMW.RequireAuth); r.Post("/preview/events", surfaces.Preview.HandleEvent) })
			}
		}

		client.mount(r)
		mountBloemAdminPush(r, surfaces.AdminPush, system, authMW)
		mountBloemSourceCode(r, surfaces.SourceCode, system, authMW)
		mountBloemSeasonalViewer(r, surfaces.SeasonalViewer, client, system)
		mountBloemPromotionsViewer(r, surfaces.PromotionsViewer, client, system)
		mountBloemBookRequests(r, surfaces.BookRequests, client, system)
		mountBloemAdultBridge(r, surfaces.AdultBridge, client)
		if authMW == nil {
			r.Get("/organizations", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte("{\"error\":\"tenant_unavailable\",\"message\":\"Tenant authorization is unavailable\"}\n"))
			})
			r.Post("/admin/session", unavailableAdminContextSession)
			r.Post("/admin/session/refresh", unavailableAdminContextSession)
			r.Delete("/admin/session", unavailableAdminContextSession)
		} else {
			r.With(authMW.RequireAuth).Get("/organizations", system.HandleOrganizations)
			if session == nil {
				r.With(authMW.RequireAuth).Post("/admin/session", unavailableAdminContextSession)
				r.With(authMW.RequireAuth).Post("/admin/session/refresh", unavailableAdminContextSession)
				r.With(authMW.RequireAuth).Delete("/admin/session", unavailableAdminContextSession)
			} else {
				r.With(authMW.RequireAuth).Post("/admin/session", session.HandleSession)
				r.With(authMW.RequireAuth).Post("/admin/session/refresh", session.HandleRefresh)
				r.With(authMW.RequireAuth).Delete("/admin/session", session.HandleDelete)
			}
		}
		if system != nil {
			system.SetOrganizationSupportAvailable(surfaces.Support.Available() && authMW != nil && adminMW != nil)
		}
		if system != nil {
			system.SetOrganizationLiveAvailable(surfaces.OrgLive.Available() && authMW != nil && adminMW != nil)
		}
		if system != nil {
			system.SetOrganizationDomainsAvailable(surfaces.Storefront.Domains != nil && authMW != nil && adminMW != nil)
		}
		mountBloemPlatformStorefront(r, surfaces.Storefront, authMW, adminMW)
		if surfaces.OrgLive.Available() && authMW != nil && adminMW != nil {
			// Outside /admin on purpose: a WebSocket client cannot send an
			// Authorization header, so the single-use ticket in the handshake
			// is the credential (the ticket route is behind the middleware).
			r.Get("/organization/live/ws", surfaces.OrgLive.ServeHTTP)
		}
		if authMW == nil || adminMW == nil {
			mountUnavailableAdminContextRoutes(r)
			return
		}
		mountPlatformEntitlementScopedRoutes(r, accountPolicyHandler, entitlementHandler, authMW, adminMW)
		r.Route("/admin", func(r chi.Router) {
			r.Use(adminMW.Require)
			mountBloemAdminBookRequests(r, surfaces.BookRequests, system)
			if surfaces.StreamInsights.Available() {
				surfaces.StreamInsights.MountPlatform(r)
				surfaces.StreamInsights.MountOrganization(r)
				system.SetStreamInsightsAvailable(true)
				system.SetOrgStreamLimitsAvailable(true)
			}
			mountBloemNativeStorageManagement(r, surfaces.NativeStorage)
			r.Get("/platform/storage/status", handlers.HandleBloemStorageStatus)
			r.Get("/platform/storage/support-bundle", handlers.HandleBloemSupportBundle)
			if entitlementHandler != nil {
				entitlement := entitlementHandler
				// The catalog list (with create, on the same path), the revisions
				// read and the per-account dry-run/apply are in
				// mountPlatformEntitlementScopedRoutes.
				r.Get("/platform/entitlement-templates/{key}", entitlement.HandleGet)
				r.Get("/platform/entitlement-templates/{key}/history", entitlement.HandleListRevisions)
				r.Post("/platform/entitlement-templates/{key}/revisions", entitlement.HandleRevise)
				r.Post("/platform/entitlement-templates/{key}/clone", entitlement.HandleClone)
				r.Post("/platform/entitlement-templates/{key}/archive", entitlement.HandleArchive)
				r.Get("/platform/organizations/{id}/entitlement", entitlement.HandleGetOrganizationEntitlement)
				r.Get("/platform/organizations/{id}/entitlement/audit", entitlement.HandleOrganizationAudit)
				r.Post("/platform/organizations/{id}/entitlement/dry-run", entitlement.HandleOrganizationDryRun)
				r.Post("/platform/organizations/{id}/entitlement/apply", entitlement.HandleOrganizationApply)
				r.Get("/platform/users/{user_id}/entitlement", entitlement.HandleGetAccountEntitlement)
				r.Post("/platform/users/{user_id}/entitlement/dry-run", entitlement.HandleAccountDryRun)
				r.Post("/platform/users/{user_id}/entitlement/apply", entitlement.HandleAccountApply)
			}
			if organizationHandler != nil {
				organization := organizationHandler
				r.Route("/organization", func(r chi.Router) {
					r.Get("/overview", organization.HandleOverview)
					r.Route("/groups", func(r chi.Router) {
						r.Get("/", organization.HandleListGroups)
						r.Post("/", organization.HandleCreateGroup)
						r.Get("/{id}", organization.HandleGetGroup)
						r.Put("/{id}", organization.HandleUpdateGroup)
						r.Delete("/{id}", organization.HandleDeleteGroup)
					})
					r.Get("/activity", organization.HandleAudit)
					r.Get("/libraries", organization.HandleListLibraries)
					r.Put("/entitlements/{folder_id}", organization.HandleUpdateEntitlement)
					r.Delete("/entitlements/{folder_id}", organization.HandleDeleteEntitlement)
					r.Get("/invitations", organization.HandleListInvitations)
					r.Post("/invitations", organization.HandleCreateInvitation)
					r.Post("/invitations/{id}/resend", organization.HandleResendInvitation)
					r.Delete("/invitations/{id}", organization.HandleRevokeInvitation)
				})
			}
			if explainHandler != nil {
				explain := explainHandler
				r.Get("/organization/policy-decisions", explain.HandleListDecisions)
				r.Get("/organization/policy-decisions/{id}", explain.HandleGetDecision)
			}
			if platformHandler != nil {
				platform := platformHandler
				r.Route("/platform/organizations", func(r chi.Router) {
					r.Get("/", platform.HandleListOrganizations)
					r.Post("/", platform.HandleCreateOrganization)
					r.Route("/{id}", func(r chi.Router) {
						r.Get("/", platform.HandleGetOrganization)
						r.Patch("/", platform.HandleUpdateOrganization)
						r.Post("/suspend", platform.HandleSuspendOrganization)
						r.Post("/reactivate", platform.HandleReactivateOrganization)
						r.Post("/transfer-ownership", platform.HandleTransferOwnership)
						r.Get("/memberships", platform.HandleListMemberships)
						r.Post("/memberships", platform.HandleCreateMembership)
						r.Patch("/memberships/{membership_id}", platform.HandleUpdateMembership)
						r.Get("/issue-reporting", platform.HandleGetOrganizationIssueReporting)
						r.Put("/issue-reporting", platform.HandleSetOrganizationIssueReporting)
						if surfaces.OrgLibraries != nil {
							r.Get("/libraries", surfaces.OrgLibraries.HandleList)
							r.Put("/libraries/{folder_id}", surfaces.OrgLibraries.HandleGrant)
							r.Delete("/libraries/{folder_id}", surfaces.OrgLibraries.HandleRevoke)
						}
						if surfaces.AdultBridge != nil {
							r.Get("/adult-entitlement", surfaces.AdultBridge.HandleGetOrgEntitlement)
							r.Put("/adult-entitlement", surfaces.AdultBridge.HandleSetOrgEntitlement)
						}
					})
				})
			}

			if surfaces.OrgLive.Available() {
				r.Post("/organization/live/ticket", surfaces.OrgLive.HandleTicket)
			}
			if surfaces.Support != nil {
				r.Get("/organization/support-capabilities", surfaces.Support.HandleCapabilities)
				r.Delete("/organization/support-access", surfaces.Support.HandleCloseSupportAccess)
				r.Get("/organization/streams", surfaces.Support.HandleListStreams)
				r.Post("/organization/streams/{session_id}/stop", surfaces.Support.HandleStopStream)
				r.Post("/organization/streams/{session_id}/message", surfaces.Support.HandleMessageStream)
			}
			if peopleHandler != nil {
				people := peopleHandler
				r.Get("/organization/entitlement-cohorts", people.HandleListEntitlementCohorts)
				r.Get("/organization/entitlement-cohorts/{cohort_id}", people.HandleGetEntitlementCohort)
				r.Route("/organization/people", func(r chi.Router) {
					r.Get("/", people.HandleListPeople)
					r.Post("/selections", people.HandleCreateSelection)
					r.Post("/policy-previews", people.HandleCreatePolicyPreview)
					r.Post("/policy-jobs", people.HandleCreatePolicyJob)
					r.Get("/policy-jobs/{job_id}", people.HandleGetPolicyJob)
					r.Post("/policy-jobs/{job_id}/cancel", people.HandleCancelPolicyJob)
					r.Post("/bulk-jobs", people.HandleCreateBulkJob)
					r.Get("/bulk-jobs/{job_id}", people.HandleGetBulkJob)
					r.Route("/{account_id}", func(r chi.Router) {
						r.Get("/", people.HandleGetPerson)
						r.Patch("/memberships/current", people.HandleUpdateMembership)
						r.Patch("/profiles/{profile_id}", people.HandleUpdateProfile)
						mountBloemOrganizationSupportPeople(r, surfaces.Support)
					})
				})
			}
			r.Handle("/*", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte("{\"error\":\"not_found\",\"message\":\"Administrative resource not found\"}\n"))
			}))
		})
	})
}

// mountPlatformEntitlementScopedRoutes is the one v2 platform surface that
// may authenticate with either a short-lived platform context or a narrowly
// scoped API key. It contains only authoritative policy reads and the bulk
// workflow. Selecting the established validator from the bearer-token prefix
// keeps both credential formats on their normal validation path.
func mountPlatformEntitlementScopedRoutes(r chi.Router, handler *handlers.AdminHandler, entitlement *handlers.EntitlementTemplatesHandler, authMW *apimw.AuthMiddleware, adminMW *apimw.AdminContextMiddleware) {
	if authMW == nil || adminMW == nil {
		return
	}
	eitherPlatformCredential := bloemEitherPlatformCredential(authMW, adminMW)
	if entitlement != nil {
		// A storefront provisions accounts on templates with its API key: it reads
		// the enabled catalog and one template's revisions (to show the limits of
		// a plan an account holds at an older revision), and previews and applies
		// one template per account. Create shares the catalog path, so it moves
		// too; its handler still requires an admin session. Only GET revisions
		// moves: POST revisions, the history alias and the single-template read
		// stay in the session-only /admin group, which chi still reaches for them.
		r.Group(func(r chi.Router) {
			r.Use(eitherPlatformCredential)
			r.Get("/admin/platform/entitlement-templates", entitlement.HandleList)
			r.Post("/admin/platform/entitlement-templates", entitlement.HandleCreate)
			r.Get("/admin/platform/entitlement-templates/{key}/revisions", entitlement.HandleListRevisions)
			r.Post("/admin/platform/accounts/{account_id}/entitlement/dry-run", entitlement.HandleAccountDryRun)
			r.Post("/admin/platform/accounts/{account_id}/entitlement/apply", entitlement.HandleAccountApply)
		})
	}
	if handler == nil {
		return
	}
	r.Group(func(r chi.Router) {
		r.Use(eitherPlatformCredential)
		// Registered one literal pattern at a time rather than by ranging over a
		// table. The route inventory analyses this file statically and models no
		// loop construct, so a `for range` here made the whole inventory refuse to
		// build -- and a pattern read from a struct field is not recoverable
		// statically even if it did. Both problems disappear when the pattern is a
		// literal at the call site.
		//
		// chi's Handle matches every method, so each route carries its own
		// single-method gate; methodOnly keeps that from being restated 14 times.
		r.Handle("/admin/platform/accounts/{account_id}/entitlement", methodOnly(http.MethodGet, handler.HandleGetAccountPolicy))
		r.Handle("/admin/platform/organizations/{organization_id}/accounts/{account_id}/entitlement", methodOnly(http.MethodGet, handler.HandleGetOrganizationAccountPolicy))
		r.Handle("/admin/platform/accounts/entitlement-snapshots", methodOnly(http.MethodPost, handler.HandleGetAccountPolicySnapshots))
		r.Handle("/admin/platform/organizations/{organization_id}/entitlement-snapshots", methodOnly(http.MethodPost, handler.HandleGetOrganizationAccountPolicySnapshots))
		r.Handle("/admin/platform/organizations/{organization_id}/entitlement-cohorts", methodOnly(http.MethodGet, handler.HandleListPlatformEntitlementCohorts))
		r.Handle("/admin/platform/organizations/{organization_id}/entitlement-cohorts/{cohort_id}", methodOnly(http.MethodGet, handler.HandleGetPlatformEntitlementCohort))
		r.Handle("/admin/platform/organizations/{organization_id}/entitlement-bulk/policy-previews", methodOnly(http.MethodPost, handler.HandleCreatePlatformOrganizationPolicyPreview))
		r.Handle("/admin/platform/organizations/{organization_id}/entitlement-bulk/policy-jobs", methodOnly(http.MethodPost, handler.HandleCreatePlatformOrganizationPolicyJob))
		r.Handle("/admin/platform/organizations/{organization_id}/entitlement-bulk/policy-jobs/{job_id}", methodOnly(http.MethodGet, handler.HandleGetPlatformOrganizationPolicyJob))
		r.Handle("/admin/platform/organizations/{organization_id}/entitlement-bulk/policy-jobs/{job_id}/cancel", methodOnly(http.MethodPost, handler.HandleCancelPlatformOrganizationPolicyJob))
		r.Handle("/admin/platform/accounts/entitlement-bulk/policy-previews", methodOnly(http.MethodPost, handler.HandleCreatePlatformDirectPolicyPreview))
		r.Handle("/admin/platform/accounts/entitlement-bulk/policy-jobs", methodOnly(http.MethodPost, handler.HandleCreatePlatformDirectPolicyJob))
		r.Handle("/admin/platform/accounts/entitlement-bulk/policy-jobs/{job_id}", methodOnly(http.MethodGet, handler.HandleGetPlatformDirectPolicyJob))
		r.Handle("/admin/platform/accounts/entitlement-bulk/policy-jobs/{job_id}/cancel", methodOnly(http.MethodPost, handler.HandleCancelPlatformDirectPolicyJob))
	})
}

func mountUnavailableAdminContextRoutes(r chi.Router) {
	r.Route("/admin", func(r chi.Router) {
		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("{\"error\":\"tenant_unavailable\",\"message\":\"Tenant authorization is unavailable\"}\n"))
		})
	})
}

func unavailableAdminContextSession(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte("{\"error\":\"tenant_unavailable\",\"message\":\"Tenant authorization is unavailable\"}\n"))
}

// methodOnly adapts a single-method handler to chi's Handle, which registers
// every method. Anything else answers 405 with the Allow header set, which is
// what the table-driven registration this replaced did inline.
func methodOnly(method string, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == method {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Allow", method)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte("{\"error\":\"method_not_allowed\",\"message\":\"Method not allowed\"}\n"))
	})
}

// mountBloemOrganizationSupportPeople mounts the support routes about one
// person of the organization, inside /organization/people/{account_id}.
func mountBloemOrganizationSupportPeople(r chi.Router, support *handlers.BloemOrganizationSupportHandler) {
	if support == nil {
		return
	}
	r.Post("/password-reset", support.HandleResetPassword)
	r.Get("/sessions", support.HandleListSessions)
	r.Delete("/sessions", support.HandleRevokeSessions)
	r.Delete("/sessions/{session_id}", support.HandleRevokeSession)
	r.Get("/devices", support.HandleListDevices)
	r.Delete("/devices/{device_id}", support.HandleDeleteDevice)
	r.Post("/profiles", support.HandleCreateProfile)
	r.Patch("/profiles/{profile_id}/details", support.HandleRenameProfile)
	r.Delete("/profiles/{profile_id}/pin", support.HandleClearProfilePIN)
	r.Delete("/profiles/{profile_id}", support.HandleRemoveProfile)
}
