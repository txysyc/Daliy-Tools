package donut

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/proxy"
)

// In-memory caches and zero-dependency singleflight deduplication for on-demand Deep Verify.
var (
	intelCacheMu sync.RWMutex
	pdbCache     = make(map[string]pdbCacheEntry)
	rdapRanges   []rdapRangeEntry

	sfMu     sync.Mutex
	sfFlight = make(map[string]*sfCall)
)

const negativeCacheTTL = 5 * time.Minute

type sfCall struct {
	done chan struct{}
	val  any
}

func doSingleflight(key string, fn func() any) any {
	sfMu.Lock()
	if c, ok := sfFlight[key]; ok {
		sfMu.Unlock()
		<-c.done
		return c.val
	}
	c := &sfCall{done: make(chan struct{})}
	sfFlight[key] = c
	sfMu.Unlock()

	c.val = fn()
	close(c.done)

	sfMu.Lock()
	delete(sfFlight, key)
	sfMu.Unlock()
	return c.val
}

type pdbEntry struct {
	ok       bool
	name     string
	infoType string
	prefixes int
	notes    string
	website  string
}

type pdbCacheEntry struct {
	entry     pdbEntry
	expiresAt time.Time // zero means no expiry (positive entry)
}

type rdapEntry struct {
	ok      bool
	name    string
	handle  string
	country string
	rir     string
	startIP net.IP
	endIP   net.IP
}

type rdapRangeEntry struct {
	entry rdapEntry
}

func (e rdapEntry) rangeText() string {
	if e.startIP != nil && e.endIP != nil {
		return e.startIP.String() + " - " + e.endIP.String()
	}
	return ""
}

// NeedsXray reports whether checking this node requires an xray binary.
func (n Node) NeedsXray() bool {
	switch n.Protocol {
	case "http", "https", "socks5", "socks4":
		return false
	default:
		return true
	}
}

// BuildXrayConfig produces an Xray-core 26.x JSON config matching Donut Browser's client.rs.
func BuildXrayConfig(n Node, listenPort int) (map[string]any, error) {
	ob, err := buildXrayOutbound(n)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []map[string]any{
			{
				"tag":      "local-socks",
				"listen":   "127.0.0.1",
				"port":     listenPort,
				"protocol": "socks",
				"settings": map[string]any{
					"auth": "noauth",
					"udp":  true,
					"ip":   "127.0.0.1",
				},
			},
		},
		"outbounds": []map[string]any{ob},
	}, nil
}

func buildXrayOutbound(n Node) (map[string]any, error) {
	if !n.DonutReady || n.Host == "" || n.Port <= 0 {
		return nil, fmt.Errorf("不支持检测该节点（%s）", n.Protocol)
	}

	switch n.Protocol {
	case "ss":
		if n.Username == "" {
			return nil, errors.New("Shadowsocks 缺少加密方式")
		}
		return map[string]any{
			"tag":      "proxy",
			"protocol": "shadowsocks",
			"settings": map[string]any{
				"servers": []map[string]any{
					{
						"address":  n.Host,
						"port":     n.Port,
						"method":   n.Username,
						"password": n.Password,
					},
				},
			},
		}, nil

	case "hysteria2":
		u, err := url.Parse(n.ShareLink)
		if err != nil {
			return nil, err
		}
		q := u.Query()
		tlsCfg := map[string]any{"alpn": []string{"h3"}}
		if sni := nonIPSNI(q.Get("sni"), n.Host); sni != "" {
			tlsCfg["serverName"] = sni
		}
		if pin := normalizeCertPin(q.Get("pinSHA256")); pin != "" {
			tlsCfg["pinnedPeerCertSha256"] = pin
		} else if pin := normalizeCertPin(q.Get("pcs")); pin != "" {
			tlsCfg["pinnedPeerCertSha256"] = pin
		}
		stream := map[string]any{
			"network": "hysteria",
			"hysteriaSettings": map[string]any{
				"version": 2,
				"auth":    n.Password,
			},
			"security":    "tls",
			"tlsSettings": tlsCfg,
		}
		if strings.EqualFold(q.Get("obfs"), "salamander") {
			if op := q.Get("obfs-password"); op != "" {
				stream["finalmask"] = map[string]any{
					"udp": []map[string]any{
						{
							"type":     "salamander",
							"settings": map[string]any{"password": op},
						},
					},
				}
			}
		}
		return map[string]any{
			"tag":      "proxy",
			"protocol": "hysteria",
			"settings": map[string]any{
				"version": 2,
				"address": n.Host,
				"port":    n.Port,
			},
			"streamSettings": stream,
		}, nil

	case "trojan":
		u, err := url.Parse(n.ShareLink)
		if err != nil {
			return nil, err
		}
		stream := buildStreamSettingsFromQuery(u.Query(), "tls", n.Host)
		return map[string]any{
			"tag":      "proxy",
			"protocol": "trojan",
			"settings": map[string]any{
				"servers": []map[string]any{
					{"address": n.Host, "port": n.Port, "password": n.Password},
				},
			},
			"streamSettings": stream,
		}, nil

	case "vless":
		u, err := url.Parse(n.ShareLink)
		if err != nil {
			return nil, err
		}
		q := u.Query()
		user := map[string]any{"id": n.Password, "encryption": "none"}
		if flow := strings.TrimSpace(q.Get("flow")); flow != "" {
			user["flow"] = flow
		}
		stream := buildStreamSettingsFromQuery(q, "none", n.Host)
		return map[string]any{
			"tag":      "proxy",
			"protocol": "vless",
			"settings": map[string]any{
				"vnext": []map[string]any{
					{"address": n.Host, "port": n.Port, "users": []map[string]any{user}},
				},
			},
			"streamSettings": stream,
		}, nil

	case "vmess":
		q, id, scy, err := extractVMessQuery(n.ShareLink)
		if err != nil {
			return nil, err
		}
		if id == "" {
			id = n.Password
		}
		if scy == "" {
			scy = "auto"
		}
		stream := buildStreamSettingsFromQuery(q, "none", n.Host)
		return map[string]any{
			"tag":      "proxy",
			"protocol": "vmess",
			"settings": map[string]any{
				"vnext": []map[string]any{
					{
						"address": n.Host,
						"port":    n.Port,
						"users":   []map[string]any{{"id": id, "security": scy}},
					},
				},
			},
			"streamSettings": stream,
		}, nil

	default:
		return nil, fmt.Errorf("不支持通过 Xray 检测 %s 协议", n.Protocol)
	}
}

func extractVMessQuery(link string) (url.Values, string, string, error) {
	if strings.Contains(strings.TrimPrefix(link, "vmess://"), "@") {
		u, err := url.Parse(link)
		if err != nil {
			return nil, "", "", err
		}
		q := u.Query()
		return q, u.User.Username(), q.Get("encryption"), nil
	}
	m, err := decodeVMessJSON(link)
	if err != nil {
		return nil, "", "", err
	}
	q := url.Values{}
	netType := strings.ToLower(strings.TrimSpace(anyString(m["net"])))
	if netType != "" {
		q.Set("type", netType)
	}
	if tlsVal := strings.ToLower(strings.TrimSpace(anyString(m["tls"]))); tlsVal == "tls" {
		q.Set("security", "tls")
	}
	for _, k := range []string{"sni", "alpn", "fp", "pcs", "vcn"} {
		if v := strings.TrimSpace(anyString(m[k])); v != "" {
			q.Set(k, v)
		}
	}
	hostVal := strings.TrimSpace(anyString(m["host"]))
	pathVal := strings.TrimSpace(anyString(m["path"]))
	if netType == "grpc" {
		if pathVal != "" {
			q.Set("serviceName", pathVal)
		}
		if hostVal != "" {
			q.Set("authority", hostVal)
		}
		if mode := strings.TrimSpace(anyString(m["type"])); mode != "" && mode != "none" {
			q.Set("mode", mode)
		}
	} else {
		if hostVal != "" {
			q.Set("host", hostVal)
		}
		if pathVal != "" {
			q.Set("path", pathVal)
		}
		if ht := strings.TrimSpace(anyString(m["type"])); ht != "" && ht != "none" {
			q.Set("headerType", ht)
		}
	}
	return q, anyString(m["id"]), anyString(m["scy"]), nil
}

// nonIPSNI returns sni (or fallbackHost) unless it is a raw IP literal,
// because RFC 6066 forbids IP literals inside TLS SNI.
func nonIPSNI(sni, fallbackHost string) string {
	sni = strings.TrimSpace(sni)
	if sni == "" {
		sni = strings.TrimSpace(fallbackHost)
	}
	sni = strings.Trim(sni, "[]")
	if sni == "" || net.ParseIP(sni) != nil {
		return ""
	}
	return sni
}

func buildStreamSettingsFromQuery(q url.Values, defaultSecurity, fallbackHost string) map[string]any {
	netType := strings.ToLower(strings.TrimSpace(q.Get("type")))
	if netType == "" || netType == "tcp" {
		netType = "raw"
	}
	sec := strings.ToLower(strings.TrimSpace(q.Get("security")))
	if sec == "" {
		sec = defaultSecurity
	}

	sni := nonIPSNI(q.Get("sni"), fallbackHost)

	stream := map[string]any{
		"network":  netType,
		"security": sec,
		"sockopt": map[string]any{
			"tcpKeepAliveIdle":     30,
			"tcpKeepAliveInterval": 15,
		},
	}

	switch sec {
	case "tls":
		tlsCfg := map[string]any{}
		if sni != "" {
			tlsCfg["serverName"] = sni
		}
		if alpn := splitNonEmptyCSV(q.Get("alpn")); len(alpn) > 0 {
			tlsCfg["alpn"] = alpn
		}
		if fp := strings.TrimSpace(q.Get("fp")); fp != "" {
			tlsCfg["fingerprint"] = fp
		}
		if pin := normalizeCertPin(q.Get("pcs")); pin != "" {
			tlsCfg["pinnedPeerCertSha256"] = pin
		}
		if vcn := strings.TrimSpace(q.Get("vcn")); vcn != "" {
			tlsCfg["verifyPeerCertByName"] = vcn
		}
		stream["tlsSettings"] = tlsCfg
	case "reality":
		reality := map[string]any{
			"show":       false,
			"serverName": sni,
			"publicKey":  strings.TrimSpace(q.Get("pbk")),
			"shortId":    strings.TrimSpace(q.Get("sid")),
			"spiderX":    strings.TrimSpace(q.Get("spx")),
		}
		if fp := strings.TrimSpace(q.Get("fp")); fp != "" {
			reality["fingerprint"] = fp
		}
		stream["realitySettings"] = reality
	}

	switch netType {
	case "raw":
		if strings.EqualFold(q.Get("headerType"), "http") {
			path := q.Get("path")
			if path == "" {
				path = "/"
			}
			req := map[string]any{"path": []string{path}}
			if h := strings.TrimSpace(q.Get("host")); h != "" {
				req["headers"] = map[string]any{"Host": []string{h}}
			}
			// Xray 26.x uses rawSettings for network="raw".
			stream["rawSettings"] = map[string]any{
				"header": map[string]any{"type": "http", "request": req},
			}
		}
	case "ws":
		ws := map[string]any{"path": defaultSlash(q.Get("path"))}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			ws["host"] = h
		}
		stream["wsSettings"] = ws
	case "httpupgrade":
		hu := map[string]any{"path": defaultSlash(q.Get("path"))}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			hu["host"] = h
		}
		stream["httpupgradeSettings"] = hu
	case "xhttp", "splithttp":
		stream["network"] = "xhttp"
		xh := map[string]any{"path": defaultSlash(q.Get("path"))}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			xh["host"] = h
		}
		if mode := strings.TrimSpace(q.Get("mode")); mode != "" {
			xh["mode"] = mode
		}
		stream["xhttpSettings"] = xh
	case "grpc":
		grpc := map[string]any{
			"serviceName": strings.TrimSpace(q.Get("serviceName")),
			"multiMode":   strings.EqualFold(q.Get("mode"), "multi"),
		}
		if auth := strings.TrimSpace(q.Get("authority")); auth != "" {
			grpc["authority"] = auth
		}
		stream["grpcSettings"] = grpc
	}

	return stream
}

func normalizeCertPin(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		clean := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p), ":", ""))
		if clean != "" {
			out = append(out, clean)
		}
	}
	return strings.Join(out, ",")
}

func splitNonEmptyCSV(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func defaultSlash(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

func tlsMissingPCSHint(n Node) string {
	if n.Protocol != "trojan" && n.Protocol != "vless" && n.Protocol != "vmess" {
		return ""
	}
	if strings.Contains(n.ShareLink, "pcs=") || strings.Contains(n.ShareLink, `"pcs"`) {
		return ""
	}
	return "（若为自签证书，请先点「补全证书指纹」）"
}

// CheckNodeIP checks the real exit IP via ONE lightweight HTTPS request through the tunnel,
// then enriches completely locally using bundled GeoLite2 MMDB + native DNS PTR.
// When deepVerify is true, it also runs direct RDAP + PeeringDB verification after tearing
// down the tunnel/xray process.
func CheckNodeIP(ctx context.Context, xrayPath string, n Node, probeOpenAI, deepVerify bool) IPCheckResult {
	res := checkNodeTunnelIP(ctx, xrayPath, n, probeOpenAI)
	if deepVerify && res.OK && ctx.Err() == nil {
		deepCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if deepRes, err := DeepVerifyIP(deepCtx, res, n.Name); err == nil {
			res = deepRes
		}
	}
	return res
}

func checkNodeTunnelIP(ctx context.Context, xrayPath string, n Node, probeOpenAI bool) IPCheckResult {
	if !n.DonutReady {
		return IPCheckResult{Error: "Donut 不支持该协议"}
	}
	if n.Protocol == "socks4" {
		return IPCheckResult{Error: "暂不支持直接检测 SOCKS4，可在 Donut 内测试"}
	}
	if !n.NeedsXray() {
		return checkStandardProxyIP(ctx, n, probeOpenAI)
	}
	if xrayPath == "" || !fileExists(xrayPath) {
		return IPCheckResult{Error: "未找到 xray.exe，请在右上角指定 Donut 目录中的 xray.exe"}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return IPCheckResult{Error: "无法分配本地端口：" + err.Error()}
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	cfg, err := BuildXrayConfig(n, port)
	if err != nil {
		return IPCheckResult{Error: err.Error()}
	}
	cfgBytes, err := json.Marshal(cfg)
	if err != nil {
		return IPCheckResult{Error: err.Error()}
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := exec.CommandContext(runCtx, xrayPath, "run", "-config", "stdin:")
	hideConsoleWindow(cmd)
	cmd.Stdin = bytes.NewReader(cfgBytes)
	var stderr safeBuffer
	var stdout safeBuffer
	cmd.Stderr = &stderr
	cmd.Stdout = &stdout

	if err := cmd.Start(); err != nil {
		return IPCheckResult{Error: "启动 xray 失败：" + err.Error()}
	}
	attachToJob(cmd)

	exited := make(chan error, 1)
	go func() {
		exited <- cmd.Wait()
	}()
	defer func() {
		cancel()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case <-exited:
		case <-time.After(1 * time.Second):
		}
	}()

	socksAddr := fmt.Sprintf("127.0.0.1:%d", port)
	ready := false
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return IPCheckResult{Error: "已取消检测"}
		}
		select {
		case err := <-exited:
			detail := lastNonEmptyLine(stderr.String() + "\n" + stdout.String())
			if detail == "" && err != nil {
				detail = err.Error()
			}
			return IPCheckResult{Error: trimText("xray 启动失败："+detail, 90)}
		default:
		}
		conn, err := net.DialTimeout("tcp", socksAddr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			ready = true
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !ready {
		return IPCheckResult{Error: "等待本地 Xray 端口超时"}
	}

	socksDialer, err := proxy.SOCKS5("tcp", socksAddr, nil, proxy.Direct)
	if err != nil {
		return IPCheckResult{Error: "创建 SOCKS5 客户端失败：" + err.Error()}
	}
	ctxDialer, ok := socksDialer.(proxy.ContextDialer)
	if !ok {
		return IPCheckResult{Error: "SOCKS5 拨号器不支持 Context"}
	}
	transport := &http.Transport{
		DialContext:       ctxDialer.DialContext,
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()

	res := runFastLocalIPIntel(runCtx, transport, n.Name, probeOpenAI)
	if !res.OK && ctx.Err() == nil {
		res.Error += tlsMissingPCSHint(n)
	}
	return res
}

func checkStandardProxyIP(ctx context.Context, n Node, probeOpenAI bool) IPCheckResult {
	var pu *url.URL
	if n.ShareLink != "" {
		if parsed, err := url.Parse(n.ShareLink); err == nil && parsed.Host != "" {
			pu = parsed
		}
	}
	if pu == nil {
		var ui *url.Userinfo
		if n.Username != "" || n.Password != "" {
			ui = url.UserPassword(n.Username, n.Password)
		}
		pu = &url.URL{
			Scheme: n.Protocol,
			User:   ui,
			Host:   net.JoinHostPort(n.Host, strconv.Itoa(n.Port)),
		}
	}

	var transport *http.Transport
	if n.Protocol == "socks5" {
		var auth *proxy.Auth
		if pu.User != nil {
			pw, _ := pu.User.Password()
			auth = &proxy.Auth{User: pu.User.Username(), Password: pw}
		}
		d, err := proxy.SOCKS5("tcp", pu.Host, auth, proxy.Direct)
		if err != nil {
			return IPCheckResult{Error: err.Error()}
		}
		ctxDialer, ok := d.(proxy.ContextDialer)
		if !ok {
			return IPCheckResult{Error: "SOCKS5 拨号器不支持 Context"}
		}
		transport = &http.Transport{
			DialContext:       ctxDialer.DialContext,
			DisableKeepAlives: true,
		}
	} else {
		transport = &http.Transport{
			Proxy:             http.ProxyURL(pu),
			DisableKeepAlives: true,
		}
	}
	defer transport.CloseIdleConnections()
	return runFastLocalIPIntel(ctx, transport, n.Name, probeOpenAI)
}

func runFastLocalIPIntel(ctx context.Context, transport *http.Transport, nodeName string, probeOpenAI bool) IPCheckResult {
	client := &http.Client{Transport: transport, Timeout: 8 * time.Second}

	ev, err := fetchExitTrace(ctx, client)
	if err != nil {
		if ctx.Err() != nil {
			return IPCheckResult{Error: "已取消检测"}
		}
		return IPCheckResult{Error: trimText(err.Error(), 72)}
	}

	// Local offline MMDB enrichment (zero network, < 1ms).
	geo := getLocalGeoIP()
	if country, code, region, city, tz, ok := geo.LookupCity(ev.IP); ok {
		ev.HasLocalCity = true
		ev.Country = country
		ev.CountryCode = code
		ev.Region = region
		ev.City = city
		ev.Timezone = tz
	}
	if asnNum, org, ok := geo.LookupASN(ev.IP); ok {
		ev.HasLocalASN = true
		ev.ASNNum = asnNum
		ev.ASNOrg = org
	}

	// Run local native DNS PTR and optional OpenAI API probe in parallel.
	var mu sync.Mutex
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		ptrCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer cancel()
		names, lookupErr := net.DefaultResolver.LookupAddr(ptrCtx, ev.IP)
		mu.Lock()
		ev.PTRChecked = true
		if lookupErr == nil && len(names) > 0 {
			ev.PTR = strings.TrimSuffix(strings.TrimSpace(names[0]), ".")
		}
		mu.Unlock()
	}()

	if probeOpenAI {
		wg.Add(1)
		go func() {
			defer wg.Done()
			oaiClient := &http.Client{Transport: transport, Timeout: 6 * time.Second}
			checked, allowed, status := probeOpenAIRegion(ctx, oaiClient)
			mu.Lock()
			ev.OpenAIChecked = checked
			ev.OpenAIAllowed = allowed
			ev.OpenAIStatus = status
			mu.Unlock()
		}()
	}

	wg.Wait()
	return AnalyzeIPIntel(ev, nodeName)
}

func fetchExitTrace(ctx context.Context, client *http.Client) (IPEvidence, error) {
	// Primary: Cloudflare trace (1 HTTPS request -> IP + independent country loc + colo + warp + RTT).
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://1.1.1.1/cdn-cgi/trace", nil)
	if err == nil {
		start := time.Now()
		resp, doErr := client.Do(req)
		if doErr == nil {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8*1024))
			_ = resp.Body.Close()
			if readErr == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
				if ev, ok := parseCloudflareTrace(string(body)); ok {
					ev.LatencyMs = time.Since(start).Milliseconds()
					return ev, nil
				}
			}
		}
	}

	// Fallback: api64.ipify.org
	fbClient := &http.Client{Transport: client.Transport, Timeout: 6 * time.Second}
	req2, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api64.ipify.org?format=text", nil)
	if err != nil {
		return IPEvidence{}, err
	}
	start := time.Now()
	resp2, err := fbClient.Do(req2)
	if err != nil {
		return IPEvidence{}, err
	}
	body2, err := io.ReadAll(io.LimitReader(resp2.Body, 256))
	_ = resp2.Body.Close()
	if err != nil {
		return IPEvidence{}, err
	}
	ipStr := strings.TrimSpace(string(body2))
	if net.ParseIP(ipStr) == nil {
		return IPEvidence{}, errors.New("无法解析出口 IP")
	}
	return IPEvidence{
		IP:          ipStr,
		TraceSource: "ipify",
		LatencyMs:   time.Since(start).Milliseconds(),
	}, nil
}

func parseCloudflareTrace(body string) (IPEvidence, bool) {
	var ev IPEvidence
	ev.TraceSource = "cloudflare"
	for _, line := range strings.Split(body, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch k {
		case "ip":
			ev.IP = v
		case "loc":
			ev.CFCountry = strings.ToUpper(v)
		case "colo":
			ev.CFColo = strings.ToUpper(v)
		case "warp":
			ev.CFWarp = strings.ToLower(v)
		}
	}
	if net.ParseIP(ev.IP) == nil {
		return IPEvidence{}, false
	}
	return ev, true
}

func probeOpenAIRegion(ctx context.Context, client *http.Client) (checked, allowed bool, status string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.openai.com/v1/models", nil)
	if err != nil {
		return false, false, "未确认"
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, false, "未确认"
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024))
	_ = resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusOK:
		return true, true, fmt.Sprintf("支持 (%d)", resp.StatusCode)
	case http.StatusForbidden:
		low := strings.ToLower(string(body))
		if strings.Contains(low, "unsupported_country") || strings.Contains(low, "country, region, or territory not supported") {
			return true, false, "地区受限 (403)"
		}
		return true, false, "被拦截 (403)"
	default:
		return true, false, fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
}

// parsePublicIP validates a user-supplied IPv4 or IPv6 string (stripping optional brackets)
// and rejects private, loopback, link-local, multicast, or unspecified addresses.
func parsePublicIP(rawIP string) (net.IP, error) {
	cleaned := strings.TrimSpace(rawIP)
	cleaned = strings.TrimPrefix(cleaned, "[")
	cleaned = strings.TrimSuffix(cleaned, "]")
	ip := net.ParseIP(cleaned)
	if ip == nil {
		return nil, errors.New("请输入有效的 IPv4 或 IPv6 地址（例如 38.92.26.69）")
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return nil, errors.New("该地址为内网或保留 IP，无法进行公网归属分析")
	}
	return ip, nil
}

// AnalyzeIPAddress analyzes any public IPv4/IPv6 address locally via bundled GeoLite2 MMDB
// and native DNS PTR, optionally enriching with direct Deep Verify (RDAP/PeeringDB).
func AnalyzeIPAddress(ctx context.Context, rawIP string, deepVerify bool) (IPCheckResult, error) {
	ip, err := parsePublicIP(rawIP)
	if err != nil {
		return IPCheckResult{}, err
	}
	ipStr := ip.String()
	ev := IPEvidence{
		IP:          ipStr,
		TraceSource: "manual",
	}

	geo := getLocalGeoIP()
	if country, code, region, city, tz, ok := geo.LookupCity(ipStr); ok {
		ev.HasLocalCity = true
		ev.Country = country
		ev.CountryCode = code
		ev.Region = region
		ev.City = city
		ev.Timezone = tz
	}
	if asnNum, org, ok := geo.LookupASN(ipStr); ok {
		ev.HasLocalASN = true
		ev.ASNNum = asnNum
		ev.ASNOrg = org
	}

	ptrCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	names, lookupErr := net.DefaultResolver.LookupAddr(ptrCtx, ipStr)
	cancel()
	ev.PTRChecked = true
	if lookupErr == nil && len(names) > 0 {
		ev.PTR = strings.TrimSuffix(strings.TrimSpace(names[0]), ".")
	}

	res := AnalyzeIPIntel(ev, "")
	if deepVerify && ctx.Err() == nil {
		if deepRes, derr := DeepVerifyIP(ctx, res, ""); derr == nil {
			res = deepRes
		}
	}
	return res, nil
}

// DeepVerifyIP runs on-demand direct RDAP + PeeringDB lookups (NEVER spawning xray.exe)
// using cached ranges, ARIN vCard country parsing, and singleflight deduplication.
func DeepVerifyIP(ctx context.Context, prev IPCheckResult, nodeName string) (IPCheckResult, error) {
	if !prev.OK || prev.IP == "" {
		return prev, errors.New("请先完成基础 IP 检测")
	}
	var ev IPEvidence
	if prev.Evidence != nil {
		ev = *prev.Evidence
	} else {
		ev.IP = prev.IP
		ev.Country = prev.Country
		ev.CountryCode = prev.Code
		ev.City = prev.City
		ev.Timezone = prev.Timezone
		ev.ASNOrg = prev.ISP
		ev.LatencyMs = prev.LatencyMs
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if sysProxy := detectSystemProxy(); sysProxy != "" {
		if pu, err := url.Parse(sysProxy); err == nil && pu.Host != "" {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 8 * time.Second}

	var mu sync.Mutex
	var wg sync.WaitGroup

	if ev.ASNNum > 0 {
		asnStr := strconv.Itoa(ev.ASNNum)
		wg.Add(1)
		go func() {
			defer wg.Done()
			pe := fetchPeeringDB(ctx, client, asnStr)
			if pe.ok {
				mu.Lock()
				ev.HasPeeringDB = true
				ev.PDBName = pe.name
				ev.PDBInfoType = pe.infoType
				ev.PDBPrefixes4 = pe.prefixes
				ev.PDBNotes = pe.notes
				ev.PDBWebsite = pe.website
				mu.Unlock()
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		re := fetchRDAP(ctx, client, ev.IP)
		if re.ok {
			mu.Lock()
			ev.HasRDAP = true
			ev.RDAPName = re.name
			ev.RDAPHandle = re.handle
			ev.RDAPCountry = re.country
			ev.RDAPRIR = re.rir
			ev.RDAPRange = re.rangeText()
			mu.Unlock()
		}
	}()

	wg.Wait()
	return AnalyzeIPIntel(ev, nodeName), nil
}

func fetchPeeringDB(ctx context.Context, client *http.Client, asnNum string) pdbEntry {
	now := time.Now()
	intelCacheMu.RLock()
	if ce, ok := pdbCache[asnNum]; ok && (ce.expiresAt.IsZero() || now.Before(ce.expiresAt)) {
		intelCacheMu.RUnlock()
		return ce.entry
	}
	intelCacheMu.RUnlock()

	res := doSingleflight("pdb:"+asnNum, func() any {
		var payload struct {
			Data []struct {
				Name          string `json:"name"`
				InfoType      string `json:"info_type"`
				InfoPrefixes4 int    `json:"info_prefixes4"`
				Notes         string `json:"notes"`
				Website       string `json:"website"`
			} `json:"data"`
		}
		endpoint := "https://www.peeringdb.com/api/net?asn=" + url.QueryEscape(asnNum)
		if err := getJSON(ctx, client, endpoint, &payload); err != nil || len(payload.Data) == 0 {
			intelCacheMu.Lock()
			pdbCache[asnNum] = pdbCacheEntry{expiresAt: time.Now().Add(negativeCacheTTL)}
			intelCacheMu.Unlock()
			return pdbEntry{}
		}
		d := payload.Data[0]
		entry := pdbEntry{
			ok:       true,
			name:     d.Name,
			infoType: d.InfoType,
			prefixes: d.InfoPrefixes4,
			notes:    d.Notes,
			website:  d.Website,
		}
		intelCacheMu.Lock()
		pdbCache[asnNum] = pdbCacheEntry{entry: entry}
		intelCacheMu.Unlock()
		return entry
	})
	return res.(pdbEntry)
}

func ipTo16(ip net.IP) net.IP {
	if ip == nil {
		return nil
	}
	return ip.To16()
}

func lookupRDAPCache(ipStr string) (rdapEntry, bool) {
	ip16 := ipTo16(net.ParseIP(ipStr))
	if ip16 == nil {
		return rdapEntry{}, false
	}
	intelCacheMu.RLock()
	defer intelCacheMu.RUnlock()
	for _, r := range rdapRanges {
		if r.entry.startIP != nil && r.entry.endIP != nil &&
			bytes.Compare(ip16, r.entry.startIP) >= 0 &&
			bytes.Compare(ip16, r.entry.endIP) <= 0 {
			return r.entry, true
		}
	}
	return rdapEntry{}, false
}

func storeRDAPCache(e rdapEntry) {
	if e.startIP == nil || e.endIP == nil {
		return
	}
	intelCacheMu.Lock()
	defer intelCacheMu.Unlock()
	for _, r := range rdapRanges {
		if bytes.Equal(r.entry.startIP, e.startIP) && bytes.Equal(r.entry.endIP, e.endIP) {
			return
		}
	}
	rdapRanges = append(rdapRanges, rdapRangeEntry{entry: e})
}

func inferRIRFromURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	switch {
	case strings.Contains(h, "arin"):
		return "ARIN"
	case strings.Contains(h, "apnic"),
		strings.Contains(h, "nic.ad.jp"),
		strings.Contains(h, "twnic.net.tw"),
		strings.Contains(h, "cnnic.cn"),
		strings.Contains(h, "idnic.net"),
		strings.Contains(h, "krnic"),
		strings.Contains(h, "kisa.or.kr"),
		strings.Contains(h, "irinn.in"):
		return "APNIC"
	case strings.Contains(h, "ripe"):
		return "RIPE"
	case strings.Contains(h, "lacnic"),
		strings.Contains(h, "registro.br"),
		strings.Contains(h, "nic.mx"):
		return "LACNIC"
	case strings.Contains(h, "afrinic"):
		return "AFRINIC"
	default:
		return ""
	}
}

func rdapRequestURL(ipStr string) (string, error) {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return "", errors.New("invalid IP")
	}
	// Do NOT url.PathEscape IPv6 colons — RDAP endpoints expect literal colons.
	return "https://rdap.org/ip/" + ip.String(), nil
}

func fetchRDAP(ctx context.Context, client *http.Client, ipStr string) rdapEntry {
	if cached, ok := lookupRDAPCache(ipStr); ok {
		return cached
	}
	reqURL, err := rdapRequestURL(ipStr)
	if err != nil {
		return rdapEntry{}
	}

	res := doSingleflight("rdap:"+reqURL, func() any {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return rdapEntry{}
		}
		resp, err := client.Do(req)
		if err != nil {
			return rdapEntry{}
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return rdapEntry{}
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		if err != nil {
			return rdapEntry{}
		}
		entry := parseRDAPBody(body, resp.Request.URL)
		if entry.ok {
			storeRDAPCache(entry)
		}
		return entry
	})
	return res.(rdapEntry)
}

func parseRDAPBody(body []byte, finalURL *url.URL) rdapEntry {
	var payload struct {
		Name         string            `json:"name"`
		Handle       string            `json:"handle"`
		Country      string            `json:"country"`
		StartAddress string            `json:"startAddress"`
		EndAddress   string            `json:"endAddress"`
		Entities     []json.RawMessage `json:"entities"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return rdapEntry{}
	}
	cc := strings.ToUpper(strings.TrimSpace(payload.Country))
	if cc == "" {
		cc = extractCountryFromRDAPEntities(payload.Entities)
	}
	return rdapEntry{
		ok:      true,
		name:    payload.Name,
		handle:  payload.Handle,
		country: cc,
		rir:     inferRIRFromURL(finalURL),
		startIP: ipTo16(net.ParseIP(strings.TrimSpace(payload.StartAddress))),
		endIP:   ipTo16(net.ParseIP(strings.TrimSpace(payload.EndAddress))),
	}
}

// extractCountryFromRDAPEntities extracts an ISO-2 country code from ARIN/RIR vcardArray `adr` entries.
func extractCountryFromRDAPEntities(entities []json.RawMessage) string {
	for _, raw := range entities {
		var ent struct {
			VCardArray []json.RawMessage `json:"vcardArray"`
			Entities   []json.RawMessage `json:"entities"`
		}
		if json.Unmarshal(raw, &ent) != nil {
			continue
		}
		if len(ent.VCardArray) >= 2 {
			var props [][]json.RawMessage
			if json.Unmarshal(ent.VCardArray[1], &props) == nil {
				for _, prop := range props {
					if len(prop) < 4 {
						continue
					}
					var propName string
					if json.Unmarshal(prop[0], &propName) != nil || !strings.EqualFold(propName, "adr") {
						continue
					}
					var adrParts []any
					if json.Unmarshal(prop[3], &adrParts) == nil && len(adrParts) >= 7 {
						if cc := normalizeCountryToken(anyString(adrParts[6])); cc != "" {
							return cc
						}
					}
					// Fallback: inspect `label` parameter in prop[1]
					var params map[string]any
					if json.Unmarshal(prop[1], &params) == nil {
						if lbl := anyString(params["label"]); lbl != "" {
							lines := strings.Split(lbl, "\n")
							last := strings.TrimSpace(lines[len(lines)-1])
							if cc := normalizeCountryToken(last); cc != "" {
								return cc
							}
						}
					}
				}
			}
		}
		if cc := extractCountryFromRDAPEntities(ent.Entities); cc != "" {
			return cc
		}
	}
	return ""
}

func normalizeCountryToken(s string) string {
	t := strings.ToUpper(strings.TrimSpace(s))
	if len(t) == 2 && t[0] >= 'A' && t[0] <= 'Z' && t[1] >= 'A' && t[1] <= 'Z' {
		return t
	}
	switch t {
	case "UNITED STATES", "UNITED STATES OF AMERICA", "USA":
		return "US"
	case "CANADA":
		return "CA"
	case "UNITED KINGDOM", "GREAT BRITAIN":
		return "GB"
	case "GERMANY":
		return "DE"
	case "JAPAN":
		return "JP"
	case "SINGAPORE":
		return "SG"
	case "HONG KONG":
		return "HK"
	case "TAIWAN":
		return "TW"
	case "SOUTH KOREA", "KOREA":
		return "KR"
	case "NETHERLANDS":
		return "NL"
	case "FRANCE":
		return "FR"
	case "AUSTRALIA":
		return "AU"
	default:
		return ""
	}
}

func getJSON(ctx context.Context, client *http.Client, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, out)
}

// CheckNodesIP checks selected nodes concurrently with bounded workers and streams results live.
func CheckNodesIP(
	ctx context.Context,
	xrayPath string,
	nodes []Node,
	probeOpenAI bool,
	deepVerify bool,
	onProgress func(done, total int),
	onResult func(id string, res IPCheckResult),
) (okCount, failCount, nonHostingCount int) {
	total := len(nodes)
	if total == 0 {
		return 0, 0, 0
	}
	const maxWorkers = 4
	workers := maxWorkers
	if total < workers {
		workers = total
	}
	ch := make(chan Node, total)
	for _, n := range nodes {
		ch <- n
	}
	close(ch)

	var done atomic.Int32
	var okA, failA, nonHostA atomic.Int32
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for n := range ch {
				if ctx.Err() != nil {
					return
				}
				res := CheckNodeIP(ctx, xrayPath, n, probeOpenAI, deepVerify)
				if ctx.Err() != nil && !res.OK {
					return
				}
				if res.OK {
					okA.Add(1)
					if res.IsNonHosting() {
						nonHostA.Add(1)
					}
				} else {
					failA.Add(1)
				}
				if onResult != nil {
					onResult(n.ID, res)
				}
				d := int(done.Add(1))
				if onProgress != nil {
					onProgress(d, total)
				}
			}
		}()
	}
	wg.Wait()
	return int(okA.Load()), int(failA.Load()), int(nonHostA.Load())
}

type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len() > 16*1024 {
		b.buf.Reset()
	}
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func lastNonEmptyLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			return t
		}
	}
	return ""
}

func trimText(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}
