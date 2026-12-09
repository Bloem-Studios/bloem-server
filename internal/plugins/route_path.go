package plugins

import (
	"net/http"
	"strings"
)

// canonicalRoutePath reports whether a plugin route path has one spelling
// only. The proxy decides a route's access on the path it forwards, so a
// path a plugin could read as another route (dot segments, empty segments,
// backslashes, or percent-encoding beyond the default such as %2F or %2e)
// is refused rather than classed under a broader wildcard.
func canonicalRoutePath(r *http.Request, routePath string) bool {
	if r.URL.RawPath != "" || !strings.HasPrefix(routePath, "/") || strings.Contains(routePath, `\`) {
		return false
	}
	if routePath == "/" {
		return true
	}
	for _, segment := range strings.Split(routePath[1:], "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}
