package stryve

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

const (
	// MaxBodyBytes caps every Stryve response we read.
	MaxBodyBytes = 64 * 1024
	// RequestTimeout is the total time one call may take.
	RequestTimeout = 10 * time.Second
	// tokenRefreshMargin: a token this close to expiry is replaced before use.
	tokenRefreshMargin = 24 * time.Hour
	defaultTokenTTL    = 24 * time.Hour
)

// Every call except Token must answer JSON with success == true (SEC-009).
// Stryve's supplier-integration docs show success on every answer.
const requireSuccess = true

// Config configures the real client.
type Config struct {
	// BaseURL is STRYVE_BASE_URL. It is the only host this client talks to.
	BaseURL string
	// Limiter is shared by every connection. Nil disables local limiting.
	Limiter *Limiter
	// Transport replaces the default transport (tests). The client still
	// applies its own timeout and refuses redirects.
	Transport http.RoundTripper
	// Now is the clock; tests inject one.
	Now func() time.Time
	// Timeout is the total time one call may take (default RequestTimeout).
	Timeout time.Duration
	// Log receives one line per call: method, path, status, duration,
	// connection id, our code. Nothing else is ever logged.
	Log *slog.Logger
	// BreakerThreshold failures within BreakerWindow open a connection's
	// breaker for BreakerOpenFor (defaults 5, 30s, 30s).
	BreakerThreshold int
	BreakerWindow    time.Duration
	BreakerOpenFor   time.Duration
}

type httpClient struct {
	base     *url.URL
	hc       *http.Client
	limiter  *Limiter
	breakers *breakers
	now      func() time.Time
	log      *slog.Logger
}

var errRedirect = errors.New("stryve: redirects are not followed")

// New builds the real Client. It refuses a base URL that is not an absolute
// http(s) URL without credentials; requiring https outside development is the
// configuration layer's job.
func New(cfg Config) (Client, error) {
	u, err := url.Parse(strings.TrimRight(cfg.BaseURL, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("stryve: BaseURL must be an absolute http(s) URL without credentials")
	}
	rt := cfg.Transport
	if rt == nil {
		rt = &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: RequestTimeout,
			MaxIdleConns:          20,
			MaxIdleConnsPerHost:   10,
			IdleConnTimeout:       60 * time.Second,
		}
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	threshold, window, openFor := cfg.BreakerThreshold, cfg.BreakerWindow, cfg.BreakerOpenFor
	if threshold <= 0 {
		threshold = 5
	}
	if window <= 0 {
		window = 30 * time.Second
	}
	if openFor <= 0 {
		openFor = 30 * time.Second
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = RequestTimeout
	}
	return &httpClient{
		base: u,
		hc: &http.Client{
			Transport: rt,
			Timeout:   timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return errRedirect
			},
		},
		limiter:  cfg.Limiter,
		breakers: newBreakers(threshold, window, openFor, now),
		now:      now,
		log:      log,
	}, nil
}

// stamp is Stryve's YmdHis format in UTC (supplier-integration docs).
func (c *httpClient) stamp() string { return c.now().UTC().Format("20060102150405") }

type call struct {
	name   string // for logs only
	path   string
	fields []Field // sent as one JSON object of strings; signed ones are listed by the caller
	authed bool
	// notFoundIsDistinct maps a JSON "does not exist" answer to CodeNotFound.
	notFoundIsDistinct bool
	// alreadyRegisteredIsDistinct maps send-for-signup's success:false "User is
	// already registered" answer to ErrAlreadyRegistered.
	alreadyRegisteredIsDistinct bool
}

// reply is a validated JSON answer.
type reply struct {
	status int
	body   map[string]json.RawMessage
}

func (c *httpClient) Token(ctx context.Context, cred Credentials) (Token, error) {
	t, err := c.fetchToken(ctx, cred)
	if err == nil && cred.OnToken != nil {
		cred.OnToken(t)
	}
	return t, err
}

func (c *httpClient) fetchToken(ctx context.Context, cred Credentials) (Token, error) {
	r, err := c.do(ctx, cred, call{
		name: "token", path: "/oauth2/token",
		fields: []Field{
			{"clientId", cred.ClientID}, {"clientSecret", cred.ClientSecret}, {"grantType", "client_credentials"},
		},
	}, "")
	if err != nil {
		return Token{}, err
	}
	access := jsonString(r.body["accessToken"])
	if access == "" {
		return Token{}, &Error{Code: CodeUnexpected, Status: r.status}
	}
	ttl := defaultTokenTTL
	if secs, ok := jsonInt(r.body["expiresIn"]); ok && secs > 0 {
		ttl = time.Duration(secs) * time.Second
	}
	return Token{AccessToken: access, ExpiresAt: c.now().Add(ttl)}, nil
}

func (c *httpClient) CreateInvoice(ctx context.Context, cred Credentials, req CreateInvoiceRequest) (CreateInvoiceResult, error) {
	signed := []Field{
		{"supplier_reference", req.SupplierReference},
		{"amount", req.Amount.String()},
		{"transaction_time", c.stamp()},
	}
	fields := append(append([]Field{}, signed...),
		Field{"description", req.Description},
		Field{"return_url", req.ReturnURL},
		Field{"signed_field_names", SignedFieldNames(signed)},
		Field{"signature", Sign([]byte(cred.SigningKey), signed)},
	)
	r, err := c.authedCall(ctx, cred, call{name: "create_invoice", path: "/payments/invoices/create", fields: fields, authed: true})
	if err != nil {
		return CreateInvoiceResult{}, err
	}
	res := CreateInvoiceResult{InvoiceID: jsonString(r.body["invoice_id"]), RedirectURL: jsonString(r.body["redirect_url"])}
	if res.RedirectURL == "" {
		return CreateInvoiceResult{}, &Error{Code: CodeUnexpected, Status: r.status}
	}
	if amount, present, ok := jsonAmount(r.body["amount"]); !ok || present && amount.Minor() != req.Amount.Minor() {
		return CreateInvoiceResult{}, &Error{Code: CodeUnexpected, Status: r.status}
	}
	if res.InvoiceID == "" {
		// A retry with the same supplier_reference returns the still-payable
		// invoice's redirect_url without invoice_id (supplier-integration docs).
		// Look it up by our own unique reference and require the same amount.
		st, err := c.CheckStatus(ctx, cred, InvoiceRef{SupplierReference: req.SupplierReference})
		if err != nil {
			return CreateInvoiceResult{}, err
		}
		if st.HasAmount && st.Amount.Minor() != req.Amount.Minor() {
			return CreateInvoiceResult{}, &Error{Code: CodeUnexpected, Status: r.status}
		}
		res.InvoiceID = st.InvoiceID
		res.Reused = true
	}
	return res, nil
}

func (c *httpClient) CheckStatus(ctx context.Context, cred Credentials, ref InvoiceRef) (StatusResult, error) {
	idField, ok := refField(ref)
	if !ok {
		return StatusResult{}, &Error{Code: CodeUnexpected}
	}
	r, err := c.authedCall(ctx, cred, c.signedFormCall("check_status", "/payments/invoices/check-status", cred, idField))
	if err != nil {
		return StatusResult{}, err
	}
	res := StatusResult{InvoiceID: jsonString(r.body["invoice_id"]), Status: InvoiceStatus(strings.ToLower(jsonString(r.body["status"])))}
	_ = json.Unmarshal(r.body["supplier_reference"], &res.SupplierReference)
	_ = json.Unmarshal(r.body["redirect_url"], &res.RedirectURL)
	amount, present, ok := jsonAmount(r.body["amount"])
	if !ok {
		return StatusResult{}, &Error{Code: CodeUnexpected, Status: r.status}
	}
	res.Amount, res.HasAmount = amount, present
	if ref.InvoiceID != "" && res.InvoiceID != ref.InvoiceID {
		// The answer must be about the invoice we asked for.
		return StatusResult{}, &Error{Code: CodeUnexpected, Status: r.status}
	}
	if res.InvoiceID == "" || res.Status == "" {
		return StatusResult{}, &Error{Code: CodeUnexpected, Status: r.status}
	}
	return res, nil
}

func (c *httpClient) CancelInvoice(ctx context.Context, cred Credentials, ref InvoiceRef) (CancelResult, error) {
	if ref.InvoiceID == "" {
		return CancelResult{}, &Error{Code: CodeUnexpected}
	}
	r, err := c.authedCall(ctx, cred, c.signedFormCall("cancel_invoice", "/payments/invoices/cancel", cred, Field{"invoice_id", ref.InvoiceID}))
	if err != nil {
		return CancelResult{}, err
	}
	// The cancel answer is undocumented (research R18): success == true is all
	// we rely on, and the caller confirms with a follow-up CheckStatus.
	return CancelResult{InvoiceID: jsonString(r.body["invoice_id"]), Status: InvoiceStatus(strings.ToLower(jsonString(r.body["status"])))}, nil
}

func (c *httpClient) CheckNumber(ctx context.Context, cred Credentials, mobile string) (bool, error) {
	r, err := c.authedCall(ctx, cred, call{name: "check_number", path: "/payments/check-number", authed: true,
		fields: []Field{{"mobile_number", mobile}}})
	if err != nil {
		return false, err
	}
	b, ok := jsonBool(r.body["is_stryve_user"])
	if !ok {
		return false, &Error{Code: CodeUnexpected, Status: r.status}
	}
	return b, nil
}

func (c *httpClient) SignupLink(ctx context.Context, cred Credentials, mobile string) (string, error) {
	r, err := c.authedCall(ctx, cred, call{name: "send_for_signup", path: "/payments/send-for-signup", authed: true,
		fields: []Field{{"mobile_number", mobile}}, alreadyRegisteredIsDistinct: true})
	if err != nil {
		return "", err
	}
	u := jsonString(r.body["return_url"])
	if u == "" {
		return "", &Error{Code: CodeUnexpected, Status: r.status}
	}
	return u, nil
}

func refField(ref InvoiceRef) (Field, bool) {
	switch {
	case ref.InvoiceID != "":
		return Field{"invoice_id", ref.InvoiceID}, true
	case ref.SupplierReference != "":
		return Field{"supplier_reference", ref.SupplierReference}, true
	}
	return Field{}, false
}

// signedFormCall builds a urlencoded call whose signed fields are id + timestamp.
func (c *httpClient) signedFormCall(name, path string, cred Credentials, id Field) call {
	signed := []Field{id, {"timestamp", c.stamp()}}
	return call{
		name: name, path: path, authed: true, notFoundIsDistinct: name == "check_status",
		fields: append(append([]Field{}, signed...),
			Field{"signed_field_names", SignedFieldNames(signed)},
			Field{"signature", Sign([]byte(cred.SigningKey), signed)},
		),
	}
}

// authedCall makes sure there is a usable token, performs the call, and on a
// 401 gets a fresh token and retries exactly once.
func (c *httpClient) authedCall(ctx context.Context, cred Credentials, cl call) (reply, error) {
	token := cred.AccessToken
	if token == "" || (!cred.TokenExpiresAt.IsZero() && c.now().Add(tokenRefreshMargin).After(cred.TokenExpiresAt)) {
		t, err := c.Token(ctx, cred)
		if err != nil {
			return reply{}, err
		}
		token = t.AccessToken
	}
	r, err := c.do(ctx, cred, cl, token)
	if CodeOf(err) == codeUnauthorized {
		t, terr := c.Token(ctx, cred)
		if terr != nil {
			return reply{}, terr
		}
		r, err = c.do(ctx, cred, cl, t.AccessToken)
		if CodeOf(err) == codeUnauthorized {
			return reply{}, &Error{Code: CodeCredentialsRejected, Status: http.StatusUnauthorized}
		}
	}
	return r, err
}

// codeUnauthorized is internal: a 401 on an authed call, never returned.
const codeUnauthorized Code = "unauthorized"

// do performs one HTTP call and validates the answer.
func (c *httpClient) do(ctx context.Context, cred Credentials, cl call, token string) (reply, error) {
	start := c.now()
	status, code := 0, Code("")
	defer func() {
		attrs := []slog.Attr{
			slog.String("call", cl.name), slog.String("path", cl.path), slog.Int("status", status),
			slog.Int64("duration_ms", c.now().Sub(start).Milliseconds()), slog.Int64("connection_id", cred.ConnectionID),
		}
		level := slog.LevelDebug
		if code != "" && code != codeUnauthorized {
			level = slog.LevelWarn
			attrs = append(attrs, slog.String("code", string(code)))
		}
		c.log.LogAttrs(ctx, level, "stryve call", attrs...)
	}()
	fail := func(e *Error) (reply, error) {
		code, status = e.Code, e.Status
		return reply{}, e
	}

	br := c.breakers.get(cred.ConnectionID)
	if !br.allow() {
		return fail(&Error{Code: CodeUnavailable})
	}
	if c.limiter != nil {
		if ok, wait := c.limiter.reserveContext(ctx, cred.ConnectionID, priorityFrom(ctx)); !ok {
			return fail(&Error{Code: CodeRateLimited, RetryAfter: wait})
		}
	}

	body, contentType, err := encodeFields(cl)
	if err != nil {
		return fail(&Error{Code: CodeUnexpected})
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+cl.path, body)
	if err != nil {
		return fail(&Error{Code: CodeUnexpected})
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Dawa24/1.0")
	if cl.authed {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return reply{}, ctx.Err()
		}
		br.failure()
		return fail(&Error{Code: classifyTransportError(err), TimedOut: isTimeout(err)})
	}
	defer resp.Body.Close()
	status = resp.StatusCode

	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxBodyBytes+1))
	if err != nil {
		br.failure()
		return fail(&Error{Code: CodeUnavailable, Status: status, TimedOut: isTimeout(err)})
	}
	if c.limiter != nil {
		remaining, have := headerInt(resp.Header.Get("X-RateLimit-Remaining"))
		retry, _ := headerInt(resp.Header.Get("Retry-After"))
		c.limiter.observeContext(ctx, remaining, have, status, time.Duration(retry)*time.Second)
	}
	if len(raw) > MaxBodyBytes {
		br.failure()
		return fail(&Error{Code: CodeUnexpected, Status: status})
	}

	switch {
	case status == http.StatusTooManyRequests:
		retry, _ := headerInt(resp.Header.Get("Retry-After"))
		return fail(&Error{Code: CodeRateLimited, Status: status, RetryAfter: time.Duration(retry) * time.Second})
	case status >= 500:
		br.failure()
		return fail(&Error{Code: CodeUnavailable, Status: status})
	case status >= 300 && status < 400:
		return fail(&Error{Code: CodeUnexpected, Status: status})
	}

	if status == http.StatusUnauthorized {
		if cl.authed {
			return fail(&Error{Code: codeUnauthorized, Status: status})
		}
		return fail(&Error{Code: CodeCredentialsRejected, Status: status})
	}

	parsed, isJSON := parseObject(raw)
	if !isJSON {
		// An HTML error page from a proxy is an outage as far as we can tell.
		br.failure()
		return fail(&Error{Code: CodeUnavailable, Status: status})
	}
	br.success()

	if status == http.StatusForbidden {
		if strings.Contains(strings.ToLower(jsonString(parsed["message"])), "invalid signature") {
			return fail(&Error{Code: CodeSignatureRejected, Status: status})
		}
		return fail(&Error{Code: CodeUnexpected, Status: status})
	}
	if !cl.authed && cl.name == "token" {
		// The token call has no success flag; 400 means bad client id or secret.
		if status == http.StatusBadRequest {
			return fail(&Error{Code: CodeCredentialsRejected, Status: status})
		}
		if status != http.StatusOK {
			return fail(&Error{Code: CodeUnexpected, Status: status})
		}
		return reply{status: status, body: parsed}, nil
	}
	if status >= 400 {
		if cl.notFoundIsDistinct {
			return fail(&Error{Code: CodeNotFound, Status: status})
		}
		return fail(&Error{Code: CodeUnexpected, Status: status})
	}
	if requireSuccess && !jsonTrue(parsed["success"]) {
		if cl.notFoundIsDistinct && status == http.StatusOK {
			return fail(&Error{Code: CodeNotFound, Status: status})
		}
		if cl.alreadyRegisteredIsDistinct && strings.Contains(strings.ToLower(jsonString(parsed["message"])), "already registered") {
			return reply{}, ErrAlreadyRegistered
		}
		return fail(&Error{Code: CodeUnexpected, Status: status})
	}
	return reply{status: status, body: parsed}, nil
}

func classifyTransportError(err error) Code {
	if errors.Is(err, errRedirect) {
		return CodeUnexpected
	}
	return CodeUnavailable
}

// encodeFields sends one JSON object whose values are all strings, so signed
// values (for example "1500.00") reach Stryve exactly as they were signed.
func encodeFields(cl call) (io.Reader, string, error) {
	obj := make(map[string]string, len(cl.fields))
	for _, f := range cl.fields {
		obj[f.Name] = f.Value
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return nil, "", err
	}
	return bytes.NewReader(raw), "application/json", nil
}

// jsonAmount reads an optional decimal amount. present is false when the field
// is absent or null; ok is false when it is present but not an exact amount.
func jsonAmount(raw json.RawMessage) (amount money.Amount, present, ok bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return money.Zero, false, true
	}
	a, err := money.Parse(jsonString(raw))
	if err != nil {
		return money.Zero, true, false
	}
	return a, true, true
}

func parseObject(raw []byte) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

func headerInt(v string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	return n, err == nil
}

// jsonString reads a JSON string, or a JSON number rendered as text.
func jsonString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return ""
}

func jsonInt(raw json.RawMessage) (int64, bool) {
	s := jsonString(raw)
	if s == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

// jsonTrue is true only for the JSON literal true: "true" and 1 do not count as
// success (SEC-009).
func jsonTrue(raw json.RawMessage) bool {
	var b bool
	return len(raw) > 0 && json.Unmarshal(raw, &b) == nil && b
}

func jsonBool(raw json.RawMessage) (bool, bool) {
	if len(raw) == 0 {
		return false, false
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b, true
	}
	switch strings.ToLower(jsonString(raw)) {
	case "true", "1":
		return true, true
	case "false", "0":
		return false, true
	}
	return false, false
}
