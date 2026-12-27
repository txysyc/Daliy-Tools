package donut

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestGenerateAndRoundTripChainScript(t *testing.T) {
	dir := t.TempDir()
	profilesDir := filepath.Join(dir, "profiles")
	if err := os.MkdirAll(profilesDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Custom user Script.js (should be backed up once to Script.js.bak).
	scriptPath := filepath.Join(profilesDir, "Script.js")
	origCustomJS := "// custom user script\nfunction main(config) { config.custom = true; return config; }\n"
	if err := os.WriteFile(scriptPath, []byte(origCustomJS), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := ChainConfig{
		Version: 1,
		Rules: []ChainRule{
			{
				ID:        "rule-1",
				Enabled:   true,
				Name:      "静态IP-美国",
				Port:      10001,
				RelayMode: "fallback",
				Relays: []ClashProxyItem{
					{
						ID:     "r1",
						Name:   "US Relay",
						Type:   "vless",
						Server: "relay.example.com",
						Port:   443,
						Raw: map[string]any{
							"name":   "US Relay",
							"type":   "vless",
							"server": "relay.example.com",
							"port":   443,
							"uuid":   "11111111-2222-3333-4444-555555555555",
							"tls":    true,
						},
					},
				},
				Exits: []ClashProxyItem{
					{
						ID:     "e1",
						Name:   "US Static",
						Type:   "socks5",
						Server: "203.0.113.10",
						Port:   1080,
						Raw: map[string]any{
							"name":     "US Static",
							"type":     "socks5",
							"server":   "203.0.113.10",
							"port":     1080,
							"username": "u",
							"password": "p",
						},
					},
				},
			},
			{
				ID:        "rule-2",
				Enabled:   false,
				Name:      "备用日本",
				Port:      17901,
				RelayMode: "select",
			},
		},
	}

	// Simulate a stale managed Merge.yaml containing both our entries and user fields.
	metaJSON, _ := json.Marshal(cfg)
	b64 := base64.StdEncoding.EncodeToString(metaJSON)
	mergePath := filepath.Join(profilesDir, "Merge.yaml")
	staleMerge := chainYAMLMarkerBegin + "\n# " + b64 + "\n" + chainYAMLMarkerEnd + "\n" + `profile:
  store-selected: true
dns:
  enable: true
append-proxies:
  - name: Custom-User-Proxy
    type: http
    server: 9.9.9.9
    port: 8080
  - name: "[静态IP-美国] US Relay"
    type: vless
    server: relay.example.com
    port: 443
append-proxy-groups:
  - name: 静态IP-美国-出口
    type: select
    proxies:
      - 静态IP-美国-出口1
listeners:
  - name: user-custom-listener
    type: mixed
    port: 18888
    listen: 127.0.0.1
    proxy: Custom-User-Proxy
  - name: static-ip-10001
    type: mixed
    port: 10001
    listen: 127.0.0.1
    proxy: 静态IP-美国-出口
`
	if err := os.WriteFile(mergePath, []byte(staleMerge), 0o600); err != nil {
		t.Fatal(err)
	}

	savedPath, backedUp, cleanedMerge, err := SaveClashVergeScript(dir, cfg, 7900)
	if err != nil {
		t.Fatalf("SaveClashVergeScript failed: %v", err)
	}
	if savedPath != scriptPath || !backedUp || !cleanedMerge {
		t.Fatalf("unexpected save result: path=%q backedUp=%t cleanedMerge=%t", savedPath, backedUp, cleanedMerge)
	}
	bakData, err := os.ReadFile(scriptPath + ".bak")
	if err != nil || string(bakData) != origCustomJS {
		t.Fatalf("backup mismatch: err=%v got=%q", err, string(bakData))
	}

	// Verify Merge.yaml cleaned of managed entries while preserving user fields.
	mergeAfter, err := os.ReadFile(mergePath)
	if err != nil {
		t.Fatal(err)
	}
	mergeStr := string(mergeAfter)
	if strings.Contains(mergeStr, chainYAMLMarkerBegin) || strings.Contains(mergeStr, "[静态IP-美国] US Relay") || strings.Contains(mergeStr, "10001") {
		t.Errorf("expected stale managed entries removed from Merge.yaml:\n%s", mergeStr)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(mergeAfter, &doc); err != nil {
		t.Fatalf("cleaned Merge.yaml invalid YAML: %v", err)
	}
	if prof := anyMap(doc["profile"]); !anyBool(prof["store-selected"]) {
		t.Errorf("expected profile.store-selected preserved, got %v", doc["profile"])
	}
	if dns := anyMap(doc["dns"]); !anyBool(dns["enable"]) {
		t.Errorf("expected dns.enable preserved, got %v", doc["dns"])
	}
	if list, _ := doc["append-proxies"].([]any); len(list) != 1 {
		t.Errorf("expected 1 custom append-proxy preserved, got %d (%v)", len(list), list)
	}
	if _, has := doc["append-proxy-groups"]; has {
		t.Errorf("expected empty append-proxy-groups deleted, got %v", doc["append-proxy-groups"])
	}
	if list, _ := doc["listeners"].([]any); len(list) != 1 {
		t.Errorf("expected 1 custom listener preserved, got %d (%v)", len(list), list)
	}

	srcBytes, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	src := string(srcBytes)
	if strings.Contains(src, "?.") || strings.Contains(src, "??") {
		t.Errorf("generated Script.js must not use optional chaining or nullish coalescing")
	}

	loaded, found, err := LoadChainConfig(dir)
	if err != nil || !found {
		t.Fatalf("LoadChainConfig failed: found=%t err=%v", found, err)
	}
	if len(loaded.Rules) != 2 || loaded.Rules[0].Port != 10001 || loaded.Rules[1].Enabled {
		t.Fatalf("round-trip mismatch: %+v", loaded.Rules)
	}

	// Verify runtime behavior & idempotency in Node if available.
	if nodeBin, err := exec.LookPath("node"); err == nil {
		jsCheck := `const fs=require('fs'),vm=require('vm');` +
			`const src=fs.readFileSync(process.argv[1],'utf8');` +
			`const ctx={}; vm.runInNewContext(src,ctx);` +
			`const c1=ctx.main({},'sub1'); const c2=ctx.main(c1,'sub2');` +
			`if(c2.proxies.length!==2) throw new Error('proxies='+c2.proxies.length);` +
			`if(c2['proxy-groups'].length!==2) throw new Error('groups='+c2['proxy-groups'].length);` +
			`if(c2.listeners.length!==1 || c2.listeners[0].port!==10001) throw new Error('listeners');` +
			`const ex=c2.proxies.find(p=>p.name==='[静态IP-美国] US Static');` +
			`if(!ex || ex['dialer-proxy']!=='静态IP-美国-中转组') throw new Error('dialer');`
		cmd := exec.Command(nodeBin, "-e", jsCheck, scriptPath)
		if out, runErr := cmd.CombinedOutput(); runErr != nil {
			t.Fatalf("node runtime check failed: %v\n%s", runErr, string(out))
		}
	}
}

func TestMergeMigrationAndCustomMergePreserved(t *testing.T) {
	// 1. LoadChainConfig falls back to Merge.yaml marker when Script.js has no marker.
	dir1 := t.TempDir()
	p1 := filepath.Join(dir1, "profiles")
	_ = os.MkdirAll(p1, 0o755)
	rawJSON := `{"version":1,"rules":[{"id":"r1","enabled":true,"name":"静态IP-迁移","port":10001,"relay_mode":"fallback","relays":[],"exits":[{"name":"E1","type":"socks5","server":"1.2.3.4","port":1080,"raw":{"name":"E1","type":"socks5","server":"1.2.3.4","port":1080}}]}]}`
	b64 := base64.StdEncoding.EncodeToString([]byte(rawJSON))
	_ = os.WriteFile(filepath.Join(p1, "Merge.yaml"), []byte(
		chainYAMLMarkerBegin+"\n# "+b64+"\n"+chainYAMLMarkerEnd+"\nprofile:\n  store-selected: true\n",
	), 0o600)
	loaded, found, err := LoadChainConfig(dir1)
	if err != nil || !found || len(loaded.Rules) != 1 || loaded.Rules[0].Port != 10001 || loaded.Rules[0].Name != "静态IP-迁移" {
		t.Fatalf("merge migration failed: found=%t err=%v rules=%+v", found, err, loaded.Rules)
	}

	// 2. Custom user Merge.yaml without our marker must NEVER be touched.
	dir2 := t.TempDir()
	p2 := filepath.Join(dir2, "profiles")
	_ = os.MkdirAll(p2, 0o755)
	customMerge := "profile:\n  store-selected: true\ndns:\n  enable: true\n"
	_ = os.WriteFile(filepath.Join(p2, "Merge.yaml"), []byte(customMerge), 0o600)
	_, _, cleaned, err := SaveClashVergeScript(dir2, loaded, 7900)
	if err != nil || cleaned {
		t.Fatalf("expected custom Merge.yaml untouched: cleaned=%t err=%v", cleaned, err)
	}
	afterMerge, _ := os.ReadFile(filepath.Join(p2, "Merge.yaml"))
	if string(afterMerge) != customMerge {
		t.Errorf("custom Merge.yaml was modified: %q", string(afterMerge))
	}
}

func TestBootstrapFromClashVergeYAML(t *testing.T) {
	dir := t.TempDir()
	sample := `mixed-port: 7900
proxies:
  - name: 静态IP-中转1
    type: vless
    server: r1.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
  - name: 静态IP-美国-443
    type: trojan
    server: 15.204.89.179
    port: 443
    password: secret
    dialer-proxy: 静态IP-中转组
proxy-groups:
  - name: 静态IP-中转组
    type: fallback
    proxies:
      - 静态IP-中转1
  - name: 静态IP-美国出口
    type: select
    proxies:
      - 静态IP-美国-443
listeners:
  - name: us-static-ip
    type: mixed
    port: 17900
    listen: 127.0.0.1
    proxy: 静态IP-美国出口
`
	if err := os.WriteFile(filepath.Join(dir, "clash-verge.yaml"), []byte(sample), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, found, err := LoadChainConfig(dir)
	if err != nil || !found || len(cfg.Rules) != 1 {
		t.Fatalf("bootstrap failed: found=%t err=%v rules=%+v", found, err, cfg.Rules)
	}
	r := cfg.Rules[0]
	if r.Name != "静态IP-美国" {
		t.Errorf("expected trimmed rule name 静态IP-美国, got %q", r.Name)
	}
	if r.Port != 17900 || len(r.Relays) != 1 || len(r.Exits) != 1 || r.RelayMode != "fallback" {
		t.Fatalf("unexpected bootstrapped rule: %+v", r)
	}
	if _, has := r.Exits[0].Raw["dialer-proxy"]; has {
		t.Errorf("expected dialer-proxy stripped from bootstrapped exit Raw")
	}
}

func TestParseClashProxyInput(t *testing.T) {
	cases := []struct {
		name     string
		in       string
		wantType string
		wantName string
	}{
		{"socks5", "socks5://user:pass@1.2.3.4:1080#US-Static", "socks5", "US-Static"},
		{"trojan", "trojan://pw@t.example.com:443?sni=t.example.com&type=ws&path=%2Fws#T1", "trojan", "T1"},
		{"vless-reality", "vless://11111111-2222-3333-4444-555555555555@v.example.com:443?security=reality&sni=apple.com&pbk=PK&sid=AA#V1", "vless", "V1"},
		{"hysteria2", "hysteria2://pw@h.example.com:8443?sni=cf.com&obfs=salamander&obfs-password=salt#H1", "hysteria2", "H1"},
		{"yaml-mapping", "name: Y1\ntype: http\nserver: 1.2.3.4\nport: 8080", "http", "Y1"},
		{"yaml-list", "- name: Y2\n  type: socks5\n  server: 1.2.3.5\n  port: 1080", "socks5", "Y2"},
	}
	for _, tc := range cases {
		items, err := ParseClashProxyInput(tc.in)
		if err != nil || len(items) != 1 {
			t.Fatalf("%s: err=%v items=%+v", tc.name, err, items)
		}
		if items[0].Type != tc.wantType || items[0].Name != tc.wantName {
			t.Errorf("%s: got type=%q name=%q, want %q/%q", tc.name, items[0].Type, items[0].Name, tc.wantType, tc.wantName)
		}
	}
}

func TestValidateChainConfig(t *testing.T) {
	exit := ClashProxyItem{Name: "E1", Type: "socks5", Server: "1.2.3.4", Port: 1080}

	// Valid direct rule (0 relays).
	if err := ValidateChainConfig(ChainConfig{Rules: []ChainRule{
		{ID: "1", Enabled: true, Name: "Direct", Port: 17900, Exits: []ClashProxyItem{exit}},
	}}, 7900); err != nil {
		t.Errorf("expected valid direct rule, got %v", err)
	}

	// Main mixed-port collision.
	if err := ValidateChainConfig(ChainConfig{Rules: []ChainRule{
		{ID: "1", Enabled: true, Name: "Bad", Port: 7900, Exits: []ClashProxyItem{exit}},
	}}, 7900); err == nil {
		t.Errorf("expected error for main mixed-port collision")
	}

	// Duplicate port.
	if err := ValidateChainConfig(ChainConfig{Rules: []ChainRule{
		{ID: "1", Enabled: true, Name: "A", Port: 17900, Exits: []ClashProxyItem{exit}},
		{ID: "2", Enabled: true, Name: "B", Port: 17900, Exits: []ClashProxyItem{exit}},
	}}, 7900); err == nil {
		t.Errorf("expected error for duplicate port")
	}

	// Missing exits.
	if err := ValidateChainConfig(ChainConfig{Rules: []ChainRule{
		{ID: "1", Enabled: true, Name: "Empty", Port: 17900},
	}}, 7900); err == nil {
		t.Errorf("expected error for empty exits")
	}
}

func TestProxyMatchKey(t *testing.T) {
	a := ClashProxyItem{
		Name:   "🇺🇸美国圣何塞01 | 三网推荐",
		Type:   "vless",
		Server: "pq.us01.yydjc.top",
		Port:   443,
		Raw: map[string]any{
			"servername": "updates.cdn-apple.com",
		},
	}
	b := ClashProxyItem{
		Name:   "静态IP-中转1",
		Type:   "vless",
		Server: "PQ.US01.YYDJC.TOP",
		Port:   443,
		Raw: map[string]any{
			"sni": "updates.cdn-apple.com",
		},
	}
	if proxyMatchKey(a) != proxyMatchKey(b) {
		t.Errorf("expected renamed identical node to match: %q vs %q", proxyMatchKey(a), proxyMatchKey(b))
	}

	ws1 := ClashProxyItem{
		Name:   "CDN-A",
		Type:   "vless",
		Server: "cdn.example.com",
		Port:   443,
		Raw:    map[string]any{"ws-opts": map[string]any{"path": "/a", "headers": map[string]any{"Host": "a.example.com"}}},
	}
	ws2 := ClashProxyItem{
		Name:   "CDN-B",
		Type:   "vless",
		Server: "cdn.example.com",
		Port:   443,
		Raw:    map[string]any{"ws-opts": map[string]any{"path": "/b", "headers": map[string]any{"Host": "b.example.com"}}},
	}
	if proxyMatchKey(ws1) == proxyMatchKey(ws2) {
		t.Errorf("expected shared CDN nodes with different ws path/host not to collide: %q", proxyMatchKey(ws1))
	}
}

func TestRelayModesScriptGeneration(t *testing.T) {
	relay := ClashProxyItem{
		ID:     "r1",
		Name:   "R1",
		Type:   "vless",
		Server: "r1.example.com",
		Port:   443,
		Raw:    map[string]any{"name": "R1", "type": "vless", "server": "r1.example.com", "port": 443, "uuid": "11111111-2222-3333-4444-555555555555"},
	}
	exit := ClashProxyItem{
		ID:     "e1",
		Name:   "E1",
		Type:   "socks5",
		Server: "203.0.113.10",
		Port:   1080,
		Raw:    map[string]any{"name": "E1", "type": "socks5", "server": "203.0.113.10", "port": 1080},
	}

	cases := []struct {
		mode     string
		contains []string
	}{
		{"fallback", []string{`"type": "fallback"`, `"interval": 600`}},
		{"url-test", []string{`"type": "url-test"`, `"tolerance": 50`, `"interval": 300`}},
		{"select", []string{`"type": "select"`}},
		{"load-balance-ch", []string{`"type": "load-balance"`, `"strategy": "consistent-hashing"`}},
		{"load-balance-rr", []string{`"type": "load-balance"`, `"strategy": "round-robin"`}},
	}

	for _, tc := range cases {
		dir := t.TempDir()
		cfg := ChainConfig{
			Version: 1,
			Rules: []ChainRule{
				{
					ID:        "rule-1",
					Enabled:   true,
					Name:      "静态IP",
					Port:      10001,
					RelayMode: tc.mode,
					Relays:    []ClashProxyItem{relay},
					Exits:     []ClashProxyItem{exit},
				},
			},
		}
		scriptPath, _, _, err := SaveClashVergeScript(dir, cfg, 7900)
		if err != nil {
			t.Fatalf("mode %s SaveClashVergeScript failed: %v", tc.mode, err)
		}
		raw, err := os.ReadFile(scriptPath)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		for _, want := range tc.contains {
			if !strings.Contains(src, want) {
				t.Errorf("mode %s missing %s in generated Script.js", tc.mode, want)
			}
		}
		loaded, found, err := LoadChainConfig(dir)
		if err != nil || !found || len(loaded.Rules) != 1 || loaded.Rules[0].RelayMode != tc.mode {
			t.Errorf("mode %s round-trip failed: found=%t err=%v got=%+v", tc.mode, found, err, loaded.Rules)
		}
	}
}

func TestFormatChainProxyNameAndActiveSource(t *testing.T) {
	used := make(map[string]bool)
	n1 := formatChainProxyName("静态IP-美国", ClashProxyItem{Name: "香港HK-HY2", Source: "魔戒.net", Type: "hysteria2", Server: "hk.example.com", Port: 443}, used)
	if n1 != "[魔戒.net] 香港HK-HY2" {
		t.Errorf("n1 = %q, want [魔戒.net] 香港HK-HY2", n1)
	}
	// Duplicate node across rules should get a unique suffix.
	n2 := formatChainProxyName("静态IP-备用", ClashProxyItem{Name: "香港HK-HY2", Source: "魔戒.net", Type: "hysteria2", Server: "hk.example.com", Port: 443}, used)
	if n2 != "[魔戒.net] 香港HK-HY2 #2" {
		t.Errorf("n2 = %q, want [魔戒.net] 香港HK-HY2 #2", n2)
	}
	// Already prefixed should not be double-prefixed.
	n3 := formatChainProxyName("静态IP-美国", ClashProxyItem{Name: "[家宽链式代理] JP01", Source: "家宽链式代理", Type: "vless", Server: "jp.example.com", Port: 443}, used)
	if n3 != "[家宽链式代理] JP01" {
		t.Errorf("n3 = %q, want [家宽链式代理] JP01", n3)
	}

	// LoadClashVergeSources should resolve active profile name from profiles.yaml current UID.
	dir := t.TempDir()
	profilesDir := filepath.Join(dir, "profiles")
	if err := os.MkdirAll(profilesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	profilesYAML := `current: sub1
items:
  - uid: sub1
    type: remote
    name: 家宽链式代理
    file: sub1.yaml
`
	clashYAML := `mixed-port: 7900
proxies:
  - name: JP01
    type: vless
    server: jp.example.com
    port: 443
`
	_ = os.WriteFile(filepath.Join(dir, "profiles.yaml"), []byte(profilesYAML), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "clash-verge.yaml"), []byte(clashYAML), 0o600)
	_ = os.WriteFile(filepath.Join(profilesDir, "sub1.yaml"), []byte(clashYAML), 0o600)

	sources, mp, err := LoadClashVergeSources(dir)
	if err != nil || mp != 7900 || len(sources) < 1 {
		t.Fatalf("LoadClashVergeSources failed: mp=%d len=%d err=%v", mp, len(sources), err)
	}
	if sources[0].Proxies[0].Source != "家宽链式代理" {
		t.Errorf("active proxy Source = %q, want 家宽链式代理", sources[0].Proxies[0].Source)
	}
}
