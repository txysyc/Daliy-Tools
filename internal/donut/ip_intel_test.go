package donut

import (
	"strings"
	"testing"
)

func assertScoreInvariant(t *testing.T, res IPCheckResult) {
	t.Helper()
	if res.BaseScore != BaseIPScore {
		t.Fatalf("BaseScore = %d, want %d", res.BaseScore, BaseIPScore)
	}
	sum := res.BaseScore
	for _, r := range res.Reasons {
		sum += r.Delta
	}
	if sum != res.Score {
		t.Fatalf("score invariant violated: Base(%d) + sum(Delta) = %d, got Score = %d; reasons=%+v",
			res.BaseScore, sum, res.Score, res.Reasons)
	}
	if res.Score < 0 || res.Score > 100 {
		t.Fatalf("score out of bounds: %d", res.Score)
	}
}

func TestFailClosedUnknownIP(t *testing.T) {
	ev := IPEvidence{
		IP:          "198.51.100.10",
		TraceSource: "ipify",
		LatencyMs:   180,
	}
	res := AnalyzeIPIntel(ev, "Unknown Node")
	assertScoreInvariant(t, res)
	if res.Score >= 60 || res.IsHighScore() {
		t.Errorf("unknown IP must fail-closed (<60), got %d (%s)", res.Score, res.Grade)
	}
	if res.Confidence != "低" {
		t.Errorf("Confidence = %q, want 低", res.Confidence)
	}
}

func TestFiberStateOfflineAndDeepVerify(t *testing.T) {
	// Fast offline path: only Cloudflare trace + local MMDB + DNS PTR.
	offlineEv := IPEvidence{
		IP:           "38.92.26.69",
		TraceSource:  "cloudflare",
		CFCountry:    "US",
		CFColo:       "LAX",
		CFWarp:       "off",
		HasLocalCity: true,
		Country:      "美国",
		CountryCode:  "US",
		City:         "德雷珀",
		Timezone:     "America/Denver",
		HasLocalASN:  true,
		ASNNum:       26042,
		ASNOrg:       "FiberState, LLC",
		PTRChecked:   true,
		PTR:          "",
		LatencyMs:    185,
	}
	r1 := AnalyzeIPIntel(offlineEv, "守候网络（us02）")
	assertScoreInvariant(t, r1)
	if r1.Category != "机房/托管" || !r1.Hosting || r1.IsNonHosting() {
		t.Fatalf("offline FiberState wrong category: %+v", r1)
	}
	if r1.Score > 55 {
		t.Errorf("hosting IP exceeded cap: %d", r1.Score)
	}
	if r1.Confidence != "高" {
		t.Errorf("exact ASN + MMDB + CF should be 高 confidence, got %q", r1.Confidence)
	}

	// After Deep Verify adds PeeringDB + RDAP.
	deepEv := offlineEv
	deepEv.HasPeeringDB = true
	deepEv.PDBName = "FIBERSTATE"
	deepEv.PDBInfoType = "Content"
	deepEv.PDBNotes = "Salt Lake City, UT – FiberState Data Center (HQ)"
	deepEv.HasRDAP = true
	deepEv.RDAPName = "COGENT-A"
	deepEv.RDAPRIR = "ARIN"

	r2 := AnalyzeIPIntel(deepEv, "守候网络（us02）")
	assertScoreInvariant(t, r2)
	if r2.Category != "机房/托管" || !r2.DeepVerified {
		t.Fatalf("deep FiberState unexpected: %+v", r2)
	}
	if r2.NativeStatus != "大区一致" {
		t.Errorf("NativeStatus = %q, want 大区一致", r2.NativeStatus)
	}
	if r2.Score >= r1.Score {
		t.Errorf("deep verify DC evidence should lower score: offline=%d deep=%d", r1.Score, r2.Score)
	}
	t.Logf("FiberState offline=%s | deep=%s", r1.ShortBadge(), r2.ShortBadge())
}

func TestComcastNativeResidential(t *testing.T) {
	ev := IPEvidence{
		IP:           "73.15.22.10",
		TraceSource:  "cloudflare",
		CFCountry:    "US",
		CFWarp:       "off",
		HasLocalCity: true,
		Country:      "美国",
		CountryCode:  "US",
		City:         "San Jose",
		Timezone:     "America/Los_Angeles",
		HasLocalASN:  true,
		ASNNum:       7922,
		ASNOrg:       "Comcast Cable Communications, LLC",
		PTRChecked:   true,
		PTR:          "c-73-15-22-10.hsd1.ca.comcast.net",
		HasPeeringDB: true,
		PDBInfoType:  "Cable/DSL/ISP",
		HasRDAP:      true,
		RDAPRIR:      "ARIN",
		RDAPCountry:  "US",
		LatencyMs:    155,
	}
	res := AnalyzeIPIntel(ev, "US 家宽 01")
	assertScoreInvariant(t, res)
	if res.Category != "住宅宽带" || res.NativeStatus != "原生 IP" {
		t.Fatalf("unexpected res: cat=%q native=%q", res.Category, res.NativeStatus)
	}
	if res.Grade != "A+" || res.Score < 85 {
		t.Errorf("expected A+, got %s(%d)", res.Grade, res.Score)
	}
	if res.Advice.HighRisk != "推荐" {
		t.Errorf("HighRisk = %q, want 推荐", res.Advice.HighRisk)
	}
	t.Logf("Residential: %s | native=%s", res.ShortBadge(), res.NativeStatus)
}

func TestMixedCarrierNotBlindlyResidential(t *testing.T) {
	for _, tc := range []struct {
		asn int
		org string
	}{
		{4713, "NTT Communications"},
		{4760, "HKT Limited"},
	} {
		ev := IPEvidence{
			IP:           "203.0.113.5",
			TraceSource:  "cloudflare",
			CFCountry:    "JP",
			HasLocalCity: true,
			CountryCode:  "JP",
			HasLocalASN:  true,
			ASNNum:       tc.asn,
			ASNOrg:       tc.org,
		}
		res := AnalyzeIPIntel(ev, "Test")
		assertScoreInvariant(t, res)
		if res.Category != "综合运营商" {
			t.Errorf("%s (AS%d) got category %q, want 综合运营商", tc.org, tc.asn, res.Category)
		}
	}
}

func TestCategoryScoreConsistencyAndWarp(t *testing.T) {
	// VPN/WARP must stay <= 30 even with positive PTR & RDAP match.
	warpEv := IPEvidence{
		IP:           "104.28.1.1",
		TraceSource:  "cloudflare",
		CFCountry:    "US",
		CFWarp:       "on",
		HasLocalCity: true,
		CountryCode:  "US",
		HasLocalASN:  true,
		ASNNum:       7922,
		ASNOrg:       "Comcast Cable",
		PTRChecked:   true,
		PTR:          "c-1-2-3-4.hsd1.ca.comcast.net",
		HasRDAP:      true,
		RDAPRIR:      "ARIN",
		RDAPCountry:  "US",
	}
	res := AnalyzeIPIntel(warpEv, "WARP")
	assertScoreInvariant(t, res)
	if res.Category != "代理/VPN" || !res.Proxy || res.Score > 30 {
		t.Errorf("WARP must be 代理/VPN <= 30, got %s(%d) proxy=%t", res.Category, res.Score, res.Proxy)
	}

	// Educational/Research must actually subtract -4.
	eduEv := IPEvidence{
		IP:           "198.51.100.5",
		TraceSource:  "cloudflare",
		CFCountry:    "US",
		HasLocalCity: true,
		CountryCode:  "US",
		HasPeeringDB: true,
		PDBInfoType:  "Educational/Research",
	}
	eduRes := AnalyzeIPIntel(eduEv, "Edu")
	assertScoreInvariant(t, eduRes)
	if eduRes.Score != BaseIPScore+4-4 {
		t.Errorf("Educational/Research delta mismatch: got %d, want %d", eduRes.Score, BaseIPScore)
	}
}

func TestPTRAndNodeNameRegressions(t *testing.T) {
	// Residential PTRs containing "static" or ".dc." must NOT be flagged hosting.
	for _, ptr := range []string{
		"static-1-2-3-4.res.east.verizon.net",
		"host-1.dc.verizon.net",
	} {
		if reHostingPTR.MatchString(strings.ToLower(ptr)) {
			t.Errorf("reHostingPTR falsely matched residential PTR %q", ptr)
		}
	}

	// Node names containing GB traffic, Trojan TR-01, or generic MY-VPS must NOT trigger false countries.
	for _, name := range []string{"剩余流量：500GB", "TR-01", "TR02", "MY-VPS", "MY_NODE"} {
		if got := guessCountryFromNodeName(name); got != "" {
			t.Errorf("guessCountryFromNodeName(%q) = %q, want empty", name, got)
		}
	}
	// Real country codes still match.
	if got := guessCountryFromNodeName("HK01 0.20x"); got != "HK" {
		t.Errorf("HK01 -> %q, want HK", got)
	}
	if got := guessCountryFromNodeName("守候网络（us02）"); got != "US" {
		t.Errorf("us02 -> %q, want US", got)
	}
	if got := guessCountryFromNodeName("Kazakhstan KZ01"); got != "KZ" {
		t.Errorf("KZ01 -> %q, want KZ", got)
	}

	// RIPE must include KZ, GE, MD, BY, QA, GI.
	for _, cc := range []string{"KZ", "GE", "MD", "BY", "QA", "GI"} {
		if !rirMatchesCountry("RIPE", cc) {
			t.Errorf("RIPE should match %s", cc)
		}
	}

	// Word-boundary check: "Dawson" must NOT match hosting "aws"; "Orange County" must NOT match residential "orange".
	if reHostingOrg.MatchString("dawson telecom") {
		t.Errorf("reHostingOrg falsely matched 'dawson telecom'")
	}
	if reMixedCarrierOrg.MatchString("orange county telecom") {
		t.Errorf("reMixedCarrierOrg falsely matched 'orange county telecom'")
	}
}

func TestManualIPConfidenceAndSourceCount(t *testing.T) {
	// Manual input must NOT inflate SourceCount.
	base := IPEvidence{
		IP:           "38.92.26.69",
		TraceSource:  "manual",
		HasLocalCity: true,
		CountryCode:  "US",
		HasLocalASN:  true,
		ASNNum:       26042,
		ASNOrg:       "FiberState, LLC",
	}
	rMid := AnalyzeIPIntel(base, "")
	assertScoreInvariant(t, rMid)
	if rMid.SourceCount != 1 {
		t.Errorf("manual SourceCount = %d, want 1 (MMDB only)", rMid.SourceCount)
	}
	if rMid.Confidence != "中" {
		t.Errorf("MMDB + exact ASN manual Confidence = %q, want 中", rMid.Confidence)
	}

	// With Deep Verify (RDAP), confidence upgrades to 高.
	withRDAP := base
	withRDAP.HasRDAP = true
	withRDAP.RDAPRIR = "ARIN"
	rHigh := AnalyzeIPIntel(withRDAP, "")
	assertScoreInvariant(t, rHigh)
	if rHigh.Confidence != "高" || rHigh.SourceCount != 2 {
		t.Errorf("manual + RDAP got Confidence=%q SourceCount=%d", rHigh.Confidence, rHigh.SourceCount)
	}

	// Without MMDB, confidence is 低.
	rLow := AnalyzeIPIntel(IPEvidence{IP: "198.51.100.1", TraceSource: "manual"}, "")
	assertScoreInvariant(t, rLow)
	if rLow.Confidence != "低" || rLow.SourceCount != 0 {
		t.Errorf("manual without MMDB got Confidence=%q SourceCount=%d", rLow.Confidence, rLow.SourceCount)
	}
}
