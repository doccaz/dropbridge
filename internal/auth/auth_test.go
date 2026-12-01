package auth

import (
	"strings"
	"testing"
	"time"
)

func TestPasswordHashVerify(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil || !strings.HasPrefix(h, "$argon2id$") {
		t.Fatalf("hash: %q %v", h, err)
	}
	if !VerifyPassword(h, "correct horse") {
		t.Fatal("right password must verify")
	}
	for _, bad := range []string{"", "correct horse ", "Correct horse", "wrong"} {
		if VerifyPassword(h, bad) {
			t.Errorf("password %q must not verify", bad)
		}
	}
	h2, _ := HashPassword("correct horse")
	if h == h2 {
		t.Fatal("salts must differ between hashes")
	}
}

func TestVerifyRejectsMalformed(t *testing.T) {
	for _, h := range []string{"", "plain", "$argon2id$", "$argon2id$v=19$m=1,t=1,p=1$!!$!!", "$bcrypt$x$y$z$w", "$argon2id$v=19$m=999999999,t=1,p=1$AAAA$AAAA"} {
		if VerifyPassword(h, "x") {
			t.Errorf("malformed hash %q must not verify", h)
		}
	}
	if VerifyPassword("", "") {
		t.Fatal("empty hash must never verify, even for an empty password")
	}
}

func TestNewTokenUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		tok, err := NewToken()
		if err != nil || len(tok) < 22 || strings.ContainsAny(tok, "/+= ") {
			t.Fatalf("bad token %q %v", tok, err)
		}
		if seen[tok] {
			t.Fatal("duplicate token")
		}
		seen[tok] = true
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := NewLimiter(3, time.Minute)
	l.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if !l.Allow("1.2.3.4") {
			t.Fatalf("attempt %d should be allowed", i)
		}
		l.Fail("1.2.3.4")
	}
	if l.Allow("1.2.3.4") {
		t.Fatal("must lock after 3 failures")
	}
	if !l.Allow("5.6.7.8") {
		t.Fatal("other keys unaffected")
	}
	now = now.Add(61 * time.Second)
	if !l.Allow("1.2.3.4") {
		t.Fatal("must unlock after the window")
	}
	l.Fail("1.2.3.4")
	l.Success("1.2.3.4")
	for i := 0; i < 2; i++ {
		l.Fail("1.2.3.4")
	}
	if !l.Allow("1.2.3.4") {
		t.Fatal("success must reset the failure count")
	}
}

func TestLimiterBoundsMemory(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := NewLimiter(1, time.Second)
	l.now = func() time.Time { return now }
	for i := 0; i < 1000; i++ {
		l.Fail(strings.Repeat("a", i%50) + string(rune('A'+i%26)) + time.Duration(i).String())
	}
	now = now.Add(time.Hour)
	l.Allow("trigger-gc")
	if n := l.size(); n > 1 {
		t.Fatalf("expired entries must be purged, have %d", n)
	}
}
