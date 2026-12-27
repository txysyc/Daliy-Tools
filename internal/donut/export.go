package donut

import "net"

// DetectSystemProxy returns the active OS HTTP/SOCKS proxy URL if enabled.
func DetectSystemProxy() string { return detectSystemProxy() }

// DetectXrayPath locates an installed xray binary (for VLESS/VMess/Trojan/Hy2 IP checks).
func DetectXrayPath() string { return detectXrayPath() }

// FileExists reports whether path exists and is a regular file.
func FileExists(path string) bool { return fileExists(path) }

// ParsePublicIP validates and parses a literal public IPv4 or IPv6 address.
func ParsePublicIP(raw string) (net.IP, error) { return parsePublicIP(raw) }

// RelayModeOptions returns all supported Clash/Mihomo relay group strategies.
func RelayModeOptions() []string {
	out := make([]string, len(relayModeOptions))
	copy(out, relayModeOptions)
	return out
}

// NormalizeRelayMode normalizes a relay group strategy name.
func NormalizeRelayMode(mode string) string { return normalizeRelayMode(mode) }

// RelayModeLabel returns a descriptive Chinese label for a relay strategy.
func RelayModeLabel(mode string) string { return relayModeLabel(mode) }

// RelayModeShortLabel returns a concise Chinese label for a relay strategy.
func RelayModeShortLabel(mode string) string { return relayModeShortLabel(mode) }

// ProxyMatchKey returns a stable deduplication key for a Clash proxy entry.
func ProxyMatchKey(item ClashProxyItem) string { return proxyMatchKey(item) }

// CloneProxyMap deep-copies a raw Clash proxy configuration map.
func CloneProxyMap(m map[string]any) map[string]any { return cloneProxyMap(m) }
