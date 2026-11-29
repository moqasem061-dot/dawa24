package identity

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

func verifyPasswordFixture(t *testing.T) (*Service, *mockRepo, int64) {
	t.Helper()
	repo := newMockRepo()
	hash, err := HashPassword("CorrectHorse1!")
	if err != nil {
		t.Fatal(err)
	}
	u := &User{Email: "stepup@dawa24.test", PasswordHash: hash}
	if err := repo.CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	return NewService(repo, nil, slog.New(slog.NewTextHandler(io.Discard, nil))), repo, u.ID
}

func TestVerifyPasswordAcceptsTheRightPassword(t *testing.T) {
	svc, repo, id := verifyPasswordFixture(t)
	if err := svc.VerifyPassword(context.Background(), id, "CorrectHorse1!"); err != nil {
		t.Fatalf("VerifyPassword: %v", err)
	}
	// It is not a sign-in: it must not stamp a last-login time.
	if sec := repo.securities[id]; sec != nil && sec.LastLoginAt != nil {
		t.Error("VerifyPassword recorded a login")
	}
}

func TestVerifyPasswordRefusesAWrongPasswordAndCountsTowardLockout(t *testing.T) {
	svc, repo, id := verifyPasswordFixture(t)
	ctx := context.Background()
	for i := 1; i <= MaxFailedLoginsBeforeLockout; i++ {
		err := svc.VerifyPassword(ctx, id, "wrong-password")
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: err = %v, want ErrInvalidCredentials", i, err)
		}
	}
	if sec := repo.securities[id]; sec == nil || sec.LockedUntil == nil {
		t.Fatal("five failures did not lock the account")
	}
	// Even the right password is refused while locked, and says so.
	err := svc.VerifyPassword(ctx, id, "CorrectHorse1!")
	if apperr.KindOf(err) != apperr.KindForbidden {
		t.Fatalf("locked account: err = %v, want a forbidden error", err)
	}
}

func TestVerifyPasswordSuccessClearsEarlierFailures(t *testing.T) {
	svc, repo, id := verifyPasswordFixture(t)
	ctx := context.Background()
	_ = svc.VerifyPassword(ctx, id, "nope")
	_ = svc.VerifyPassword(ctx, id, "nope")
	if err := svc.VerifyPassword(ctx, id, "CorrectHorse1!"); err != nil {
		t.Fatal(err)
	}
	if repo.securities[id].LoginAttempts != 0 {
		t.Errorf("attempts = %d after a success, want 0", repo.securities[id].LoginAttempts)
	}
}

func TestVerifyPasswordEmptyAndUnknownUsers(t *testing.T) {
	svc, _, id := verifyPasswordFixture(t)
	ctx := context.Background()
	if err := svc.VerifyPassword(ctx, id, ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("empty password: err = %v", err)
	}
	// An unknown user looks exactly like a wrong password.
	if err := svc.VerifyPassword(ctx, 987654, "CorrectHorse1!"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("unknown user: err = %v", err)
	}
	if err := svc.VerifyPassword(ctx, 0, "x"); err == nil {
		t.Error("user id 0 must be refused")
	}
}
