// Package totp implements RFC 6238 for the owner's authenticator accounts.
package totp

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Account struct {
	Name      string
	Tag       string `json:"tag,omitempty"`
	Key       []byte
	Algorithm string
	Digits    int
	Period    int
}

var algorithms = map[string]func() hash.Hash{"SHA1": sha1.New, "SHA256": sha256.New, "SHA512": sha512.New}
var invalid = errors.New("密钥格式有误，请使用 Base32 字符 A–Z、2–7")
var badURI = errors.New("链接无效，仅支持 otpauth://totp/ 链接")

func (a Account) Valid() bool {
	return len(a.Key) > 0 && len(a.Key) <= 1024 && algorithms[a.Algorithm] != nil &&
		(a.Digits == 6 || a.Digits == 8) && a.Period >= 1 && a.Period <= 3600
}

func ValidName(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 80 &&
		!strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) })
}

// ValidTag validates an optional account type label (empty is allowed).
func ValidTag(s string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(s)) <= 40 &&
		!strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) })
}

// NormalizeTag trims whitespace and applies canonical brand casing for known labels.
func NormalizeTag(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.EqualFold(s, "chatgpt") {
		return "ChatGPT"
	}
	return s
}

// Parse never returns a diagnostic containing the original URI or key.
func Parse(raw string) (Account, error) {
	s := strings.TrimSpace(raw)
	a := Account{Algorithm: "SHA1", Digits: 6, Period: 30}
	if len(s) > 8192 {
		return Account{}, errors.New("密钥或链接过长")
	}
	if strings.Contains(s, ":") {
		u, err := url.Parse(s)
		if err != nil || u.Scheme != "otpauth" || !strings.EqualFold(u.Host, "totp") || u.User != nil || u.Fragment != "" {
			return Account{}, badURI
		}
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return Account{}, badURI
		}
		for _, v := range q {
			if len(v) != 1 {
				return Account{}, badURI
			}
		}
		a.Name = strings.TrimSpace(strings.TrimPrefix(u.Path, "/"))
		if issuer := strings.TrimSpace(q.Get("issuer")); issuer != "" && !strings.Contains(a.Name, ":") {
			a.Name = strings.TrimSuffix(issuer+": "+a.Name, ": ")
		}
		if !ValidName(a.Name) {
			a.Name = ""
		}
		if q.Has("algorithm") {
			a.Algorithm = strings.ReplaceAll(strings.ToUpper(q.Get("algorithm")), "-", "")
		}
		if q.Has("digits") {
			a.Digits, _ = strconv.Atoi(q.Get("digits"))
		}
		if q.Has("period") {
			a.Period, _ = strconv.Atoi(q.Get("period"))
		}
		s = q.Get("secret")
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		if r >= 'a' && r <= 'z' {
			return r - 'a' + 'A'
		}
		return r
	}, s)
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	if strings.Contains(s, "=") {
		enc = base32.StdEncoding
	}
	key, err := enc.DecodeString(s)
	if err != nil || len(key) == 0 || len(key) > 1024 || enc.EncodeToString(key) != s {
		return Account{}, invalid
	}
	a.Key = key
	if !a.Valid() {
		return Account{}, errors.New("仅支持 SHA1/256/512、6 或 8 位、1–3600 秒周期")
	}
	return a, nil
}

// Current returns the zero-padded code and whole seconds until rollover.
func (a Account) Current(now time.Time) (string, int) {
	if !a.Valid() || now.Unix() < 0 {
		return "", 0
	}
	period := int64(a.Period)
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(now.Unix()/period))
	mac := hmac.New(algorithms[a.Algorithm], a.Key)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 15
	n := binary.BigEndian.Uint32(sum[offset:]) & 0x7fffffff
	mod := uint32(1000000)
	if a.Digits == 8 {
		mod = 100000000
	}
	return fmt.Sprintf("%0*d", a.Digits, n%mod), int(period - now.Unix()%period)
}

func (a Account) Matches(s string, now time.Time) bool {
	expected, _ := a.Current(now)
	return expected != "" && hmac.Equal([]byte(expected), []byte(strings.TrimSpace(s)))
}
