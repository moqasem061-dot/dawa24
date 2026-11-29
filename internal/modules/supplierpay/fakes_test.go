package supplierpay

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve/fake"
)

// Canary credentials: the leak tests assert these strings never appear in an
// audit row, a notice or a log line.
const (
	canaryID     = "canary-client-id-9f3a"
	canarySecret = "canary-client-secret-77c1"
	canaryKey    = "canary-signing-key-b5d2"
)

type testClock struct{ t time.Time }

func (c *testClock) Now() time.Time          { return c.t }
func (c *testClock) advance(d time.Duration) { c.t = c.t.Add(d) }

// memRepo is an in-memory ConnectionRepository and JobsRepository with the same
// rules the SQL implementation enforces.
type memRepo struct {
	mu        sync.Mutex
	clock     *testClock
	conns     map[int64]*memConn
	audits    []Audit
	auditAt   []time.Time
	unpaid    map[int64]int // open unpaid invoices per organization
	nextID    int64
	cancelled map[int64]int
}

type memConn struct {
	Connection
	versions map[int]*SealedCredentials
	states   map[int]CredentialState
}

func newMemRepo(clock *testClock) *memRepo {
	return &memRepo{clock: clock, conns: map[int64]*memConn{}, unpaid: map[int64]int{}, nextID: 100, cancelled: map[int64]int{}}
}

func (r *memRepo) GetConnection(_ context.Context, org int64) (*Connection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.conns[org]
	if !ok {
		return nil, ErrNoConnection
	}
	cp := c.Connection
	cp.OpenInvoices = r.unpaid[org]
	return &cp, nil
}

func (r *memRepo) log(a Audit) {
	r.audits = append(r.audits, a)
	r.auditAt = append(r.auditAt, r.clock.Now())
}

func (r *memRepo) CreateConnection(_ context.Context, in NewConnection) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.conns[in.OrganizationID]
	switch {
	case !ok:
		if in.Sealed.Version != 1 {
			return ErrConnectionChanged
		}
		r.nextID++
		c = &memConn{versions: map[int]*SealedCredentials{}, states: map[int]CredentialState{}}
		c.ID, c.OrganizationID = r.nextID, in.OrganizationID
		r.conns[in.OrganizationID] = c
	case ok:
		return ErrAlreadyConnected
	}
	s := in.Sealed
	c.versions[s.Version], c.states[s.Version] = &s, CredCurrent
	c.Status, c.CredentialsVersion, c.ClientIDHint = ConnActive, s.Version, s.ClientIDHint
	c.ConnectedBy, c.ConnectedAt = in.ActorUserID, r.clock.Now()
	r.log(in.Audit)
	return nil
}

func (r *memRepo) StagePending(_ context.Context, in StagePending) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.conns[in.OrganizationID]
	if !ok {
		return ErrNotConnected
	}
	if c.AdminSuspendedAt != nil {
		return ErrSuspended
	}
	if c.PendingVersion != nil {
		return ErrPendingExists
	}
	if in.Sealed.Version != c.CredentialsVersion+1 {
		return ErrConnectionChanged
	}
	s := in.Sealed
	c.versions[s.Version], c.states[s.Version] = &s, CredPending
	v, eff, by := s.Version, in.EffectiveAt, in.ActorUserID
	c.PendingVersion, c.PendingEffectiveAt, c.PendingBy, c.PendingHint = &v, &eff, &by, s.ClientIDHint
	r.log(in.Audit)
	return nil
}

func (r *memRepo) CancelPending(_ context.Context, org int64, a Audit) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.conns[org]
	if !ok || c.PendingVersion == nil {
		return ErrNoPending
	}
	delete(c.versions, *c.PendingVersion)
	delete(c.states, *c.PendingVersion)
	c.PendingVersion, c.PendingEffectiveAt, c.PendingBy, c.PendingHint = nil, nil, nil, ""
	r.log(a)
	return nil
}

func (r *memRepo) SetStatus(_ context.Context, org int64, to ConnectionStatus, a Audit) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.conns[org]
	if !ok || c.Status == ConnDisconnected {
		return ErrNotConnected
	}
	if to != ConnActive && to != ConnOff {
		return ErrNotDisconnectedStatus
	}
	c.Status = to
	r.log(a)
	return nil
}

func (r *memRepo) Disconnect(_ context.Context, in DisconnectRequest) (DisconnectResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.conns[in.OrganizationID]
	if !ok || c.Status == ConnDisconnected {
		return DisconnectResult{}, ErrNotConnected
	}
	res := DisconnectResult{}
	if n := r.unpaid[in.OrganizationID]; n > 0 {
		if !in.CancelUnpaid {
			return DisconnectResult{}, ErrOpenInvoices
		}
		res.CancelRequested = n
		r.cancelled[in.OrganizationID] += n
		r.unpaid[in.OrganizationID] = 0
	}
	if c.PendingVersion != nil {
		delete(c.versions, *c.PendingVersion)
		delete(c.states, *c.PendingVersion)
		c.PendingVersion, c.PendingEffectiveAt, c.PendingBy, c.PendingHint = nil, nil, nil, ""
	}
	c.Status, c.ClientIDHint = ConnDisconnected, ""
	r.log(in.Audit)
	return res, nil
}

func (r *memRepo) LoadCredentials(_ context.Context, org int64, version int) (*SealedCredentials, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.conns[org]
	if !ok || c.versions[version] == nil {
		return nil, ErrNoConnection
	}
	cp := *c.versions[version]
	return &cp, nil
}

func (r *memRepo) SaveToken(_ context.Context, org int64, version int, enc []byte, keyID string, exp time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.conns[org]; ok && c.versions[version] != nil {
		c.versions[version].TokenEnc, c.versions[version].TokenKeyID, c.versions[version].TokenExpiresAt = enc, keyID, &exp
	}
	return nil
}

func (r *memRepo) MarkOK(context.Context, int64, time.Time) error            { return nil }
func (r *memRepo) MarkError(context.Context, int64, string, time.Time) error { return nil }

func (r *memRepo) matching(q AuditCount) []time.Time {
	var out []time.Time
	for i, a := range r.audits {
		if q.OrganizationID != 0 && a.OrganizationID != q.OrganizationID {
			continue
		}
		if q.ActorUserID != 0 && a.ActorUserID != q.ActorUserID {
			continue
		}
		ok := false
		for _, act := range q.Actions {
			ok = ok || act == a.Action
		}
		if ok && r.auditAt[i].After(q.Since) {
			out = append(out, r.auditAt[i])
		}
	}
	return out
}

func (r *memRepo) CountAudit(_ context.Context, q AuditCount) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.matching(q)), nil
}

func (r *memRepo) RecordAudit(_ context.Context, a Audit) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.log(a)
	return nil
}

func (r *memRepo) PromoteDue(_ context.Context, now time.Time) ([]Promotion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Promotion
	for org, c := range r.conns {
		if c.PendingVersion == nil || c.PendingEffectiveAt.After(now) || c.AdminSuspendedAt != nil {
			continue
		}
		v := *c.PendingVersion
		c.states[c.CredentialsVersion] = CredRetired
		c.states[v] = CredCurrent
		out = append(out, Promotion{OrganizationID: org, ConnectionID: c.ID, Version: v, RequestedBy: *c.PendingBy})
		c.ClientIDHint = c.PendingHint
		c.CredentialsVersion = v
		if c.Status == ConnDisconnected {
			c.Status = ConnActive
		}
		c.PendingVersion, c.PendingEffectiveAt, c.PendingBy, c.PendingHint = nil, nil, nil, ""
		r.log(Audit{OrganizationID: org, Action: AuditPendingApplied, EntityType: "supplierpay_connection",
			EntityID: fmt.Sprint(org), After: map[string]any{"version": v}})
	}
	return out, nil
}

func (r *memRepo) PurgeCredentials(context.Context) (PurgeResult, error) { return PurgeResult{}, nil }

func (r *memRepo) currentVersion(org int64) int { return r.conns[org].CredentialsVersion }

// --- other fakes -----------------------------------------------------------

type fakeStepUp struct {
	password, totp string
	mfa            bool
	calls          int
	locked         bool
}

func (f *fakeStepUp) MFAEnabled(context.Context, int64) (bool, error) { return f.mfa, nil }
func (f *fakeStepUp) VerifyPassword(_ context.Context, _ int64, pw string) error {
	f.calls++
	if f.locked {
		return ErrAccountLocked
	}
	if pw != f.password {
		return ErrWrongPassword
	}
	return nil
}
func (f *fakeStepUp) VerifyMFA(_ context.Context, _ int64, code string) (bool, error) {
	return code == f.totp, nil
}

type fakeNotifier struct {
	mu      sync.Mutex
	notices []Notice
}

func (n *fakeNotifier) Notify(_ context.Context, x Notice) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.notices = append(n.notices, x)
	return nil
}

type fakeDir struct{ people []Person }

func (d fakeDir) MembersWith(_ context.Context, _ int64, perm string) ([]Person, error) {
	if perm != PermManage {
		return nil, fmt.Errorf("unexpected permission %q", perm)
	}
	return d.people, nil
}

// env wires a ConnectionService over the real client and the fake Stryve.
type env struct {
	t      *testing.T
	svc    *ConnectionService
	repo   *memRepo
	srv    *fake.Server
	stepUp *fakeStepUp
	notif  *fakeNotifier
	clock  *testClock
	box    *secretbox.Box
	logs   *bytes.Buffer
	actor  Actor
}

const (
	testOrg  int64 = 7001
	testUser int64 = 9001
)

func newEnv(t *testing.T, tune func(*stryve.Config)) *env {
	t.Helper()
	srv := fake.New(fake.Account{ClientID: canaryID, ClientSecret: canarySecret, SigningKey: canaryKey})
	t.Cleanup(srv.Close)
	clock := &testClock{t: time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)}
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cfg := stryve.Config{BaseURL: srv.URL, Now: clock.Now, Log: log, Timeout: 400 * time.Millisecond}
	if tune != nil {
		tune(&cfg)
	}
	client, err := stryve.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	box, err := secretbox.New(map[string][]byte{"v1": key}, "v1")
	if err != nil {
		t.Fatal(err)
	}
	repo := newMemRepo(clock)
	stepUp := &fakeStepUp{password: "CorrectHorse1!", totp: "123456"}
	notif := &fakeNotifier{}
	svc := NewConnectionService(ConnectionDeps{
		Repo: repo, Jobs: repo, Box: box, Client: client, StepUp: stepUp, Notifier: notif,
		Dir:   fakeDir{people: []Person{{UserID: 1, Email: "owner@example.test"}, {UserID: 2, Email: "manager@example.test"}, {UserID: testUser, Email: "me@example.test"}}},
		Clock: clock, Log: log,
	})
	return &env{t: t, svc: svc, repo: repo, srv: srv, stepUp: stepUp, notif: notif, clock: clock, box: box, logs: logs,
		actor: Actor{UserID: testUser, OrganizationID: testOrg}}
}

func (e *env) good() SubmitInput {
	return SubmitInput{
		Credentials: PlainCredentials{ClientID: canaryID, ClientSecret: canarySecret, SigningKey: canaryKey},
		StepUp:      StepUp{CurrentPassword: "CorrectHorse1!"},
	}
}

var _ = io.Discard
var _ = errors.New
