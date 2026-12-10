package password

import (
	"strings"
	"testing"
)

func TestHashAndVerify(t *testing.T) {
	hash, err := Hash("Sup3rAdm1n")
	if err != nil {
		t.Fatalf("Hash error: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$") {
		t.Fatalf("unexpected hash prefix: %s", hash)
	}

	ok, err := Verify("Sup3rAdm1n", hash)
	if err != nil || !ok {
		t.Fatalf("expected Verify to succeed, ok=%v err=%v", ok, err)
	}

	ok, err = Verify("wrong-password", hash)
	if err != nil || ok {
		t.Fatalf("expected Verify to reject wrong password, ok=%v err=%v", ok, err)
	}
}

func TestVerifyInvalidFormat(t *testing.T) {
	if _, err := Verify("abc", "$bcrypt$invalid"); err == nil {
		t.Fatal("expected ErrInvalidHash for non-argon2id hash")
	}
}
