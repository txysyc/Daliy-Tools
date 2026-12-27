package donut

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Node represents a single proxy node parsed from a subscription or share link.
type Node struct {
	ID         string
	Name       string
	Protocol   string // trojan, vless, vmess, hysteria2, ss, http, https, socks4, socks5, etc.
	Host       string
	Port       int
	Username   string // ss: cipher; http/socks: username
	Password   string // ss/trojan/hy2/http/socks: password; vless/vmess: uuid
	ShareLink  string // canonical link for Donut Import / clipboard
	DonutReady bool   // true if Donut supports importing via TXT or JSON
	LinkImport bool   // true if Donut accepts the line in bulk share-link TXT import
	Note       string // Chinese hint or warning
}

// Address formats host:port (wrapping IPv6 hosts in brackets).
func (n Node) Address() string {
	if n.Host == "" {
		return ""
	}
	if n.Port <= 0 {
		return n.Host
	}
	return net.JoinHostPort(n.Host, strconv.Itoa(n.Port))
}

// DonutExportData matches Donut Browser's ProxyExportData JSON format.
type DonutExportData struct {
	Version    string               `json:"version"`
	Proxies    []DonutExportedProxy `json:"proxies"`
	ExportedAt string               `json:"exported_at"`
	Source     string               `json:"source"`
}

// DonutExportedProxy matches Donut Browser's ExportedProxy JSON format.
type DonutExportedProxy struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Host     string `json:"host"`
	Port     uint16 `json:"port"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	VlessURI string `json:"vless_uri,omitempty"`
}

const maxSubscriptionBytes = 10 * 1024 * 1024 // 10 MiB

// FetchSubscription downloads subscription content locally with an optional HTTP/SOCKS proxy.
func FetchSubscription(rawURL, proxyAddr string, asClash bool) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return "", errors.New("请输入订阅链接")
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("订阅链接必须以 http:// 或 https:// 开头")
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	proxyAddr = strings.TrimSpace(proxyAddr)
	if proxyAddr != "" {
		if !strings.Contains(proxyAddr, "://") {
			proxyAddr = "http://" + proxyAddr
		}
		pu, err := url.Parse(proxyAddr)
		if err != nil || pu.Host == "" {
			return "", fmt.Errorf("本地代理地址格式无效：%s", proxyAddr)
		}
		transport.Proxy = http.ProxyURL(pu)
	} else {
		transport.Proxy = nil
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	if asClash {
		req.Header.Set("User-Agent", "clash-verge/v2.2.0")
	} else {
		req.Header.Set("User-Agent", "v2rayN/7.10.0")
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("拉取订阅失败：%w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("订阅服务器返回 HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSubscriptionBytes+1))
	if err != nil {
		return "", fmt.Errorf("读取订阅内容失败：%w", err)
	}
	if len(body) > maxSubscriptionBytes {
		return "", errors.New("订阅内容超过 10 MB 限制")
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return "", errors.New("订阅返回为空")
	}
	return text, nil
}

// ParseInput detects Base64, Clash YAML, or plain share links and parses them into nodes.
func ParseInput(raw string) ([]Node, string, error) {
	trimmed := strings.TrimPrefix(raw, "\ufeff")
	trimmed = strings.TrimSpace(trimmed)
	if trimmed == "" {
		return nil, "", errors.New("内容为空，请粘贴订阅文本、Clash YAML 或节点链接")
	}

	// 1. Check Clash / Mihomo YAML.
	if looksLikeClashYAML(trimmed) {
		nodes, err := parseClashYAML(trimmed)
		if err != nil {
			return nil, "Clash YAML", err
		}
		if len(nodes) == 0 {
			return nil, "Clash YAML", errors.New("YAML 中未找到 proxies 节点")
		}
		return assignIDs(nodes), "Clash YAML", nil
	}

	// 2. Check plain share links.
	if nodes := parseLinkLines(trimmed); len(nodes) > 0 {
		return assignIDs(nodes), "节点分享链接", nil
	}

	// 3. Try Base64-encoded link list.
	if decoded, ok := tryDecodeBase64(trimmed); ok {
		if looksLikeClashYAML(decoded) {
			nodes, err := parseClashYAML(decoded)
			if err != nil {
				return nil, "Base64 / Clash YAML", err
			}
			if len(nodes) == 0 {
				return nil, "Base64 / Clash YAML", errors.New("解码后的 YAML 中未找到 proxies 节点")
			}
			return assignIDs(nodes), "Base64 / Clash YAML", nil
		}
		if nodes := parseLinkLines(decoded); len(nodes) > 0 {
			return assignIDs(nodes), "Base64 订阅", nil
		}
	}

	return nil, "", errors.New("未识别到支持的节点格式（支持 Base64 订阅、Clash YAML、以及 trojan/vless/vmess/hysteria2/ss 等分享链接）")
}

func assignIDs(nodes []Node) []Node {
	for i := range nodes {
		nodes[i].ID = strconv.Itoa(i)
		if nodes[i].Name == "" {
			if addr := nodes[i].Address(); addr != "" {
				nodes[i].Name = fmt.Sprintf("%s-%s", strings.ToUpper(nodes[i].Protocol), addr)
			} else {
				nodes[i].Name = fmt.Sprintf("%s-%d", strings.ToUpper(nodes[i].Protocol), i+1)
			}
		}
	}
	return nodes
}

func looksLikeClashYAML(s string) bool {
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "proxies:") || t == "proxies:" {
			return true
		}
	}
	return false
}

func tryDecodeBase64(s string) (string, bool) {
	compact := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		default:
			return r
		}
	}, s)
	if len(compact) < 8 {
		return "", false
	}

	// Normalize URL-safe Base64 and restore missing padding.
	std := strings.NewReplacer("-", "+", "_", "/").Replace(compact)
	if rem := len(std) % 4; rem != 0 {
		if rem == 1 {
			return "", false
		}
		std += strings.Repeat("=", 4-rem)
	}

	decoded, err := base64.StdEncoding.DecodeString(std)
	if err != nil || len(decoded) == 0 || !utf8.Valid(decoded) {
		return "", false
	}
	return string(decoded), true
}

func isKnownSchemeLine(line string) bool {
	idx := strings.Index(line, "://")
	if idx <= 0 {
		return false
	}
	scheme := strings.ToLower(line[:idx])
	switch scheme {
	case "trojan", "vless", "vmess", "hysteria2", "hy2", "ss", "ssr",
		"tuic", "anytls", "hysteria", "wireguard", "wg",
		"http", "https", "socks", "socks4", "socks5":
		return true
	default:
		return false
	}
}

func parseLinkLines(text string) []Node {
	var nodes []Node
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || !isKnownSchemeLine(line) {
			continue
		}
		if n, ok := parseShareLink(line); ok {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func parseShareLink(line string) (Node, bool) {
	idx := strings.Index(line, "://")
	if idx <= 0 {
		return Node{}, false
	}
	scheme := strings.ToLower(line[:idx])

	switch scheme {
	case "vmess":
		return parseVMessLink(line)
	case "ss":
		return parseSSLink(line)
	case "trojan":
		return parseTrojanLink(line)
	case "vless":
		return parseVLESSLink(line)
	case "hysteria2", "hy2":
		return parseHysteria2Link(line)
	case "http", "https", "socks", "socks4", "socks5":
		return parseStandardProxyLink(scheme, line)
	default:
		// tuic, anytls, ssr, hysteria, wireguard
		n := Node{
			Protocol:   scheme,
			ShareLink:  line,
			DonutReady: false,
			LinkImport: false,
			Note:       fmt.Sprintf("Donut 暂不支持 %s 协议", strings.ToUpper(scheme)),
		}
		if u, err := url.Parse(line); err == nil {
			n.Host = u.Hostname()
			n.Port, _ = strconv.Atoi(u.Port())
			n.Name = decodeFragment(u.Fragment)
		}
		return n, true
	}
}

func decodeFragment(frag string) string {
	if frag == "" {
		return ""
	}
	if decoded, err := url.PathUnescape(frag); err == nil {
		return strings.TrimSpace(decoded)
	}
	return strings.TrimSpace(frag)
}

func parseTrojanLink(line string) (Node, bool) {
	u, err := url.Parse(line)
	if err != nil || u.Hostname() == "" {
		return Node{}, false
	}
	port, _ := strconv.Atoi(u.Port())
	if port == 0 {
		port = 443
	}
	q := u.Query()
	var notes []string
	// Donut Browser refuses Trojan links that carry a flow parameter.
	if q.Has("flow") {
		q.Del("flow")
		notes = append(notes, "已移除 flow 参数（Donut 不支持 Trojan flow）")
		u.RawQuery = q.Encode()
		line = u.String()
	}
	if q.Get("allowInsecure") == "1" || strings.EqualFold(q.Get("allowInsecure"), "true") || q.Get("insecure") == "1" {
		if q.Get("pcs") == "" {
			notes = append(notes, "含跳过证书验证，若为自签证书请点「补全证书指纹」")
		}
	}
	pw := u.User.Username()
	return Node{
		Name:       decodeFragment(u.Fragment),
		Protocol:   "trojan",
		Host:       u.Hostname(),
		Port:       port,
		Password:   pw,
		ShareLink:  line,
		DonutReady: true,
		LinkImport: true,
		Note:       strings.Join(notes, "；"),
	}, true
}

func parseVLESSLink(line string) (Node, bool) {
	u, err := url.Parse(line)
	if err != nil || u.Hostname() == "" {
		return Node{}, false
	}
	port, _ := strconv.Atoi(u.Port())
	if port == 0 {
		port = 443
	}
	q := u.Query()
	var notes []string
	flow := strings.ToLower(strings.TrimSpace(q.Get("flow")))
	netType := strings.ToLower(strings.TrimSpace(q.Get("type")))
	sec := strings.ToLower(strings.TrimSpace(q.Get("security")))
	if flow == "xtls-rprx-vision" {
		tcpLike := netType == "" || netType == "tcp" || netType == "raw"
		tlsLike := sec == "tls" || sec == "reality"
		if !tcpLike || !tlsLike {
			notes = append(notes, "XTLS Vision 仅支持 TCP+TLS/REALITY，Donut 可能拒绝")
		}
	}
	return Node{
		Name:       decodeFragment(u.Fragment),
		Protocol:   "vless",
		Host:       u.Hostname(),
		Port:       port,
		Password:   u.User.Username(),
		ShareLink:  line,
		DonutReady: true,
		LinkImport: true,
		Note:       strings.Join(notes, "；"),
	}, true
}

func parseVMessLink(line string) (Node, bool) {
	body := strings.TrimPrefix(line, "vmess://")
	body = strings.TrimPrefix(body, "VMESS://")

	// URL form: vmess://uuid@host:port?...#name
	if strings.Contains(body, "@") {
		u, err := url.Parse(line)
		if err != nil || u.Hostname() == "" {
			return Node{}, false
		}
		port, _ := strconv.Atoi(u.Port())
		return Node{
			Name:       decodeFragment(u.Fragment),
			Protocol:   "vmess",
			Host:       u.Hostname(),
			Port:       port,
			Password:   u.User.Username(),
			ShareLink:  line,
			DonutReady: true,
			LinkImport: true,
		}, true
	}

	// Base64 JSON form.
	if hash := strings.IndexByte(body, '#'); hash >= 0 {
		body = body[:hash]
	}
	decoded, ok := tryDecodeBase64(body)
	if !ok {
		return Node{}, false
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(decoded), &m); err != nil {
		return Node{}, false
	}
	host := anyString(m["add"])
	port := anyInt(m["port"])
	if host == "" || port <= 0 {
		return Node{}, false
	}
	return Node{
		Name:       strings.TrimSpace(anyString(m["ps"])),
		Protocol:   "vmess",
		Host:       host,
		Port:       port,
		Password:   anyString(m["id"]),
		ShareLink:  line,
		DonutReady: true,
		LinkImport: true,
	}, true
}

func parseHysteria2Link(line string) (Node, bool) {
	u, err := url.Parse(line)
	if err != nil || u.Hostname() == "" {
		return Node{}, false
	}
	port, _ := strconv.Atoi(u.Port())
	if port == 0 {
		port = 443
	}
	q := u.Query()
	var notes []string
	if q.Has("mport") {
		notes = append(notes, "包含端口跳跃（mport），Donut 不支持")
	}
	if obfs := strings.ToLower(strings.TrimSpace(q.Get("obfs"))); obfs != "" && obfs != "none" && obfs != "salamander" {
		notes = append(notes, "Donut 仅支持 salamander 混淆")
	}
	pw := u.User.Username()
	if u.User != nil {
		if p, ok := u.User.Password(); ok {
			pw = pw + ":" + p
		}
	}
	return Node{
		Name:       decodeFragment(u.Fragment),
		Protocol:   "hysteria2",
		Host:       u.Hostname(),
		Port:       port,
		Password:   pw,
		ShareLink:  line,
		DonutReady: true,
		LinkImport: true,
		Note:       strings.Join(notes, "；"),
	}, true
}

func parseSSLink(line string) (Node, bool) {
	rest := line[len("ss://"):]
	var name string
	if hash := strings.IndexByte(rest, '#'); hash >= 0 {
		name = decodeFragment(rest[hash+1:])
		rest = rest[:hash]
	}
	if q := strings.IndexByte(rest, '?'); q >= 0 {
		rest = rest[:q]
	}

	var cipher, password, host string
	var port int

	if at := strings.LastIndexByte(rest, '@'); at >= 0 {
		// SIP002: userinfo@host:port
		userPart := rest[:at]
		hostPort := rest[at+1:]
		if decoded, ok := tryDecodeBase64(userPart); ok && strings.Contains(decoded, ":") {
			cipher, password, _ = strings.Cut(decoded, ":")
		} else {
			if unesc, err := url.PathUnescape(userPart); err == nil {
				userPart = unesc
			}
			cipher, password, _ = strings.Cut(userPart, ":")
		}
		h, p, err := net.SplitHostPort(strings.TrimSuffix(hostPort, "/"))
		if err != nil {
			return Node{}, false
		}
		host = h
		port, _ = strconv.Atoi(p)
	} else {
		// Legacy: base64(method:password@host:port)
		decoded, ok := tryDecodeBase64(rest)
		if !ok {
			return Node{}, false
		}
		at := strings.LastIndexByte(decoded, '@')
		if at < 0 {
			return Node{}, false
		}
		cipher, password, _ = strings.Cut(decoded[:at], ":")
		h, p, err := net.SplitHostPort(decoded[at+1:])
		if err != nil {
			return Node{}, false
		}
		host = h
		port, _ = strconv.Atoi(p)
	}

	if host == "" || port <= 0 || cipher == "" {
		return Node{}, false
	}
	return Node{
		Name:       name,
		Protocol:   "ss",
		Host:       host,
		Port:       port,
		Username:   cipher,
		Password:   password,
		ShareLink:  line,
		DonutReady: true,
		LinkImport: false,
		Note:       "不支持粘贴 ss://，请使用「导出 Donut JSON」导入",
	}, true
}

func parseStandardProxyLink(scheme, line string) (Node, bool) {
	if scheme == "socks" {
		scheme = "socks5"
	}
	u, err := url.Parse(line)
	if err != nil || u.Hostname() == "" {
		return Node{}, false
	}
	port, _ := strconv.Atoi(u.Port())
	if port == 0 {
		switch scheme {
		case "https":
			port = 443
		case "socks4", "socks5":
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
	return Node{
		Name:       decodeFragment(u.Fragment),
		Protocol:   scheme,
		Host:       u.Hostname(),
		Port:       port,
		Username:   user,
		Password:   pass,
		ShareLink:  line,
		DonutReady: true,
		LinkImport: true,
	}, true
}

func parseClashYAML(text string) ([]Node, error) {
	var cfg struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal([]byte(text), &cfg); err != nil {
		return nil, fmt.Errorf("解析 Clash YAML 失败：%w", err)
	}
	var nodes []Node
	for _, p := range cfg.Proxies {
		if n, ok := convertClashProxy(p); ok {
			nodes = append(nodes, n)
		}
	}
	return nodes, nil
}

func convertClashProxy(p map[string]any) (Node, bool) {
	typ := strings.ToLower(strings.TrimSpace(anyString(p["type"])))
	if typ == "" {
		return Node{}, false
	}
	name := strings.TrimSpace(anyString(p["name"]))
	host := strings.TrimSpace(anyString(p["server"]))
	port := anyInt(p["port"])

	switch typ {
	case "trojan":
		return clashTrojan(name, host, port, p)
	case "vless":
		return clashVLESS(name, host, port, p)
	case "vmess":
		return clashVMess(name, host, port, p)
	case "hysteria2", "hy2":
		return clashHysteria2(name, host, port, p)
	case "ss", "shadowsocks":
		return clashSS(name, host, port, p)
	case "http", "https", "socks5":
		return clashStandardProxy(typ, name, host, port, p)
	default:
		return Node{
			Name:       name,
			Protocol:   typ,
			Host:       host,
			Port:       port,
			DonutReady: false,
			LinkImport: false,
			Note:       fmt.Sprintf("Donut 暂不支持 %s 协议", strings.ToUpper(typ)),
		}, true
	}
}

func clashTrojan(name, host string, port int, p map[string]any) (Node, bool) {
	password := anyString(p["password"])
	if host == "" || port <= 0 || password == "" {
		return Node{}, false
	}
	q := url.Values{}
	q.Set("security", "tls")
	sni := anyString(p["sni"])
	if sni == "" {
		sni = anyString(p["servername"])
	}
	if sni != "" {
		q.Set("sni", sni)
	}
	var notes []string
	if anyBool(p["skip-cert-verify"]) {
		notes = append(notes, "含跳过证书验证，若为自签证书请点「补全证书指纹」")
	}
	if fp := anyString(p["client-fingerprint"]); fp != "" {
		q.Set("fp", fp)
	}
	if alpn := anyStringSlice(p["alpn"]); len(alpn) > 0 {
		q.Set("alpn", strings.Join(alpn, ","))
	}
	applyClashTransport(q, p)

	if anyString(p["flow"]) != "" {
		notes = append(notes, "已忽略 flow 参数（Donut 不支持 Trojan flow）")
	}

	u := &url.URL{
		Scheme:   "trojan",
		User:     url.User(password),
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		RawQuery: q.Encode(),
		Fragment: name,
	}
	return Node{
		Name:       name,
		Protocol:   "trojan",
		Host:       host,
		Port:       port,
		Password:   password,
		ShareLink:  u.String(),
		DonutReady: true,
		LinkImport: true,
		Note:       strings.Join(notes, "；"),
	}, true
}

func clashVLESS(name, host string, port int, p map[string]any) (Node, bool) {
	uuid := anyString(p["uuid"])
	if host == "" || port <= 0 || uuid == "" {
		return Node{}, false
	}
	q := url.Values{}
	q.Set("encryption", "none")

	netType := strings.ToLower(strings.TrimSpace(anyString(p["network"])))
	reality := anyMap(p["reality-opts"])
	hasReality := reality != nil && anyString(reality["public-key"]) != ""
	tlsEnabled := anyBool(p["tls"]) || hasReality

	security := "none"
	if hasReality {
		security = "reality"
	} else if tlsEnabled {
		security = "tls"
	}
	q.Set("security", security)

	sni := anyString(p["servername"])
	if sni == "" {
		sni = anyString(p["sni"])
	}
	if sni != "" {
		q.Set("sni", sni)
	}
	if fp := anyString(p["client-fingerprint"]); fp != "" {
		q.Set("fp", fp)
	}
	if alpn := anyStringSlice(p["alpn"]); len(alpn) > 0 {
		q.Set("alpn", strings.Join(alpn, ","))
	}
	var notes []string
	if hasReality {
		q.Set("pbk", anyString(reality["public-key"]))
		if sid := anyString(reality["short-id"]); sid != "" {
			q.Set("sid", sid)
		}
		if spx := anyString(reality["spider-x"]); spx != "" {
			q.Set("spx", spx)
		}
	} else if anyBool(p["skip-cert-verify"]) && tlsEnabled {
		notes = append(notes, "含跳过证书验证，若为自签证书请点「补全证书指纹」")
	}

	if flow := anyString(p["flow"]); flow != "" {
		tcpLike := netType == "" || netType == "tcp" || netType == "raw"
		if strings.EqualFold(flow, "xtls-rprx-vision") && (!tcpLike || security == "none") {
			notes = append(notes, "已忽略不兼容的 flow（Vision 仅支持 TCP+TLS/REALITY）")
		} else {
			q.Set("flow", flow)
		}
	}

	applyClashTransport(q, p)

	u := &url.URL{
		Scheme:   "vless",
		User:     url.User(uuid),
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		RawQuery: q.Encode(),
		Fragment: name,
	}
	return Node{
		Name:       name,
		Protocol:   "vless",
		Host:       host,
		Port:       port,
		Password:   uuid,
		ShareLink:  u.String(),
		DonutReady: true,
		LinkImport: true,
		Note:       strings.Join(notes, "；"),
	}, true
}

func clashVMess(name, host string, port int, p map[string]any) (Node, bool) {
	uuid := anyString(p["uuid"])
	if host == "" || port <= 0 || uuid == "" {
		return Node{}, false
	}
	netType := strings.ToLower(strings.TrimSpace(anyString(p["network"])))
	if netType == "" {
		netType = "tcp"
	}
	cipher := anyString(p["cipher"])
	if cipher == "" {
		cipher = "auto"
	}
	sni := anyString(p["servername"])
	if sni == "" {
		sni = anyString(p["sni"])
	}
	tlsVal := ""
	if anyBool(p["tls"]) {
		tlsVal = "tls"
	}

	vm := map[string]any{
		"v":    "2",
		"ps":   name,
		"add":  host,
		"port": strconv.Itoa(port),
		"id":   uuid,
		"aid":  strconv.Itoa(anyInt(p["alterId"])),
		"scy":  cipher,
		"net":  netType,
		"type": "none",
		"host": "",
		"path": "",
		"tls":  tlsVal,
		"sni":  sni,
	}
	if alpn := anyStringSlice(p["alpn"]); len(alpn) > 0 {
		vm["alpn"] = strings.Join(alpn, ",")
	}
	if fp := anyString(p["client-fingerprint"]); fp != "" {
		vm["fp"] = fp
	}

	switch netType {
	case "ws":
		if ws := anyMap(p["ws-opts"]); ws != nil {
			if path := anyString(ws["path"]); path != "" {
				vm["path"] = path
			}
			if h := mapGetCaseInsensitive(anyMap(ws["headers"]), "host"); h != "" {
				vm["host"] = h
			}
		}
	case "grpc":
		if grpc := anyMap(p["grpc-opts"]); grpc != nil {
			vm["path"] = anyString(grpc["grpc-service-name"])
		}
	case "h2":
		if h2 := anyMap(p["h2-opts"]); h2 != nil {
			vm["path"] = anyString(h2["path"])
			if hosts := anyStringSlice(h2["host"]); len(hosts) > 0 {
				vm["host"] = hosts[0]
			}
		}
	case "http":
		vm["net"] = "tcp"
		vm["type"] = "http"
		if ho := anyMap(p["http-opts"]); ho != nil {
			if paths := anyStringSlice(ho["path"]); len(paths) > 0 {
				vm["path"] = paths[0]
			}
			if hosts := anyStringSlice(anyMap(ho["headers"])["Host"]); len(hosts) > 0 {
				vm["host"] = hosts[0]
			}
		}
	}

	data, err := json.Marshal(vm)
	if err != nil {
		return Node{}, false
	}
	link := "vmess://" + base64.StdEncoding.EncodeToString(data)
	return Node{
		Name:       name,
		Protocol:   "vmess",
		Host:       host,
		Port:       port,
		Password:   uuid,
		ShareLink:  link,
		DonutReady: true,
		LinkImport: true,
	}, true
}

func clashHysteria2(name, host string, port int, p map[string]any) (Node, bool) {
	password := anyString(p["password"])
	if password == "" {
		password = anyString(p["auth"])
	}
	if host == "" || port <= 0 || password == "" {
		return Node{}, false
	}
	q := url.Values{}
	if sni := anyString(p["sni"]); sni != "" {
		q.Set("sni", sni)
	}
	if anyBool(p["skip-cert-verify"]) {
		q.Set("insecure", "1")
	}
	if alpn := anyStringSlice(p["alpn"]); len(alpn) > 0 {
		q.Set("alpn", strings.Join(alpn, ","))
	}

	var notes []string
	if ports := anyString(p["ports"]); ports != "" {
		notes = append(notes, "含端口跳跃（ports），Donut 不支持，已仅保留主端口")
	}
	if obfs := strings.ToLower(strings.TrimSpace(anyString(p["obfs"]))); obfs != "" && obfs != "none" {
		if obfs == "salamander" {
			q.Set("obfs", "salamander")
			if op := anyString(p["obfs-password"]); op != "" {
				q.Set("obfs-password", op)
			}
		} else {
			notes = append(notes, fmt.Sprintf("Donut 不支持 %s 混淆（仅支持 salamander）", obfs))
		}
	}

	u := &url.URL{
		Scheme:   "hysteria2",
		User:     url.User(password),
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		RawQuery: q.Encode(),
		Fragment: name,
	}
	return Node{
		Name:       name,
		Protocol:   "hysteria2",
		Host:       host,
		Port:       port,
		Password:   password,
		ShareLink:  u.String(),
		DonutReady: true,
		LinkImport: true,
		Note:       strings.Join(notes, "；"),
	}, true
}

func clashSS(name, host string, port int, p map[string]any) (Node, bool) {
	cipher := anyString(p["cipher"])
	password := anyString(p["password"])
	if host == "" || port <= 0 || cipher == "" {
		return Node{}, false
	}
	userinfo := base64.RawURLEncoding.EncodeToString([]byte(cipher + ":" + password))
	u := &url.URL{
		Scheme:   "ss",
		User:     url.User(userinfo),
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		Fragment: name,
	}
	return Node{
		Name:       name,
		Protocol:   "ss",
		Host:       host,
		Port:       port,
		Username:   cipher,
		Password:   password,
		ShareLink:  u.String(),
		DonutReady: true,
		LinkImport: false,
		Note:       "不支持粘贴 ss://，请使用「导出 Donut JSON」导入",
	}, true
}

func clashStandardProxy(typ, name, host string, port int, p map[string]any) (Node, bool) {
	if host == "" || port <= 0 {
		return Node{}, false
	}
	if typ == "http" && anyBool(p["tls"]) {
		typ = "https"
	}
	user := anyString(p["username"])
	pass := anyString(p["password"])
	var ui *url.Userinfo
	if user != "" || pass != "" {
		ui = url.UserPassword(user, pass)
	}
	u := &url.URL{
		Scheme:   typ,
		User:     ui,
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		Fragment: name,
	}
	return Node{
		Name:       name,
		Protocol:   typ,
		Host:       host,
		Port:       port,
		Username:   user,
		Password:   pass,
		ShareLink:  u.String(),
		DonutReady: true,
		LinkImport: true,
	}, true
}

func applyClashTransport(q url.Values, p map[string]any) {
	netType := strings.ToLower(strings.TrimSpace(anyString(p["network"])))
	if netType == "" || netType == "tcp" {
		q.Set("type", "tcp")
		return
	}
	q.Set("type", netType)
	switch netType {
	case "ws":
		if ws := anyMap(p["ws-opts"]); ws != nil {
			if path := anyString(ws["path"]); path != "" {
				q.Set("path", path)
			}
			if h := mapGetCaseInsensitive(anyMap(ws["headers"]), "host"); h != "" {
				q.Set("host", h)
			}
		}
	case "grpc":
		if grpc := anyMap(p["grpc-opts"]); grpc != nil {
			if sn := anyString(grpc["grpc-service-name"]); sn != "" {
				q.Set("serviceName", sn)
			}
		}
	case "h2":
		if h2 := anyMap(p["h2-opts"]); h2 != nil {
			if path := anyString(h2["path"]); path != "" {
				q.Set("path", path)
			}
			if hosts := anyStringSlice(h2["host"]); len(hosts) > 0 {
				q.Set("host", hosts[0])
			}
		}
	case "httpupgrade":
		if hu := anyMap(p["httpupgrade-opts"]); hu != nil {
			if path := anyString(hu["path"]); path != "" {
				q.Set("path", path)
			}
			if h := anyString(hu["host"]); h != "" {
				q.Set("host", h)
			}
		}
	}
}

// ExportShareLinks joins Donut-compatible TXT share links (one per line).
func ExportShareLinks(nodes []Node) (string, int) {
	var lines []string
	for _, n := range nodes {
		if n.LinkImport && n.ShareLink != "" {
			lines = append(lines, n.ShareLink)
		}
	}
	return strings.Join(lines, "\n"), len(lines)
}

// ExportDonutJSON generates a JSON file matching Donut Browser's Import dialog format.
// It preserves exact node names and supports Shadowsocks (ss) alongside Xray links.
func ExportDonutJSON(nodes []Node) ([]byte, int, error) {
	data := DonutExportData{
		Version:    "1.0",
		Proxies:    make([]DonutExportedProxy, 0, len(nodes)),
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
		Source:     "donut-sub-tool",
	}
	for _, n := range nodes {
		if !n.DonutReady || n.Host == "" || n.Port <= 0 || n.Port > 65535 {
			continue
		}
		ep := DonutExportedProxy{
			Name: n.Name,
			Type: n.Protocol,
			Host: n.Host,
			Port: uint16(n.Port),
		}
		switch n.Protocol {
		case "trojan", "vless", "vmess", "hysteria2":
			ep.VlessURI = n.ShareLink
		default:
			ep.Username = n.Username
			ep.Password = n.Password
		}
		data.Proxies = append(data.Proxies, ep)
	}
	if len(data.Proxies) == 0 {
		return nil, 0, errors.New("没有可导出的 Donut 兼容节点")
	}
	out, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return nil, 0, err
	}
	return out, len(data.Proxies), nil
}

func anyString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return ""
	}
}

func anyInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case uint64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}

func anyBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		b, _ := strconv.ParseBool(strings.TrimSpace(x))
		return b
	default:
		return false
	}
}

func anyMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func mapGetCaseInsensitive(m map[string]any, key string) string {
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return anyString(v)
		}
	}
	return ""
}

func anyStringSlice(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s := anyString(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		if strings.TrimSpace(x) != "" {
			return []string{strings.TrimSpace(x)}
		}
		return nil
	default:
		return nil
	}
}
