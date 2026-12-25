package totp

import (
	"strings"
	"testing"
	"time"
)

func TestRFC6238(t *testing.T) {
	for _, v := range []struct {
		sec  int64
		want [3]string
	}{
		{59, [3]string{"94287082", "46119246", "90693936"}},
		{1111111109, [3]string{"07081804", "68084774", "25091201"}},
		{1111111111, [3]string{"14050471", "67062674", "99943326"}},
		{1234567890, [3]string{"89005924", "91819424", "93441116"}},
		{2000000000, [3]string{"69279037", "90698825", "38618901"}},
		{20000000000, [3]string{"65353130", "77737706", "47863826"}},
	} {
		for i, alg := range []string{"SHA1", "SHA256", "SHA512"} {
			a := Account{Key: []byte(strings.Repeat("1234567890", 7)[:[]int{20, 32, 64}[i]]), Algorithm: alg, Digits: 8, Period: 30}
			if !a.Matches(v.want[i], time.Unix(v.sec, 0)) {
				t.Errorf("%s %d", alg, v.sec)
			}
		}
	}
}
func TestParse(t *testing.T) {
	a, err := Parse("gezd gnbv-gy3tqojq gezdgnbvgy3tqojq")
	if err != nil {
		t.Fatal(err)
	}
	code, left := a.Current(time.Unix(59, 999999999))
	if code != "287082" || left != 1 || a.Matches(code, time.Unix(60, 0)) {
		t.Fatal("rollover")
	}
	if _, left = a.Current(time.Unix(60, 0)); left != 30 {
		t.Fatal(left)
	}
	a, err = Parse("otpauth://totp/Test%3Ame?secret=MY%3D%3D%3D%3D%3D%3D&digits=8&algorithm=SHA-256&period=60")
	if err != nil || a.Name != "Test:me" || a.Period != 60 || a.Digits != 8 || a.Algorithm != "SHA256" {
		t.Fatal("URI")
	}
	for _, s := range []string{"", "111", "M", "AB", "MY=", "otpauth://hotp/a?secret=MY", "otpauth://totp/a?secret=MY&secret=MY", "otpauth://totp/a?secret=MY&period=0", "otpauth://totp/a?secret=MY&digits=4", "otpauth://totp/%ZZ?secret=MY"} {
		if _, err := Parse(s); err == nil {
			t.Error("expected rejection")
		}
	}
}
