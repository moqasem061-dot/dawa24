package httpx

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The Stryve return token travels in the URL path. It must not reach the
// request log, the panic log or the error log (SEC-008).
func TestReturnTokenNeverReachesLogs(t *testing.T) {
	const token = "SECRET-return-token-Zq81"
	path := "/payments/stryve/return/" + token

	for name, handler := range map[string]http.HandlerFunc{
		"ok":    func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusSeeOther) },
		"error": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) },
		"panic": func(w http.ResponseWriter, r *http.Request) { panic("boom") },
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			log := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
			h := Logger(log)(Recover(log)(handler))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			out := buf.String()
			if out == "" {
				t.Fatal("expected a log line")
			}
			if strings.Contains(out, token) {
				t.Fatalf("the return token reached the log:\n%s", out)
			}
			if !strings.Contains(out, "/payments/stryve/return/[redacted]") {
				t.Fatalf("the redacted path is missing from the log:\n%s", out)
			}
		})
	}
}

func TestCallbackTokenAndSignalNeverReachLogs(t *testing.T) {
	const token = "callback-token-CANARY"
	const signature = "signature-CANARY"
	for _, prefix := range []string{"/webhooks/stryve/", "/payments/stryve/return/"} {
		var buf bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&buf, nil))
		h := Logger(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", prefix+token+"?signature="+signature, strings.NewReader("raw-body-CANARY")))
		for _, secret := range []string{token, signature, "raw-body-CANARY"} {
			if strings.Contains(buf.String(), secret) {
				t.Fatalf("secret in log: %s", secret)
			}
		}
	}
}
