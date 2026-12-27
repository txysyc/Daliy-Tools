package donut

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	chainYAMLMarkerBegin = "# STATIC_CHAIN_CONFIG_BEGIN"
	chainYAMLMarkerEnd   = "# STATIC_CHAIN_CONFIG_END"
	chainJSMarkerBegin   = "// STATIC_CHAIN_CONFIG_BEGIN"
	chainJSMarkerEnd     = "// STATIC_CHAIN_CONFIG_END"

	defaultClashVergeScript = "// Define main function (script entry)\n\nfunction main(config, profileName) {\n  return config;\n}\n"
)

// ClashProxyItem represents a single Clash/Mihomo proxy entry with its full raw config.
type ClashProxyItem struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	Server     string         `json:"server"`
	Port       int            `json:"port"`
	Source     string         `json:"source,omitempty"`
	OrigDialer string         `json:"orig_dialer,omitempty"`
	Raw        map[string]any `json:"raw"`
}

// ClashProfileSource is a Clash Verge Rev profile (active config or subscription YAML).
type ClashProfileSource struct {
	ID       string
	Name     string
	FilePath string
	Proxies  []ClashProxyItem
}

// relayModeOptions lists all supported Clash/Mihomo relay group strategies.
var relayModeOptions = []string{
	"fallback",
	"url-test",
	"select",
	"load-balance-ch",
	"load-balance-rr",
}

func normalizeRelayMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "url-test":
		return "url-test"
	case "select":
		return "select"
	case "load-balance-ch":
		return "load-balance-ch"
	case "load-balance-rr":
		return "load-balance-rr"
	default:
		return "fallback"
	}
}

func relayModeLabel(mode string) string {
	switch normalizeRelayMode(mode) {
	case "url-test":
		return "自动测速选最快 (url-test)"
	case "select":
		return "手动选择 (select)"
	case "load-balance-ch":
		return "负载均衡·同站固定 (hash)"
	case "load-balance-rr":
		return "负载均衡·轮询 (round-robin)"
	default:
		return "自动故障转移 (fallback)"
	}
}

func relayModeShortLabel(mode string) string {
	switch normalizeRelayMode(mode) {
	case "url-test":
		return "自动测速"
	case "select":
		return "手动选择"
	case "load-balance-ch":
		return "同站固定"
	case "load-balance-rr":
		return "轮询负载"
	default:
		return "故障转移"
	}
}

// ChainRule defines one fixed local mixed listener port with optional relay hops and landing exits.
type ChainRule struct {
	ID        string           `json:"id"`
	Enabled   bool             `json:"enabled"`
	Name      string           `json:"name"`
	Port      int              `json:"port"`
	RelayMode string           `json:"relay_mode"` // "fallback" or "select"
	Relays    []ClashProxyItem `json:"relays"`
	Exits     []ClashProxyItem `json:"exits"`
}

// ChainConfig is the persisted state embedded in Clash Verge Rev's global Script.js.
type ChainConfig struct {
	Version int         `json:"version"`
	Rules   []ChainRule `json:"rules"`
}

// DetectClashVergeDir locates the Clash Verge Rev configuration directory on this machine.
func DetectClashVergeDir() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return ""
	}
	candidates := []string{
		filepath.Join(appData, "io.github.clash-verge-rev.clash-verge-rev"),
		filepath.Join(appData, "clash-verge"),
	}
	for _, dir := range candidates {
		if fileExists(filepath.Join(dir, "profiles.yaml")) || fileExists(filepath.Join(dir, "clash-verge.yaml")) {
			return dir
		}
	}
	return ""
}

// LoadClashVergeSources reads active clash-verge.yaml and profiles.yaml subscription files.
func LoadClashVergeSources(dir string) ([]ClashProfileSource, int, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, 7900, errors.New("未指定 Clash Verge 配置目录")
	}
	mixedPort := 7900
	var sources []ClashProfileSource
	activeSourceName := "当前生效配置"

	type profileMetaItem struct {
		UID  string `yaml:"uid"`
		Type string `yaml:"type"`
		Name string `yaml:"name"`
		File string `yaml:"file"`
	}
	var meta struct {
		Current string            `yaml:"current"`
		Items   []profileMetaItem `yaml:"items"`
	}
	profilesMetaPath := filepath.Join(dir, "profiles.yaml")
	hasMeta := false
	if metaBytes, err := os.ReadFile(profilesMetaPath); err == nil {
		if yaml.Unmarshal(metaBytes, &meta) == nil {
			hasMeta = true
			if cur := strings.TrimSpace(meta.Current); cur != "" {
				for _, it := range meta.Items {
					if strings.TrimSpace(it.UID) == cur {
						label := strings.TrimSpace(it.Name)
						if label == "" && strings.TrimSpace(it.File) != "" {
							label = strings.TrimSuffix(it.File, filepath.Ext(it.File))
						}
						if label != "" {
							activeSourceName = label
						}
						break
					}
				}
			}
		}
	}

	activePath := filepath.Join(dir, "clash-verge.yaml")
	if data, err := os.ReadFile(activePath); err == nil {
		if mp, items, parseErr := parseClashConfigYAML(data, activeSourceName, "__active__"); parseErr == nil {
			if mp > 0 {
				mixedPort = mp
			}
			sources = append(sources, ClashProfileSource{
				ID:       "__active__",
				Name:     "当前生效配置",
				FilePath: activePath,
				Proxies:  items,
			})
		}
	}

	if hasMeta {
		for _, it := range meta.Items {
			typ := strings.ToLower(strings.TrimSpace(it.Type))
			if (typ != "remote" && typ != "local") || strings.TrimSpace(it.File) == "" {
				continue
			}
			filePath := filepath.Join(dir, "profiles", it.File)
			raw, readErr := os.ReadFile(filePath)
			if readErr != nil {
				continue
			}
			label := strings.TrimSpace(it.Name)
			if label == "" {
				label = strings.TrimSuffix(it.File, filepath.Ext(it.File))
			}
			uid := strings.TrimSpace(it.UID)
			if uid == "" {
				uid = it.File
			}
			_, items, parseErr := parseClashConfigYAML(raw, label, uid)
			if parseErr != nil || len(items) == 0 {
				continue
			}
			sources = append(sources, ClashProfileSource{
				ID:       uid,
				Name:     label,
				FilePath: filePath,
				Proxies:  items,
			})
		}
	}

	if len(sources) == 0 {
		return nil, mixedPort, errors.New("未在该目录下找到可读取的 Clash Verge 配置或订阅文件")
	}
	return sources, mixedPort, nil
}

func parseClashConfigYAML(data []byte, sourceName, sourceID string) (int, []ClashProxyItem, error) {
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return 0, nil, err
	}
	mixedPort := anyInt(doc["mixed-port"])
	rawProxies, ok := doc["proxies"].([]any)
	if !ok {
		return mixedPort, nil, nil
	}
	out := make([]ClashProxyItem, 0, len(rawProxies))
	for idx, entry := range rawProxies {
		m := normalizeProxyMap(entry)
		if m == nil {
			continue
		}
		item, ok := proxyItemFromMap(m, sourceName, fmt.Sprintf("%s:%d", sourceID, idx))
		if !ok {
			continue
		}
		out = append(out, item)
	}
	return mixedPort, out, nil
}

func normalizeProxyMap(v any) map[string]any {
	norm := normalizeYAMLValue(v)
	m, ok := norm.(map[string]any)
	if !ok || m == nil {
		return nil
	}
	return m
}

func normalizeYAMLValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalizeYAMLValue(val)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[fmt.Sprint(k)] = normalizeYAMLValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = normalizeYAMLValue(val)
		}
		return out
	default:
		return x
	}
}

func cloneProxyMap(src map[string]any) map[string]any {
	if src == nil {
		return map[string]any{}
	}
	b, err := json.Marshal(normalizeYAMLValue(src))
	if err != nil {
		out := make(map[string]any, len(src))
		for k, v := range src {
			out[k] = normalizeYAMLValue(v)
		}
		return out
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return map[string]any{}
	}
	return out
}

func proxyItemFromMap(m map[string]any, sourceName, id string) (ClashProxyItem, bool) {
	name := strings.TrimSpace(anyString(m["name"]))
	typ := strings.ToLower(strings.TrimSpace(anyString(m["type"])))
	server := strings.TrimSpace(anyString(m["server"]))
	port := anyInt(m["port"])
	if typ == "" || server == "" || port <= 0 {
		return ClashProxyItem{}, false
	}
	if name == "" {
		name = fmt.Sprintf("%s-%s:%d", strings.ToUpper(typ), server, port)
	}
	raw := cloneProxyMap(m)
	origDialer := strings.TrimSpace(anyString(raw["dialer-proxy"]))
	return ClashProxyItem{
		ID:         id,
		Name:       name,
		Type:       typ,
		Server:     server,
		Port:       port,
		Source:     sourceName,
		OrigDialer: origDialer,
		Raw:        raw,
	}, true
}

// LoadChainConfig loads persisted ChainConfig from profiles/Script.js markers,
// falls back to legacy profiles/Merge.yaml markers (for migrating edits saved there),
// or bootstraps rules from existing listeners inside clash-verge.yaml.
func LoadChainConfig(dir string) (ChainConfig, bool, error) {
	if strings.TrimSpace(dir) == "" {
		return ChainConfig{Version: 1}, false, nil
	}
	scriptPath := filepath.Join(dir, "profiles", "Script.js")
	if data, err := os.ReadFile(scriptPath); err == nil {
		if cfg, ok, decErr := extractChainConfigFromText(string(data), chainJSMarkerBegin, chainJSMarkerEnd, "//"); ok {
			if decErr != nil {
				return ChainConfig{Version: 1}, false, decErr
			}
			return cfg, true, nil
		}
	}

	mergePath := filepath.Join(dir, "profiles", "Merge.yaml")
	if data, err := os.ReadFile(mergePath); err == nil {
		if cfg, ok, decErr := extractChainConfigFromText(string(data), chainYAMLMarkerBegin, chainYAMLMarkerEnd, "#"); ok {
			if decErr != nil {
				return ChainConfig{Version: 1}, false, decErr
			}
			return cfg, true, nil
		}
	}

	activePath := filepath.Join(dir, "clash-verge.yaml")
	if data, err := os.ReadFile(activePath); err == nil {
		if cfg, ok := bootstrapChainConfigFromClashYAML(data); ok {
			return cfg, true, nil
		}
	}
	return ChainConfig{Version: 1}, false, nil
}

func extractChainConfigFromText(src, beginMarker, endMarker, linePrefix string) (ChainConfig, bool, error) {
	start := strings.Index(src, beginMarker)
	if start < 0 {
		return ChainConfig{}, false, nil
	}
	rest := src[start+len(beginMarker):]
	end := strings.Index(rest, endMarker)
	if end < 0 {
		return ChainConfig{}, true, errors.New("固定出口配置标记不完整")
	}
	block := rest[:end]
	var b64 strings.Builder
	for _, line := range strings.Split(block, "\n") {
		t := strings.TrimSpace(line)
		t = strings.TrimPrefix(t, linePrefix)
		t = strings.TrimSpace(t)
		if t != "" {
			b64.WriteString(t)
		}
	}
	decoded, err := base64.StdEncoding.DecodeString(b64.String())
	if err != nil {
		return ChainConfig{}, true, fmt.Errorf("解析内嵌固定出口配置失败：%w", err)
	}
	var cfg ChainConfig
	if err := json.Unmarshal(decoded, &cfg); err != nil {
		return ChainConfig{}, true, fmt.Errorf("解析固定出口配置 JSON 失败：%w", err)
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	return cfg, true, nil
}

func bootstrapChainConfigFromClashYAML(data []byte) (ChainConfig, bool) {
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return ChainConfig{}, false
	}
	listeners, ok := doc["listeners"].([]any)
	if !ok || len(listeners) == 0 {
		return ChainConfig{}, false
	}

	proxyByName := make(map[string]ClashProxyItem)
	if rawProxies, ok := doc["proxies"].([]any); ok {
		for idx, entry := range rawProxies {
			m := normalizeProxyMap(entry)
			if m == nil {
				continue
			}
			item, ok := proxyItemFromMap(m, "当前生效配置", fmt.Sprintf("boot:%d", idx))
			if ok {
				proxyByName[item.Name] = item
			}
		}
	}

	groupByName := make(map[string]map[string]any)
	if rawGroups, ok := doc["proxy-groups"].([]any); ok {
		for _, entry := range rawGroups {
			m := normalizeProxyMap(entry)
			if m == nil {
				continue
			}
			name := strings.TrimSpace(anyString(m["name"]))
			if name != "" {
				groupByName[name] = m
			}
		}
	}

	var rules []ChainRule
	for _, entry := range listeners {
		l := normalizeProxyMap(entry)
		if l == nil {
			continue
		}
		port := anyInt(l["port"])
		target := strings.TrimSpace(anyString(l["proxy"]))
		if port <= 0 || target == "" {
			continue
		}
		listen := strings.TrimSpace(anyString(l["listen"]))
		if listen != "" && listen != "127.0.0.1" && listen != "localhost" {
			continue
		}

		ruleName := target
		if trimmed := strings.TrimSuffix(ruleName, "-出口"); trimmed != ruleName && strings.TrimSpace(trimmed) != "" {
			ruleName = strings.TrimSpace(trimmed)
		} else if trimmed := strings.TrimSuffix(ruleName, "出口"); trimmed != ruleName && strings.TrimSpace(trimmed) != "" {
			ruleName = strings.TrimSpace(trimmed)
		}

		var exits []ClashProxyItem
		if g, ok := groupByName[target]; ok {
			for _, pName := range anyStringSlice(g["proxies"]) {
				if it, exists := proxyByName[pName]; exists {
					exits = append(exits, it)
				}
			}
		} else if it, ok := proxyByName[target]; ok {
			exits = append(exits, it)
		}
		if len(exits) == 0 {
			continue
		}

		var relays []ClashProxyItem
		relayMode := "fallback"
		dialerName := exits[0].OrigDialer
		if dialerName != "" {
			if rg, ok := groupByName[dialerName]; ok {
				gt := strings.ToLower(strings.TrimSpace(anyString(rg["type"])))
				switch gt {
				case "select":
					relayMode = "select"
				case "url-test":
					relayMode = "url-test"
				case "load-balance":
					strat := strings.ToLower(strings.TrimSpace(anyString(rg["strategy"])))
					if strat == "round-robin" {
						relayMode = "load-balance-rr"
					} else {
						relayMode = "load-balance-ch"
					}
				default:
					relayMode = "fallback"
				}
				for _, pName := range anyStringSlice(rg["proxies"]) {
					if it, exists := proxyByName[pName]; exists {
						relays = append(relays, it)
					}
				}
			} else if it, ok := proxyByName[dialerName]; ok {
				relays = append(relays, it)
			}
		}

		// Clean dialer-proxy inside cloned raw maps so rules manage chaining cleanly.
		for i := range exits {
			exits[i].Raw = cloneProxyMap(exits[i].Raw)
			delete(exits[i].Raw, "dialer-proxy")
		}
		for i := range relays {
			relays[i].Raw = cloneProxyMap(relays[i].Raw)
			delete(relays[i].Raw, "dialer-proxy")
		}

		rules = append(rules, ChainRule{
			ID:        fmt.Sprintf("rule-%d", len(rules)+1),
			Enabled:   true,
			Name:      ruleName,
			Port:      port,
			RelayMode: relayMode,
			Relays:    relays,
			Exits:     exits,
		})
	}

	if len(rules) == 0 {
		return ChainConfig{}, false
	}
	return ChainConfig{Version: 1, Rules: rules}, true
}

func proxyMatchKey(it ClashProxyItem) string {
	sni := ""
	wsPath := ""
	wsHost := ""
	grpcSvc := ""
	user := ""
	if it.Raw != nil {
		sni = firstNonEmpty(anyString(it.Raw["servername"]), anyString(it.Raw["sni"]))
		if ws := anyMap(it.Raw["ws-opts"]); ws != nil {
			wsPath = strings.TrimSpace(anyString(ws["path"]))
			if hdrs := anyMap(ws["headers"]); hdrs != nil {
				wsHost = strings.TrimSpace(mapGetCaseInsensitive(hdrs, "host"))
			}
		}
		if g := anyMap(it.Raw["grpc-opts"]); g != nil {
			grpcSvc = strings.TrimSpace(anyString(g["grpc-service-name"]))
		}
		user = strings.TrimSpace(anyString(it.Raw["username"]))
	}
	return strings.Join([]string{
		strings.ToLower(strings.TrimSpace(it.Type)),
		strings.ToLower(strings.TrimSpace(it.Server)),
		fmt.Sprintf("%d", it.Port),
		strings.ToLower(sni),
		wsPath,
		strings.ToLower(wsHost),
		grpcSvc,
		user,
	}, "|")
}

// ParseClashProxyInput parses either Clash YAML proxy snippets or share links
// into ClashProxyItem entries ready to be used as relays or landing exits.
func ParseClashProxyInput(raw string) ([]ClashProxyItem, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("请输入节点链接或 Clash YAML 节点配置")
	}

	// 1. Try share links first if any non-empty line starts with a known scheme.
	lines := strings.Split(trimmed, "\n")
	hasScheme := false
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if isKnownSchemeLine(t) {
			hasScheme = true
			break
		}
	}
	if hasScheme {
		var items []ClashProxyItem
		for idx, ln := range lines {
			t := strings.TrimSpace(ln)
			if t == "" || strings.HasPrefix(t, "#") || !isKnownSchemeLine(t) {
				continue
			}
			it, err := parseShareLinkToClashItem(t, idx)
			if err != nil {
				return nil, fmt.Errorf("第 %d 行节点解析失败：%w", idx+1, err)
			}
			items = append(items, it)
		}
		if len(items) == 0 {
			return nil, errors.New("未解析到有效节点链接")
		}
		return items, nil
	}

	// 2. Try Clash YAML: {"proxies": [...]}, sequence [...], or single mapping {...}.
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(trimmed), &doc); err == nil && doc != nil {
		if rawList, ok := doc["proxies"].([]any); ok {
			var items []ClashProxyItem
			for idx, entry := range rawList {
				m := normalizeProxyMap(entry)
				if m == nil {
					continue
				}
				if it, ok := proxyItemFromMap(m, "手动导入", fmt.Sprintf("manual:%d", idx)); ok {
					items = append(items, it)
				}
			}
			if len(items) > 0 {
				return items, nil
			}
		}
		m := normalizeProxyMap(doc)
		if it, ok := proxyItemFromMap(m, "手动导入", "manual:0"); ok {
			return []ClashProxyItem{it}, nil
		}
	}

	var seq []any
	if err := yaml.Unmarshal([]byte(trimmed), &seq); err == nil && len(seq) > 0 {
		var items []ClashProxyItem
		for idx, entry := range seq {
			m := normalizeProxyMap(entry)
			if m == nil {
				continue
			}
			if it, ok := proxyItemFromMap(m, "手动导入", fmt.Sprintf("manual:%d", idx)); ok {
				items = append(items, it)
			}
		}
		if len(items) > 0 {
			return items, nil
		}
	}

	return nil, errors.New("无法识别该节点内容（支持 socks5://、http://、trojan://、vless://、vmess://、hysteria2://、ss:// 或 Clash YAML）")
}

func parseShareLinkToClashItem(link string, idx int) (ClashProxyItem, error) {
	n, ok := parseShareLink(link)
	if !ok {
		return ClashProxyItem{}, errors.New("链接格式无效")
	}
	if n.Host == "" || n.Port <= 0 {
		return ClashProxyItem{}, errors.New("缺少主机或端口")
	}
	name := strings.TrimSpace(n.Name)
	if name == "" {
		name = fmt.Sprintf("%s-%s:%d", strings.ToUpper(n.Protocol), n.Host, n.Port)
	}

	raw := map[string]any{
		"name":   name,
		"server": n.Host,
		"port":   n.Port,
	}

	switch n.Protocol {
	case "socks5", "socks":
		raw["type"] = "socks5"
		raw["udp"] = true
		if n.Username != "" {
			raw["username"] = n.Username
		}
		if n.Password != "" {
			raw["password"] = n.Password
		}
	case "http", "https":
		raw["type"] = "http"
		if n.Protocol == "https" {
			raw["tls"] = true
		}
		if n.Username != "" {
			raw["username"] = n.Username
		}
		if n.Password != "" {
			raw["password"] = n.Password
		}
	case "trojan":
		u, err := url.Parse(link)
		if err != nil {
			return ClashProxyItem{}, err
		}
		q := u.Query()
		raw["type"] = "trojan"
		raw["password"] = n.Password
		raw["udp"] = true
		if sni := firstNonEmpty(q.Get("sni"), q.Get("peer")); sni != "" {
			raw["sni"] = sni
		}
		if fp := strings.TrimSpace(q.Get("fp")); fp != "" {
			raw["client-fingerprint"] = fp
		}
		if alpn := splitComma(q.Get("alpn")); len(alpn) > 0 {
			raw["alpn"] = alpn
		}
		if isTruthyParam(q.Get("allowInsecure")) || isTruthyParam(q.Get("insecure")) {
			raw["skip-cert-verify"] = true
		}
		applyURLTransportToClashMap(raw, q)
	case "vless":
		u, err := url.Parse(link)
		if err != nil {
			return ClashProxyItem{}, err
		}
		q := u.Query()
		raw["type"] = "vless"
		raw["uuid"] = n.Password
		raw["udp"] = true
		sec := strings.ToLower(strings.TrimSpace(q.Get("security")))
		if sec == "tls" || sec == "reality" {
			raw["tls"] = true
		}
		if sni := strings.TrimSpace(q.Get("sni")); sni != "" {
			raw["servername"] = sni
		}
		if fp := strings.TrimSpace(q.Get("fp")); fp != "" {
			raw["client-fingerprint"] = fp
		}
		if flow := strings.TrimSpace(q.Get("flow")); flow != "" {
			raw["flow"] = flow
		}
		if alpn := splitComma(q.Get("alpn")); len(alpn) > 0 {
			raw["alpn"] = alpn
		}
		if sec == "reality" {
			ro := map[string]any{}
			if pbk := strings.TrimSpace(q.Get("pbk")); pbk != "" {
				ro["public-key"] = pbk
			}
			if sid := strings.TrimSpace(q.Get("sid")); sid != "" {
				ro["short-id"] = sid
			}
			if len(ro) > 0 {
				raw["reality-opts"] = ro
			}
		} else if isTruthyParam(q.Get("allowInsecure")) || isTruthyParam(q.Get("insecure")) {
			raw["skip-cert-verify"] = true
		}
		applyURLTransportToClashMap(raw, q)
	case "vmess":
		raw["type"] = "vmess"
		raw["uuid"] = n.Password
		raw["alterId"] = 0
		raw["cipher"] = "auto"
		raw["udp"] = true
		if m, err := decodeVMessJSON(link); err == nil {
			if scy := strings.TrimSpace(anyString(m["scy"])); scy != "" {
				raw["cipher"] = scy
			}
			if aid := anyInt(m["aid"]); aid > 0 {
				raw["alterId"] = aid
			}
			if strings.EqualFold(anyString(m["tls"]), "tls") {
				raw["tls"] = true
			}
			if sni := firstNonEmpty(anyString(m["sni"]), anyString(m["host"])); sni != "" {
				raw["servername"] = sni
			}
			if fp := strings.TrimSpace(anyString(m["fp"])); fp != "" {
				raw["client-fingerprint"] = fp
			}
			if alpn := splitComma(anyString(m["alpn"])); len(alpn) > 0 {
				raw["alpn"] = alpn
			}
			netType := strings.ToLower(strings.TrimSpace(anyString(m["net"])))
			if netType == "ws" {
				raw["network"] = "ws"
				wsOpts := map[string]any{}
				if p := strings.TrimSpace(anyString(m["path"])); p != "" {
					wsOpts["path"] = p
				}
				if h := strings.TrimSpace(anyString(m["host"])); h != "" {
					wsOpts["headers"] = map[string]any{"Host": h}
				}
				if len(wsOpts) > 0 {
					raw["ws-opts"] = wsOpts
				}
			} else if netType == "grpc" {
				raw["network"] = "grpc"
				if p := strings.TrimSpace(anyString(m["path"])); p != "" {
					raw["grpc-opts"] = map[string]any{"grpc-service-name": p}
				}
			}
		}
	case "hysteria2", "hy2":
		u, err := url.Parse(link)
		if err != nil {
			return ClashProxyItem{}, err
		}
		q := u.Query()
		raw["type"] = "hysteria2"
		raw["password"] = n.Password
		if sni := strings.TrimSpace(q.Get("sni")); sni != "" {
			raw["sni"] = sni
		}
		if isTruthyParam(q.Get("insecure")) || isTruthyParam(q.Get("allowInsecure")) {
			raw["skip-cert-verify"] = true
		}
		if obfs := strings.TrimSpace(q.Get("obfs")); obfs != "" {
			raw["obfs"] = obfs
		}
		if obfsPw := strings.TrimSpace(q.Get("obfs-password")); obfsPw != "" {
			raw["obfs-password"] = obfsPw
		}
		if alpn := splitComma(q.Get("alpn")); len(alpn) > 0 {
			raw["alpn"] = alpn
		} else {
			raw["alpn"] = []string{"h3"}
		}
	case "ss":
		raw["type"] = "ss"
		raw["cipher"] = n.Username
		raw["password"] = n.Password
		raw["udp"] = true
	default:
		return ClashProxyItem{}, fmt.Errorf("暂不支持将 %s 链接转为 Clash 节点", strings.ToUpper(n.Protocol))
	}

	item, ok := proxyItemFromMap(raw, "手动导入", fmt.Sprintf("manual:%d", idx))
	if !ok {
		return ClashProxyItem{}, errors.New("节点缺少必填字段")
	}
	return item, nil
}

func applyURLTransportToClashMap(raw map[string]any, q url.Values) {
	netType := strings.ToLower(strings.TrimSpace(q.Get("type")))
	if netType == "" {
		netType = "tcp"
	}
	raw["network"] = netType
	switch netType {
	case "ws":
		wsOpts := map[string]any{}
		if p := strings.TrimSpace(q.Get("path")); p != "" {
			wsOpts["path"] = p
		}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			wsOpts["headers"] = map[string]any{"Host": h}
		}
		if len(wsOpts) > 0 {
			raw["ws-opts"] = wsOpts
		}
	case "grpc":
		grpcOpts := map[string]any{}
		if svc := firstNonEmpty(q.Get("serviceName"), q.Get("path")); svc != "" {
			grpcOpts["grpc-service-name"] = svc
		}
		if len(grpcOpts) > 0 {
			raw["grpc-opts"] = grpcOpts
		}
	}
}

func splitComma(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func isTruthyParam(v string) bool {
	return v == "1" || strings.EqualFold(strings.TrimSpace(v), "true")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

// ValidateChainConfig validates enabled rules before writing Script.js.
func ValidateChainConfig(cfg ChainConfig, mainMixedPort int) error {
	usedPorts := make(map[int]string)
	usedNames := make(map[string]bool)

	for _, r := range cfg.Rules {
		if !r.Enabled {
			continue
		}
		name := strings.TrimSpace(r.Name)
		if name == "" {
			return errors.New("存在已启用但未填写名称的规则")
		}
		if usedNames[name] {
			return fmt.Errorf("规则名称重复：%s（请修改为不同名称）", name)
		}
		usedNames[name] = true

		if r.Port < 1024 || r.Port > 65535 {
			return fmt.Errorf("规则「%s」的端口 %d 无效（需在 1024–65535 之间）", name, r.Port)
		}
		if mainMixedPort > 0 && r.Port == mainMixedPort {
			return fmt.Errorf("规则「%s」的端口 %d 与 Clash Verge 主端口冲突", name, r.Port)
		}
		if other, exists := usedPorts[r.Port]; exists {
			return fmt.Errorf("端口 %d 被「%s」和「%s」重复占用", r.Port, other, name)
		}
		usedPorts[r.Port] = name

		if len(r.Exits) == 0 {
			return fmt.Errorf("规则「%s」还没有配置落地出口节点", name)
		}
	}
	return nil
}

// formatChainProxyName formats a managed proxy name as "[<机场名称>] <原节点名称>"
// (falling back to ruleName when Source is empty/generic) while avoiding duplicates
// and never colliding with a subscription's bare proxy names.
func formatChainProxyName(ruleName string, item ClashProxyItem, used map[string]bool) string {
	baseName := strings.TrimSpace(item.Name)
	if baseName == "" {
		baseName = strings.TrimSpace(anyString(item.Raw["name"]))
	}
	if baseName == "" {
		baseName = fmt.Sprintf("%s-%s:%d", strings.ToUpper(item.Type), item.Server, item.Port)
	}

	src := strings.TrimSpace(item.Source)
	if src == "" || src == "当前生效配置" {
		src = ruleName
	}

	candidate := baseName
	if src != "" && !strings.HasPrefix(baseName, "["+src+"]") && !strings.HasPrefix(baseName, src+" · ") && !strings.HasPrefix(baseName, ruleName+"-") {
		candidate = fmt.Sprintf("[%s] %s", src, baseName)
	}

	if !used[candidate] {
		used[candidate] = true
		return candidate
	}
	for n := 2; ; n++ {
		next := fmt.Sprintf("%s #%d", candidate, n)
		if !used[next] {
			used[next] = true
			return next
		}
	}
}

// GenerateClashVergeScript helpers build proxies, groups, and listeners for each enabled rule.
func buildChainEntries(cfg ChainConfig) (proxies []map[string]any, groups []map[string]any, listeners []map[string]any) {
	proxies = make([]map[string]any, 0)
	groups = make([]map[string]any, 0)
	listeners = make([]map[string]any, 0)
	usedNames := make(map[string]bool)

	for _, r := range cfg.Rules {
		if !r.Enabled {
			continue
		}
		ruleName := strings.TrimSpace(r.Name)
		relayGroupName := ""

		if len(r.Relays) > 0 {
			relayGroupName = ruleName + "-中转组"
			relayNames := make([]string, 0, len(r.Relays))
			for _, rel := range r.Relays {
				p := cloneProxyMap(rel.Raw)
				pName := formatChainProxyName(ruleName, rel, usedNames)
				p["name"] = pName
				delete(p, "dialer-proxy")
				proxies = append(proxies, p)
				relayNames = append(relayNames, pName)
			}
			mode := normalizeRelayMode(r.RelayMode)
			grp := map[string]any{
				"name":    relayGroupName,
				"proxies": relayNames,
			}
			switch mode {
			case "select":
				grp["type"] = "select"
			case "url-test":
				grp["type"] = "url-test"
				grp["url"] = "https://cp.cloudflare.com/generate_204"
				grp["interval"] = 300
				grp["tolerance"] = 50
				grp["lazy"] = true
			case "load-balance-ch":
				grp["type"] = "load-balance"
				grp["strategy"] = "consistent-hashing"
				grp["url"] = "https://cp.cloudflare.com/generate_204"
				grp["interval"] = 300
				grp["lazy"] = true
			case "load-balance-rr":
				grp["type"] = "load-balance"
				grp["strategy"] = "round-robin"
				grp["url"] = "https://cp.cloudflare.com/generate_204"
				grp["interval"] = 300
				grp["lazy"] = true
			default:
				grp["type"] = "fallback"
				grp["url"] = "https://cp.cloudflare.com/generate_204"
				grp["interval"] = 600
				grp["lazy"] = true
			}
			groups = append(groups, grp)
		}

		exitGroupName := ruleName + "-出口"
		exitNames := make([]string, 0, len(r.Exits))
		for _, ex := range r.Exits {
			p := cloneProxyMap(ex.Raw)
			pName := formatChainProxyName(ruleName, ex, usedNames)
			p["name"] = pName
			if relayGroupName != "" {
				p["dialer-proxy"] = relayGroupName
			} else {
				delete(p, "dialer-proxy")
			}
			proxies = append(proxies, p)
			exitNames = append(exitNames, pName)
		}

		groups = append(groups, map[string]any{
			"name":    exitGroupName,
			"type":    "select",
			"proxies": exitNames,
		})

		listeners = append(listeners, map[string]any{
			"name":   fmt.Sprintf("static-ip-%d", r.Port),
			"type":   "mixed",
			"port":   r.Port,
			"listen": "127.0.0.1",
			"proxy":  exitGroupName,
		})
	}
	return proxies, groups, listeners
}

func mergeNamedMaps(existingRaw any, removeNames map[string]bool, additions []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(additions))
	seen := make(map[string]bool)
	if list, ok := existingRaw.([]any); ok {
		for _, entry := range list {
			m := normalizeProxyMap(entry)
			if m == nil {
				continue
			}
			name := strings.TrimSpace(anyString(m["name"]))
			if name != "" && removeNames[name] {
				continue
			}
			if name != "" {
				seen[name] = true
			}
			out = append(out, m)
		}
	}
	for _, add := range additions {
		name := strings.TrimSpace(anyString(add["name"]))
		if name != "" && seen[name] {
			continue
		}
		if name != "" {
			seen[name] = true
		}
		out = append(out, cloneProxyMap(add))
	}
	return out
}

func mergeListenerMaps(existingRaw any, removePorts map[int]bool, additions []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(additions))
	seen := make(map[int]bool)
	if list, ok := existingRaw.([]any); ok {
		for _, entry := range list {
			m := normalizeProxyMap(entry)
			if m == nil {
				continue
			}
			port := anyInt(m["port"])
			if port > 0 && removePorts[port] {
				continue
			}
			if port > 0 {
				seen[port] = true
			}
			out = append(out, m)
		}
	}
	for _, add := range additions {
		port := anyInt(add["port"])
		if port > 0 && seen[port] {
			continue
		}
		if port > 0 {
			seen[port] = true
		}
		out = append(out, cloneProxyMap(add))
	}
	return out
}

// GenerateClashVergeScript builds an engine-safe Clash Verge Rev global Script.js
// with embedded base64 JSON metadata for lossless round-trip editing.
// Global Script.js is required on Clash Verge Rev v2.x because v1.x append-proxies /
// append-proxy-groups keys in Merge.yaml are no longer processed by the renderer.
func GenerateClashVergeScript(cfg ChainConfig) (string, error) {
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	metaJSON, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	b64 := base64.StdEncoding.EncodeToString(metaJSON)

	extraProxies, extraGroups, extraListeners := buildChainEntries(cfg)

	proxiesJSON, err := json.MarshalIndent(extraProxies, "  ", "  ")
	if err != nil {
		return "", err
	}
	groupsJSON, err := json.MarshalIndent(extraGroups, "  ", "  ")
	if err != nil {
		return "", err
	}
	listenersJSON, err := json.MarshalIndent(extraListeners, "  ", "  ")
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	buf.WriteString("// Global Extend Script for Clash Verge Rev\n")
	buf.WriteString("// Generated by DonutSubTool (Static IP Chain Manager).\n")
	buf.WriteString(chainJSMarkerBegin + "\n")
	for i := 0; i < len(b64); i += 100 {
		end := i + 100
		if end > len(b64) {
			end = len(b64)
		}
		buf.WriteString("// " + b64[i:end] + "\n")
	}
	buf.WriteString(chainJSMarkerEnd + "\n\n")
	buf.WriteString("function main(config, profileName) {\n")
	buf.WriteString("  if (!config || typeof config !== \"object\") {\n")
	buf.WriteString("    config = {};\n")
	buf.WriteString("  }\n")
	buf.WriteString("  if (!Array.isArray(config.proxies)) {\n")
	buf.WriteString("    config.proxies = [];\n")
	buf.WriteString("  }\n")
	buf.WriteString("  if (!Array.isArray(config[\"proxy-groups\"])) {\n")
	buf.WriteString("    config[\"proxy-groups\"] = [];\n")
	buf.WriteString("  }\n")
	buf.WriteString("  if (!Array.isArray(config.listeners)) {\n")
	buf.WriteString("    config.listeners = [];\n")
	buf.WriteString("  }\n\n")
	buf.WriteString("  var extraProxies = ")
	buf.Write(proxiesJSON)
	buf.WriteString(";\n\n")
	buf.WriteString("  var extraGroups = ")
	buf.Write(groupsJSON)
	buf.WriteString(";\n\n")
	buf.WriteString("  var extraListeners = ")
	buf.Write(listenersJSON)
	buf.WriteString(";\n\n")
	buf.WriteString("  var existProxyNames = {};\n")
	buf.WriteString("  var i;\n")
	buf.WriteString("  for (i = 0; i < config.proxies.length; i++) {\n")
	buf.WriteString("    if (config.proxies[i] && config.proxies[i].name) {\n")
	buf.WriteString("      existProxyNames[config.proxies[i].name] = true;\n")
	buf.WriteString("    }\n")
	buf.WriteString("  }\n")
	buf.WriteString("  for (i = 0; i < extraProxies.length; i++) {\n")
	buf.WriteString("    if (!existProxyNames[extraProxies[i].name]) {\n")
	buf.WriteString("      config.proxies.push(extraProxies[i]);\n")
	buf.WriteString("    }\n")
	buf.WriteString("  }\n\n")
	buf.WriteString("  var existGroupNames = {};\n")
	buf.WriteString("  for (i = 0; i < config[\"proxy-groups\"].length; i++) {\n")
	buf.WriteString("    if (config[\"proxy-groups\"][i] && config[\"proxy-groups\"][i].name) {\n")
	buf.WriteString("      existGroupNames[config[\"proxy-groups\"][i].name] = true;\n")
	buf.WriteString("    }\n")
	buf.WriteString("  }\n")
	buf.WriteString("  for (i = 0; i < extraGroups.length; i++) {\n")
	buf.WriteString("    if (!existGroupNames[extraGroups[i].name]) {\n")
	buf.WriteString("      config[\"proxy-groups\"].push(extraGroups[i]);\n")
	buf.WriteString("    }\n")
	buf.WriteString("  }\n\n")
	buf.WriteString("  var existPorts = {};\n")
	buf.WriteString("  for (i = 0; i < config.listeners.length; i++) {\n")
	buf.WriteString("    if (config.listeners[i] && config.listeners[i].port) {\n")
	buf.WriteString("      existPorts[config.listeners[i].port] = true;\n")
	buf.WriteString("    }\n")
	buf.WriteString("  }\n")
	buf.WriteString("  for (i = 0; i < extraListeners.length; i++) {\n")
	buf.WriteString("    if (!existPorts[extraListeners[i].port]) {\n")
	buf.WriteString("      config.listeners.push(extraListeners[i]);\n")
	buf.WriteString("    }\n")
	buf.WriteString("  }\n\n")
	buf.WriteString("  return config;\n")
	buf.WriteString("}\n")

	return buf.String(), nil
}

func isDefaultClashVergeScript(src string) bool {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return true
	}
	compact := strings.ReplaceAll(trimmed, "\r\n", "\n")
	return strings.Contains(compact, "function main(config, profileName) {\n  return config;\n}") && len(compact) < 160
}

func stripManagedMergeYAML(existingYAML []byte) (string, bool) {
	src := string(existingYAML)
	if !strings.Contains(src, chainYAMLMarkerBegin) {
		return "", false
	}

	prevProxyNames := make(map[string]bool)
	prevGroupNames := make(map[string]bool)
	prevPorts := make(map[int]bool)
	if prevCfg, ok, decErr := extractChainConfigFromText(src, chainYAMLMarkerBegin, chainYAMLMarkerEnd, "#"); ok && decErr == nil {
		oldProxies, oldGroups, oldListeners := buildChainEntries(prevCfg)
		for _, p := range oldProxies {
			if n := strings.TrimSpace(anyString(p["name"])); n != "" {
				prevProxyNames[n] = true
			}
		}
		for _, g := range oldGroups {
			if n := strings.TrimSpace(anyString(g["name"])); n != "" {
				prevGroupNames[n] = true
			}
		}
		for _, l := range oldListeners {
			if port := anyInt(l["port"]); port > 0 {
				prevPorts[port] = true
			}
		}
	}

	var doc map[string]any
	var parsed map[string]any
	if err := yaml.Unmarshal(existingYAML, &parsed); err == nil && parsed != nil {
		if norm, ok := normalizeYAMLValue(parsed).(map[string]any); ok {
			doc = norm
		}
	}
	if doc == nil {
		doc = map[string]any{
			"profile": map[string]any{"store-selected": true},
		}
	}

	if kept := mergeNamedMaps(doc["append-proxies"], prevProxyNames, nil); len(kept) > 0 {
		doc["append-proxies"] = kept
	} else {
		delete(doc, "append-proxies")
	}
	if kept := mergeNamedMaps(doc["append-proxy-groups"], prevGroupNames, nil); len(kept) > 0 {
		doc["append-proxy-groups"] = kept
	} else {
		delete(doc, "append-proxy-groups")
	}
	if kept := mergeListenerMaps(doc["listeners"], prevPorts, nil); len(kept) > 0 {
		doc["listeners"] = kept
	} else {
		delete(doc, "listeners")
	}

	var yamlBuf bytes.Buffer
	enc := yaml.NewEncoder(&yamlBuf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return "", false
	}
	_ = enc.Close()

	return "# Profile Enhancement Merge Template for Clash Verge\n\n" + yamlBuf.String(), true
}

// SaveClashVergeScript validates cfg, backs up any custom non-default Script.js once,
// writes the generated global script atomically into <dir>/profiles/Script.js, and
// strips any legacy managed entries from profiles/Merge.yaml (preserving user fields).
func SaveClashVergeScript(dir string, cfg ChainConfig, mainMixedPort int) (scriptPath string, backedUp bool, cleanedLegacyMerge bool, err error) {
	if strings.TrimSpace(dir) == "" {
		return "", false, false, errors.New("未设置 Clash Verge 配置目录，请先点击「选择目录」")
	}
	if err := ValidateChainConfig(cfg, mainMixedPort); err != nil {
		return "", false, false, err
	}
	src, err := GenerateClashVergeScript(cfg)
	if err != nil {
		return "", false, false, err
	}
	profilesDir := filepath.Join(dir, "profiles")
	if err := os.MkdirAll(profilesDir, 0o755); err != nil {
		return "", false, false, fmt.Errorf("创建 profiles 目录失败：%w", err)
	}

	scriptPath = filepath.Join(profilesDir, "Script.js")
	bakPath := scriptPath + ".bak"
	if existing, readErr := os.ReadFile(scriptPath); readErr == nil {
		exStr := string(existing)
		if !strings.Contains(exStr, chainJSMarkerBegin) && !isDefaultClashVergeScript(exStr) && !fileExists(bakPath) {
			if writeBakErr := os.WriteFile(bakPath, existing, 0o600); writeBakErr == nil {
				backedUp = true
			}
		}
	}

	tmpPath := scriptPath + ".tmp"
	wrote := false
	if err := os.WriteFile(tmpPath, []byte(src), 0o600); err == nil {
		if renameErr := os.Rename(tmpPath, scriptPath); renameErr == nil {
			wrote = true
		} else {
			_ = os.Remove(tmpPath)
		}
	}
	if !wrote {
		if err := os.WriteFile(scriptPath, []byte(src), 0o600); err != nil {
			return "", backedUp, false, fmt.Errorf("写入 Script.js 失败：%w", err)
		}
	}

	// Clean up stale managed entries from Merge.yaml (never touching user-authored fields).
	mergePath := filepath.Join(profilesDir, "Merge.yaml")
	if mergeData, readErr := os.ReadFile(mergePath); readErr == nil {
		if cleanedYAML, ok := stripManagedMergeYAML(mergeData); ok {
			if writeErr := os.WriteFile(mergePath, []byte(cleanedYAML), 0o600); writeErr == nil {
				cleanedLegacyMerge = true
			}
		}
	}

	return scriptPath, backedUp, cleanedLegacyMerge, nil
}
