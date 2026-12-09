package config

import (
	"fmt"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
)

const (
	// EbookRequestsEnabledSettingKey controls internal ebook request admission.
	// Public audiobook requests do not depend on this opt-in.
	EbookRequestsEnabledSettingKey = "bloem.requests.ebooks_enabled"

	// StrmAllowPrivateAddressesSettingKey lets `.strm` URLs reach addresses
	// on the server's private network (loopback, link-local, private, CGNAT,
	// metadata). Off by default; internal/remotesource reads it.
	StrmAllowPrivateAddressesSettingKey = "bloem.strm.allow_private_addresses"

	// AdminLiveActivitiesSettingKey lets the server keep the admin apps' scan and
	// backup Live Activities current through the push relay's live_activity mode.
	// Off by default: an operator turns it on once the relay has that mode, and
	// until then the server advertises nothing and the apps keep their own updates.
	// internal/notifications reads it.
	AdminLiveActivitiesSettingKey = "bloem.notifications.admin_live_activities_enabled"

	// FallbackRootsSettingKey lists the libraries' fallback roots, a JSON array
	// of {"library_id": int, "path": string} with an optional
	// "mirrors_prefix": folders whose files are hidden second copies, played
	// only when the primary copy cannot play. Empty by default;
	// internal/fallbackroots reads it and registers the roots.
	FallbackRootsSettingKey = fallbackroots.SettingKey

	// EmbedBooksEnabledSettingKey controls whether ebooks and audiobooks are
	// embedded into media_item_embeddings (and counted toward semantic search
	// coverage). True by default to match Silo; turning it off restricts
	// embeddings to video items without affecting keyword search or non-vector
	// book recommendations.
	EmbedBooksEnabledSettingKey = "bloem.recommendations.embed_books_enabled"

	// BookCatalogEnabledSettingKey turns the outside book catalog search on
	// the request pages on or off. On by default; internal/bookcatalog reads it.
	BookCatalogEnabledSettingKey = "bloem.book_catalog.enabled"

	// BookCatalogCountrySettingKey is the two-letter store region that picks
	// Apple's storefront, the Audible marketplace and the chart country.
	BookCatalogCountrySettingKey = "bloem.book_catalog.country"
)

// bloemAdminSettingDefaults extends Silo's adminSettingDefaults.
var bloemAdminSettingDefaults = map[string]string{
	EbookRequestsEnabledSettingKey:      "false",
	StrmAllowPrivateAddressesSettingKey: "false",
	AdminLiveActivitiesSettingKey:       "false",
	FallbackRootsSettingKey:             "[]",
	EmbedBooksEnabledSettingKey:         "true",
	BookCatalogEnabledSettingKey:        "true",
	BookCatalogCountrySettingKey:        "us",
	"livetv.dvr_path":                   DefaultLiveTVDVRPath,
	"livetv.max_transcodes":             "3",
	"livetv.hw_accel":                   DefaultLiveTVHWAccel,
	"livetv.hw_decode":                  DefaultLiveTVHWDecode,
	"livetv.encoder_preset":             DefaultLiveTVEncoderPreset,
	"livetv.framerate_cap":              DefaultLiveTVFrameRateCap,
	"livetv.max_resolution":             DefaultLiveTVMaxResolution,
	"livetv.play_method":                DefaultLiveTVPlayMethod,

	// LAN service advertisement (_bloem._tcp mDNS). Off by default: it needs
	// the host's L2 broadcast domain, and operators on shared networks may
	// not want the server announcing itself.
	"lan.advertisement_enabled": "false",
}

func init() {
	for key, value := range bloemAdminSettingDefaults {
		adminSettingDefaults[key] = value
	}
}

// normalizeBloemAdminSetting validates Bloem-owned admin settings, and Bloem's
// wider choices for Silo settings, before Silo's NormalizeAdminSetting switch.
// value is the trimmed input.
func normalizeBloemAdminSetting(key, value string) (string, bool, error) {
	var (
		normalized string
		err        error
	)
	switch key {
	case EbookRequestsEnabledSettingKey, StrmAllowPrivateAddressesSettingKey, AdminLiveActivitiesSettingKey, EmbedBooksEnabledSettingKey, BookCatalogEnabledSettingKey, "lan.advertisement_enabled":
		normalized, err = normalizeAdminBool(key, value)
	case BookCatalogCountrySettingKey:
		normalized, err = normalizeBookCatalogCountry(value)
	case FallbackRootsSettingKey:
		normalized, err = fallbackroots.Normalize(value)
	case "livetv.max_transcodes":
		normalized, err = normalizeAdminInt(key, value, -1, 1024)
	case "livetv.hw_accel":
		normalized, err = normalizeAdminEnum(key, value, "auto", "qsv", "vaapi", "nvenc", "videotoolbox", "none")
	case "livetv.hw_decode":
		normalized, err = normalizeAdminEnum(key, value, "auto", "on", "off")
	case "livetv.encoder_preset":
		normalized, err = normalizeAdminEnum(key, value, "low_latency", "balanced", "quality")
	case "livetv.framerate_cap":
		normalized, err = normalizeAdminEnum(key, value, "source", "60", "30")
	case "livetv.max_resolution":
		normalized, err = normalizeAdminEnum(key, value, "source", "1080p", "720p")
	case "livetv.play_method":
		normalized, err = normalizeAdminEnum(key, value, "auto", "copy", "transcode")
	default:
		return "", false, nil
	}
	return normalized, true, err
}

// normalizeBookCatalogCountry accepts two lowercase ASCII letters.
func normalizeBookCatalogCountry(value string) (string, error) {
	if len(value) == 2 && value[0] >= 'a' && value[0] <= 'z' && value[1] >= 'a' && value[1] <= 'z' {
		return value, nil
	}
	return "", fmt.Errorf("%s must be two lowercase letters", BookCatalogCountrySettingKey)
}
