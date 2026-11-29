package supplierpay

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"testing"
	"time"
)

type numberMemory struct {
	candidates []NumberCandidate
	saved      NumberCandidate
	attempts   int
}

func (m *numberMemory) NumberCandidates(context.Context, NumberTarget) ([]NumberCandidate, error) {
	return m.candidates, nil
}
func (m *numberMemory) ReserveNumberLookup(context.Context, NumberLookup) error {
	m.attempts++
	return nil
}
func (m *numberMemory) SaveBuyerNumber(_ context.Context, _ NumberTarget, c NumberCandidate, _ time.Time) error {
	m.saved = c
	return nil
}
func (m *numberMemory) NumberConfirmed(context.Context, NumberTarget) (bool, error) {
	return m.saved.Mobile != "", nil
}

type numberClient struct {
	stryve.Client
	seen  []string
	found string
}

func (c *numberClient) CheckNumber(_ context.Context, _ stryve.Credentials, mobile string) (bool, error) {
	c.seen = append(c.seen, mobile)
	return mobile == c.found, nil
}

func TestBuyerNumberResolutionOrderAndInvalidNumbers(t *testing.T) {
	repo := &numberMemory{candidates: []NumberCandidate{{Mobile: "01012345678", Source: "remembered"}, {Mobile: "garbage", Source: "branch"}, {Mobile: "+20 111 234 5678", Source: "user"}}}
	client := &numberClient{found: "01112345678"}
	svc := BuyerNumberService{Repo: repo, Client: client, Clock: SystemClock{}}
	answer, err := svc.resolveWithCredentials(context.Background(), NumberTarget{}, stryve.Credentials{})
	if err != nil || !answer.Found || repo.attempts != 2 || len(client.seen) != 2 || client.seen[0] != "01012345678" || client.seen[1] != "01112345678" {
		t.Fatalf("order/format failed: %+v seen=%v err=%v", answer, client.seen, err)
	}
	if repo.saved.Source != "user" || repo.saved.Mobile != "01112345678" {
		t.Fatal("normalized confirmed number not remembered")
	}
}
