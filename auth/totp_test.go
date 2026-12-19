package auth

import (
	"testing"
	"time"
)

func TestTOTPCodeCannotBeUsedTwice(t *testing.T) {
	secret := NewTOTPSecret()
	now := time.Unix(1_800_000_015, 0)
	code, err := TOTPCode(secret, now)
	if err != nil {
		t.Fatal(err)
	}
	step, ok := verifyTOTPAt(secret, code, 0, now)
	if !ok || step != now.Unix()/30 {
		t.Fatalf("fresh code refused: %d %v", step, ok)
	}
	if _, ok := verifyTOTPAt(secret, code, step, now); ok {
		t.Fatal("the same code worked twice")
	}
	if _, ok := verifyTOTPAt(secret, code, step, now.Add(25*time.Second)); ok {
		t.Fatal("the same code worked again within the drift window")
	}
	next, _ := TOTPCode(secret, now.Add(30*time.Second))
	if s, ok := verifyTOTPAt(secret, next, step, now.Add(30*time.Second)); !ok || s != step+1 {
		t.Fatalf("the next code was refused: %d %v", s, ok)
	}
	old, _ := TOTPCode(secret, now.Add(-30*time.Second))
	if _, ok := verifyTOTPAt(secret, old, step, now); ok {
		t.Fatal("a code older than the last used one worked")
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef"} {
		if _, ok := verifyTOTPAt(secret, bad, 0, now); ok {
			t.Fatalf("%q accepted", bad)
		}
	}
	if !VerifyTOTP(secret, mustCode(t, secret, time.Now())) {
		t.Fatal("VerifyTOTP refused a current code")
	}
}

func mustCode(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	c, err := TOTPCode(secret, at)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
