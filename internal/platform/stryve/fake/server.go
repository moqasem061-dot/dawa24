// Package fake is an in-process Stryve for tests. It verifies request
// signatures with the real signer, issues tokens, creates, checks and cancels
// invoices, and can be told to misbehave: 5xx, slow answers, HTML, redirects,
// success:false with HTTP 200, 429 and oversized bodies.
//
// The answers it gives for cases Stryve's document does not describe (not
// found, cancel) are our best assumption (research R18); change them here when
// Stryve confirms the real answers.
package fake

import (
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
)

// Mode is how the server answers.
type Mode int

const (
	ModeOK Mode = iota
	Mode500
	// ModeSlow holds the request for SlowFor before answering.
	ModeSlow
	ModeHTML
	// ModeRedirect answers 302 to a path on the same server.
	ModeRedirect
	// ModeSuccessFalse answers HTTP 200 with {"success":false}.
	ModeSuccessFalse
	// ModeSuccessTrueEverything answers {"success":true,...} even for unknown
	// invoices, so a connection probe sees an impossible success.
	ModeSuccessTrueEverything
	ModeOversized
	Mode429
	// ModeInvalidSignature answers 403 {"message":"Invalid signature"}.
	ModeInvalidSignature
)

// Account is one supplier's credentials at the fake Stryve.
type Account struct {
	ClientID, ClientSecret, SigningKey string
}

// Invoice is an invoice held by the fake.
type Invoice struct {
	ID                string
	SupplierReference string
	Amount            string
	Status            string // pending, paid, cancelled
	ClientID          string
	ReturnURL         string
	Description       string
}

// Request is what the fake saw. Credentials and tokens are not recorded.
type Request struct {
	Path        string
	ContentType string
	Fields      map[string]string
	HasBearer   bool
}

// Server is the fake Stryve.
type Server struct {
	*httptest.Server

	mu       sync.Mutex
	accounts map[string]Account // by client id
	tokens   map[string]string  // token -> client id
	invoices map[string]*Invoice
	users    map[string]bool
	requests []Request
	mode     Mode
	pathMode map[string]Mode
	nextID   int
	// SlowFor is how long ModeSlow holds a request.
	SlowFor time.Duration
	// Remaining is sent as X-RateLimit-Remaining when >= 0.
	Remaining int
	// PayHost, when set, is the host of every redirect_url the fake returns
	// (default: the fake's own host).
	PayHost string
	// NotFoundStatus is the HTTP status for an unknown invoice (default 404).
	NotFoundStatus int
}

// New starts a fake with the given accounts. Close it with Close.
func New(accounts ...Account) *Server {
	s := &Server{
		accounts: map[string]Account{}, tokens: map[string]string{}, invoices: map[string]*Invoice{},
		users: map[string]bool{}, pathMode: map[string]Mode{}, Remaining: -1, NotFoundStatus: http.StatusNotFound,
	}
	for _, a := range accounts {
		s.accounts[a.ClientID] = a
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	return s
}

// SetMode sets the behaviour for every path.
func (s *Server) SetMode(m Mode) { s.mu.Lock(); s.mode = m; s.mu.Unlock() }

// SetPathMode overrides the behaviour for one path, for example
// "/payments/invoices/create".
func (s *Server) SetPathMode(path string, m Mode) { s.mu.Lock(); s.pathMode[path] = m; s.mu.Unlock() }

// AddAccount registers an account.
func (s *Server) AddAccount(a Account) { s.mu.Lock(); s.accounts[a.ClientID] = a; s.mu.Unlock() }

// RevokeTokens makes every issued token invalid (the next call answers 401).
func (s *Server) RevokeTokens() { s.mu.Lock(); s.tokens = map[string]string{}; s.mu.Unlock() }

// SetStryveUser records whether a mobile number belongs to a Stryve user.
func (s *Server) SetStryveUser(mobile string, ok bool) {
	s.mu.Lock()
	s.users[mobile] = ok
	s.mu.Unlock()
}

// AddInvoice puts an invoice into the fake (for adoption tests).
func (s *Server) AddInvoice(inv Invoice) { s.mu.Lock(); s.invoices[inv.ID] = &inv; s.mu.Unlock() }

// SetStatus changes an invoice's status, as when the buyer pays.
func (s *Server) SetStatus(id, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if inv := s.invoices[id]; inv != nil {
		inv.Status = status
	}
}

// Invoice returns a copy of an invoice.
func (s *Server) Invoice(id string) (Invoice, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if inv := s.invoices[id]; inv != nil {
		return *inv, true
	}
	return Invoice{}, false
}

// InvoiceByReference finds an invoice by supplier reference.
func (s *Server) InvoiceByReference(ref string) (Invoice, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, inv := range s.invoices {
		if inv.SupplierReference == ref {
			return *inv, true
		}
	}
	return Invoice{}, false
}

// Requests returns what the fake has seen, oldest first.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// RequestsTo returns the requests to one path.
func (s *Server) RequestsTo(path string) []Request {
	var out []Request
	for _, r := range s.Requests() {
		if r.Path == path {
			out = append(out, r)
		}
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	// Stryve's supplier-integration docs: every call is a JSON object.
	fields := map[string]string{}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var obj map[string]any
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&obj)
		for k, v := range obj {
			switch t := v.(type) {
			case string:
				fields[k] = t
			case float64, bool:
				b, _ := json.Marshal(t)
				fields[k] = string(b)
			}
		}
	}
	bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	s.requests = append(s.requests, Request{
		Path: r.URL.Path, ContentType: r.Header.Get("Content-Type"), Fields: fields, HasBearer: bearer != "",
	})
	mode, ok := s.pathMode[r.URL.Path]
	if !ok {
		mode = s.mode
	}
	slow, remaining := s.SlowFor, s.Remaining
	s.mu.Unlock()

	if remaining >= 0 {
		w.Header().Set("X-RateLimit-Remaining", fmt.Sprint(remaining))
	}
	switch mode {
	case Mode500:
		writeJSON(w, http.StatusInternalServerError, map[string]any{"message": "boom"})
		return
	case ModeSlow:
		select {
		case <-time.After(slow):
		case <-r.Context().Done():
			return
		}
	case ModeHTML:
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>Bad gateway</body></html>"))
		return
	case ModeRedirect:
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
		return
	case ModeSuccessFalse:
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": "nope"})
		return
	case ModeOversized:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"pad":"` + strings.Repeat("x", 70*1024) + `"}`))
		return
	case Mode429:
		w.Header().Set("Retry-After", "7")
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"message": "slow down"})
		return
	case ModeInvalidSignature:
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Invalid signature"})
		return
	}

	if r.URL.Path == "/oauth2/token" {
		s.token(w, fields)
		return
	}
	clientID, ok := s.authenticate(bearer)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "Unauthenticated."})
		return
	}
	switch r.URL.Path {
	case "/payments/invoices/create":
		s.create(w, clientID, fields, mode)
	case "/payments/invoices/check-status":
		s.check(w, clientID, fields, mode)
	case "/payments/invoices/cancel":
		s.cancel(w, clientID, fields)
	case "/payments/check-number":
		s.mu.Lock()
		isUser := s.users[fields["mobile_number"]]
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "is_stryve_user": isUser})
	case "/payments/send-for-signup":
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "return_url": "https://signup.stryve.example/join?ref=fake"})
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) token(w http.ResponseWriter, f map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[f["clientId"]]
	if !ok || a.ClientSecret != f["clientSecret"] || f["grantType"] != "client_credentials" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "invalid client"})
		return
	}
	s.nextID++
	tok := fmt.Sprintf("fake-token-%d", s.nextID)
	s.tokens[tok] = a.ClientID
	writeJSON(w, http.StatusOK, map[string]any{"accessToken": tok, "expiresIn": 31536000, "tokenType": "Bearer"})
}

func (s *Server) authenticate(bearer string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.tokens[bearer]
	return id, ok
}

// verify checks the signature of a signed call against the account's key.
func (s *Server) verify(clientID string, f map[string]string) bool {
	s.mu.Lock()
	acc := s.accounts[clientID]
	s.mu.Unlock()
	var fields []stryve.Field
	for _, n := range strings.Split(f["signed_field_names"], ",") {
		fields = append(fields, stryve.Field{Name: n, Value: f[n]})
	}
	want := stryve.Sign([]byte(acc.SigningKey), fields)
	return hmac.Equal([]byte(want), []byte(f["signature"]))
}

func (s *Server) create(w http.ResponseWriter, clientID string, f map[string]string, mode Mode) {
	if !s.verify(clientID, f) {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Invalid signature"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	host := s.PayHost
	if host == "" {
		host = strings.TrimPrefix(s.URL, "http://")
	}
	// Supplier-integration docs: the same supplier_reference returns HTTP 200
	// with the existing redirect_url (no invoice_id) while payable, else 403.
	for _, inv := range s.invoices {
		if inv.ClientID == clientID && inv.SupplierReference == f["supplier_reference"] {
			if inv.Status != "pending" && inv.Status != "overdue" {
				writeJSON(w, http.StatusForbidden, map[string]any{"success": false, "message": "Invoice is not payable"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Invoice already exists", "redirect_url": "https://" + host + "/pay/" + inv.ID})
			return
		}
	}
	s.nextID++
	id := fmt.Sprintf("inv-%d", s.nextID)
	s.invoices[id] = &Invoice{
		ID: id, SupplierReference: f["supplier_reference"], Amount: f["amount"], Status: "pending",
		ClientID: clientID, ReturnURL: f["return_url"], Description: f["description"],
	}
	writeJSON(w, http.StatusCreated, map[string]any{"success": true, "message": "Invoice created successfully", "invoice_id": id, "amount": f["amount"], "redirect_url": "https://" + host + "/pay/" + id})
}

func (s *Server) find(clientID string, f map[string]string) *Invoice {
	for _, inv := range s.invoices {
		if inv.ClientID != clientID {
			continue
		}
		if f["invoice_id"] != "" && inv.ID == f["invoice_id"] {
			return inv
		}
		if f["invoice_id"] == "" && f["supplier_reference"] != "" && inv.SupplierReference == f["supplier_reference"] {
			return inv
		}
	}
	return nil
}

func (s *Server) check(w http.ResponseWriter, clientID string, f map[string]string, mode Mode) {
	if !s.verify(clientID, f) {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Invalid signature"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inv := s.find(clientID, f)
	if inv == nil {
		if mode == ModeSuccessTrueEverything {
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "invoice_id": "x", "status": "pending"})
			return
		}
		writeJSON(w, s.NotFoundStatus, map[string]any{"success": false, "message": "Invoice not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Invoice found", "invoice_id": inv.ID, "amount": inv.Amount, "status": inv.Status})
}

func (s *Server) cancel(w http.ResponseWriter, clientID string, f map[string]string) {
	if !s.verify(clientID, f) {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Invalid signature"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inv := s.find(clientID, f)
	if inv == nil {
		writeJSON(w, s.NotFoundStatus, map[string]any{"success": false, "message": "Invoice not found"})
		return
	}
	if inv.Status == "paid" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"success": false, "message": "already paid"})
		return
	}
	inv.Status = "cancelled"
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "invoice_id": inv.ID, "status": "cancelled"})
}
