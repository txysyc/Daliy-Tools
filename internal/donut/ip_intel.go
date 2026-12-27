package donut

import (
	"fmt"
	"regexp"
	"strings"
)

// BaseIPScore is the fail-closed neutral starting score.
// An unknown IP with no positive residential evidence stays in C (~50-52),
// never entering the green high-score (>= 70) bucket.
const BaseIPScore = 52

// ScoreReason explains one concrete piece of evidence contributing to the IP score.
type ScoreReason struct {
	Kind   string `json:"kind"`   // "good", "warn", "bad", "info"
	Delta  int    `json:"delta"`  // exact score adjustment
	Label  string `json:"label"`  // concise title
	Detail string `json:"detail"` // supporting raw value
}

// IPEvidence aggregates observations from minimal exit trace, local offline MMDB,
// native DNS PTR, and optional on-demand direct Deep Verify (RDAP / PeeringDB).
type IPEvidence struct {
	IP string

	// Exit trace (1 lightweight HTTPS request through the proxy tunnel)
	TraceSource string // "cloudflare" or "ipify"
	CFCountry   string // Cloudflare trace `loc`
	CFColo      string // Cloudflare trace `colo`
	CFWarp      string // "off", "on", "plus"
	LatencyMs   int64

	// Local offline MaxMind MMDB (zero network requests)
	HasLocalCity bool
	Country      string
	CountryCode  string
	Region       string
	City         string
	Timezone     string

	HasLocalASN bool
	ASNNum      int
	ASNOrg      string

	// Local native DNS PTR (direct, 1.5s timeout)
	PTRChecked bool
	PTR        string

	// Optional on-demand Deep Verify (direct, cached, singleflight)
	HasPeeringDB bool
	PDBName      string
	PDBInfoType  string // "Cable/DSL/ISP", "Content", "NSP", "Enterprise", "Educational/Research"
	PDBPrefixes4 int
	PDBNotes     string
	PDBWebsite   string

	HasRDAP     bool
	RDAPName    string
	RDAPHandle  string
	RDAPCountry string // explicit ISO-2 from top-level country or ARIN vcard
	RDAPRIR     string // "ARIN", "APNIC", "RIPE", "LACNIC", "AFRINIC"
	RDAPRange   string // e.g. "38.0.0.0 - 38.255.255.255"

	// Optional OpenAI API region probe (informational only, never affects purity score)
	OpenAIChecked bool
	OpenAIAllowed bool
	OpenAIStatus  string
}

// ScenarioAdvice summarizes suitability for common usage scenarios.
type ScenarioAdvice struct {
	ChatGPT  string `json:"chatgpt"`
	Browsing string `json:"browsing"`
	HighRisk string `json:"high_risk"`
}

// IPCheckResult stores the real exit-IP check outcome and explainable analysis.
type IPCheckResult struct {
	OK           bool           `json:"ok"`
	IP           string         `json:"ip"`
	Country      string         `json:"country"`
	Code         string         `json:"code"`
	City         string         `json:"city"`
	Timezone     string         `json:"timezone"`
	ISP          string         `json:"isp"`
	Org          string         `json:"org,omitempty"`
	ASN          string         `json:"asn"`
	PTR          string         `json:"ptr,omitempty"`
	Category     string         `json:"category"`      // 住宅宽带 / 移动网络 / 综合运营商 / 商业/普通 / 机房/托管 / 代理/VPN
	NativeStatus string         `json:"native_status"` // 原生 IP / 广播 IP / 疑似广播 IP / 大区一致 / 定位冲突 / 未知
	BaseScore    int            `json:"base_score"`    // always BaseIPScore when OK
	Score        int            `json:"score"`         // strictly BaseScore + sum(Reasons.Delta)
	Grade        string         `json:"grade"`         // A+ / A / B / C / D
	Confidence   string         `json:"confidence"`    // 高 / 中 / 低
	SourceCount  int            `json:"source_count"`
	DeepVerified bool           `json:"deep_verified"`
	OpenAIStatus string         `json:"openai_status,omitempty"`
	SourcesBrief string         `json:"sources_brief,omitempty"`
	Advice       ScenarioAdvice `json:"advice"`
	Reasons      []ScoreReason  `json:"reasons,omitempty"`

	Hosting   bool   `json:"hosting"`
	Proxy     bool   `json:"proxy"`
	Mobile    bool   `json:"mobile"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
	Source    string `json:"source,omitempty"`

	// Preserved for on-demand Deep Verify without bloating exported JSON.
	Evidence *IPEvidence `json:"-"`
}

// TypeTag returns the concise IP category label.
func (r IPCheckResult) TypeTag() string {
	if !r.OK {
		return "失败"
	}
	if r.Category != "" {
		return r.Category
	}
	switch {
	case r.Proxy:
		return "代理/VPN"
	case r.Hosting:
		return "机房/托管"
	case r.Mobile:
		return "移动网络"
	default:
		return "商业/普通"
	}
}

// ShortBadge returns a compact badge string for a node row.
func (r IPCheckResult) ShortBadge() string {
	if !r.OK {
		return "检测失败"
	}
	loc := r.Code
	if loc == "" {
		loc = r.Country
	}
	cat := r.TypeTag()
	suffix := ""
	if r.LatencyMs > 0 {
		suffix = fmt.Sprintf(" · %dms", r.LatencyMs)
	}
	if loc != "" {
		if r.Grade != "" {
			return fmt.Sprintf("%s · %s(%d) · %s%s", loc, r.Grade, r.Score, cat, suffix)
		}
		return fmt.Sprintf("%s · %s%s", loc, cat, suffix)
	}
	return fmt.Sprintf("%s(%d)%s", cat, r.Score, suffix)
}

// DetailText returns a single-line human-readable summary of the exit IP details.
func (r IPCheckResult) DetailText() string {
	if !r.OK {
		return "IP 检测失败：" + r.Error
	}
	parts := []string{r.IP}
	if r.City != "" {
		parts = append(parts, r.City)
	} else if r.Country != "" {
		parts = append(parts, r.Country)
	}
	if r.ISP != "" {
		ispText := r.ISP
		if r.ASN != "" {
			ispText += " (" + r.ASN + ")"
		}
		parts = append(parts, ispText)
	} else if r.ASN != "" {
		parts = append(parts, r.ASN)
	}
	if r.NativeStatus != "" && r.NativeStatus != "未知" {
		parts = append(parts, r.NativeStatus)
	}
	if r.OpenAIStatus != "" && r.OpenAIStatus != "未确认" {
		parts = append(parts, "OpenAI API:"+r.OpenAIStatus)
	}
	return strings.Join(parts, " · ")
}

// IsNonHosting reports whether the check succeeded and was not classified as hosting or proxy/VPN.
func (r IPCheckResult) IsNonHosting() bool {
	if !r.OK {
		return false
	}
	if r.Category != "" {
		return r.Category != "机房/托管" && r.Category != "代理/VPN"
	}
	return !r.Hosting && !r.Proxy
}

// IsHighScore reports whether the IP purity score is >= 70.
func (r IPCheckResult) IsHighScore() bool {
	return r.OK && r.Score >= 70
}

type asnClass uint8

const (
	asnUnknown asnClass = iota
	asnHosting
	asnVPN
	asnResidential
	asnMixedCarrier
)

// AnalyzeIPIntel evaluates gathered evidence into a strictly additive, fail-closed,
// explainable IP purity score and classification.
//
// Invariant: res.Score == res.BaseScore + sum(r.Delta for r in res.Reasons).
func AnalyzeIPIntel(ev IPEvidence, nodeName string) IPCheckResult {
	evCopy := ev
	var asnStr string
	if ev.ASNNum > 0 {
		asnStr = fmt.Sprintf("AS%d", ev.ASNNum)
	}
	code := strings.ToUpper(strings.TrimSpace(ev.CountryCode))
	if code == "" {
		code = strings.ToUpper(strings.TrimSpace(ev.CFCountry))
	}

	res := IPCheckResult{
		OK:           true,
		IP:           ev.IP,
		Country:      ev.Country,
		Code:         code,
		City:         ev.City,
		Timezone:     ev.Timezone,
		ISP:          strings.TrimSpace(ev.ASNOrg),
		Org:          strings.TrimSpace(ev.ASNOrg),
		ASN:          asnStr,
		PTR:          strings.TrimSpace(ev.PTR),
		NativeStatus: "未知",
		BaseScore:    BaseIPScore,
		DeepVerified: ev.HasPeeringDB || ev.HasRDAP,
		OpenAIStatus: ev.OpenAIStatus,
		LatencyMs:    ev.LatencyMs,
		Source:       ev.TraceSource,
		Evidence:     &evCopy,
	}

	score := BaseIPScore
	var reasons []ScoreReason
	addReason := func(kind string, delta int, label, detail string) {
		score += delta
		reasons = append(reasons, ScoreReason{Kind: kind, Delta: delta, Label: label, Detail: detail})
	}

	// Track source summary and count (manual input is NOT counted as an external data source).
	srcCount := 0
	var srcParts []string
	if ev.TraceSource != "" && ev.TraceSource != "manual" {
		srcCount++
		if ev.TraceSource == "cloudflare" {
			tf := ev.CFCountry
			if ev.CFColo != "" {
				tf += "/" + ev.CFColo
			}
			if ev.CFWarp != "" && ev.CFWarp != "off" {
				tf += ",warp=" + ev.CFWarp
			}
			srcParts = append(srcParts, "Cloudflare("+tf+")")
		} else {
			srcParts = append(srcParts, ev.TraceSource)
		}
	}
	if ev.HasLocalCity || ev.HasLocalASN {
		srcCount++
		lbl := "离线MMDB("
		var bits []string
		if ev.HasLocalCity {
			bits = append(bits, ev.CountryCode)
		}
		if ev.HasLocalASN && asnStr != "" {
			bits = append(bits, asnStr)
		}
		lbl += strings.Join(bits, "/") + ")"
		srcParts = append(srcParts, lbl)
	}
	if ev.PTRChecked && ev.PTR != "" {
		srcCount++
		srcParts = append(srcParts, "DNS PTR")
	}
	if ev.HasPeeringDB {
		srcCount++
		srcParts = append(srcParts, "PeeringDB("+ev.PDBInfoType+")")
	}
	if ev.HasRDAP {
		srcCount++
		rd := ev.RDAPRIR
		if ev.RDAPCountry != "" {
			rd += ":" + ev.RDAPCountry
		}
		if ev.RDAPName != "" {
			rd += " " + ev.RDAPName
		}
		srcParts = append(srcParts, "RDAP("+strings.TrimSpace(rd)+")")
	}
	res.SourceCount = srcCount
	res.SourcesBrief = strings.Join(srcParts, " | ")

	hostingSignals := 0
	proxySignals := 0
	residentialSignals := 0
	mixedSignals := 0
	exactASNHit := false

	// 1. Cloudflare WARP detection (direct authoritative signal from 1.1.1.1/cdn-cgi/trace)
	if w := strings.ToLower(strings.TrimSpace(ev.CFWarp)); w == "on" || w == "plus" {
		proxySignals++
		addReason("bad", -28, "Cloudflare WARP 出口", "warp="+w)
	}

	// 2. Exact ASN classification map (zero substring false positives)
	if ev.ASNNum > 0 {
		if cls, ok := asnClassMap[ev.ASNNum]; ok {
			exactASNHit = true
			switch cls {
			case asnVPN:
				proxySignals++
				addReason("bad", -30, "ASN 属于知名 VPN/代理商", fmt.Sprintf("%s %s", asnStr, ev.ASNOrg))
			case asnHosting:
				hostingSignals += 2
				addReason("bad", -18, "ASN 属于云厂商/数据中心/托管商", fmt.Sprintf("%s %s", asnStr, ev.ASNOrg))
			case asnResidential:
				residentialSignals += 2
				addReason("good", 22, "ASN 属于消费级宽带运营商", fmt.Sprintf("%s %s", asnStr, ev.ASNOrg))
			case asnMixedCarrier:
				mixedSignals++
				addReason("info", 4, "ASN 为综合电信运营商（兼有家宽与 IDC）", fmt.Sprintf("%s %s", asnStr, ev.ASNOrg))
			}
		}
	}

	// 3. Word-boundary semantic fallback (only when ASN is not in exact map)
	if !exactASNHit && ev.ASNOrg != "" {
		orgLow := strings.ToLower(ev.ASNOrg)
		switch {
		case reVPNOrg.MatchString(orgLow):
			proxySignals++
			addReason("bad", -26, "组织名命中 VPN/代理商特征", ev.ASNOrg)
		case reHostingOrg.MatchString(orgLow):
			hostingSignals++
			addReason("bad", -14, "组织名命中机房/云/托管特征", ev.ASNOrg)
		case reMixedCarrierOrg.MatchString(orgLow):
			mixedSignals++
			addReason("info", 2, "组织名为综合电信运营商", ev.ASNOrg)
		case reResidentialOrg.MatchString(orgLow):
			residentialSignals++
			addReason("good", 12, "组织名命中常见宽带/家庭运营商", ev.ASNOrg)
		}
	}

	// 4. Native DNS PTR analysis (fixed: removed high-FP tokens static/dc/vm/node/customer/client/pool)
	if ev.PTRChecked {
		if ev.PTR == "" {
			addReason("info", -2, "无 PTR 反向 DNS 记录", "常见于新分配段或机房 IP")
		} else {
			ptrLow := strings.ToLower(ev.PTR)
			hostMatch := reHostingPTR.MatchString(ptrLow)
			resMatch := reResidentialPTR.MatchString(ptrLow)
			switch {
			case hostMatch && !resMatch:
				hostingSignals++
				addReason("warn", -12, "PTR 主机名呈云/机房/代理命名", ev.PTR)
			case resMatch && !hostMatch:
				residentialSignals++
				addReason("good", 10, "PTR 主机名呈宽带/动态用户命名", ev.PTR)
			case hostMatch && resMatch:
				addReason("info", 0, "PTR 同时含多种命名特征", ev.PTR)
			default:
				addReason("info", 0, "PTR 反向 DNS", ev.PTR)
			}
		}
	}

	// 5. Independent double-source Geo check: Cloudflare `loc` vs local MaxMind MMDB
	cfCC := strings.ToUpper(strings.TrimSpace(ev.CFCountry))
	mmCC := strings.ToUpper(strings.TrimSpace(ev.CountryCode))
	if cfCC != "" && mmCC != "" {
		if cfCC == mmCC {
			addReason("good", 4, "Cloudflare 与离线库国家一致", cfCC)
		} else {
			res.NativeStatus = "定位冲突"
			addReason("bad", -16, "Cloudflare 与离线库国家冲突（疑似广播/拉回 IP）", fmt.Sprintf("CF:%s vs MMDB:%s", cfCC, mmCC))
		}
	}

	// 6. Optional on-demand Deep Verify: PeeringDB ASN authoritative role
	if ev.HasPeeringDB {
		it := strings.TrimSpace(ev.PDBInfoType)
		switch {
		case strings.EqualFold(it, "Cable/DSL/ISP"):
			residentialSignals++
			addReason("good", 14, "PeeringDB 官方类型为宽带/ISP", fmt.Sprintf("%s: %s", asnStr, it))
		case strings.EqualFold(it, "Content"), strings.EqualFold(it, "CDN"):
			hostingSignals++
			addReason("bad", -14, "PeeringDB 官方类型为内容/托管网络", fmt.Sprintf("%s: %s", asnStr, it))
		case strings.EqualFold(it, "NSP"):
			addReason("warn", -6, "PeeringDB 官方类型为骨干传输网", fmt.Sprintf("%s: %s", asnStr, it))
		case strings.EqualFold(it, "Enterprise"):
			addReason("info", -8, "PeeringDB 官方类型为企业网", fmt.Sprintf("%s: %s", asnStr, it))
		case strings.EqualFold(it, "Educational/Research"):
			addReason("info", -4, "PeeringDB 为教育/科研网络", fmt.Sprintf("%s: %s", asnStr, it))
		}
		pdbText := strings.ToLower(ev.PDBName + " " + ev.PDBNotes)
		if rePDBHosting.MatchString(pdbText) {
			hostingSignals++
			addReason("bad", -10, "PeeringDB 简介含机房/托管特征", ev.PDBName)
		}
	}

	// 7. Optional on-demand Deep Verify: RDAP registration country / RIR
	if ev.HasRDAP && res.Code != "" && res.NativeStatus != "定位冲突" {
		if ev.RDAPCountry != "" {
			if strings.EqualFold(ev.RDAPCountry, res.Code) {
				res.NativeStatus = "原生 IP"
				addReason("good", 8, "RDAP 注册国家与出口国家一致", fmt.Sprintf("%s = %s (%s)", ev.RDAPCountry, res.Code, ev.RDAPRIR))
			} else {
				res.NativeStatus = "广播 IP"
				addReason("bad", -16, "RDAP 注册国家与出口国家不一致（广播 IP）", fmt.Sprintf("注册:%s vs 出口:%s", ev.RDAPCountry, res.Code))
			}
		} else if ev.RDAPRIR != "" {
			if rirMatchesCountry(ev.RDAPRIR, res.Code) {
				res.NativeStatus = "大区一致"
				addReason("info", 0, "RDAP 大区与出口国家匹配（未标国别）", fmt.Sprintf("%s ↔ %s", ev.RDAPRIR, res.Code))
			} else {
				res.NativeStatus = "疑似广播 IP"
				addReason("warn", -12, "RDAP 大区与出口国家不匹配", fmt.Sprintf("%s ↔ %s", ev.RDAPRIR, res.Code))
			}
		}
		if ev.RDAPName != "" && hostingSignals > 0 && reTransitBlock.MatchString(strings.ToLower(ev.RDAPName)) {
			addReason("info", 0, "RDAP 归属大型上游传输块", ev.RDAPName+" ("+ev.RDAPRIR+")")
		}
	}

	// 8. Purely informational checks (Delta = 0, never corrupt IP purity score)
	if want := guessCountryFromNodeName(nodeName); want != "" && res.Code != "" && want != res.Code {
		addReason("warn", 0, "节点名称与实际出口国家不符", fmt.Sprintf("节点名含 %s，实际出口 %s", want, res.Code))
	}
	if ev.OpenAIChecked {
		if ev.OpenAIAllowed {
			addReason("good", 0, "OpenAI API 地区支持（不代表网页版可免验证）", ev.OpenAIStatus)
		} else if strings.Contains(ev.OpenAIStatus, "受限") || strings.Contains(ev.OpenAIStatus, "拦截") {
			addReason("warn", 0, "OpenAI API 地区受限/被拦", ev.OpenAIStatus)
		} else {
			addReason("info", 0, "OpenAI API 状态", ev.OpenAIStatus)
		}
	}
	if ev.LatencyMs > 0 {
		if ev.LatencyMs <= 300 {
			addReason("good", 0, "隧道就近响应较快", fmt.Sprintf("%d ms", ev.LatencyMs))
		} else if ev.LatencyMs > 1200 {
			addReason("warn", 0, "隧道响应偏慢", fmt.Sprintf("%d ms", ev.LatencyMs))
		} else {
			addReason("info", 0, "隧道响应耗时", fmt.Sprintf("%d ms", ev.LatencyMs))
		}
	}

	// 9. Determine category before enforcing consistent score caps.
	switch {
	case proxySignals > 0:
		res.Category = "代理/VPN"
	case hostingSignals > 0 && hostingSignals >= residentialSignals:
		res.Category = "机房/托管"
	case residentialSignals >= 2 && hostingSignals == 0:
		res.Category = "住宅宽带"
	case residentialSignals > 0 && hostingSignals == 0 && mixedSignals == 0:
		res.Category = "住宅宽带"
	case mixedSignals > 0 && hostingSignals == 0:
		res.Category = "综合运营商"
	default:
		res.Category = "商业/普通"
	}

	// Enforce category-score consistency with explicit adjustment reasons.
	switch res.Category {
	case "代理/VPN":
		if score > 30 {
			delta := 30 - score
			addReason("warn", delta, "分类上限约束（代理/VPN ≤ 30）", fmt.Sprintf("原 %d → %d", score-delta, 30))
		}
	case "机房/托管":
		if score > 55 {
			delta := 55 - score
			addReason("warn", delta, "分类上限约束（机房/托管 ≤ 55）", fmt.Sprintf("原 %d → %d", score-delta, 55))
		}
	}

	if score < 0 {
		addReason("info", -score, "得分下限截断（≥ 0）", fmt.Sprintf("原 %d → 0", score))
	} else if score > 100 {
		addReason("info", 100-score, "得分上限截断（≤ 100）", fmt.Sprintf("原 %d → 100", score))
	}

	res.Score = score
	res.Hosting = res.Category == "机房/托管"
	res.Proxy = res.Category == "代理/VPN"

	switch {
	case score >= 85:
		res.Grade = "A+"
	case score >= 75:
		res.Grade = "A"
	case score >= 58:
		res.Grade = "B"
	case score >= 35:
		res.Grade = "C"
	default:
		res.Grade = "D"
	}

	// Honest confidence grading based on genuinely independent signals.
	hasMMDB := ev.HasLocalCity || ev.HasLocalASN
	hasCF := ev.CFCountry != ""
	hasDeep := ev.HasRDAP || ev.HasPeeringDB
	switch {
	case hasMMDB && hasCF && (hasDeep || exactASNHit):
		res.Confidence = "高"
	case hasMMDB && hasDeep:
		res.Confidence = "高"
	case hasMMDB && hasCF:
		res.Confidence = "中"
	case hasMMDB && (exactASNHit || (ev.PTRChecked && ev.PTR != "")):
		res.Confidence = "中"
	default:
		res.Confidence = "低"
	}

	res.Reasons = reasons
	res.Advice = buildScenarioAdvice(res, ev)
	return res
}

func buildScenarioAdvice(res IPCheckResult, ev IPEvidence) ScenarioAdvice {
	var adv ScenarioAdvice
	if ev.OpenAIChecked && !ev.OpenAIAllowed && strings.Contains(ev.OpenAIStatus, "受限") {
		adv.ChatGPT = "不推荐（API 地区受限）"
	} else if res.Category == "代理/VPN" || res.Score < 25 {
		adv.ChatGPT = "不推荐（易触发验证）"
	} else if res.Category == "住宅宽带" && res.Score >= 75 {
		adv.ChatGPT = "推荐（仍需实际过 CF）"
	} else if res.Score >= 35 {
		adv.ChatGPT = "可试（API/Web 风控不同）"
	} else {
		adv.ChatGPT = "谨慎"
	}

	switch {
	case res.Score >= 35 && res.Category != "代理/VPN":
		adv.Browsing = "推荐"
	case res.Score >= 20:
		adv.Browsing = "一般"
	default:
		adv.Browsing = "较差"
	}

	switch {
	case res.Category == "住宅宽带" &&
		(res.NativeStatus == "原生 IP" || res.NativeStatus == "大区一致") &&
		res.Score >= 80:
		adv.HighRisk = "推荐"
	case (res.Category == "住宅宽带" || res.Category == "综合运营商") && res.Score >= 60:
		adv.HighRisk = "谨慎"
	default:
		adv.HighRisk = "不推荐"
	}
	return adv
}

// rirMatchesCountry covers the full ISO-3166-1 alpha-2 allocation sets for all 5 RIRs.
func rirMatchesCountry(rir, cc string) bool {
	cc = strings.ToUpper(strings.TrimSpace(cc))
	if cc == "" {
		return true
	}
	switch strings.ToUpper(strings.TrimSpace(rir)) {
	case "ARIN":
		return strings.Contains("|AG|AI|AW|BB|BM|BQ|BS|CA|CW|DM|DO|GD|GP|GU|HT|JM|KN|KY|LC|MF|MQ|MS|PR|SX|TC|TT|UM|US|VC|VG|VI|", "|"+cc+"|")
	case "APNIC":
		return strings.Contains("|AF|AS|AU|BD|BN|BT|CC|CK|CN|CX|FJ|FM|GU|HK|ID|IN|IO|JP|KH|KI|KP|KR|LA|LK|MH|MM|MN|MO|MP|MV|MY|NC|NF|NP|NR|NU|NZ|PF|PG|PH|PK|PW|SB|SG|TH|TK|TL|TO|TV|TW|VU|VN|WF|WS|", "|"+cc+"|")
	case "RIPE":
		return strings.Contains("|AD|AE|AL|AM|AT|AX|AZ|BA|BE|BG|BH|BY|CH|CY|CZ|DE|DK|EE|ES|FI|FO|FR|GB|GE|GG|GI|GL|GR|HR|HU|IE|IL|IM|IQ|IR|IS|IT|JE|JO|KG|KW|KZ|LB|LI|LT|LU|LV|MC|MD|ME|MK|MT|NL|NO|OM|PL|PS|PT|QA|RO|RS|RU|SA|SE|SI|SJ|SK|SM|SY|TJ|TM|TR|UA|UZ|VA|XK|YE|", "|"+cc+"|")
	case "LACNIC":
		return strings.Contains("|AR|AW|BO|BR|BZ|CL|CO|CR|CU|CW|EC|FK|GF|GT|GY|HN|HT|MX|NI|PA|PE|PY|SR|SV|SX|TT|UY|VE|", "|"+cc+"|")
	case "AFRINIC":
		return strings.Contains("|AO|BF|BI|BJ|BW|CD|CF|CG|CI|CM|CV|DJ|DZ|EG|EH|ER|ET|GA|GH|GM|GN|GQ|GW|KE|KM|LR|LS|LY|MA|MG|ML|MR|MU|MW|MZ|NA|NE|NG|RE|RW|SC|SD|SH|SL|SN|SO|SS|ST|SZ|TD|TG|TN|TZ|UG|YT|ZA|ZM|ZW|", "|"+cc+"|")
	default:
		return true
	}
}

type nodeCountryRule struct {
	code string
	re   *regexp.Regexp
}

func guessCountryFromNodeName(name string) string {
	cleaned := reStripTrafficTokens.ReplaceAllString(strings.ToUpper(name), " ")
	cleaned = reStripTrojanIndex.ReplaceAllString(cleaned, " ")
	cleaned = reStripMyGeneric.ReplaceAllString(cleaned, " ")

	for _, r := range precompiledNodeCountryRules {
		if r.re.MatchString(cleaned) {
			return r.code
		}
	}
	return ""
}

func mustWordRule(code string, words ...string) nodeCountryRule {
	var parts []string
	for _, w := range words {
		isASCII := true
		for i := range len(w) {
			if w[i] > 127 {
				isASCII = false
				break
			}
		}
		if isASCII && len(w) <= 3 {
			parts = append(parts, `(?:^|[^A-Z])`+regexp.QuoteMeta(w)+`(?:[^A-Z]|$)`)
		} else {
			parts = append(parts, regexp.QuoteMeta(w))
		}
	}
	return nodeCountryRule{
		code: code,
		re:   regexp.MustCompile(strings.Join(parts, "|")),
	}
}

var (
	// Exact ASN classification table: zero false positives from substring matching.
	asnClassMap = map[int]asnClass{
		// Hosting / Cloud / CDN / Colocation
		16509: asnHosting, 14618: asnHosting, // AWS
		15169: asnHosting, 396982: asnHosting, // Google Cloud / Google LLC
		8075:   asnHosting, // Microsoft Azure
		13335:  asnHosting, // Cloudflare
		14061:  asnHosting, // DigitalOcean
		20473:  asnHosting, // Vultr / Choopa
		63949:  asnHosting, // Linode / Akamai Connected Cloud
		24940:  asnHosting, // Hetzner
		16276:  asnHosting, // OVH
		51167:  asnHosting, // Contabo
		31898:  asnHosting, // Oracle Cloud
		45102:  asnHosting, 37963: asnHosting, // Alibaba Cloud
		132203: asnHosting, 45090: asnHosting, // Tencent Cloud
		136907: asnHosting, // Huawei Cloud
		26042:  asnHosting, // FiberState
		9009:   asnHosting, // M247
		60068:  asnHosting, // Datacamp / CDN77
		60781:  asnHosting, 28753: asnHosting, 16265: asnHosting, // LeaseWeb
		21859:  asnHosting, // Zenlayer
		174:    asnHosting, // Cogent
		6939:   asnHosting, // Hurricane Electric
		36352:  asnHosting, // RackNerd / ColoCrossing
		40676:  asnHosting, // Psychz
		8100:   asnHosting, // QuadraNet
		25820:  asnHosting, // IT7 / BandwagonHost
		54574:  asnHosting, 906: asnHosting, // DMIT
		57695:  asnHosting, // Misaka
		3214:   asnHosting, 9312: asnHosting, // xTom
		199524: asnHosting, // GCore
		12876:  asnHosting, // Scaleway
		8560:   asnHosting, // IONOS
		197540: asnHosting, // Netcup
		202053: asnHosting, // UpCloud
		46844:  asnHosting, // Sharktech
		29802:  asnHosting, // Hivelocity
		54825:  asnHosting, // Equinix / Packet
		53667:  asnHosting, // BuyVM / FranTech
		62240:  asnHosting, // Clouvider
		54113:  asnHosting, // Fastly
		20940:  asnHosting, // Akamai

		// VPN / Commercial Proxy Providers
		198093: asnVPN, // Mullvad
		209103: asnVPN, // Proton
		212238: asnVPN, // Datacamp / Nord / Surfshark VPN ranges
		394711: asnVPN, // ExpressVPN

		// Predominantly Consumer Eyeball / Residential ISPs
		7922:   asnResidential, // Comcast
		20115:  asnResidential, 11351: asnResidential, 10796: asnResidential, 11427: asnResidential, // Charter / Spectrum
		22773:  asnResidential, // Cox
		5650:   asnResidential, // Frontier
		6128:   asnResidential, // Optimum / Altice
		30036:  asnResidential, // Mediacom
		16591:  asnResidential, // Google Fiber
		14593:  asnResidential, // Starlink
		5089:   asnResidential, // Virgin Media
		2856:   asnResidential, // BT Consumer
		5607:   asnResidential, // Sky UK
		12322:  asnResidential, // Free SAS
		9824:   asnResidential, // J:COM
		2527:   asnResidential, // Sony NURO / So-net
		9269:   asnResidential, // HKBN
		131477: asnResidential, // MyRepublic
		18106:  asnResidential, // ViewQwest

		// Mixed Large Telcos (both consumer broadband AND major IDC/cloud business)
		4713: asnMixedCarrier, 2914: asnMixedCarrier, // NTT
		17676: asnMixedCarrier, // SoftBank
		2516:  asnMixedCarrier, // KDDI
		4760:  asnMixedCarrier, 3491: asnMixedCarrier, // PCCW / HKT
		3462:  asnMixedCarrier, // Chunghwa / HiNet
		7473:  asnMixedCarrier, 3758: asnMixedCarrier, // Singtel
		4657:  asnMixedCarrier, // StarHub
		4766:  asnMixedCarrier, // KT
		9318:  asnMixedCarrier, // SK Broadband
		3786:  asnMixedCarrier, // LG Uplus
		7018:  asnMixedCarrier, // AT&T
		701:   asnMixedCarrier, // Verizon
		3320:  asnMixedCarrier, // Deutsche Telekom
		3215:  asnMixedCarrier, // Orange
		3209:  asnMixedCarrier, 1273: asnMixedCarrier, // Vodafone
		4134:  asnMixedCarrier, // ChinaNet
		4837:  asnMixedCarrier, // China Unicom
		9808:  asnMixedCarrier, 58453: asnMixedCarrier, // China Mobile
	}

	// Precompiled word-boundary fallback regexes (used only when ASN is absent from asnClassMap).
	reVPNOrg          = regexp.MustCompile(`\b(nordvpn|mullvad|expressvpn|protonvpn|proton\s+ag|surfshark|private\s+internet\s+access|cyberghost|vyprvpn|windscribe|ipvanish|tor\s+exit|airvpn|hide\.me)\b`)
	reHostingOrg      = regexp.MustCompile(`\b(hosting|datacenter|data\s+center|colocation|colo|vps|servers?|compute|digitalocean|vultr|linode|hetzner|ovh|contabo|oracle|amazon|aws|google\s+llc|google\s+cloud|microsoft\s+corp(?:oration)?|azure|racknerd|choopa|zenlayer|psychz|quadranet|multacom|colocrossing|hostwinds|ionos|scaleway|kamatera|leaseweb|m247|datacamp|cdn77|cloudflare|fastly|alibaba|aliyun|tencent|huawei\s+cloud|fiberstate|bandwagon|dmit|misaka|xtom|akari|gcore|melbikomas|netcup|hostinger|upcloud|sharktech|reliablesite|performive|flexential|equinix|tierpoint|coresite|hivelocity|phoenixnap|datapacket|buyvm|frantech|greencloud|virmach|rackspace|softlayer|clouvider|hosthatch|serverius|alexhost|fdcservers|limestone|cherry\s+servers|krypt|anexia|nocix|wholesale\s+internet|bunnyway|tzulo|servermania|webnx)\b`)
	reMixedCarrierOrg = regexp.MustCompile(`\b(ntt|softbank|kddi|pccw|hkt|chunghwa|hinet|singtel|starhub|kt\s+corp|sk\s+broadband|lg\s+uplus|at&t|verizon|deutsche\s+telekom|vodafone|chinanet|china\s+telecom|china\s+unicom|china\s+mobile|telefonica|orange\s+s\.?a\.?)\b`)
	reResidentialOrg  = regexp.MustCompile(`\b(comcast|xfinity|charter|spectrum|cox\s+communications|frontier\s+communications|centurylink|t-mobile|google\s+fiber|windstream|optimum|altice|mediacom|astound|earthlink|starlink|hughesnet|virgin\s+media|sky\s+broadband|free\s+sas|bouygues|hkbn|myrepublic|viewqwest|j:com|nuro|biglobe)\b`)

	// Fixed PTR regexes: removed high-FP tokens (static, dc\d*, vm, node, customer, client, pool).
	reHostingPTR     = regexp.MustCompile(`amazonaws\.com$|googleusercontent\.com$|vultrusercontent\.com$|linodeusercontent\.com$|contaboserver\.net$|your-server\.de$|digitalocean\.com$|ovh\.(?:net|ca|us)$|hetzner\.(?:com|de)$|\b(?:vps|dedi|dedicated|cloud|colo|proxy|vpn|tor-?exit|relay|ec2)\b`)
	reResidentialPTR = regexp.MustCompile(`\b(?:hsd\d*|fios|ftth|adsl|vdsl|dsl|cable|broadband|dhcp|dynamic|dyn|cpe|res|home)\b|^c-\d+-\d+-|\.(?:comcast\.net|verizon\.net|charter\.com|rr\.com|cox\.net|sbcglobal\.net|optusnet\.com\.au|btcentralplus\.com|ocn\.ne\.jp|bbtec\.net)$`)

	rePDBHosting   = regexp.MustCompile(`\b(?:data\s+center|datacenter|colocation|dedicated\s+server|bare\s+metal|vps|cloud\s+hosting|hosting\s+provider|iaas|web\s+hosting|server\s+hosting)\b`)
	reTransitBlock = regexp.MustCompile(`\b(?:cogent|level3|lumen|hurricane|arelion|telia|ntt-gin)\b`)

	// Precompiled sanitizers to prevent false positives in guessCountryFromNodeName.
	reStripTrafficTokens = regexp.MustCompile(`\d+(?:\.\d+)?\s*(?:GB|TB|MB|KB|GIB|TIB)\b`)
	reStripTrojanIndex   = regexp.MustCompile(`(?:^|[^A-Z])TR-?\d+(?:[^A-Z]|$)`)
	reStripMyGeneric     = regexp.MustCompile(`(?:^|[^A-Z])MY[-_\s]*(?:SERVER|VPS|NODE|PROXY|IP)(?:[^A-Z]|$)`)

	precompiledNodeCountryRules = []nodeCountryRule{
		mustWordRule("HK", "香港", "HK", "HONG KONG", "HONGKONG"),
		mustWordRule("TW", "台湾", "TW", "TAIWAN", "台北"),
		mustWordRule("US", "美国", "US", "USA", "LOS ANGELES", "SAN JOSE", "SEATTLE", "NEW YORK", "DALLAS", "CHICAGO", "MIAMI"),
		mustWordRule("CA", "加拿大", "CA", "CANADA", "TORONTO", "VANCOUVER"),
		mustWordRule("JP", "日本", "JP", "JAPAN", "TOKYO", "OSAKA", "东京", "大阪"),
		mustWordRule("KR", "韩国", "KR", "KOREA", "SEOUL", "首尔"),
		mustWordRule("SG", "新加坡", "SG", "SINGAPORE", "狮城"),
		mustWordRule("GB", "英国", "UK", "GB", "LONDON", "伦敦", "MANCHESTER"),
		mustWordRule("DE", "德国", "DE", "GERMANY", "FRANKFURT", "法兰克福", "BERLIN"),
		mustWordRule("FR", "法国", "FR", "FRANCE", "PARIS", "巴黎"),
		mustWordRule("NL", "荷兰", "NL", "NETHERLANDS", "AMSTERDAM"),
		mustWordRule("IT", "意大利", "IT", "ITALY", "MILAN", "ROME"),
		mustWordRule("ES", "西班牙", "ES", "SPAIN", "MADRID"),
		mustWordRule("CH", "瑞士", "CH", "SWITZERLAND", "ZURICH", "苏黎世"),
		mustWordRule("SE", "瑞典", "SE", "SWEDEN", "STOCKHOLM"),
		mustWordRule("NO", "挪威", "NO", "NORWAY", "OSLO"),
		mustWordRule("FI", "芬兰", "FI", "FINLAND", "HELSINKI"),
		mustWordRule("PL", "波兰", "PL", "POLAND", "WARSAW"),
		mustWordRule("RU", "俄罗斯", "RU", "RUSSIA", "MOSCOW"),
		mustWordRule("UA", "乌克兰", "UA", "UKRAINE", "KYIV"),
		mustWordRule("TR", "土耳其", "TR", "TURKEY", "TURKIYE", "ISTANBUL"),
		mustWordRule("IE", "爱尔兰", "IE", "IRELAND", "DUBLIN"),
		mustWordRule("AT", "奥地利", "AT", "AUSTRIA", "VIENNA"),
		mustWordRule("BE", "比利时", "BE", "BELGIUM", "BRUSSELS"),
		mustWordRule("PT", "葡萄牙", "PT", "PORTUGAL", "LISBON"),
		mustWordRule("CZ", "捷克", "CZ", "CZECH", "PRAGUE"),
		mustWordRule("RO", "罗马尼亚", "RO", "ROMANIA", "BUCHAREST"),
		mustWordRule("GR", "希腊", "GR", "GREECE", "ATHENS"),
		mustWordRule("MY", "马来", "MY", "MALAYSIA", "KUALA LUMPUR"),
		mustWordRule("TH", "泰国", "TH", "THAILAND", "BANGKOK", "曼谷"),
		mustWordRule("VN", "越南", "VN", "VIETNAM", "HANOI", "HO CHI MINH"),
		mustWordRule("PH", "菲律宾", "PH", "PHILIPPINES", "MANILA"),
		mustWordRule("ID", "印尼", "印度尼西亚", "ID", "INDONESIA", "JAKARTA"),
		mustWordRule("IN", "印度", "IN", "INDIA", "MUMBAI", "DELHI"),
		mustWordRule("AU", "澳大利亚", "澳洲", "AU", "AUSTRALIA", "SYDNEY", "MELBOURNE"),
		mustWordRule("NZ", "新西兰", "NZ", "NEW ZEALAND", "AUCKLAND"),
		mustWordRule("BR", "巴西", "BR", "BRAZIL", "SAO PAULO"),
		mustWordRule("MX", "墨西哥", "MX", "MEXICO"),
		mustWordRule("AR", "阿根廷", "AR", "ARGENTINA"),
		mustWordRule("CL", "智利", "CL", "CHILE"),
		mustWordRule("AE", "阿联酋", "迪拜", "AE", "UAE", "DUBAI"),
		mustWordRule("IL", "以色列", "IL", "ISRAEL", "TEL AVIV"),
		mustWordRule("SA", "沙特", "SA", "SAUDI"),
		mustWordRule("ZA", "南非", "ZA", "SOUTH AFRICA", "JOHANNESBURG"),
		mustWordRule("NG", "尼日利亚", "NG", "NIGERIA", "LAGOS"),
		mustWordRule("EG", "埃及", "EG", "EGYPT", "CAIRO"),
		mustWordRule("KZ", "哈萨克", "KZ", "KAZAKHSTAN"),
		mustWordRule("GE", "格鲁吉亚", "GE", "GEORGIA"),
	}
)
