package donut

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestParseClashYAML(t *testing.T) {
	yamlText := `
proxies:
  - name: "HK01 0.20x"
    type: trojan
    server: hk01.example.com
    port: 443
    password: "pass word"
    sni: hk.cdn.example.com
    skip-cert-verify: true
    flow: xtls-rprx-vision
    network: ws
    ws-opts:
      path: /ws
      headers:
        Host: ws.example.com
  - name: "US VLESS"
    type: vless
    server: us.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    tls: true
    servername: www.microsoft.com
    client-fingerprint: chrome
    flow: xtls-rprx-vision
    reality-opts:
      public-key: abcdef123456
      short-id: 0123abcd
  - name: "JP VMess"
    type: vmess
    server: jp.example.com
    port: 443
    uuid: aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee
    alterId: 0
    cipher: auto
    tls: true
    network: ws
    ws-opts:
      path: /vm
      headers:
        Host: jp-ws.example.com
  - name: "SG Hy2"
    type: hysteria2
    server: sg.example.com
    port: 443
    ports: 20000-30000
    password: hy2pw
    sni: sg.example.com
    obfs: salamander
    obfs-password: obfspw
  - name: "DE SS"
    type: ss
    server: de.example.com
    port: 8388
    cipher: aes-256-gcm
    password: sspass
  - name: "Unsupported TUIC"
    type: tuic
    server: uk.example.com
    port: 443
`
	nodes, format, err := ParseInput(yamlText)
	if err != nil {
		t.Fatalf("ParseInput error: %v", err)
	}
	if format != "Clash YAML" {
		t.Errorf("format = %q, want Clash YAML", format)
	}
	if len(nodes) != 6 {
		t.Fatalf("len(nodes) = %d, want 6", len(nodes))
	}

	// Trojan: flow must be stripped for Donut compatibility.
	trojan := nodes[0]
	if !trojan.DonutReady || !trojan.LinkImport {
		t.Errorf("trojan flags unexpected: %+v", trojan)
	}
	if strings.Contains(trojan.ShareLink, "flow=") {
		t.Errorf("trojan share link must not include flow: %s", trojan.ShareLink)
	}
	u, err := url.Parse(trojan.ShareLink)
	if err != nil {
		t.Fatalf("invalid trojan URI: %v", err)
	}
	if u.Query().Get("sni") != "hk.cdn.example.com" || u.Query().Get("path") != "/ws" || u.Query().Get("host") != "ws.example.com" {
		t.Errorf("trojan query mismatch: %s", u.RawQuery)
	}

	// VLESS Reality
	vless := nodes[1]
	vu, _ := url.Parse(vless.ShareLink)
	if vu.Query().Get("security") != "reality" || vu.Query().Get("pbk") != "abcdef123456" || vu.Query().Get("sid") != "0123abcd" || vu.Query().Get("flow") != "xtls-rprx-vision" {
		t.Errorf("vless query mismatch: %s", vu.RawQuery)
	}

	// VMess JSON
	vmess := nodes[2]
	if !strings.HasPrefix(vmess.ShareLink, "vmess://") {
		t.Errorf("vmess link missing prefix: %s", vmess.ShareLink)
	}
	rawJSON, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(vmess.ShareLink, "vmess://"))
	if err != nil {
		t.Fatalf("vmess base64 invalid: %v", err)
	}
	var vm map[string]any
	if err := json.Unmarshal(rawJSON, &vm); err != nil {
		t.Fatalf("vmess JSON invalid: %v", err)
	}
	if vm["ps"] != "JP VMess" || vm["path"] != "/vm" || vm["host"] != "jp-ws.example.com" || vm["tls"] != "tls" {
		t.Errorf("vmess payload mismatch: %+v", vm)
	}

	// Hysteria2 warns on ports hopping
	hy2 := nodes[3]
	if !strings.Contains(hy2.Note, "端口跳跃") {
		t.Errorf("hy2 expected port hopping note, got %q", hy2.Note)
	}

	// SS requires JSON export
	ss := nodes[4]
	if !ss.DonutReady || ss.LinkImport || ss.Username != "aes-256-gcm" || ss.Password != "sspass" {
		t.Errorf("ss unexpected: %+v", ss)
	}

	// TUIC unsupported
	tuic := nodes[5]
	if tuic.DonutReady || tuic.LinkImport {
		t.Errorf("tuic should be unsupported: %+v", tuic)
	}

	// Export TXT omits SS and TUIC
	txt, txtCount := ExportShareLinks(nodes)
	if txtCount != 4 {
		t.Errorf("ExportShareLinks count=%d, want 4", txtCount)
	}
	for _, line := range strings.Split(txt, "\n") {
		if strings.HasPrefix(line, "ss://") || strings.HasPrefix(line, "tuic://") {
			t.Errorf("ExportShareLinks should omit ss/tuic line: %q", line)
		}
	}

	// Export Donut JSON includes SS and preserves names
	jsonBytes, jsonCount, err := ExportDonutJSON(nodes)
	if err != nil {
		t.Fatalf("ExportDonutJSON error: %v", err)
	}
	if jsonCount != 5 {
		t.Errorf("jsonCount = %d, want 5", jsonCount)
	}
	var exp DonutExportData
	if err := json.Unmarshal(jsonBytes, &exp); err != nil {
		t.Fatalf("unmarshal export JSON: %v", err)
	}
	if exp.Proxies[4].Type != "ss" || exp.Proxies[4].Username != "aes-256-gcm" || exp.Proxies[4].Password != "sspass" {
		t.Errorf("exported SS mismatch: %+v", exp.Proxies[4])
	}
	if exp.Proxies[0].Name != "HK01 0.20x" || exp.Proxies[0].VlessURI == "" {
		t.Errorf("exported Trojan mismatch: %+v", exp.Proxies[0])
	}
}

func TestParseBase64Subscription(t *testing.T) {
	lines := strings.Join([]string{
		"trojan://secret1@hk1.example.com:443?sni=hk1.example.com&flow=xtls-rprx-vision#HK%2001",
		"ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:mypw")) + "@jp1.example.com:8388#JP%20SS",
		"anytls://token@us1.example.com:443#US%20AnyTLS",
	}, "\n")
	encoded := base64.RawStdEncoding.EncodeToString([]byte(lines)) // unpadded base64

	nodes, format, err := ParseInput(encoded)
	if err != nil {
		t.Fatalf("ParseInput error: %v", err)
	}
	if format != "Base64 订阅" {
		t.Errorf("format = %q, want Base64 订阅", format)
	}
	if len(nodes) != 3 {
		t.Fatalf("len(nodes) = %d, want 3", len(nodes))
	}
	if strings.Contains(nodes[0].ShareLink, "flow=") {
		t.Errorf("trojan flow should be stripped: %s", nodes[0].ShareLink)
	}
	if nodes[0].Name != "HK 01" {
		t.Errorf("nodes[0].Name = %q, want HK 01", nodes[0].Name)
	}
	if nodes[1].Username != "aes-256-gcm" || nodes[1].Password != "mypw" || nodes[1].Name != "JP SS" {
		t.Errorf("ss parse mismatch: %+v", nodes[1])
	}
	if nodes[2].DonutReady {
		t.Errorf("anytls should be unsupported")
	}
}
