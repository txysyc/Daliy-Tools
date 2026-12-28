// Package chatgpt holds pure data structures, format parsing, and group helpers
// for storing ChatGPT accounts locally without performing any online checks.
package chatgpt

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"dailytools/internal/totp"
)

// Groups lists all supported ChatGPT account types in canonical display order.
var Groups = []string{"TEAM1X", "TEAM5X", "TEAM10X", "Plus", "PRO100", "PRO200", "PRO500"}

// UngroupedKey is the virtual filter key used for accounts without any checked group.
const UngroupedKey = "__ungrouped__"

// Account stores one ChatGPT account entry.
// No real account verification or URL probing is ever performed; Secret and
// MailURL are kept as entered.
type Account struct {
	ID       string   `json:"id"`
	Username string   `json:"username"`
	Password string   `json:"password"`
	Secret   string   `json:"secret,omitempty"`
	MailURL  string   `json:"mail_url,omitempty"`
	Groups   []string `json:"groups,omitempty"`
	Note     string   `json:"note,omitempty"`
}

// NewID generates a random opaque identifier for an account entry.
func NewID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b[:])
}

// NormalizeGroups deduplicates and orders group labels according to Groups.
func NormalizeGroups(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	present := make(map[string]bool, len(Groups))
	for _, g := range in {
		trimmed := strings.TrimSpace(g)
		for _, canon := range Groups {
			if strings.EqualFold(trimmed, canon) {
				present[canon] = true
				break
			}
		}
	}
	var out []string
	for _, canon := range Groups {
		if present[canon] {
			out = append(out, canon)
		}
	}
	return out
}

// HasGroup reports whether the account belongs to the given group (or UngroupedKey).
func (a Account) HasGroup(group string) bool {
	if group == UngroupedKey {
		return len(NormalizeGroups(a.Groups)) == 0
	}
	for _, g := range a.Groups {
		if strings.EqualFold(strings.TrimSpace(g), group) {
			return true
		}
	}
	return false
}

// MatchesGroups reports whether the account matches any checked filter group.
// When no filter is active (all false or empty map), it returns true.
func (a Account) MatchesGroups(selected map[string]bool) bool {
	anySelected := false
	for _, on := range selected {
		if on {
			anySelected = true
			break
		}
	}
	if !anySelected {
		return true
	}
	for g, on := range selected {
		if on && a.HasGroup(g) {
			return true
		}
	}
	return false
}

// FormatLine formats the account as 账号-密码[-2FA][-邮箱链接].
func (a Account) FormatLine() string {
	parts := []string{a.Username, a.Password}
	if sec := strings.TrimSpace(a.Secret); sec != "" {
		parts = append(parts, sec)
	}
	if u := strings.TrimSpace(a.MailURL); u != "" {
		parts = append(parts, u)
	}
	return strings.Join(parts, "-")
}

// IsSafeMailURL reports whether raw is an http:// or https:// URL safe to hand
// to the system browser when explicitly clicked by the user.
func IsSafeMailURL(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsFunc(s, unicode.IsControl) {
		return false
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != ""
}

// ParseTOTP attempts to parse Secret using internal/totp.
// Invalid or empty secrets return ok=false without preventing storage.
func (a Account) ParseTOTP() (totp.Account, bool) {
	raw := strings.TrimSpace(a.Secret)
	if raw == "" {
		return totp.Account{}, false
	}
	acc, err := totp.Parse(raw)
	if err != nil || !acc.Valid() {
		return totp.Account{}, false
	}
	acc.Name = strings.TrimSpace(a.Username)
	return acc, true
}

// PrimaryBadge returns the first normalized group label, or empty if ungrouped.
func (a Account) PrimaryBadge() string {
	norm := NormalizeGroups(a.Groups)
	if len(norm) == 0 {
		return ""
	}
	return norm[0]
}

// Validate checks only minimal storage invariants (non-empty username, valid ID).
// It intentionally does not validate email format, password strength, or 2FA syntax.
func Validate(a Account) error {
	if strings.TrimSpace(a.ID) == "" || strings.ContainsFunc(a.ID, unicode.IsControl) {
		return errors.New("账号 ID 无效")
	}
	if strings.TrimSpace(a.Username) == "" {
		return errors.New("账号不能为空")
	}
	return nil
}

// ValidateList verifies every account in the slice and rejects duplicate IDs.
func ValidateList(accounts []Account) error {
	seen := make(map[string]bool, len(accounts))
	for _, a := range accounts {
		if err := Validate(a); err != nil {
			return err
		}
		if seen[a.ID] {
			return errors.New("存在重复的账号 ID")
		}
		seen[a.ID] = true
	}
	return nil
}

// ParseLine parses a single entry in the form:
// 账号-密码[-2FABase32字符串][-邮箱链接]
// Delimiters supported in priority order: "----", "---", "--", "|", "\t", "-".
// Diagnostic errors never echo passwords or 2FA secrets.
func ParseLine(raw string) (Account, error) {
	s := strings.TrimPrefix(raw, "\ufeff")
	s = strings.TrimSpace(s)
	if s == "" {
		return Account{}, errors.New("输入不能为空")
	}

	// Check explicit multi-char / unambiguous delimiters before single "-".
	for _, sep := range []string{"----", "---", "--", "|", "\t"} {
		if strings.Contains(s, sep) {
			return parseDelimited(s, sep)
		}
	}

	// Single-hyphen mode: peel off optional trailing http(s):// email link first
	// so hyphens inside the URL never break field splitting.
	rest, mailURL := peelTrailingURL(s, "-")

	// Preserve otpauth:// URI intact even if its label contains hyphens.
	if idx := strings.Index(strings.ToLower(rest), "otpauth://"); idx > 0 && rest[idx-1] == '-' {
		prefix := rest[:idx-1]
		secret := strings.TrimSpace(rest[idx:])
		user, pass, err := splitUserPass(prefix)
		if err != nil {
			return Account{}, err
		}
		return Account{Username: user, Password: pass, Secret: secret, MailURL: mailURL}, nil
	}

	parts := strings.Split(rest, "-")
	var acc Account
	acc.MailURL = mailURL
	switch len(parts) {
	case 1:
		return Account{}, errors.New("格式应为：账号-密码-2FABase32字符串（可选邮箱链接）")
	case 2:
		acc.Username = strings.TrimSpace(parts[0])
		acc.Password = parts[1]
	case 3:
		acc.Username = strings.TrimSpace(parts[0])
		acc.Password = parts[1]
		acc.Secret = strings.TrimSpace(parts[2])
	default:
		userEnd := 0
		if !strings.Contains(parts[0], "@") {
			for i := 1; i < len(parts)-2; i++ {
				if strings.Contains(parts[i], "@") {
					userEnd = i
					break
				}
			}
		}
		secretStart := len(parts) - 1
		if !isSubstantialTOTP(parts[secretStart]) {
			ref := strings.TrimSpace(parts[secretStart])
			if ref == "" || len(ref) < 4 {
				if prev := strings.TrimSpace(parts[secretStart-1]); len(prev) >= 4 {
					ref = prev
				}
			}
			refUpper := isAllUpperOrDigit(ref)
			refLower := isAllLowerOrDigit(ref)
			refLen := len(ref)
			// Extend leftward across uniformly formatted Base32 chunks (e.g. GEZD-GNBV-GY3T-QOJQ)
			// without greedily swallowing lowercase/different-length password segments.
			candStart := secretStart
			for k := secretStart - 1; k >= userEnd+2; k-- {
				chunk := strings.TrimSpace(parts[k])
				if !isBase32Chunk(chunk) {
					break
				}
				if refLen >= 4 && len(chunk) != refLen {
					break
				}
				if refUpper && !isAllUpperOrDigit(chunk) {
					break
				}
				if refLower && !isAllLowerOrDigit(chunk) {
					break
				}
				candStart = k
			}
			if candStart < secretStart && isSubstantialMultiChunkTOTP(strings.Join(parts[candStart:], "-")) {
				secretStart = candStart
			}
		}
		acc.Username = strings.TrimSpace(strings.Join(parts[:userEnd+1], "-"))
		acc.Password = strings.Join(parts[userEnd+1:secretStart], "-")
		acc.Secret = strings.TrimSpace(strings.Join(parts[secretStart:], "-"))
	}

	if acc.Username == "" {
		return Account{}, errors.New("账号不能为空")
	}
	return acc, nil
}

func parseDelimited(s, sep string) (Account, error) {
	rest, mailURL := peelTrailingURL(s, sep)
	parts := strings.Split(rest, sep)
	if len(parts) < 2 {
		if mailURL != "" && strings.Contains(rest, "-") {
			user, pass, err := splitUserPass(rest)
			if err != nil {
				return Account{}, err
			}
			return Account{Username: user, Password: pass, MailURL: mailURL}, nil
		}
		return Account{}, errors.New("格式应为：账号-密码-2FABase32字符串（可选邮箱链接）")
	}
	acc := Account{
		Username: strings.TrimSpace(parts[0]),
		MailURL:  mailURL,
	}
	switch len(parts) {
	case 2:
		acc.Password = parts[1]
	case 3:
		acc.Password = parts[1]
		acc.Secret = strings.TrimSpace(parts[2])
	default:
		// If 4+ parts remain after peeling any trailing URL, keep middle segments
		// intact as password when last part isn't empty/URL, or take explicit fields
		// when 4th part looks like a link/blank.
		if len(parts) == 4 && mailURL == "" && strings.TrimSpace(parts[3]) == "" {
			acc.Password = parts[1]
			acc.Secret = strings.TrimSpace(parts[2])
		} else {
			acc.Password = strings.Join(parts[1:len(parts)-1], sep)
			acc.Secret = strings.TrimSpace(parts[len(parts)-1])
		}
	}
	if acc.Username == "" {
		return Account{}, errors.New("账号不能为空")
	}
	return acc, nil
}

func peelTrailingURL(s, sep string) (string, string) {
	lower := strings.ToLower(s)
	idx := -1
	for _, marker := range []string{sep + "https://", sep + "http://"} {
		if pos := strings.LastIndex(lower, marker); pos > idx {
			idx = pos
		}
	}
	if idx <= 0 {
		return s, ""
	}
	prefix := s[:idx]
	// Ensure at least username and password remain before the URL.
	if !strings.Contains(prefix, sep) {
		return s, ""
	}
	candidate := strings.TrimSpace(s[idx+len(sep):])
	if !IsSafeMailURL(candidate) {
		return s, ""
	}
	return prefix, candidate
}

func splitUserPass(prefix string) (string, string, error) {
	parts := strings.Split(prefix, "-")
	if len(parts) < 2 {
		return "", "", errors.New("格式应为：账号-密码-2FABase32字符串")
	}
	userEnd := 0
	if !strings.Contains(parts[0], "@") {
		for i := 1; i < len(parts)-1; i++ {
			if strings.Contains(parts[i], "@") {
				userEnd = i
				break
			}
		}
	}
	user := strings.TrimSpace(strings.Join(parts[:userEnd+1], "-"))
	pass := strings.Join(parts[userEnd+1:], "-")
	if user == "" {
		return "", "", errors.New("账号不能为空")
	}
	return user, pass, nil
}

func isSubstantialTOTP(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 8 {
		return false
	}
	acc, err := totp.Parse(trimmed)
	return err == nil && acc.Valid() && len(acc.Key) >= 5
}

func isSubstantialMultiChunkTOTP(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 16 {
		return false
	}
	acc, err := totp.Parse(trimmed)
	return err == nil && acc.Valid() && len(acc.Key) >= 10
}

func isBase32Chunk(c string) bool {
	c = strings.TrimSpace(c)
	if c == "" {
		return false
	}
	for _, r := range c {
		ok := (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '2' && r <= '7') || r == '=' || r == ' '
		if !ok {
			return false
		}
	}
	return true
}

func isAllUpperOrDigit(s string) bool {
	hasLetter := false
	for _, r := range s {
		if r >= 'a' && r <= 'z' {
			return false
		}
		if r >= 'A' && r <= 'Z' {
			hasLetter = true
		}
	}
	return hasLetter
}

func isAllLowerOrDigit(s string) bool {
	hasLetter := false
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			return false
		}
		if r >= 'a' && r <= 'z' {
			hasLetter = true
		}
	}
	return hasLetter
}

// ParseBatch parses multi-line input (skipping blank lines), assigns normalized
// defaultGroups and fresh IDs, and returns line-numbered errors without leaking secrets.
func ParseBatch(raw string, defaultGroups []string) ([]Account, []string) {
	normGroups := NormalizeGroups(defaultGroups)
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var accounts []Account
	var errs []string
	for i, line := range lines {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		if line == "" {
			continue
		}
		acc, err := ParseLine(line)
		if err != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行：%s", i+1, err.Error()))
			continue
		}
		acc.ID = NewID()
		acc.Groups = slices.Clone(normGroups)
		accounts = append(accounts, acc)
	}
	return accounts, errs
}
