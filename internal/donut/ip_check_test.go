package donut

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ensureTestGeoIP(t *testing.T) {
	t.Helper()
	if GetLocalGeoIP().Ready() {
		return
	}
	for _, cand := range []string{"geoip", filepath.Join("..", "..", "geoip"), DefaultGeoIPDir()} {
		if st, err := os.Stat(filepath.Join(cand, "GeoLite2-City.mmdb")); err == nil && !st.IsDir() {
			if ReloadLocalGeoIP(cand).Ready() {
				return
			}
		}
	}
	t.Skip("local GeoLite2 mmdb files not found")
}

func TestBuildXrayConfigProtocols(t *testing.T) {
	// 1. Trojan with pcs
	trojan := Node{
		Name:       "US02",
		Protocol:   "trojan",
		Host:       "n.example.com",
		Port:       12032,
		Password:   "pw",
		ShareLink:  "trojan://pw@n.example.com:12032?security=tls&sni=fake.example.com&pcs=502766b0e6ea5cbffdbb68fcffef53bb8ae89dd8606d097b09399467427361f8&type=tcp#US02",
		DonutReady: true,
		LinkImport: true,
	}
	cfg, err := BuildXrayConfig(trojan, 10800)
	if err != nil {
		t.Fatalf("trojan BuildXrayConfig: %v", err)
	}
	raw, _ := json.Marshal(cfg)
	if !strings.Contains(string(raw), `"pinnedPeerCertSha256":"502766b0e6ea5cbffdbb68fcffef53bb8ae89dd8606d097b09399467427361f8"`) {
		t.Errorf("trojan config missing pcs pin: %s", raw)
	}

	// 2. VMess JSON with pcs
	vmJSON, _ := json.Marshal(map[string]any{
		"v": "2", "ps": "VM", "add": "vm.example.com", "port": "443",
		"id": "11111111-2222-3333-4444-555555555555", "net": "ws",
		"host": "ws.example.com", "path": "/v", "tls": "tls", "sni": "sni.example.com",
		"pcs": "ab:cd",
	})
	vmess := Node{
		Name:       "VM",
		Protocol:   "vmess",
		Host:       "vm.example.com",
		Port:       443,
		ShareLink:  "vmess://" + base64.StdEncoding.EncodeToString(vmJSON),
		DonutReady: true,
		LinkImport: true,
	}
	vmCfg, err := BuildXrayConfig(vmess, 10801)
	if err != nil {
		t.Fatalf("vmess BuildXrayConfig: %v", err)
	}
	vmRaw, _ := json.Marshal(vmCfg)
	if !strings.Contains(string(vmRaw), `"pinnedPeerCertSha256":"abcd"`) || !strings.Contains(string(vmRaw), `"wsSettings"`) {
		t.Errorf("vmess config unexpected: %s", vmRaw)
	}

	// 3. Shadowsocks
	ss := Node{
		Name:       "SS",
		Protocol:   "ss",
		Host:       "ss.example.com",
		Port:       8388,
		Username:   "aes-256-gcm",
		Password:   "secret",
		DonutReady: true,
	}
	ssCfg, err := BuildXrayConfig(ss, 10802)
	if err != nil {
		t.Fatalf("ss BuildXrayConfig: %v", err)
	}
	ssRaw, _ := json.Marshal(ssCfg)
	if !strings.Contains(string(ssRaw), `"protocol":"shadowsocks"`) || !strings.Contains(string(ssRaw), `"method":"aes-256-gcm"`) {
		t.Errorf("ss config unexpected: %s", ssRaw)
	}

	// 4. Raw HTTP header uses Xray 26.x rawSettings, and IP literal is omitted from SNI.
	ipNode := Node{
		Name:       "IPHost",
		Protocol:   "trojan",
		Host:       "1.2.3.4",
		Port:       443,
		Password:   "pw",
		ShareLink:  "trojan://pw@1.2.3.4:443?security=tls&type=tcp&headerType=http&path=%2Ftest#IPHost",
		DonutReady: true,
		LinkImport: true,
	}
	ipCfg, err := BuildXrayConfig(ipNode, 10803)
	if err != nil {
		t.Fatalf("ipNode BuildXrayConfig: %v", err)
	}
	ipRaw, _ := json.Marshal(ipCfg)
	if !strings.Contains(string(ipRaw), `"rawSettings"`) || strings.Contains(string(ipRaw), `"tcpSettings"`) {
		t.Errorf("expected rawSettings instead of tcpSettings: %s", ipRaw)
	}
	if strings.Contains(string(ipRaw), `"serverName":"1.2.3.4"`) {
		t.Errorf("IP literal must not be set as TLS serverName: %s", ipRaw)
	}
}

func TestParseCloudflareTraceAndRDAPHelpers(t *testing.T) {
	trace := "fl=619f87\nh=1.1.1.1\nip=38.92.26.69\ncolo=LAX\nloc=US\nwarp=off\n"
	ev, ok := parseCloudflareTrace(trace)
	if !ok || ev.IP != "38.92.26.69" || ev.CFCountry != "US" || ev.CFColo != "LAX" || ev.CFWarp != "off" {
		t.Fatalf("unexpected trace parse: %+v ok=%t", ev, ok)
	}

	// IPv6 RDAP URL must NOT percent-encode colons.
	rdapURL, err := rdapRequestURL("2606:4700:4700::1111")
	if err != nil || rdapURL != "https://rdap.org/ip/2606:4700:4700::1111" {
		t.Errorf("rdapRequestURL = %q, err=%v", rdapURL, err)
	}

	// NIR RIR mapping.
	jpURL, _ := url.Parse("https://rdap.nic.ad.jp/ip/1.0.0.1")
	if got := inferRIRFromURL(jpURL); got != "APNIC" {
		t.Errorf("inferRIRFromURL(nic.ad.jp) = %q, want APNIC", got)
	}
	brURL, _ := url.Parse("https://rdap.registro.br/ip/200.0.0.1")
	if got := inferRIRFromURL(brURL); got != "LACNIC" {
		t.Errorf("inferRIRFromURL(registro.br) = %q, want LACNIC", got)
	}

	// ARIN vCard country extraction + CIDR range caching.
	arinBody := []byte(`{
		"name": "COMCAST-7922",
		"handle": "NET-73-0-0-0-1",
		"startAddress": "73.0.0.0",
		"endAddress": "73.127.255.255",
		"entities": [{
			"vcardArray": ["vcard", [
				["adr", {}, "text", ["", "", "1701 JFK Blvd", "Philadelphia", "PA", "19103", "US"]]
			]]
		}]
	}`)
	arinURL, _ := url.Parse("https://rdap.arin.net/registry/ip/73.15.22.10")
	entry := parseRDAPBody(arinBody, arinURL)
	if !entry.ok || entry.country != "US" || entry.rir != "ARIN" {
		t.Fatalf("ARIN parse unexpected: %+v", entry)
	}
	storeRDAPCache(entry)
	if cached, hit := lookupRDAPCache("73.50.1.9"); !hit || cached.name != "COMCAST-7922" {
		t.Errorf("RDAP range cache miss for 73.50.1.9: hit=%t %+v", hit, cached)
	}
	if _, hit := lookupRDAPCache("73.200.1.9"); hit {
		t.Errorf("RDAP range cache falsely hit outside endAddress")
	}
}

func TestSocks4GracefulErrorAndLabels(t *testing.T) {
	s4 := Node{Protocol: "socks4", Host: "1.2.3.4", Port: 1080, DonutReady: true}
	res := CheckNodeIP(context.Background(), "", s4, false, false)
	if res.OK || !strings.Contains(res.Error, "SOCKS4") {
		t.Errorf("socks4 expected graceful error, got %+v", res)
	}

	r1 := IPCheckResult{OK: true, IP: "38.92.26.69", Code: "US", City: "德雷珀", ISP: "FiberState, LLC", ASN: "AS26042", Timezone: "America/Denver", LatencyMs: 185, Grade: "A", Score: 78, Category: "住宅宽带"}
	if !r1.IsNonHosting() || r1.TypeTag() != "住宅宽带" {
		t.Errorf("r1 unexpected: %+v", r1)
	}
	if got := r1.ShortBadge(); got != "US · A(78) · 住宅宽带 · 185ms" {
		t.Errorf("ShortBadge = %q", got)
	}
	r2 := IPCheckResult{OK: true, Hosting: true, Proxy: true, Category: "代理/VPN"}
	if r2.IsNonHosting() || r2.TypeTag() != "代理/VPN" {
		t.Errorf("r2 unexpected: %+v", r2)
	}
}

func TestNormalizeWindowsProxyServer(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"127.0.0.1:7900", "http://127.0.0.1:7900"},
		{"http://127.0.0.1:7900", "http://127.0.0.1:7900"},
		{"http=127.0.0.1:7890;https=127.0.0.1:7891", "http://127.0.0.1:7891"},
		{"http=127.0.0.1:7890;socks=127.0.0.1:10808", "http://127.0.0.1:7890"},
		{"socks=127.0.0.1:10808", "socks5://127.0.0.1:10808"},
		{"socks=socks5://127.0.0.1:10808", "socks5://127.0.0.1:10808"},
		{"ftp=127.0.0.1:2121", ""},
	}
	for _, tc := range cases {
		if got := normalizeWindowsProxyServer(tc.in); got != tc.want {
			t.Errorf("normalizeWindowsProxyServer(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSystemProxyNode(t *testing.T) {
	n, ok := SystemProxyNode("127.0.0.1:7900")
	if !ok {
		t.Fatal("expected valid system proxy node for 127.0.0.1:7900")
	}
	if n.ID != SystemProxyNodeID || n.Protocol != "http" || n.Host != "127.0.0.1" || n.Port != 7900 {
		t.Errorf("unexpected node: %+v", n)
	}
	if !n.DonutReady || !n.LinkImport || n.NeedsXray() {
		t.Errorf("unexpected flags: DonutReady=%t LinkImport=%t NeedsXray=%t", n.DonutReady, n.LinkImport, n.NeedsXray())
	}
	if n.ShareLink != "http://127.0.0.1:7900" {
		t.Errorf("ShareLink = %q, want http://127.0.0.1:7900", n.ShareLink)
	}

	s5, ok := SystemProxyNode("socks=127.0.0.1:10808")
	if !ok || s5.Protocol != "socks5" || s5.Port != 10808 || s5.NeedsXray() {
		t.Errorf("socks5 node unexpected: ok=%t %+v", ok, s5)
	}

	auth, ok := SystemProxyNode("socks://user:pass@127.0.0.1:1080")
	if !ok || auth.Protocol != "socks5" || auth.Username != "user" || auth.Password != "pass" || auth.Port != 1080 {
		t.Errorf("auth socks node unexpected: ok=%t %+v", ok, auth)
	}

	for _, bad := range []string{"", "ftp://127.0.0.1:21", "http://127.0.0.1:99999", "http://"} {
		if _, ok := SystemProxyNode(bad); ok {
			t.Errorf("expected invalid for %q", bad)
		}
	}
}

func TestAnalyzeIPAddress(t *testing.T) {
	ensureTestGeoIP(t)
	// Valid public IPv4 (offline MMDB lookup; PTR times out quickly in sandbox).
	res, err := AnalyzeIPAddress(context.Background(), " 38.92.26.69 ", false)
	if err != nil {
		t.Fatalf("AnalyzeIPAddress(38.92.26.69) failed: %v", err)
	}
	if !res.OK || res.Code != "US" || res.ASN != "AS26042" || res.Category != "机房/托管" {
		t.Errorf("unexpected result: %+v", res)
	}
	if res.Score > 55 {
		t.Errorf("expected hosting cap <= 55, got %d", res.Score)
	}
	assertScoreInvariant(t, res)
	if strings.Contains(res.ShortBadge(), "0ms") {
		t.Errorf("manual IP ShortBadge should omit 0ms: %q", res.ShortBadge())
	}

	// Valid public IPv6 wrapped in brackets.
	res6, err := AnalyzeIPAddress(context.Background(), "[2606:4700:4700::1111]", false)
	if err != nil {
		t.Fatalf("AnalyzeIPAddress(IPv6) failed: %v", err)
	}
	if !res6.OK || res6.ASN != "AS13335" {
		t.Errorf("unexpected IPv6 result: %+v", res6)
	}
	assertScoreInvariant(t, res6)

	// Invalid / private / loopback addresses must return descriptive errors.
	for _, bad := range []string{"", "not-an-ip", "192.168.1.1", "10.0.0.1", "127.0.0.1"} {
		if _, err := AnalyzeIPAddress(context.Background(), bad, false); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestAnalyzeIPAddressWithDeepVerifyCache(t *testing.T) {
	ensureTestGeoIP(t)
	intelCacheMu.Lock()
	origPDB := pdbCache["26042"]
	origHadPDB := false
	if _, ok := pdbCache["26042"]; ok {
		origHadPDB = true
	}
	origRDAP := make([]rdapRangeEntry, len(rdapRanges))
	copy(origRDAP, rdapRanges)

	pdbCache["26042"] = pdbCacheEntry{
		entry: pdbEntry{
			ok:       true,
			name:     "FiberState, LLC",
			infoType: "Content",
			prefixes: 12,
		},
	}
	rdapRanges = append(rdapRanges, rdapRangeEntry{
		entry: rdapEntry{
			ok:      true,
			name:    "FIBERSTATE",
			handle:  "NET-38-92-26-0-1",
			country: "US",
			rir:     "ARIN",
			startIP: net.ParseIP("38.92.26.0"),
			endIP:   net.ParseIP("38.92.26.255"),
		},
	})
	intelCacheMu.Unlock()

	t.Cleanup(func() {
		intelCacheMu.Lock()
		if origHadPDB {
			pdbCache["26042"] = origPDB
		} else {
			delete(pdbCache, "26042")
		}
		rdapRanges = origRDAP
		intelCacheMu.Unlock()
	})

	res, err := AnalyzeIPAddress(context.Background(), "38.92.26.69", true)
	if err != nil {
		t.Fatalf("AnalyzeIPAddress with deep verify failed: %v", err)
	}
	if !res.OK || res.Evidence == nil {
		t.Fatalf("expected OK result with evidence, got %+v", res)
	}
	if !res.Evidence.HasRDAP || !res.Evidence.HasPeeringDB {
		t.Errorf("expected cached RDAP and PeeringDB to populate, got HasRDAP=%t HasPeeringDB=%t", res.Evidence.HasRDAP, res.Evidence.HasPeeringDB)
	}
	if res.NativeStatus == "未知" {
		t.Errorf("expected NativeStatus resolved after deep verify, got %q", res.NativeStatus)
	}
	assertScoreInvariant(t, res)
}
