package chat

import (
	"context"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

// Audit M7: the organization a conversation is addressed to can read and reply;
// an outsider cannot.
func TestCounterpartyCanReplyAndOutsiderCannot(t *testing.T) {
	svc := newService()
	ctx := context.Background()
	conv, err := svc.StartConversation(ctx, 10, 20, 1, i18n.New("استفسار", "Inquiry"), ContextGeneral, nil)
	if err != nil {
		t.Fatal(err)
	}
	if conv.CounterpartyOrgID != 20 {
		t.Fatalf("counterparty = %d, want 20", conv.CounterpartyOrgID)
	}

	tests := []struct {
		name string
		org  int64
		ok   bool
	}{
		{"the pharmacy that started it", 10, true},
		{"the supplier it was addressed to", 20, true},
		{"an unrelated organization", 30, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			org := tt.org
			_, err := svc.SendMessage(ctx, conv.ID, 99, &org, "hello")
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v, want ok=%v", err, tt.ok)
			}
		})
	}
	if _, err := svc.SendMessage(ctx, conv.ID, 99, nil, "no org"); err == nil {
		t.Fatal("a sender with no organization was accepted")
	}
}
