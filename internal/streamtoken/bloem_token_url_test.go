package streamtoken

import (
	"net/url"
	"testing"
)

func TestFromURLReadsQueryAndPathReference(t *testing.T) {
	for raw, want := range map[string]string{
		"/stream/s1?st=query-token":                               "query-token",
		"/playback/transcode/s1/master.m3u8?st=query-token":       "query-token",
		HLSReferencePath("s1", "path.token-1") + "/master.m3u8":   "path.token-1",
		"/api/v2" + HLSReferencePath("s1", "p") + "/segment/a.ts": "p",
		"/playback/transcode/s1/master.m3u8":                      "",
		"/playback/transcode/s1/st//master.m3u8":                  "",
		"/other/st/x/master.m3u8":                                 "",
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := FromURL(u); got != want {
			t.Errorf("FromURL(%q) = %q, want %q", raw, got, want)
		}
	}
	if FromURL(nil) != "" {
		t.Error("FromURL(nil) is not empty")
	}
}
