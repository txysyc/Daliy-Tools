package donut

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// SystemProxyNodeID is the stable list ID used for the recognized system proxy node.
const SystemProxyNodeID = "sysproxy"

// normalizeWindowsProxyServer normalizes Windows ProxyServer registry values
// into a URL string with an explicit scheme (http://, https://, or socks5://).
func normalizeWindowsProxyServer(server string) string {
	server = strings.TrimSpace(server)
	if server == "" {
		return ""
	}
	// Handle protocol-specific form like "http=127.0.0.1:7890;https=127.0.0.1:7891;socks=127.0.0.1:10808".
	if strings.Contains(server, "=") {
		var httpsVal, httpVal, socksVal string
		for _, part := range strings.Split(server, ";") {
			part = strings.TrimSpace(part)
			if v, ok := strings.CutPrefix(part, "https="); ok && strings.TrimSpace(v) != "" {
				httpsVal = strings.TrimSpace(v)
			} else if v, ok := strings.CutPrefix(part, "http="); ok && strings.TrimSpace(v) != "" {
				httpVal = strings.TrimSpace(v)
			} else if v, ok := strings.CutPrefix(part, "socks="); ok && strings.TrimSpace(v) != "" {
				socksVal = strings.TrimSpace(v)
			}
		}
		switch {
		case httpsVal != "":
			server = httpsVal
		case httpVal != "":
			server = httpVal
		case socksVal != "":
			if !strings.Contains(socksVal, "://") {
				return "socks5://" + socksVal
			}
			return socksVal
		default:
			return ""
		}
	}
	if !strings.Contains(server, "://") {
		return "http://" + server
	}
	return server
}

// SystemProxyNode builds a Donut-compatible Node from a raw system proxy address.
func SystemProxyNode(rawProxy string) (Node, bool) {
	normalized := normalizeWindowsProxyServer(rawProxy)
	if normalized == "" {
		return Node{}, false
	}
	u, err := url.Parse(normalized)
	if err != nil {
		return Node{}, false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	switch scheme {
	case "http", "https", "socks5":
	case "socks":
		scheme = "socks5"
	default:
		return Node{}, false
	}

	host := u.Hostname()
	if host == "" {
		return Node{}, false
	}
	port := 0
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || n > 65535 {
			return Node{}, false
		}
		port = n
	} else {
		switch scheme {
		case "https":
			port = 443
		case "socks5":
			port = 1080
		default:
			port = 80
		}
	}

	var user, pass string
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}

	canon := &url.URL{
		Scheme: scheme,
		User:   u.User,
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	return Node{
		ID:         SystemProxyNodeID,
		Name:       fmt.Sprintf("系统代理 (%s)", addr),
		Protocol:   scheme,
		Host:       host,
		Port:       port,
		Username:   user,
		Password:   pass,
		ShareLink:  canon.String(),
		DonutReady: true,
		LinkImport: true,
		Note:       "识别自当前系统代理（可直接检测当前出口 IP，也可复制到 Donut）",
	}, true
}
