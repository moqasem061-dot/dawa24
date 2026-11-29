package queue

import (
	"context"
	"log/slog"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// LazyEnqueuer allows composition at boot before the database is connected.
type LazyEnqueuer struct {
	db     *database.DB
	log    *slog.Logger
	mu     sync.Mutex
	client *Client
}

func NewLazyEnqueuer(db *database.DB, log *slog.Logger) *LazyEnqueuer {
	return &LazyEnqueuer{db: db, log: log}
}

func (e *LazyEnqueuer) EnqueueTx(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	client, err := e.insertClient()
	if err != nil {
		return nil, err
	}
	return client.EnqueueTx(ctx, tx, args, opts)
}

func (e *LazyEnqueuer) insertClient() (*Client, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.client != nil {
		return e.client, nil
	}
	client, err := NewInsertOnly(e.db, e.log)
	if err != nil {
		return nil, err
	}
	e.client = client
	return client, nil
}
