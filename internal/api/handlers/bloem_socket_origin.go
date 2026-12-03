package handlers

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/Silo-Server/silo-server/internal/clientip"
)

// Bloem's organization live socket keeps a browser origin check. Silo's v2
// sockets accept any Origin and rely on their single-use ticket; these helpers
// are the origin check Silo's sockets used before that, kept for the
// organization live socket only.

// bloemOpaqueOrigin is the Origin a page loaded from the device sends.
const bloemOpaqueOrigin = "null"

// OverlayOriginSource lists the scheme://host[:port] origins of the network
// access providers currently connected on this host, read per handshake.
type OverlayOriginSource func() []string

func overlayOriginsFrom(source *OverlayOriginSource) []string {
	if source == nil || *source == nil {
		return nil
	}
	return (*source)()
}

// socketOriginAllowed accepts no Origin, an opaque or non-http(s) app Origin,
// or a browser Origin that matches the configured public origin, the request's
// own scheme and host, or one of the overlay origins connected providers
// report. All are exact scheme and host matches; forwarded host headers are
// never consulted here.
func socketOriginAllowed(r *http.Request, publicOrigin string, overlayOrigins []string) bool {
	origins := r.Header.Values("Origin")
	if len(origins) == 0 {
		return true
	}
	if len(origins) != 1 {
		return false
	}
	if origins[0] == bloemOpaqueOrigin {
		return true
	}
	origin, err := url.Parse(origins[0])
	if err != nil {
		return false
	}
	// Requiring "scheme://" keeps a bare host:port, which parses with the host
	// as its scheme, out of the app-scheme case.
	if origin.Scheme != eventsSchemeHTTPS && origin.Scheme != eventsSchemeHTTP && strings.HasPrefix(origins[0], origin.Scheme+"://") {
		return true
	}
	if origin.User != nil || origin.Host == "" || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" || (origin.Scheme != eventsSchemeHTTPS && origin.Scheme != eventsSchemeHTTP) {
		return false
	}
	if publicOrigin != "" && bloemOriginMatches(origin, publicOrigin) {
		return true
	}
	// An empty scheme means ambiguous proxy metadata; refuse the request's own
	// origin rather than guess it.
	if scheme := clientip.RequestScheme(r); scheme != "" && bloemOriginMatches(origin, scheme+"://"+r.Host) {
		return true
	}
	for _, overlay := range overlayOrigins {
		if bloemOriginMatches(origin, overlay) {
			return true
		}
	}
	return false
}

func bloemOriginMatches(origin *url.URL, expected string) bool {
	target, err := url.Parse(expected)
	return err == nil && strings.EqualFold(origin.Host, target.Host) && strings.EqualFold(origin.Scheme, target.Scheme)
}
