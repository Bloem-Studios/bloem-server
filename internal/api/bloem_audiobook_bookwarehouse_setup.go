package api

import (
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/Silo-Server/silo-server/internal/bookrequests"
	"github.com/Silo-Server/silo-server/internal/requests"
)

// A Bookwarehouse audiobook connection (the Bookwarehouse requests plugin's
// audiobooks capability) is saved like the ebook one: the URL in base_url,
// the key in api_key_ref and only allow_http in plugin_config. The audiobook
// setup's wire shape carries it as plugin_config {base_url, allow_http} and
// credentials {api_key}, so one editor serves both plugins.
const (
	bookwarehouseAudioBaseURL   = "base_url"
	bookwarehouseAudioAllowHTTP = "allow_http"
	bookwarehouseAudioAPIKey    = "api_key"
)

// bookwarehouseAudioConfig validates the editor's settings for a Bookwarehouse
// audiobook connection and returns its base URL and plugin_config.
func bookwarehouseAudioConfig(config map[string]any) (string, map[string]any, error) {
	base, _ := config[bookwarehouseAudioBaseURL].(string)
	base = strings.TrimSpace(base)
	allow, allowSet := config[bookwarehouseAudioAllowHTTP]
	if _, isBool := allow.(bool); allowSet && !isBool {
		return "", nil, bookrequests.ErrInvalid
	}
	for key := range config {
		if key != bookwarehouseAudioBaseURL && key != bookwarehouseAudioAllowHTTP {
			return "", nil, bookrequests.ErrInvalid
		}
	}
	if base == "" || len(base) > 4096 || !utf8.ValidString(base) {
		return "", nil, bookrequests.ErrInvalid
	}
	allowHTTP, _ := allow.(bool)
	return base, map[string]any{bookwarehouseAudioAllowHTTP: allowHTTP}, nil
}

// bookwarehouseAudioKey validates an API key entered for a Bookwarehouse
// audiobook connection. The plugin checks its exact form.
func bookwarehouseAudioKey(credentials map[string]string) (string, bool, error) {
	for key := range credentials {
		if key != bookwarehouseAudioAPIKey {
			return "", false, bookrequests.ErrInvalid
		}
	}
	value, set := credentials[bookwarehouseAudioAPIKey]
	if set && value != "" && (len(value) > 8192 || !utf8.ValidString(value) || strings.ContainsAny(value, "\x00\r\n")) {
		return "", false, bookrequests.ErrInvalid
	}
	return value, set && value != "", nil
}

// bookwarehouseAudioCreate returns a new Bookwarehouse audiobook connection's
// base URL, key and plugin_config. The key is required.
func bookwarehouseAudioCreate(config map[string]any, credentials map[string]string) (string, string, map[string]any, error) {
	key, entered, err := bookwarehouseAudioKey(credentials)
	if err != nil || !entered {
		return "", "", nil, bookrequests.ErrInvalid
	}
	base, saved, err := bookwarehouseAudioConfig(config)
	if err != nil {
		return "", "", nil, err
	}
	return base, key, saved, nil
}

// bookwarehouseAudioEditorConfig is the saved connection as the editor sees
// it: plugin_config with the URL, and the name of the saved key.
func bookwarehouseAudioEditorConfig(stored *requests.Integration) (map[string]any, []string) {
	config := maps.Clone(stored.PluginConfig)
	if config == nil {
		config = map[string]any{}
	}
	config[bookwarehouseAudioBaseURL] = stored.BaseURL
	if stored.APIKeyRef == "" {
		return config, nil
	}
	return config, []string{bookwarehouseAudioAPIKey}
}

// bookwarehouseAudioUpdate applies an edit to a saved Bookwarehouse audiobook
// connection. As with the download-client credentials, the saved key is kept
// only while the URL is unchanged, so it is never sent to a new host.
func bookwarehouseAudioUpdate(stored *requests.Integration, patch map[string]any, credentials map[string]string) (string, string, map[string]any, error) {
	current, _ := bookwarehouseAudioEditorConfig(stored)
	base, config, err := bookwarehouseAudioConfig(mergeAudiobookConfig(current, patch))
	if err != nil {
		return "", "", nil, err
	}
	key, entered, err := bookwarehouseAudioKey(credentials)
	if err != nil {
		return "", "", nil, err
	}
	if !entered {
		if base != stored.BaseURL || stored.APIKeyRef == "" {
			return "", "", nil, bookrequests.ErrInvalid
		}
		key = stored.APIKeyRef
	}
	return base, key, config, nil
}
