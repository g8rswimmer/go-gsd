// Package integration connects go-gsd to other systems: GitHub, whose webhooks
// link branches and pull requests to tickets and can move them, and the signing
// that both inbound and outbound webhooks share.
package integration

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const signaturePrefix = "sha256="

// Sign returns the signature header value for body: "sha256=" and the
// hex HMAC-SHA256 of the body under the secret. GitHub signs its webhooks this
// way, and so do ours.
func Sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return signaturePrefix + hex.EncodeToString(mac.Sum(nil))
}

// VerifySignature checks a signature header against body in constant time.
func VerifySignature(secret string, body []byte, header string) bool {
	if secret == "" || !strings.HasPrefix(header, signaturePrefix) {
		return false
	}
	return hmac.Equal([]byte(Sign(secret, body)), []byte(header))
}
