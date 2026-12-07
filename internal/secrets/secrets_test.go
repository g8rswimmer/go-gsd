package secrets

import (
	"encoding/base64"
	"strings"
	"testing"
)

func key() string { return base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))) }

func TestSealAndOpen(t *testing.T) {
	b, err := New(key())
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := b.Seal("whsec_123")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sealed), "whsec_123") {
		t.Error("the sealed value contains the plaintext")
	}
	if got, err := b.Open(sealed); err != nil || got != "whsec_123" {
		t.Errorf("open = %q, %v", got, err)
	}
	other, _ := Seal2(t)
	if _, err := b.Open(other); err == nil {
		t.Error("a value sealed with another key opened")
	}
	again, _ := b.Seal("whsec_123")
	if string(again) == string(sealed) {
		t.Error("sealing twice gave the same bytes: the nonce is not random")
	}
	if _, err := b.Open(sealed[:5]); err == nil {
		t.Error("a truncated value opened")
	}
}

// Seal2 seals with a different key.
func Seal2(t *testing.T) ([]byte, error) {
	t.Helper()
	b, err := New(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("z", 32))))
	if err != nil {
		t.Fatal(err)
	}
	return b.Seal("whsec_123")
}

func TestKeyValidation(t *testing.T) {
	if b, err := New(""); b != nil || err != nil {
		t.Errorf("an empty key should give no box and no error: %v %v", b, err)
	}
	var none *Box
	if _, err := none.Seal("x"); err != ErrNoKey {
		t.Errorf("sealing without a key = %v", err)
	}
	if _, err := none.Open([]byte("x")); err != ErrNoKey {
		t.Errorf("opening without a key = %v", err)
	}
	for _, bad := range []string{"not base64!!", base64.StdEncoding.EncodeToString([]byte("short"))} {
		if _, err := New(bad); err == nil {
			t.Errorf("key %q accepted", bad)
		}
	}
}

func TestTokensAreRandom(t *testing.T) {
	a, _ := Token(24)
	b, _ := Token(24)
	if a == b || len(a) < 30 {
		t.Errorf("tokens %q %q", a, b)
	}
}
