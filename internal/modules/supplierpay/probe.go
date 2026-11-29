package supplierpay

import (
	"context"

	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
)

// ProbeResult is what a successful connection test learned: the access token
// Stryve issued, so the first invoice does not have to ask for another.
type ProbeResult struct {
	Token stryve.Token
}

// Probe tests a set of credentials against Stryve before anything is saved
// (research R3, SEC-004). It gets a token, then sends a signed check-status for
// a reference that cannot exist, and fails closed:
//
//	token refused                              -> ErrProbeCredentialsRejected
//	403 "Invalid signature"                    -> ErrProbeSignatureRejected
//	"not found" JSON answer (4xx, or success:false) -> pass
//	success:true for a reference that cannot exist -> ErrProbeUnexpected
//	timeout, 5xx, non-JSON, open breaker, 429  -> ErrProbeUnavailable
//
// Nothing about Stryve's answer is returned beyond these outcomes.
func Probe(ctx context.Context, client stryve.Client, creds PlainCredentials) (ProbeResult, error) {
	cred := stryve.Credentials{ClientID: creds.ClientID, ClientSecret: creds.ClientSecret, SigningKey: creds.SigningKey}
	ctx = stryve.WithPriority(ctx, stryve.BuyerInitiated) // a person is waiting on this form

	tok, err := client.Token(ctx, cred)
	if err != nil {
		return ProbeResult{}, mapProbeError(err)
	}
	cred.AccessToken = tok.AccessToken

	// A reference with the right shape and a random suffix: the chance that it
	// exists at Stryve is nil, so any "found" answer is a lie.
	ref, err := NewSupplierReference("PROBE")
	if err != nil {
		return ProbeResult{}, ErrProbeUnexpected
	}
	_, err = client.CheckStatus(ctx, cred, stryve.InvoiceRef{SupplierReference: ref})
	switch stryve.CodeOf(err) {
	case stryve.CodeNotFound:
		return ProbeResult{Token: tok}, nil
	case "":
		if err == nil {
			// success:true for a reference nobody created.
			return ProbeResult{}, ErrProbeUnexpected
		}
		return ProbeResult{}, ctxOrUnavailable(ctx, err)
	}
	return ProbeResult{}, mapProbeError(err)
}

func mapProbeError(err error) error {
	switch stryve.CodeOf(err) {
	case stryve.CodeCredentialsRejected:
		return ErrProbeCredentialsRejected
	case stryve.CodeSignatureRejected:
		return ErrProbeSignatureRejected
	case stryve.CodeUnavailable, stryve.CodeRateLimited:
		return ErrProbeUnavailable
	case "":
		return ErrProbeUnavailable
	}
	return ErrProbeUnexpected
}

func ctxOrUnavailable(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return ErrProbeUnavailable
}
