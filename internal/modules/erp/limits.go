package erp

import "time"

const (
	KeyPrefixLen               = 8
	DefaultRatePerMinute       = 600
	MinRatePerMinute           = 10
	MaxRatePerMinute           = 6000
	SyncBatchesPerMinute       = 6
	AuthFailuresPerIPPerMinute = 30
	// DocsPerIPPerMinute throttles the public OpenAPI file: unauthenticated,
	// so its own per-IP counter keeps it from becoming a free bandwidth tap
	// without touching the authenticated per-key limit.
	DocsPerIPPerMinute = 30
	MaxBatchItems      = 50000
	MaxBodyBytes       = 32 << 20
	MaxInflatedBytes   = 128 << 20
	SyncChunkSize      = 2500
	SyncSnoozeSeconds  = 15
	PageDefault        = 100
	PageMax            = 500
	// The ERP lists (sync items, product links, sales and purchase orders)
	// return up to 60,000 rows in one page, and that is also the default, so
	// a supplier gets everything in one call (owner decision 2026-12-16).
	SyncItemsPageDefault = 60000
	SyncItemsPageMax     = 60000
	OrderPageDefault     = 60000
	OrderPageMax         = 60000
	AckMax               = 500
	// SyncResultsPerGroup caps each group of the sync status `results`.
	SyncResultsPerGroup   = 100
	PurchaseLinesMax      = 200
	SmartOrderItemsMax    = 5000
	OffersMax             = 50
	RotateGraceDefault    = 24 * time.Hour
	RotateGraceMax        = 72 * time.Hour
	LastUsedTouchEvery    = time.Minute
	IdempotencyStaleAfter = 2 * time.Minute
	RetentionAPICalls     = 30 * 24 * time.Hour
	RetentionSyncItems    = 7 * 24 * time.Hour
	RetentionSyncBatches  = 90 * 24 * time.Hour
	RetentionReview       = 180 * 24 * time.Hour
	RetentionMatchRuns    = 30 * 24 * time.Hour
	CleanupBatchRows      = 10000
)
