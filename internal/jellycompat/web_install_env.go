package jellycompat

import "os"

// webInstallEnvKeys are the variables of the server's environment that the
// Jellyfin Web installer passes to git and npm: what they need to find their
// tools, certificates, locale, a proxy and a package registry. The checkout's
// npm lifecycle scripts and build plugins run with this environment, so the
// server's own settings, such as its database URL and secret key, stay out.
var webInstallEnvKeys = []string{
	"PATH", "HOME", "USER", "LOGNAME", "TMPDIR",
	"LANG", "LC_ALL", "LC_CTYPE", "TZ",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
	"npm_config_registry", "NPM_CONFIG_REGISTRY",
}

// webInstallEnv returns the allowlisted variables of the server's environment
// followed by extra.
func webInstallEnv(extra ...string) []string {
	env := make([]string, 0, len(webInstallEnvKeys)+len(extra))
	for _, key := range webInstallEnvKeys {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	return append(env, extra...)
}
