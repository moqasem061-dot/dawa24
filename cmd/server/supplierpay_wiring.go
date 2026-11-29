package main

import (
	"context"

	"github.com/moqasem061-dot/dawa24/internal/composition/supplierpayports"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryvegate"
)

// mountSupplierPay builds the Stryve connection service for the website
// (specs/003). With STRYVE_ENABLED off it returns nil: no route exists, no
// sidebar entry is shown and no job is registered.
//
// Like the ERP wiring it sets the deployment switch for stryvegate, and hides
// the supplier's sidebar entry from the moment an admin turns the runtime
// switch off, without a restart.
func mountSupplierPay(d supplierpayports.Deps) *supplierpay.ConnectionService {
	cfg, log := d.Config, d.Log
	stryvegate.SetDeployment(cfg.Stryve.Enabled)
	previous := rbac.NavSuppressedFunc
	rbac.NavSuppressedFunc = func(key string) bool {
		if key == "stryve_payments" {
			return !stryvegate.DeploymentEnabled()
		}
		if key == "payment_integration" {
			return !stryvegate.Enabled(context.Background())
		}
		return previous != nil && previous(key)
	}
	for _, w := range cfg.Secrets.Warnings {
		log.Warn(w)
	}
	if !cfg.Stryve.Enabled {
		rbac.NavSuppressions["payment_integration"] = true
		return nil
	}
	svc, err := supplierpayports.NewConnectionService(d)
	if err != nil {
		// Config validation already proved the keys parse, so this means the
		// feature cannot protect the credentials it would store. Refusing to
		// serve is better than serving it without that protection.
		log.Error("supplier payments are enabled but cannot start", "error", err)
		panic(err)
	}
	// The key ring is built; remove the plain key variable from the environment
	// so child processes and crash dumps of it do not carry the keys.
	secretbox.ClearEnv()
	return svc
}
