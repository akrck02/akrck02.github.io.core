package webhook_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akrck02/akrck02.github.io.core/webhook"
)

func sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerify(t *testing.T) {
	secret := "s3cr3t"
	body := []byte(`{"zen":"ok"}`)
	good := sign(secret, body)

	cases := []struct {
		name      string
		secret    string
		signature string
		body      []byte
		want      bool
	}{
		{"valid", secret, good, body, true},
		{"wrong secret", "other", good, body, false},
		{"tampered body", secret, good, []byte(`{"zen":"no"}`), false},
		{"missing prefix", secret, strings.TrimPrefix(good, "sha256="), body, false},
		{"empty secret", "", good, body, false},
		{"empty signature", secret, "", body, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := webhook.Verify(c.secret, c.signature, c.body); got != c.want {
				t.Errorf("Verify = %v, want %v", got, c.want)
			}
		})
	}
}

func TestHandler(t *testing.T) {
	secret := "s3cr3t"
	body := []byte(`{"ref":"refs/heads/master"}`)

	post := func(event, signature string, b []byte) (*httptest.ResponseRecorder, int) {
		var pushed int
		h := webhook.Handler(secret, func() { pushed++ })
		req := httptest.NewRequest(http.MethodPost, "/webhooks/github", strings.NewReader(string(b)))
		req.Header.Set("X-GitHub-Event", event)
		if signature != "" {
			req.Header.Set("X-Hub-Signature-256", signature)
		}
		rr := httptest.NewRecorder()
		h(rr, req)
		return rr, pushed
	}

	t.Run("valid push triggers onPush -> 202", func(t *testing.T) {
		rr, pushed := post("push", sign(secret, body), body)
		if rr.Code != http.StatusAccepted {
			t.Errorf("status = %d, want 202", rr.Code)
		}
		if pushed != 1 {
			t.Errorf("onPush called %d times, want 1", pushed)
		}
	})

	t.Run("bad signature -> 401, no trigger", func(t *testing.T) {
		rr, pushed := post("push", "sha256=deadbeef", body)
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rr.Code)
		}
		if pushed != 0 {
			t.Errorf("onPush called on bad signature")
		}
	})

	t.Run("ping -> 200, no trigger", func(t *testing.T) {
		rr, pushed := post("ping", sign(secret, body), body)
		if rr.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", rr.Code)
		}
		if pushed != 0 {
			t.Errorf("onPush called on ping")
		}
	})

	t.Run("other event -> 204, no trigger", func(t *testing.T) {
		rr, pushed := post("issues", sign(secret, body), body)
		if rr.Code != http.StatusNoContent {
			t.Errorf("status = %d, want 204", rr.Code)
		}
		if pushed != 0 {
			t.Errorf("onPush called on non-push event")
		}
	})
}
