package abs

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestValidFeedServerAddress(t *testing.T) {
	valid := []string{
		"http://localhost:8080",
		"https://books.example.com",
		"https://books.example.com/abs",
		"  https://books.example.com  ",
		"HTTP://books.example.com:8443/path",
	}
	for _, raw := range valid {
		if !validFeedServerAddress(raw) {
			t.Errorf("validFeedServerAddress(%q) = false, want true", raw)
		}
	}

	invalid := []string{
		"",
		"   ",
		"javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"ftp://books.example.com",
		"http://user:pass@books.example.com",
		"https://books.example.com#fragment",
		"https://books.example.com\r\nX-Injected: 1",
		"https://books.example.com\x00",
		"https://",
		"/relative/path",
		"https://books.example.com/" + strings.Repeat("a", 2048),
	}
	for _, raw := range invalid {
		if validFeedServerAddress(raw) {
			t.Errorf("validFeedServerAddress(%q) = true, want false", raw)
		}
	}
}

func TestOpenFeedRejectsNonHTTPServerAddress(t *testing.T) {
	fx := newOwnerFeedFixture(t)
	body := []byte(`{"serverAddress":"javascript:alert(1)","slug":"bad-scheme-feed"}`)
	rec := dispatchABSWithParams(
		http.MethodPost,
		"/api/feeds/item/book-1/open",
		map[string]string{"itemId": "book-1"},
		body,
		"1",
		"kid",
		fx.h.handleOpenItemFeed,
	)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d (body=%q)", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestHandleBatchGetRejectsOverCapIDs(t *testing.T) {
	h := New(Dependencies{MediaStore: noopMediaStore{}})
	ids := make([]string, 501)
	for i := range ids {
		ids[i] = fmt.Sprintf("book-%d", i)
	}
	payload, err := json.Marshal(map[string]any{"libraryItemIds": ids})
	if err != nil {
		t.Fatal(err)
	}

	rec := dispatchABSWithParams(
		http.MethodPost,
		"/api/items/batch/get",
		nil,
		payload,
		"1",
		"profile-1",
		h.handleBatchGet,
	)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d (body=%q)", rec.Code, http.StatusForbidden, rec.Body.String())
	}
	if rec.Body.String() != "Invalid payload" {
		t.Fatalf("body = %q, want %q", rec.Body.String(), "Invalid payload")
	}
}
