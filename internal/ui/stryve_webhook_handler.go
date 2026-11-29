package ui

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/httpx"
)

func (h *UIHandler) RegisterStryveWebhookRoutes(g chi.Router) {
	if h.supplierInvoices != nil && h.supplierInvoices.Signals != nil {
		g.Post("/webhooks/stryve/{callback_token}", newStryveWebhookHandler(h.supplierInvoices.Signals, h.limiter).ServeHTTP)
	}
}

func newStryveWebhookHandler(signals *supplierpay.SignalService, redis *httpx.Limiter) http.Handler {
	limits := newSignalRateLimit(redis)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Type", "application/json")
		token := chi.URLParam(r, "callback_token")
		ipHash := sha256.Sum256([]byte(httpx.ClientIP(r, 1)))
		tokenHash := sha256.Sum256([]byte(token))
		if !limits.allow(r.Context(), "ip:"+hex.EncodeToString(ipHash[:]), 300) || !limits.allow(r.Context(), "token:"+hex.EncodeToString(tokenHash[:]), 120) {
			w.Header().Set("Retry-After", "60")
			signalReply(w, http.StatusTooManyRequests, false)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				signalReply(w, 413, false)
			} else {
				signalReply(w, 400, false)
			}
			return
		}
		var target *supplierpay.SignalConnection
		if len(token) == 43 {
			target, err = signals.Repo.ResolveCallback(r.Context(), tokenHash[:])
		}
		if err != nil {
			signalReply(w, 503, false)
			return
		}
		if target == nil {
			_, err = signals.Repo.RecordSignal(r.Context(), supplierpay.SignalRecord{Kind: "callback", Outcome: "unknown_token", IPHash: ipHash[:]})
			if err != nil {
				signalReply(w, 503, false)
			} else {
				signalReply(w, 400, false)
			}
			return
		}
		var values url.Values
		switch strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]) {
		case "application/json":
			values, err = decodeSignalJSON(body)
		case "application/x-www-form-urlencoded":
			values, err = url.ParseQuery(string(body))
		default:
			signalReply(w, 400, false)
			return
		}
		if err != nil {
			signalReply(w, 400, false)
			return
		}
		ok, err := signals.Receive(r.Context(), *target, nil, "callback", values, ipHash[:])
		if err != nil {
			signalReply(w, 503, false)
			return
		}
		if !ok {
			signalReply(w, 400, false)
			return
		}
		signalReply(w, 200, true)
	})
}

func signalReply(w http.ResponseWriter, status int, ok bool) {
	w.WriteHeader(status)
	if ok {
		_, _ = io.WriteString(w, `{"ok":true}`)
	} else {
		_, _ = io.WriteString(w, `{"ok":false}`)
	}
}
