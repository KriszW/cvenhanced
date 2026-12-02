package password

import (
	"errors"
	"strings"
	"testing"
)

func TestHashAndVerify(t *testing.T) {
	hash1, err := Hash("Correct-Horse-Battery-Staple-1")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if !strings.HasPrefix(hash1, "$argon2id$v=19$") {
		t.Fatalf("unexpected PHC prefix: %s", hash1)
	}
	hash2, err := Hash("Correct-Horse-Battery-Staple-1")
	if err != nil {
		t.Fatalf("Hash 2: %v", err)
	}
	if hash1 == hash2 {
		t.Fatal("expected distinct per-hash random salts")
	}

	ok, err := Verify("Correct-Horse-Battery-Staple-1", hash1)
	if err != nil || !ok {
		t.Fatalf("Verify right password = (%v, %v)", ok, err)
	}
	ok, err = Verify("wrong-password", hash1)
	if err != nil || ok {
		t.Fatalf("Verify wrong password = (%v, %v)", ok, err)
	}
}

func TestValidateLengthBounds(t *testing.T) {
	if err := Validate("short"); !errors.Is(err, ErrTooShort) {
		t.Fatalf("short password error = %v, want ErrTooShort", err)
	}
	if err := Validate(strings.Repeat("a", MaxBytes+1)); !errors.Is(err, ErrTooLong) {
		t.Fatalf("long password error = %v, want ErrTooLong", err)
	}
}
