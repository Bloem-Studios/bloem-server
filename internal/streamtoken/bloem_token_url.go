package streamtoken

import (
	"net/url"
	"strings"
)

// FromURL is the stream token a playback URL carries: the st query parameter,
// or the token segment of a path-reference HLS URL (HLSReferencePath), which
// new HLS plans use. Bloem code that reads a plan's token back from its URL
// (the control lane's session rebuild) reads either form through it. A URL
// with neither, or a malformed token segment, carries no token.
func FromURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	if token := u.Query().Get(QueryParam); token != "" {
		return token
	}
	segments := strings.Split(u.Path, "/")
	for i := 0; i+4 < len(segments); i++ {
		if segments[i] != "playback" || segments[i+1] != "transcode" || segments[i+3] != HLSPathSegment {
			continue
		}
		token, err := url.PathUnescape(segments[i+4])
		if err != nil || token == "" || token == "." || token == ".." {
			return ""
		}
		return token
	}
	return ""
}
