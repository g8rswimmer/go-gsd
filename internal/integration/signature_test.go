package integration

import "testing"

func TestSignatures(t *testing.T) {
	body := []byte(`{"action":"opened"}`)
	sig := Sign("secret", body)
	// The shape GitHub uses.
	if len(sig) != len("sha256=")+64 || sig[:7] != "sha256=" {
		t.Fatalf("signature = %q", sig)
	}
	if !VerifySignature("secret", body, sig) {
		t.Error("a correct signature failed")
	}
	// A reference value computed independently (Python's hmac module), so this does not
	// merely check the code against itself.
	if want := "sha256=d42142b53efbc7cf5cd20b6e074eb33707e0de3b368f698e6d6f6c824ffb8d37"; sig != want {
		t.Errorf("signature = %s, want %s", sig, want)
	}
	for name, c := range map[string]struct {
		secret string
		body   []byte
		header string
	}{
		"wrong secret":  {"other", body, sig},
		"changed body":  {"secret", []byte(`{"action":"closed"}`), sig},
		"no header":     {"secret", body, ""},
		"wrong scheme":  {"secret", body, "sha1=" + sig[7:]},
		"truncated":     {"secret", body, sig[:20]},
		"empty secret":  {"", body, Sign("", body)},
		"uppercase hex": {"secret", body, "sha256=" + upper(sig[7:])},
	} {
		if VerifySignature(c.secret, c.body, c.header) {
			t.Errorf("%s verified", name)
		}
	}
}

func upper(s string) string {
	out := []byte(s)
	for i, c := range out {
		if c >= 'a' && c <= 'f' {
			out[i] = c - 32
		}
	}
	return string(out)
}
