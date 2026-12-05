package livetv

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
)

// testingAllowLoopback lets package tests drive httptest (always 127.0.0.1)
// through ValidateMediaFetchURL. Production code never sets this.
var testingAllowLoopback bool

var (
	livetvNAT64 = netip.MustParsePrefix("64:ff9b::/96")
	livetv6to4  = netip.MustParsePrefix("2002::/16")
)

// ValidateMediaFetchURL guards server-side fetches of tuner/guide/stream URLs.
// Allows http(s) for LAN HDHomeRun devices, but blocks credentialed URLs,
// loopback destinations (SSRF to the application host), link-local addresses,
// and cloud metadata endpoints.
func ValidateMediaFetchURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("%w: invalid URL", ErrInvalidArgument)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return fmt.Errorf("%w: URL must use http or https", ErrInvalidArgument)
	}
	host := parsed.Hostname()
	if host == "" {
		return fmt.Errorf("%w: URL has no host", ErrInvalidArgument)
	}
	if parsed.User != nil {
		return fmt.Errorf("%w: URL must not embed credentials", ErrInvalidArgument)
	}
	lowerHost := strings.TrimSuffix(strings.ToLower(host), ".")
	switch lowerHost {
	case "metadata.google.internal", "metadata", "metadata.aws.internal", "instance-data", "instance-data.ec2.internal":
		return fmt.Errorf("%w: host is not allowed", ErrInvalidArgument)
	case "localhost":
		if !testingAllowLoopback {
			return fmt.Errorf("%w: host is not allowed", ErrInvalidArgument)
		}
	}
	if strings.HasSuffix(lowerHost, ".localhost") && !testingAllowLoopback {
		return fmt.Errorf("%w: host is not allowed", ErrInvalidArgument)
	}
	cleanHost := strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if addr, err := netip.ParseAddr(cleanHost); err == nil {
		if isBlockedMediaAddr(addr) {
			return fmt.Errorf("%w: address is not allowed", ErrInvalidArgument)
		}
	} else if ip := net.ParseIP(host); ip != nil {
		if isBlockedMediaIP(ip) {
			return fmt.Errorf("%w: address is not allowed", ErrInvalidArgument)
		}
	}
	return nil
}

func isBlockedMediaIP(ip net.IP) bool {
	if addr, ok := netip.AddrFromSlice(ip); ok {
		return isBlockedMediaAddr(addr)
	}
	return ip.IsUnspecified() || isBlockedMetadataIP(ip) || (ip.IsLoopback() && !testingAllowLoopback)
}

func isBlockedMediaAddr(addr netip.Addr) bool {
	addr = addr.WithZone("").Unmap()
	if !addr.IsValid() || addr.IsUnspecified() || (addr.IsLoopback() && !testingAllowLoopback) {
		return true
	}
	if isBlockedMetadataAddr(addr) {
		return true
	}
	if addr.Is6() {
		raw := addr.As16()
		if livetvNAT64.Contains(addr) {
			return isBlockedMediaAddr(netip.AddrFrom4([4]byte(raw[12:16])))
		}
		if livetv6to4.Contains(addr) {
			return isBlockedMediaAddr(netip.AddrFrom4([4]byte(raw[2:6])))
		}
	}
	return false
}

func isBlockedMetadataIP(ip net.IP) bool {
	if addr, ok := netip.AddrFromSlice(ip); ok {
		return isBlockedMetadataAddr(addr)
	}
	return false
}

func isBlockedMetadataAddr(addr netip.Addr) bool {
	addr = addr.WithZone("").Unmap()
	// Link-local (169.254.0.0/16 incl. AWS IMDS/ECS, GCP, Azure; fe80::/10),
	// IPv6 EC2 IMDS (fd00:ec2::254), and Alibaba Cloud metadata (100.100.100.200).
	if addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return true
	}
	if addr == netip.MustParseAddr("fd00:ec2::254") || addr == netip.MustParseAddr("100.100.100.200") {
		return true
	}
	return false
}
