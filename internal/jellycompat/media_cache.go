package jellycompat

import "net/http"

// compatMediaCacheControl keeps media bytes out of shared caches. The media
// routes are authorized by a session named in request headers or by a play
// session, and a URL such as /Videos/{id}/stream.mkv?Static=true names no
// viewer, so a cache that stored one viewer's response could hand it to anyone.
const compatMediaCacheControl = "private, no-store"

// noStoreMediaResponses marks every media route response private and not to
// be stored, and names the auth headers in Vary, as the image routes do. A
// handler that sets its own Cache-Control (a manifest's no-store, a
// subtitle's private no-cache) replaces the default; none of them is public.
func noStoreMediaResponses(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Cache-Control", compatMediaCacheControl)
		header.Set("CDN-Cache-Control", "no-store")
		header.Set("Surrogate-Control", "no-store")
		header.Add("Vary", compatImageAuthVary)
		next.ServeHTTP(w, r)
	})
}
