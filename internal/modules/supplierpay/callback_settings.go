package supplierpay

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
)

type CallbackRepository interface {
	SetCallbackToken(context.Context, Actor, []byte) error
	HasCallbackToken(context.Context, int64) (bool, error)
}

// ChangeCallback returns the URL only at creation. Persistence receives its
// SHA-256 hash; neither audit nor manager notifications receive the token.
func (s *ConnectionService) ChangeCallback(ctx context.Context, actor Actor, step StepUp, remove bool) (string, error) {
	if actor.UserID <= 0 || actor.OrganizationID <= 0 || s.Callbacks == nil {
		return "", ErrNoConnection
	}
	if err := s.confirm(ctx, actor, step, s.Clock.Now()); err != nil {
		return "", err
	}
	var token string
	var hash []byte
	if !remove {
		if s.Invoices == nil {
			return "", ErrNoConnection
		}
		parsed, err := url.Parse(s.Invoices.BaseURL)
		if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Scheme != "https" && !(parsed.Scheme == "http" && (parsed.Hostname() == "localhost" || parsed.Hostname() == "127.0.0.1"))) {
			return "", errors.New("supplierpay: invalid public callback base")
		}
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return "", err
		}
		token = base64.RawURLEncoding.EncodeToString(raw)
		sum := sha256.Sum256([]byte(token))
		hash = sum[:]
	}
	if err := s.Callbacks.SetCallbackToken(ctx, actor, hash); err != nil {
		return "", err
	}
	if s.Invoices != nil {
		s.Invoices.notifyInvoiceGroup(ctx, actor.OrganizationID, PermManage, Event("supplierpay.callback_changed"), map[string]string{})
	}
	if remove {
		return "", nil
	}
	return strings.TrimRight(s.Invoices.BaseURL, "/") + "/webhooks/stryve/" + token, nil
}
func (s *ConnectionService) CallbackConfigured(ctx context.Context, orgID int64) (bool, error) {
	if s.Callbacks == nil {
		return false, nil
	}
	return s.Callbacks.HasCallbackToken(ctx, orgID)
}
