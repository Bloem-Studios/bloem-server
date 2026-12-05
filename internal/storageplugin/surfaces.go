package storageplugin

import (
	"errors"

	publicv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/capability"
)

// ErrNativeSurface rejects a native manifest that declares a public surface
// the native runtime does not host.
var ErrNativeSurface = errors.New("native-only provider must not declare public capabilities other than request_router.v1, or routes")

// ValidateNativeSurfaces admits request_router.v1 declarations beside the
// storage provider (for example the Bookwarehouse storage plugin serving ebook
// and audiobook requests over its own native runtime). Native installations
// never write rows into Silo's ordinary plugin_capabilities table, and every
// other capability type and every HTTP route stays refused so the ordinary
// plugin runtime never has a reason to load the provider.
func ValidateNativeSurfaces(manifest *publicv1.PluginManifest) error {
	if len(manifest.GetHttpRoutes()) != 0 {
		return ErrNativeSurface
	}
	for _, c := range manifest.GetCapabilities() {
		if c.GetType() != capability.RequestRouter || c.GetId() == "" {
			return ErrNativeSurface
		}
	}
	return nil
}

// ManifestDeclaresRequestRouter reports whether manifest declares at least one
// request_router.v1 capability.
func ManifestDeclaresRequestRouter(manifest *publicv1.PluginManifest) bool {
	for _, c := range manifest.GetCapabilities() {
		if c.GetType() == capability.RequestRouter && c.GetId() != "" {
			return true
		}
	}
	return false
}

// ManifestHasRequestRouter reports whether manifest declares a
// request_router.v1 capability with the given non-empty capabilityID.
func ManifestHasRequestRouter(manifest *publicv1.PluginManifest, capabilityID string) bool {
	if capabilityID == "" {
		return false
	}
	for _, c := range manifest.GetCapabilities() {
		if c.GetType() == capability.RequestRouter && c.GetId() == capabilityID {
			return true
		}
	}
	return false
}
