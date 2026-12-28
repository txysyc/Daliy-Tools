package chatgpt

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const fakeBase32 = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestParseLine(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		user string
		pass string
		sec  string
		mail string
	}{
		{
			name: "standard",
			raw:  "demo-user@example.invalid-FakePass!2026-" + fakeBase32,
			user: "demo-user@example.invalid",
			pass: "FakePass!2026",
			sec:  fakeBase32,
		},
		{
			name: "hyphenated password",
			raw:  "alice@example.invalid-fake-pass-2026-" + fakeBase32,
			user: "alice@example.invalid",
			pass: "fake-pass-2026",
			sec:  fakeBase32,
		},
		{
			name: "hyphenated base32 secret",
			raw:  "bob@example.invalid-fake-pass-GEZD-GNBV-GY3T-QOJQ",
			user: "bob@example.invalid",
			pass: "fake-pass",
			sec:  "GEZD-GNBV-GY3T-QOJQ",
		},
		{
			name: "long hyphenated base32 secret",
			raw:  "bob2@example.invalid-fake-pass-GEZD-GNBV-GY3T-QOJQ-GEZD-GNBV-GY3T-QOJQ",
			user: "bob2@example.invalid",
			pass: "fake-pass",
			sec:  "GEZD-GNBV-GY3T-QOJQ-GEZD-GNBV-GY3T-QOJQ",
		},
		{
			name: "lowercase hyphenated base32 secret",
			raw:  "bob3@example.invalid-passwd-123-gezd-gnbv-gy3t-qojq",
			user: "bob3@example.invalid",
			pass: "passwd-123",
			sec:  "gezd-gnbv-gy3t-qojq",
		},
		{
			name: "four dash delimiter",
			raw:  "carol@example.invalid----fake-pass----" + fakeBase32,
			user: "carol@example.invalid",
			pass: "fake-pass",
			sec:  fakeBase32,
		},
		{
			name: "three dash delimiter with mail url",
			raw:  "carol3@example.invalid---fake-pass---" + fakeBase32 + "---https://mail-box.example.invalid/inbox?u=1",
			user: "carol3@example.invalid",
			pass: "fake-pass",
			sec:  fakeBase32,
			mail: "https://mail-box.example.invalid/inbox?u=1",
		},
		{
			name: "two dash delimiter",
			raw:  "carol2@example.invalid--fake-pass--" + fakeBase32,
			user: "carol2@example.invalid",
			pass: "fake-pass",
			sec:  fakeBase32,
		},
		{
			name: "two dash delimiter with mail url containing double dash",
			raw:  "carol2m@example.invalid--pass--sec--" + "https://mail.example.invalid/a--b",
			user: "carol2m@example.invalid",
			pass: "pass",
			sec:  "sec",
			mail: "https://mail.example.invalid/a--b",
		},
		{
			name: "single dash with hyphenated mail url",
			raw:  "u@example.invalid-FakePass-" + fakeBase32 + "-https://my-mail.example.invalid/login-page?id=a-b",
			user: "u@example.invalid",
			pass: "FakePass",
			sec:  fakeBase32,
			mail: "https://my-mail.example.invalid/login-page?id=a-b",
		},
		{
			name: "single dash without 2fa with mail url",
			raw:  "u2@example.invalid-FakePass-https://mail.example.invalid/in",
			user: "u2@example.invalid",
			pass: "FakePass",
			mail: "https://mail.example.invalid/in",
		},
		{
			name: "pipe delimiter with mail url",
			raw:  "p@example.invalid|FakePass|" + fakeBase32 + "|https://mail.example.invalid",
			user: "p@example.invalid",
			pass: "FakePass",
			sec:  fakeBase32,
			mail: "https://mail.example.invalid",
		},
		{
			name: "tab delimiter",
			raw:  "t@example.invalid\tFakePass\t" + fakeBase32,
			user: "t@example.invalid",
			pass: "FakePass",
			sec:  fakeBase32,
		},
		{
			name: "without 2fa",
			raw:  "dave@example.invalid-FakeOnlyPass",
			user: "dave@example.invalid",
			pass: "FakeOnlyPass",
			sec:  "",
		},
		{
			name: "non-base32 stored without verification",
			raw:  "fake_account_01-simplepass-NOT_VALID_BASE32",
			user: "fake_account_01",
			pass: "simplepass",
			sec:  "NOT_VALID_BASE32",
		},
		{
			name: "otpauth uri with hyphen label",
			raw:  "eve@example.invalid-FakePass-otpauth://totp/My-Demo?secret=" + fakeBase32,
			user: "eve@example.invalid",
			pass: "FakePass",
			sec:  "otpauth://totp/My-Demo?secret=" + fakeBase32,
		},
		{
			name: "trailing spaces and bom",
			raw:  "\ufeff  frank@example.invalid-FakePass- " + fakeBase32 + "  ",
			user: "frank@example.invalid",
			pass: "FakePass",
			sec:  fakeBase32,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseLine(tc.raw)
			if err != nil {
				t.Fatalf("ParseLine(%q) error: %v", tc.raw, err)
			}
			if got.Username != tc.user || got.Password != tc.pass || got.Secret != tc.sec || got.MailURL != tc.mail {
				t.Fatalf("got (%q, %q, %q, %q), want (%q, %q, %q, %q)", got.Username, got.Password, got.Secret, got.MailURL, tc.user, tc.pass, tc.sec, tc.mail)
			}
		})
	}

	if IsSafeMailURL("file:///C:/Windows/System32/cmd.exe") || IsSafeMailURL("javascript:alert(1)") || IsSafeMailURL("not-a-url") {
		t.Fatal("unsafe URL must be rejected")
	}
	if !IsSafeMailURL("https://mail.example.invalid/inbox") || !IsSafeMailURL("http://mail.example.invalid") {
		t.Fatal("http/https URL should be allowed")
	}

	for _, bad := range []string{"", "   ", "onlyusername", "-FakePass-" + fakeBase32} {
		if _, err := ParseLine(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		} else if strings.Contains(err.Error(), fakeBase32) || strings.Contains(err.Error(), "FakePass") {
			t.Errorf("error leaked secret: %v", err)
		}
	}
}

func TestGroupsAndTOTP(t *testing.T) {
	got := NormalizeGroups([]string{"pro500", "PLUS", "Business", "team10x", "unknown", "TEAM1X", "plus"})
	want := []string{"TEAM1X", "TEAM10X", "Plus", "PRO500"}
	if !slices.Equal(got, want) {
		t.Fatalf("NormalizeGroups = %v, want %v", got, want)
	}

	a := Account{
		ID:       NewID(),
		Username: "demo@example.invalid",
		Password: "FakePassword",
		Secret:   fakeBase32,
		Groups:   got,
	}
	if !a.HasGroup("Plus") || !a.HasGroup("TEAM1X") || !a.HasGroup("TEAM10X") || a.HasGroup("PRO100") || a.HasGroup("Business") {
		t.Fatalf("HasGroup mismatch for %v", a.Groups)
	}
	if a.HasGroup(UngroupedKey) {
		t.Fatal("grouped account should not match UngroupedKey")
	}
	if !a.MatchesGroups(nil) || !a.MatchesGroups(map[string]bool{"PRO500": true}) || a.MatchesGroups(map[string]bool{"PRO200": true}) {
		t.Fatal("MatchesGroups mismatch")
	}
	if a.PrimaryBadge() != "TEAM1X" {
		t.Fatalf("PrimaryBadge = %q, want TEAM1X", a.PrimaryBadge())
	}

	totpAcc, ok := a.ParseTOTP()
	if !ok {
		t.Fatal("expected valid TOTP secret")
	}
	code, _ := totpAcc.Current(time.Unix(59, 0))
	if code != "287082" {
		t.Fatalf("unexpected TOTP code %q, want 287082", code)
	}

	// Non-Base32 secrets still pass storage validation.
	nonB32 := Account{ID: NewID(), Username: "plain@example.invalid", Password: "pw", Secret: "not-base32"}
	if err := Validate(nonB32); err != nil {
		t.Fatalf("Validate should not reject non-Base32 secret: %v", err)
	}
	if _, ok := nonB32.ParseTOTP(); ok {
		t.Fatal("expected ParseTOTP to return false for invalid Base32")
	}
	if !nonB32.HasGroup(UngroupedKey) {
		t.Fatal("expected ungrouped account to match UngroupedKey")
	}
}

func TestParseBatch(t *testing.T) {
	raw := "\nfake1@example.invalid-PassOne-" + fakeBase32 + "\r\nbadline\nfake2@example.invalid-PassTwo-raw2fa\n  \n"
	accs, errs := ParseBatch(raw, []string{"pro200", "team5x"})
	if len(accs) != 2 || len(errs) != 1 {
		t.Fatalf("got %d accounts and %d errors: %v", len(accs), len(errs), errs)
	}
	if accs[0].ID == "" || accs[1].ID == "" || accs[0].ID == accs[1].ID {
		t.Fatalf("expected unique non-empty IDs: %+v", accs)
	}
	if !slices.Equal(accs[0].Groups, []string{"TEAM5X", "PRO200"}) {
		t.Fatalf("unexpected groups: %v", accs[0].Groups)
	}
	if !strings.HasPrefix(errs[0], "第 3 行：") {
		t.Fatalf("expected line-numbered error, got %q", errs[0])
	}
	if err := ValidateList(accs); err != nil {
		t.Fatalf("ValidateList failed: %v", err)
	}
}
