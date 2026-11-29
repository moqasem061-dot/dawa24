package main

import (
	"time"

	"github.com/riverqueue/river"

	"github.com/moqasem061-dot/dawa24/internal/composition/supplierpayports"
	"github.com/moqasem061-dot/dawa24/internal/modules/identity"
	identitypg "github.com/moqasem061-dot/dawa24/internal/modules/identity/postgres"
	supplierpayjobs "github.com/moqasem061-dot/dawa24/internal/modules/supplierpay/jobs"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
)

// registerSupplierPayWorkers wires the Stryve jobs onto the worker binary: the
// promote-pending job that applies replacement credentials after their 24 hour
// hold, and the job that destroys credentials nobody needs. It is called only
// when STRYVE_ENABLED is on, like the ERP workers. It returns the worker count
// and the periodic jobs so the gate stays testable.
//
// Later stories add the invoice workers (create, recheck, cancel) here.
func registerSupplierPayWorkers(
	workers *river.Workers,
	d supplierpayports.Deps,
) (int, []*river.PeriodicJob, error) {
	db, log := d.DB, d.Log
	// The worker never signs anyone in: the identity service is built without a
	// session store and is used only to look up the e-mail addresses of the
	// people an alert goes to.
	d.Identity = identity.NewService(identitypg.NewRepository(db), nil, log)
	d.Resolver = rbac.NewResolver(db)
	svc, err := supplierpayports.NewConnectionService(d)
	if err != nil {
		return 0, nil, err
	}
	river.AddWorker(workers, supplierpayjobs.NewPromotePendingWorker(svc, log))
	river.AddWorker(workers, supplierpayjobs.NewPurgeCredentialsWorker(svc, log))
	river.AddWorker(workers, supplierpayjobs.NewCreateInvoiceWorker(svc.Invoices))
	river.AddWorker(workers, supplierpayjobs.NewRecheckWorker(svc.Invoices))
	river.AddWorker(workers, supplierpayjobs.NewCancelInvoiceWorker(svc.Invoices))
	river.AddWorker(workers, supplierpayjobs.NewCheckInvoiceWorker(svc.Invoices))

	promote := river.NewPeriodicJob(
		river.PeriodicInterval(time.Minute),
		func() (river.JobArgs, *river.InsertOpts) {
			return queue.SupplierPayPromotePendingArgs{}, nil
		},
		nil,
	)
	purge := river.NewPeriodicJob(
		river.PeriodicInterval(time.Hour),
		func() (river.JobArgs, *river.InsertOpts) {
			return queue.SupplierPayPurgeCredentialsArgs{}, nil
		},
		nil,
	)
	recheck := river.NewPeriodicJob(river.PeriodicInterval(time.Minute), func() (river.JobArgs, *river.InsertOpts) { return queue.SupplierPayRecheckArgs{}, nil }, nil)
	return 6, []*river.PeriodicJob{promote, purge, recheck}, nil
}
