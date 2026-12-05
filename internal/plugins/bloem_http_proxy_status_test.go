package plugins

import (
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
)

func TestWritePluginRouteResponseRejectsInvalidStatusCodes(t *testing.T) {
	for _, code := range []int32{-1, 99, 100, 101, 199, 600, 1000, math.MaxInt32} {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/plugins/1/route", nil)
		rec := httptest.NewRecorder()

		writePluginRouteResponse(rec, req, 1, &pluginv1.HandleHTTPResponse{
			StatusCode: code,
			Headers: map[string]string{
				"Content-Type": "text/html",
			},
			Body: []byte("untrusted"),
		})

		if rec.Code != http.StatusBadGateway {
			t.Fatalf("status code %d: got HTTP %d, want %d", code, rec.Code, http.StatusBadGateway)
		}
		if rec.Header().Get("Content-Type") == "text/html" {
			t.Fatalf("status code %d: plugin headers were relayed on 502", code)
		}
	}
}

func TestWritePluginRouteResponseOmitsBodyForNoBodyStatuses(t *testing.T) {
	for _, code := range []int32{http.StatusNoContent, http.StatusNotModified} {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/plugins/1/route", nil)
		rec := httptest.NewRecorder()

		writePluginRouteResponse(rec, req, 1, &pluginv1.HandleHTTPResponse{
			StatusCode: code,
			Body:       []byte("should-not-be-written"),
		})

		if rec.Code != int(code) {
			t.Fatalf("status code %d: got HTTP %d", code, rec.Code)
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("status code %d: wrote body %q, want empty", code, rec.Body.String())
		}
	}
}
