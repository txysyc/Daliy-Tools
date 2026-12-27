package donut

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalGeoIPLookups(t *testing.T) {
	dir := ""
	for _, cand := range []string{"geoip", filepath.Join("..", "..", "geoip"), DefaultGeoIPDir()} {
		if st, err := os.Stat(filepath.Join(cand, "GeoLite2-City.mmdb")); err == nil && !st.IsDir() {
			dir = cand
			break
		}
	}
	if dir == "" {
		t.Skip("local GeoLite2 mmdb files not found")
	}
	g := loadLocalGeoIP(dir)
	if g.CityErr != nil {
		t.Fatalf("CityDB load failed: %v", g.CityErr)
	}
	if g.ASNErr != nil {
		t.Fatalf("ASNDB load failed: %v", g.ASNErr)
	}
	if !g.Ready() {
		t.Fatalf("expected LocalGeoIP ready, got %s", g.Status())
	}

	// 1. FiberState node (38.92.26.69)
	country, code, region, city, tz, ok := g.LookupCity("38.92.26.69")
	if !ok {
		t.Fatalf("LookupCity(38.92.26.69) not found")
	}
	if code != "US" || tz != "America/Denver" {
		t.Errorf("38.92.26.69 city = (%s, %s, %s, %s, %s)", country, code, region, city, tz)
	}
	asn, org, ok := g.LookupASN("38.92.26.69")
	if !ok || asn != 26042 || !strings.Contains(strings.ToLower(org), "fiberstate") {
		t.Errorf("38.92.26.69 asn = (%d, %q, %t)", asn, org, ok)
	}

	// 2. Cloudflare 1.1.1.1
	asn, org, ok = g.LookupASN("1.1.1.1")
	if !ok || asn != 13335 || !strings.Contains(strings.ToLower(org), "cloudflare") {
		t.Errorf("1.1.1.1 asn = (%d, %q, %t)", asn, org, ok)
	}

	// 3. Google DNS 8.8.8.8
	_, code, _, _, _, ok = g.LookupCity("8.8.8.8")
	if !ok || code != "US" {
		t.Errorf("8.8.8.8 city code = %q, ok = %t", code, ok)
	}
	asn, org, ok = g.LookupASN("8.8.8.8")
	if !ok || asn != 15169 || !strings.Contains(strings.ToLower(org), "google") {
		t.Errorf("8.8.8.8 asn = (%d, %q, %t)", asn, org, ok)
	}

	// 4. IPv6 Cloudflare 2606:4700:4700::1111
	asn, org, ok = g.LookupASN("2606:4700:4700::1111")
	if !ok || asn != 13335 || !strings.Contains(strings.ToLower(org), "cloudflare") {
		t.Errorf("2606:4700:4700::1111 asn = (%d, %q, %t)", asn, org, ok)
	}
}
