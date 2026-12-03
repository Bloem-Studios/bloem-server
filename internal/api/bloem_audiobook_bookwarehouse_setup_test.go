package api

import (
	"errors"
	"testing"

	"github.com/Silo-Server/silo-server/internal/bookrequests"
	"github.com/Silo-Server/silo-server/internal/requests"
)

// A Bookwarehouse audiobook connection keeps its saved key only while its URL
// is unchanged, takes only base_url and allow_http, and shows the editor the
// URL and the key's name, never the key.
func TestBookwarehouseAudiobookConnectionEdits(t *testing.T) {
	stored := &requests.Integration{BaseURL: "https://books.example.test", APIKeyRef: "synthetic-user-key", PluginConfig: map[string]any{"allow_http": false}}
	config, names := bookwarehouseAudioEditorConfig(stored)
	if config["base_url"] != "https://books.example.test" || config["allow_http"] != false || len(names) != 1 || names[0] != "api_key" {
		t.Fatalf("editor view %v %v", config, names)
	}
	if stored.PluginConfig["base_url"] != nil {
		t.Fatal("editor view changed the saved settings")
	}

	base, key, saved, err := bookwarehouseAudioUpdate(stored, map[string]any{"allow_http": true}, nil)
	if err != nil || base != stored.BaseURL || key != "synthetic-user-key" || saved["allow_http"] != true || len(saved) != 1 {
		t.Fatalf("same URL keeps the key: %q %q %v %v", base, key, saved, err)
	}
	if _, _, _, err = bookwarehouseAudioUpdate(stored, map[string]any{"base_url": "https://elsewhere.example.test"}, nil); !errors.Is(err, bookrequests.ErrInvalid) {
		t.Fatalf("a saved key followed a new URL: %v", err)
	}
	base, key, _, err = bookwarehouseAudioUpdate(stored, map[string]any{"base_url": "https://elsewhere.example.test"}, map[string]string{"api_key": "synthetic-new-key"})
	if err != nil || base != "https://elsewhere.example.test" || key != "synthetic-new-key" {
		t.Fatalf("new URL with a new key: %q %q %v", base, key, err)
	}
	for name, patch := range map[string]map[string]any{
		"other setting":    {"qbittorrent_url": "https://client.example.test"},
		"cleared URL":      {"base_url": nil},
		"string allow":     {"allow_http": "yes"},
		"service_kind set": {"service_kind": "movie"},
	} {
		if _, _, _, err = bookwarehouseAudioUpdate(stored, patch, nil); !errors.Is(err, bookrequests.ErrInvalid) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
	if _, _, _, err = bookwarehouseAudioUpdate(stored, nil, map[string]string{"qbittorrent_password": "x"}); !errors.Is(err, bookrequests.ErrInvalid) {
		t.Fatalf("download-client credential accepted: %v", err)
	}
}
