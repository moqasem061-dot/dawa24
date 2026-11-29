package stryvegate

import (
	"context"
	"net/http"
	"sync/atomic"

	"github.com/moqasem061-dot/dawa24/internal/platform/features"
)

// The deployment switch starts off, unlike erpgate's: nothing about Stryve
// happens on a deployment until its operator turns it on.
var deployed atomic.Bool

// SetDeployment records the deployment switch. The composition root calls it
// once, at boot, with the value of STRYVE_ENABLED.
func SetDeployment(on bool) { deployed.Store(on) }

// DeploymentEnabled reports the deployment switch alone.
func DeploymentEnabled() bool { return deployed.Load() }

// Enabled reports whether the feature is on: deployed and not switched off by
// an admin. It gates new work only (checkout offers, new invoices, settings
// pages); invoices that already exist keep being checked and stay payable while
// the feature is off (FR-033).
func Enabled(ctx context.Context) bool {
	return deployed.Load() && features.Enabled(ctx, features.KeyStryveEnabled)
}

// RequireEnabled answers 404 while the feature is off, as if the routes it
// guards did not exist. It evaluates the switch per request, so flipping it
// takes effect on the next request.
func RequireEnabled(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !Enabled(r.Context()) {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
