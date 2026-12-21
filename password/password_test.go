package password

import (
	"errors"
	"strings"
	"testing"
)

func TestHashVerifyAndRehash(t *testing.T) {
	a, err := Hash("hello 🌍")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Hash("hello 🌍")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("salt should make hashes unique")
	}
	if !strings.HasPrefix(a, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatal(a)
	}
	valid, err := Verify("hello 🌍", a)
	if err != nil || !valid {
		t.Fatalf("valid=%v err=%v", valid, err)
	}
	valid, err = Verify("incorrect", a)
	if err != nil || valid {
		t.Fatalf("valid=%v err=%v", valid, err)
	}
	upgrade, err := NeedsRehash(a)
	if err != nil || upgrade {
		t.Fatalf("upgrade=%v err=%v", upgrade, err)
	}
}

func TestInvalidInputAndCostBounds(t *testing.T) {
	if _, err := Hash(""); !errors.Is(err, ErrInvalidPassword) {
		t.Fatal(err)
	}
	if _, err := Hash(strings.Repeat("x", maxPasswordBytes+1)); !errors.Is(err, ErrInvalidPassword) {
		t.Fatal(err)
	}
	for _, encoded := range []string{
		"", "not-a-hash", "$argon2id$v=19$m=9999999,t=2,p=1$AAAA$AAAA",
		"$argon2id$v=19$m=19456,t=999,p=1$AAAA$AAAA",
		"$argon2id$v=19$m=19456,t=2,p=0$AAAA$AAAA",
	} {
		if _, err := Verify("abc", encoded); !errors.Is(err, ErrInvalidHash) {
			t.Errorf("%q: %v", encoded, err)
		}
	}
}
