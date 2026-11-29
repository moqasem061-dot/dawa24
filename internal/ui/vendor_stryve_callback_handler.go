package ui

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/httpx"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"net/http"
	"sync"
	"time"
)

type supplierCallbackSettings interface {
	ChangeCallback(context.Context, supplierpay.Actor, supplierpay.StepUp, bool) (string, error)
	CallbackConfigured(context.Context, int64) (bool, error)
}
type callbackFlash struct {
	url     string
	owner   supplierpay.Actor
	session [32]byte
	expires time.Time
}
type callbackFlashStore struct {
	mu      sync.Mutex
	entries map[string]callbackFlash
}

func (s *callbackFlashStore) put(value callbackFlash) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	id := base64.RawURLEncoding.EncodeToString(raw)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for key, entry := range s.entries {
		if !now.Before(entry.expires) {
			delete(s.entries, key)
		}
	}
	if s.entries == nil {
		s.entries = map[string]callbackFlash{}
	}
	if len(s.entries) >= 10000 {
		return "", supplierpay.ErrAttemptsLimited
	}
	value.expires = now.Add(2 * time.Minute)
	s.entries[id] = value
	return id, nil
}
func (s *callbackFlashStore) take(id string, owner supplierpay.Actor, session [32]byte) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok || entry.owner != owner || entry.session != session {
		return ""
	}
	delete(s.entries, id)
	if !time.Now().Before(entry.expires) {
		return ""
	}
	return entry.url
}
func (h *UIHandler) callbackSession(r *http.Request) [32]byte {
	name := h.sessionCookieName
	if name == "" {
		name = httpx.SessionCookieName
	}
	cookie, err := r.Cookie(name)
	if err != nil {
		return sha256.Sum256(nil)
	}
	return sha256.Sum256([]byte(cookie.Value))
}

const callbackFlashCookie = "stryve_callback_flash"

func (h *UIHandler) VendorStryveCallback(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	_, actor, ok := stryveSession(r)
	settings, supported := h.supplierPay.(supplierCallbackSettings)
	if !ok || !supported || h.supplierCallbackFlash == nil {
		http.NotFound(w, r)
		return
	}
	if !h.stryveForm(w, r) {
		return
	}
	remove := r.PostFormValue("remove") == "1"
	callbackURL, err := settings.ChangeCallback(stryveTenantContext(r, actor.OrganizationID), actor, stryveStepUp(r), remove)
	if err != nil {
		h.stryveDone(w, r, "error", h.supplierPayMessage(r.Context(), err, langOf(r)))
		return
	}
	if callbackURL != "" {
		id, err := h.supplierCallbackFlash.put(callbackFlash{url: callbackURL, owner: actor, session: h.callbackSession(r)})
		if err != nil {
			h.renderError(w, r, err)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: callbackFlashCookie, Value: id, Path: stryvePath, HttpOnly: true, Secure: h.secureCookie, SameSite: http.SameSiteStrictMode, MaxAge: 120})
	}
	h.stryveDone(w, r, "success", i18n.T(langOf(r), "supplierpay.callback.changed"))
}

func (h *UIHandler) takeCallbackFlash(w http.ResponseWriter, r *http.Request, actor supplierpay.Actor) string {
	cookie, err := r.Cookie(callbackFlashCookie)
	if err != nil {
		return ""
	}
	http.SetCookie(w, &http.Cookie{Name: callbackFlashCookie, Value: "", Path: stryvePath, HttpOnly: true, Secure: h.secureCookie, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	return h.supplierCallbackFlash.take(cookie.Value, actor, h.callbackSession(r))
}
