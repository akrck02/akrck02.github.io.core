// Package webhook verifies and handles GitHub webhook deliveries.
//
// It lives on the writer side (the CLI daemon), never in the public read-only
// API. A verified push triggers a sync; verification uses the HMAC-SHA256
// signature GitHub sends in X-Hub-Signature-256.
package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
)

const signaturePrefix = "sha256="

// maxBody caps how much of a delivery we read (GitHub payloads are small).
const maxBody = 5 << 20 // 5 MiB

// Verify reports whether signature matches HMAC-SHA256(body, secret). It is
// constant-time and fails closed on an empty secret or malformed signature.
func Verify(secret, signature string, body []byte) bool {
	if secret == "" || !strings.HasPrefix(signature, signaturePrefix) {
		return false
	}
	want := signature[len(signaturePrefix):]

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	got := hex.EncodeToString(mac.Sum(nil))

	return hmac.Equal([]byte(got), []byte(want))
}

// IsPush reports whether the X-GitHub-Event header names a push event.
func IsPush(event string) bool { return event == "push" }

// Handler returns an http.Handler for POST /webhooks/github. onPush is invoked
// (synchronously — keep it fast, e.g. a non-blocking trigger) for verified push
// deliveries. Responses: 202 push accepted, 200 ping, 204 ignored event,
// 401 bad signature, 400 unreadable body.
func Handler(secret string, onPush func()) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
		if err != nil {
			http.Error(w, "unreadable body", http.StatusBadRequest)
			return
		}

		if !Verify(secret, r.Header.Get("X-Hub-Signature-256"), body) {
			http.Error(w, "invalid signature", http.StatusUnauthorized)
			return
		}

		switch event := r.Header.Get("X-GitHub-Event"); {
		case event == "ping":
			w.WriteHeader(http.StatusOK)
		case IsPush(event):
			onPush()
			w.WriteHeader(http.StatusAccepted)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}
}
