package donut

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func startSelfSignedTLSServer(t *testing.T) (host string, port int, wantPin string, closeFn func()) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "fake-sni.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		DNSNames:     []string{"fake-sni.example.com"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	wantPin = hex.EncodeToString(sum[:])

	cert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  key,
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				if tc, ok := conn.(*tls.Conn); ok {
					_ = tc.Handshake()
				}
			}(c)
		}
	}()
	h, pStr, _ := net.SplitHostPort(ln.Addr().String())
	p, _ := strconv.Atoi(pStr)
	return h, p, wantPin, func() { _ = ln.Close() }
}

func TestPinSelectedCertsSelfSignedTrojanAndVMess(t *testing.T) {
	host, port, wantPin, closeFn := startSelfSignedTLSServer(t)
	defer closeFn()

	vmessJSON, _ := json.Marshal(map[string]any{
		"v": "2", "ps": "VM Self", "add": host, "port": strconv.Itoa(port),
		"id": "11111111-2222-3333-4444-555555555555", "net": "tcp",
		"tls": "tls", "sni": "fake-sni.example.com",
	})
	vmessLink := "vmess://" + base64.StdEncoding.EncodeToString(vmessJSON)
	trojanLink := "trojan://pw@" + net.JoinHostPort(host, strconv.Itoa(port)) + "?security=tls&sni=fake-sni.example.com&allowInsecure=1&type=tcp#TJ%20Self"

	nodes := assignIDs([]Node{
		{Name: "TJ Self", Protocol: "trojan", Host: host, Port: port, ShareLink: trojanLink, DonutReady: true, LinkImport: true},
		{Name: "VM Self", Protocol: "vmess", Host: host, Port: port, ShareLink: vmessLink, DonutReady: true, LinkImport: true},
		{Name: "HY2", Protocol: "hysteria2", Host: host, Port: port, ShareLink: "hysteria2://pw@example.com:443#HY2", DonutReady: true, LinkImport: true},
	})

	targets := map[string]bool{"0": true, "1": true, "2": true}
	updated, sum := pinSelectedCertsWithTimeout(context.Background(), nodes, targets, 3*time.Second, nil)

	if sum.Pinned != 2 || sum.Skipped != 1 || sum.Failed != 0 {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	tu, err := url.Parse(updated[0].ShareLink)
	if err != nil {
		t.Fatal(err)
	}
	if tu.Query().Get("pcs") != wantPin {
		t.Errorf("trojan pcs = %q, want %q", tu.Query().Get("pcs"), wantPin)
	}
	if tu.Query().Has("allowInsecure") {
		t.Errorf("allowInsecure should be removed from %s", updated[0].ShareLink)
	}

	vm, err := decodeVMessJSON(updated[1].ShareLink)
	if err != nil {
		t.Fatal(err)
	}
	if vm["pcs"] != wantPin {
		t.Errorf("vmess pcs = %v, want %q", vm["pcs"], wantPin)
	}
	if !strings.Contains(updated[2].Note, "QUIC/UDP") {
		t.Errorf("hysteria2 expected QUIC skip note, got %q", updated[2].Note)
	}
}
