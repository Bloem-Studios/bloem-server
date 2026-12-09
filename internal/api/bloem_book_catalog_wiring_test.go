package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBookCatalogSettingsFailClosed(t *testing.T) {
	values := map[string]string{}
	var failure error
	s := bloemBookCatalogSettings{get: func(_ context.Context, key string) (string, error) {
		return values[key], failure
	}}
	ctx := context.Background()
	if !s.BookCatalogEnabled(ctx) || s.BookCatalogCountry(ctx) != "us" {
		t.Fatal("a missing row means the defaults: on, us")
	}
	values["bloem.book_catalog.enabled"] = "false"
	values["bloem.book_catalog.country"] = "nl"
	if s.BookCatalogEnabled(ctx) || s.BookCatalogCountry(ctx) != "nl" {
		t.Fatal("stored values ignored")
	}
	values["bloem.book_catalog.enabled"] = "true"
	failure = errors.New("db down")
	if s.BookCatalogEnabled(ctx) {
		t.Fatal("a read error must turn the catalog off")
	}
	if s.BookCatalogCountry(ctx) != "us" {
		t.Fatal("a read error falls back to the default country")
	}
}

func TestBookCatalogClientRefusesCrossHostRedirect(t *testing.T) {
	var elsewhereHits int
	elsewhere := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		elsewhereHits++
		_, _ = w.Write([]byte("elsewhere"))
	}))
	defer elsewhere.Close()
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/same" {
			_, _ = w.Write([]byte("same host"))
			return
		}
		target := elsewhere.URL
		if r.URL.Path == "/hop" {
			target = "/same"
		}
		http.Redirect(w, r, target, http.StatusFound)
	}))
	defer origin.Close()

	client := newBloemBookCatalogHTTPClient()
	// Trust the test servers' certificates; the redirect policy is what is tested.
	client.Transport = origin.Client().Transport

	resp, err := client.Get(origin.URL + "/other")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || elsewhereHits != 0 {
		t.Fatalf("followed a redirect to another host: status=%d hits=%d", resp.StatusCode, elsewhereHits)
	}
	resp, err = client.Get(origin.URL + "/hop")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("a same-host https redirect should be followed, got %d", resp.StatusCode)
	}
}
