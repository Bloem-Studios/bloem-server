package livetv

import (
	"errors"
	"net/http"
	"net/url"
	"time"
)

const xtreamMaxRedirects = 3

// xtreamCheckRedirect allows up to 3 hops of 301/302/307/308 redirects so
// commercial Xtream providers using CDN / load-balancer redirects work cleanly,
// while validating every hop against scheme + SSRF/private-IP guards and
// stripping sensitive auth headers on cross-origin hops.
func xtreamCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > xtreamMaxRedirects {
		return errors.New("too many redirects")
	}
	if req.Response != nil {
		switch req.Response.StatusCode {
		case http.StatusMovedPermanently,
			http.StatusFound,
			http.StatusTemporaryRedirect,
			http.StatusPermanentRedirect:
		default:
			return errors.New("redirect status is not allowed")
		}
	}
	var origin *url.URL
	if len(via) > 0 {
		origin = via[0].URL
	}
	if err := ValidateMediaRedirectURL(req.URL.String(), origin); err != nil {
		return err
	}
	markCrossHostHop(req, origin)
	if len(via) > 0 && !sameNormalizedOrigin(via[len(via)-1].URL, req.URL) {
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
		req.Header.Del("Proxy-Authorization")
	}
	return nil
}

// newXtreamGuideHTTPClient builds the client for the XMLTV download. XMLTV
// documents can be tens of megabytes from slow providers, so, unlike
// NewMediaHTTPClient, there is no whole-request Client.Timeout covering the
// body. The SSRF-guarded dialer, dial/TLS timeouts, the response-header
// timeout and bounded SSRF-validated redirects keep fetches safe; the body is
// bounded by the guide sync context deadline and the parser's xtreamXMLLimit.
func newXtreamGuideHTTPClient(headerTimeout time.Duration) *http.Client {
	transport := newMediaTransport()
	transport.ResponseHeaderTimeout = headerTimeout
	return &http.Client{Transport: transport, CheckRedirect: xtreamCheckRedirect}
}
