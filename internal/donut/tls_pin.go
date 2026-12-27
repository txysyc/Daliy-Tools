package donut

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type certProbeStatus int

const (
	certProbeSkipped certProbeStatus = iota
	certProbeAlreadyPinned
	certProbeValid
	certProbePinned
	certProbeFailed
)

type tlsTarget struct {
	Host string
	Port int
	SNI  string
}

func extractTLSTarget(n Node) (target tlsTarget, alreadyPinned bool, skipReason string, ok bool) {
	if !n.DonutReady || !n.LinkImport || n.Host == "" || n.Port <= 0 {
		return tlsTarget{}, false, "", false
	}
	switch n.Protocol {
	case "hysteria2":
		return tlsTarget{}, false, "Hysteria2 基于 QUIC/UDP，暂不支持自动探测证书指纹", false
	case "trojan", "vless", "vmess":
	default:
		return tlsTarget{}, false, "", false
	}

	if n.Protocol == "vmess" && !strings.Contains(strings.TrimPrefix(n.ShareLink, "vmess://"), "@") {
		m, err := decodeVMessJSON(n.ShareLink)
		if err != nil {
			return tlsTarget{}, false, "VMess JSON 解析失败", false
		}
		if strings.ToLower(strings.TrimSpace(anyString(m["tls"]))) != "tls" {
			return tlsTarget{}, false, "", false
		}
		if strings.TrimSpace(anyString(m["pcs"])) != "" {
			return tlsTarget{}, true, "", false
		}
		sni := strings.TrimSpace(anyString(m["sni"]))
		if sni == "" {
			sni = strings.TrimSpace(anyString(m["host"]))
		}
		if sni == "" {
			sni = n.Host
		}
		return tlsTarget{Host: n.Host, Port: n.Port, SNI: sni}, false, "", true
	}

	u, err := url.Parse(n.ShareLink)
	if err != nil {
		return tlsTarget{}, false, "链接解析失败", false
	}
	q := u.Query()
	sec := strings.ToLower(strings.TrimSpace(q.Get("security")))
	if n.Protocol == "trojan" {
		if sec == "none" || sec == "reality" {
			return tlsTarget{}, false, "", false
		}
	} else {
		// vless / vmess URL form
		if sec != "tls" {
			return tlsTarget{}, false, "", false
		}
	}
	if strings.TrimSpace(q.Get("pcs")) != "" {
		return tlsTarget{}, true, "", false
	}
	sni := strings.TrimSpace(q.Get("sni"))
	if sni == "" {
		sni = strings.TrimSpace(q.Get("host"))
	}
	if sni == "" {
		sni = n.Host
	}
	return tlsTarget{Host: n.Host, Port: n.Port, SNI: sni}, false, "", true
}

func decodeVMessJSON(link string) (map[string]any, error) {
	body := strings.TrimPrefix(link, "vmess://")
	body = strings.TrimPrefix(body, "VMESS://")
	if hash := strings.IndexByte(body, '#'); hash >= 0 {
		body = body[:hash]
	}
	decoded, ok := tryDecodeBase64(body)
	if !ok {
		return nil, errors.New("invalid base64")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(decoded), &m); err != nil {
		return nil, err
	}
	return m, nil
}

func applyCertPin(n Node, pinHex string) (Node, error) {
	pinHex = strings.ToLower(strings.TrimSpace(pinHex))
	if n.Protocol == "vmess" && !strings.Contains(strings.TrimPrefix(n.ShareLink, "vmess://"), "@") {
		m, err := decodeVMessJSON(n.ShareLink)
		if err != nil {
			return n, err
		}
		m["pcs"] = pinHex
		delete(m, "allowInsecure")
		delete(m, "insecure")
		data, err := json.Marshal(m)
		if err != nil {
			return n, err
		}
		n.ShareLink = "vmess://" + base64.StdEncoding.EncodeToString(data)
		n.Note = appendNote(n.Note, fmt.Sprintf("已补全证书指纹 pcs=%s…", pinHex[:12]))
		return n, nil
	}

	u, err := url.Parse(n.ShareLink)
	if err != nil {
		return n, err
	}
	q := u.Query()
	q.Del("allowInsecure")
	q.Del("insecure")
	q.Set("pcs", pinHex)
	u.RawQuery = q.Encode()
	n.ShareLink = u.String()
	n.Note = appendNote(n.Note, fmt.Sprintf("已补全证书指纹 pcs=%s…", pinHex[:12]))
	return n, nil
}

func appendNote(existing, addition string) string {
	// Replace previous cert-probe messages to keep notes concise.
	parts := strings.Split(existing, "；")
	kept := make([]string, 0, len(parts)+1)
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "已补全证书指纹") ||
			strings.HasPrefix(p, "TLS 证书有效") ||
			strings.HasPrefix(p, "证书探测失败") ||
			strings.HasPrefix(p, "含跳过证书验证") {
			continue
		}
		kept = append(kept, p)
	}
	if addition != "" {
		kept = append(kept, addition)
	}
	return strings.Join(kept, "；")
}

func isCertVerifyError(err error) bool {
	if err == nil {
		return false
	}
	var ua x509.UnknownAuthorityError
	var he x509.HostnameError
	var ci x509.CertificateInvalidError
	if errors.As(err, &ua) || errors.As(err, &he) || errors.As(err, &ci) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "x509:") || strings.Contains(msg, "certificate")
}

func probeCertPin(ctx context.Context, t tlsTarget, timeout time.Duration) (certProbeStatus, string, error) {
	addr := net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
	nd := &net.Dialer{Timeout: timeout}

	// 1. Try standard CA & hostname verification first.
	d1 := tls.Dialer{
		NetDialer: nd,
		Config:    &tls.Config{ServerName: t.SNI},
	}
	conn, err := d1.DialContext(ctx, "tcp", addr)
	if err == nil {
		_ = conn.Close()
		return certProbeValid, "", nil
	}
	if !isCertVerifyError(err) {
		return certProbeFailed, "", err
	}

	// 2. Cert verification failed — fetch leaf certificate SHA-256 fingerprint for Xray pcs pinning.
	d2 := tls.Dialer{
		NetDialer: nd,
		Config: &tls.Config{
			ServerName:         t.SNI,
			InsecureSkipVerify: true, // Used strictly to read the peer cert hash for pcs pinning.
		},
	}
	conn2, err2 := d2.DialContext(ctx, "tcp", addr)
	if err2 != nil {
		return certProbeFailed, "", err2
	}
	defer conn2.Close()

	tc, ok := conn2.(*tls.Conn)
	if !ok {
		return certProbeFailed, "", errors.New("unexpected connection type")
	}
	certs := tc.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return certProbeFailed, "", errors.New("服务器未返回 TLS 证书")
	}
	sum := sha256.Sum256(certs[0].Raw)
	return certProbePinned, hex.EncodeToString(sum[:]), nil
}

// CertPinSummary reports counts from a batch TLS certificate probe.
type CertPinSummary struct {
	Pinned  int
	Valid   int
	Already int
	Skipped int
	Failed  int
}

// PinSelectedCerts probes TLS certificates for the given node IDs (in nodes)
// and injects Donut's `pcs` SHA-256 pin parameter into self-signed/mismatched nodes.
func PinSelectedCerts(
	ctx context.Context,
	nodes []Node,
	targetIDs map[string]bool,
	onProgress func(done, total int),
) ([]Node, CertPinSummary) {
	return pinSelectedCertsWithTimeout(ctx, nodes, targetIDs, 6*time.Second, onProgress)
}

func pinSelectedCertsWithTimeout(
	ctx context.Context,
	nodes []Node,
	targetIDs map[string]bool,
	timeout time.Duration,
	onProgress func(done, total int),
) ([]Node, CertPinSummary) {
	updated := make([]Node, len(nodes))
	copy(updated, nodes)

	type job struct {
		idx    int
		target tlsTarget
	}
	var jobs []job
	var summary CertPinSummary

	for i, n := range updated {
		if !targetIDs[n.ID] {
			continue
		}
		target, already, skipReason, ok := extractTLSTarget(n)
		if already {
			summary.Already++
			continue
		}
		if !ok {
			summary.Skipped++
			if skipReason != "" {
				updated[i].Note = appendNote(updated[i].Note, skipReason)
			}
			continue
		}
		jobs = append(jobs, job{idx: i, target: target})
	}

	total := len(jobs)
	if total == 0 {
		return updated, summary
	}

	const maxWorkers = 6
	workers := maxWorkers
	if total < workers {
		workers = total
	}
	jobCh := make(chan job, total)
	for _, j := range jobs {
		jobCh <- j
	}
	close(jobCh)

	var done atomic.Int32
	var mu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for j := range jobCh {
				st, pinHex, err := probeCertPin(ctx, j.target, timeout)
				mu.Lock()
				switch st {
				case certProbeValid:
					summary.Valid++
					updated[j.idx].Note = appendNote(updated[j.idx].Note, "TLS 证书有效，无需 pcs")
				case certProbePinned:
					if next, aerr := applyCertPin(updated[j.idx], pinHex); aerr == nil {
						updated[j.idx] = next
						summary.Pinned++
					} else {
						summary.Failed++
						updated[j.idx].Note = appendNote(updated[j.idx].Note, "证书探测失败："+aerr.Error())
					}
				default:
					summary.Failed++
					reason := "连接失败"
					if err != nil {
						reason = err.Error()
						if len(reason) > 48 {
							reason = reason[:48] + "…"
						}
					}
					updated[j.idx].Note = appendNote(updated[j.idx].Note, "证书探测失败："+reason)
				}
				mu.Unlock()
				d := int(done.Add(1))
				if onProgress != nil {
					onProgress(d, total)
				}
			}
		}()
	}
	wg.Wait()
	return updated, summary
}
