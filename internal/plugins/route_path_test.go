package plugins

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
)

// wildcardRouteService has a public wildcard beside a stricter admin route.
type wildcardRouteService struct{ profileTestProxyService }

func (wildcardRouteService) RouteDescriptors(context.Context, int) ([]*pluginv1.HttpRouteDescriptor, error) {
	return []*pluginv1.HttpRouteDescriptor{
		{Method: http.MethodGet, Path: "/public/*", Access: "public"},
		{Method: http.MethodGet, Path: "/admin", Access: "admin"},
		{Method: http.MethodGet, Path: "/", Access: "public"},
	}, nil
}

// A path the plugin could read as another route than the one its access
// was decided on is refused before it reaches the plugin.
func TestHTTPProxyRefusesUncanonicalRoutePaths(t *testing.T) {
	for _, target := range []string{
		"/public/%2e%2e/admin",
		"/public/..%2Fadmin",
		"/public%2F..%2Fadmin",
		"/public/x/%2e/y",
		"/public//admin",
		"/public/x/",
		`/public/..\admin`,
	} {
		client := &profileTestRouteClient{}
		proxy := NewHTTPProxy(wildcardRouteService{profileTestProxyService{client: client}}, profileTestInstallationStore{})
		req := httptest.NewRequest(http.MethodGet, "/api/v2/plugin-content/plugins/1"+target, nil)
		rec := httptest.NewRecorder()
		proxy.serveRoute(rec, req, 1, false, false)
		if rec.Code != http.StatusNotFound || client.request != nil {
			t.Errorf("%s: status %d, forwarded %v; want 404 and nothing forwarded", target, rec.Code, client.request != nil)
		}
	}
	for _, target := range []string{"/public/page", "/public/a%20b", "/"} {
		client := &profileTestRouteClient{}
		proxy := NewHTTPProxy(wildcardRouteService{profileTestProxyService{client: client}}, profileTestInstallationStore{})
		req := httptest.NewRequest(http.MethodGet, "/api/v2/plugin-content/plugins/1"+target, nil)
		rec := httptest.NewRecorder()
		proxy.serveRoute(rec, req, 1, false, false)
		if rec.Code != http.StatusOK || client.request == nil {
			t.Errorf("%s: status %d; want the canonical path served", target, rec.Code)
		}
	}
}
