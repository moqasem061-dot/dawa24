package identity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

// Audit M3: a locked account answers the right and the wrong password alike.
func TestLockedAccountDoesNotRevealTheRightPassword(t *testing.T) {
	repo := newMockRepo()
	hash, err := HashPassword("CorrectHorse1!")
	if err != nil {
		t.Fatal(err)
	}
	u := &User{Email: "victim@dawa24.test", PasswordHash: hash}
	if err := repo.CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	svc := NewService(repo, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()

	for i := 0; i < MaxFailedLoginsBeforeLockout; i++ {
		if _, err := svc.Login(ctx, LoginInput{Email: u.Email, Password: "wrong"}); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
	if sec := repo.securities[u.ID]; sec == nil || sec.LockedUntil == nil {
		t.Fatal("the account did not lock")
	}
	attemptsBefore := repo.securities[u.ID].LoginAttempts

	for name, pw := range map[string]string{"right password": "CorrectHorse1!", "wrong password": "wrong"} {
		_, err := svc.Login(ctx, LoginInput{Email: u.Email, Password: pw})
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%s on a locked account: err = %v, want the same invalid-credentials answer", name, err)
		}
	}
	if got := repo.securities[u.ID].LoginAttempts; got != attemptsBefore {
		t.Errorf("guesses during the lock were counted: %d -> %d", attemptsBefore, got)
	}
}

// factorRepo adds the atomic second-factor store to the mock repository, with
// the same semantics as the SQL: step must increase, recovery codes swap only
// when unchanged.
type factorRepo struct {
	*mockRepo
	mu       sync.Mutex
	lastStep map[int64]int64
}

func (r *factorRepo) AdvanceTOTPStep(_ context.Context, userID, step int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if last, ok := r.lastStep[userID]; ok && last >= step {
		return false, nil
	}
	r.lastStep[userID] = step
	return true, nil
}

// GetMFA hands out a copy, as a database read does.
func (r *factorRepo) GetMFA(_ context.Context, userID int64) (*UserMFA, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *r.mfas[userID]
	return &cp, nil
}

func (r *factorRepo) ConsumeRecoveryCodes(_ context.Context, userID int64, old, updated []byte) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	mfa := r.mfas[userID]
	if mfa == nil || string(mfa.RecoveryCodes) != string(old) {
		return false, nil
	}
	mfa.RecoveryCodes = updated
	return true, nil
}

func factorFixture(t *testing.T, codes []string) (*Service, *UserMFA, string) {
	t.Helper()
	base := newMockRepo()
	repo := &factorRepo{mockRepo: base, lastStep: map[int64]int64{}}
	const secret = "JBSWY3DPEHPK3PXP"
	raw, _ := json.Marshal(hashRecoveryCodes(codes))
	mfa := &UserMFA{UserID: 7, TOTPSecret: []byte(secret), RecoveryCodes: raw, Enabled: true}
	base.mfas[7] = mfa
	return NewService(repo, nil, slog.New(slog.NewTextHandler(io.Discard, nil))), mfa, secret
}

// Audit L4: a TOTP code is accepted once.
func TestTOTPCodeCannotBeReplayed(t *testing.T) {
	svc, _, secret := factorFixture(t, nil)
	ctx := context.Background()
	code, err := GenerateTOTPCode(secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := svc.VerifyMFA(ctx, 7, code); err != nil || !ok {
		t.Fatalf("first use: ok=%v err=%v", ok, err)
	}
	if ok, _ := svc.VerifyMFA(ctx, 7, code); ok {
		t.Fatal("the same code was accepted twice")
	}
}

// Audit L4: a recovery code works once, also when two requests race for it.
func TestRecoveryCodeIsSingleUse(t *testing.T) {
	svc, mfa, _ := factorFixture(t, []string{"ABCD1234", "WXYZ5678"})
	ctx := context.Background()

	var wg sync.WaitGroup
	results := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// checkMFACode is the step that spends the code; the failure counters
			// VerifyMFA adds around it are not what is under test.
			m, _ := svc.repo.GetMFA(ctx, 7)
			results <- svc.checkMFACode(ctx, m, "ABCD-1234")
		}()
	}
	wg.Wait()
	close(results)
	accepted := 0
	for ok := range results {
		if ok {
			accepted++
		}
	}
	if accepted != 1 {
		t.Fatalf("recovery code accepted %d times, want exactly 1", accepted)
	}
	svcRepo := svc.repo.(*factorRepo)
	svcRepo.mu.Lock()
	stored := svcRepo.mfas[7].RecoveryCodes
	svcRepo.mu.Unlock()
	_ = mfa
	var left []string
	if err := json.Unmarshal(stored, &left); err != nil || len(left) != 1 {
		t.Fatalf("remaining codes = %v (%v), want 1", left, err)
	}
	if m, _ := svc.repo.GetMFA(ctx, 7); svc.checkMFACode(ctx, m, "ABCD1234") {
		t.Fatal("a spent recovery code was accepted again")
	}
	if ok, _ := svc.VerifyMFA(ctx, 7, "WXYZ5678"); !ok {
		t.Fatal("the other recovery code stopped working")
	}
}
