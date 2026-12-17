package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"log/slog"
	"strconv"
	"strings"
	"unicode"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/modules/org"
	"github.com/moqasem061-dot/dawa24/internal/modules/smartorder"
	"github.com/moqasem061-dot/dawa24/internal/modules/smartorder/pipeline"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
)

// erpSmartOrderRuns is the part of smartorder.Service the drafter uses.
type erpSmartOrderRuns interface {
	Profile(ctx context.Context, orgID int64) (*smartorder.Profile, error)
	Start(ctx context.Context, opts smartorder.StartOptions) (*smartorder.Run, error)
	SaveFile(ctx context.Context, runID, orgID int64, filename string, content []byte) error
}

// erpSmartOrderOrgs is the part of org.Service the drafter uses for the branch
// checks and the AI switch, the same reads the website's form makes.
type erpSmartOrderOrgs interface {
	GetBranch(ctx context.Context, id int64) (*org.Branch, error)
	BranchHasInstitutionalWorks(ctx context.Context, branchID int64) (bool, error)
	GetOrganization(ctx context.Context, id int64) (*org.Organization, error)
}

// erpSmartOrderGrants resolves what a user may do (rbac.Resolver).
type erpSmartOrderGrants interface {
	Resolve(ctx context.Context, userID, orgID int64) (rbac.Grant, error)
}

// erpSmartOrderStatusReader reads a run back for the ERP (smartOrderAutopilot).
type erpSmartOrderStatusReader = erp.SmartOrderStatusReader

// SmartOrderStatus implements erp.SmartOrderStatusReader.
func (d *erpSmartOrderDrafter) SmartOrderStatus(ctx context.Context, orgID int64, id string) (erp.SmartOrderStatus, error) {
	if d.status == nil {
		return erp.SmartOrderStatus{}, erp.NewError("ERP_UNAVAILABLE", 503, nil)
	}
	return d.status.SmartOrderStatus(ctx, orgID, id)
}

// erpSmartOrderAuto completes a drafted run without a person
// (smartOrderAutopilot). Nil leaves the draft at the mapping step.
type erpSmartOrderAuto interface {
	Begin(ctx context.Context, run *smartorder.Run, userID int64) error
}

// erpSmartOrderAI reports whether the Gateway is reachable (gateway.Client).
type erpSmartOrderAI interface {
	Enabled() bool
}

// erpSmartOrderDrafter turns a product list into a smart-order run parked at the
// column-mapping step. It builds a CSV the mapping step reads by itself, starts the
// run with the buyer's saved defaults (what the website's form would post) and
// stores the file. It does not confirm the mapping, stage lines or queue anything:
// the buyer continues from the smart-order history page.
type erpSmartOrderDrafter struct {
	runs erpSmartOrderRuns
	orgs erpSmartOrderOrgs
	ai   erpSmartOrderAI
	// grants checks the buying user holds the permissions the smart-order pages
	// require. Nil skips the check (tests that do not exercise it).
	grants erpSmartOrderGrants
	// auto completes the run end to end (owner decision 2026-12-17). When it
	// cannot start, the draft stays at the mapping step for a person.
	auto erpSmartOrderAuto
	// status answers GET /erp/v1/smart-orders/{id}.
	status erpSmartOrderStatusReader
	log    *slog.Logger
}

var _ erp.SmartOrderDrafter = (*erpSmartOrderDrafter)(nil)

// Draft implements erp.SmartOrderDrafter.
func (d *erpSmartOrderDrafter) Draft(ctx context.Context, req erp.SmartOrderDraftRequest) (erp.SmartOrderDraft, error) {
	if reason, err := d.permissionRefusal(ctx, req.UserID, req.OrganizationID); err != nil {
		return erp.SmartOrderDraft{}, erp.NewError("ERP_INTERNAL", 500, nil)
	} else if reason != "" {
		return erp.SmartOrderDraft{}, erp.NewError("ERP_SMART_ORDER_NOT_ALLOWED", 403, map[string]any{"reason": reason})
	}
	if reason := d.branchRefusal(ctx, req.OrganizationID, req.BranchID); reason != "" {
		return erp.SmartOrderDraft{}, erp.NewError("ERP_SMART_ORDER_NOT_ALLOWED", 403, map[string]any{"reason": reason})
	}
	content, err := smartOrderCSV(req.Items)
	if err != nil {
		return erp.SmartOrderDraft{}, erp.NewError("ERP_INTERNAL", 500, nil)
	}
	filename := smartOrderFilename(req.Name)
	// Same guard as the upload form: an unreadable file leaves no run behind.
	if _, err := pipeline.Inspect(content, filename); err != nil {
		d.log.WarnContext(ctx, "erp smart order: generated file is not readable", "error", err)
		return erp.SmartOrderDraft{}, erp.NewError("ERP_INTERNAL", 500, nil)
	}
	opts, err := d.startOptions(ctx, req, filename)
	if err != nil {
		return erp.SmartOrderDraft{}, erp.NewError("ERP_INTERNAL", 500, nil)
	}
	run, err := d.runs.Start(ctx, opts)
	if err != nil {
		d.log.WarnContext(ctx, "erp smart order: start failed", "organization_id", req.OrganizationID, "error", err)
		return erp.SmartOrderDraft{}, erp.NewError("ERP_INTERNAL", 500, nil)
	}
	if err := d.runs.SaveFile(ctx, run.ID, run.OrganizationID, filename, content); err != nil {
		d.log.ErrorContext(ctx, "erp smart order: could not store the file; the draft has none",
			"run_id", run.ID, "organization_id", run.OrganizationID, "error", err)
		return erp.SmartOrderDraft{}, erp.NewError("ERP_INTERNAL", 500, nil)
	}
	step := smartOrderMappingStep
	if d.auto != nil {
		if err := d.auto.Begin(ctx, run, req.UserID); err != nil {
			// The draft is intact at the mapping step; a person can finish it.
			d.log.WarnContext(ctx, "erp smart order: autopilot did not start; left at mapping",
				"run_id", run.ID, "organization_id", run.OrganizationID, "error", err)
		} else {
			step = run.CurrentStep
		}
	}
	return erp.SmartOrderDraft{PublicID: run.PublicID, RunNumber: run.RunNumber, State: string(run.Status), Step: step, CreatedAt: run.CreatedAt}, nil
}

// permissionRefusal checks the buying user is an active member who holds both
// permissions the /customer/smart-order routes guard on: BuySmartOrderView (the
// history page and the mapping page the draft resumes at) and BuySmartOrderRun
// (confirming the mapping and everything after). Without them the draft would
// sit in a history the user cannot open. It returns the reason, or "".
func (d *erpSmartOrderDrafter) permissionRefusal(ctx context.Context, userID, orgID int64) (string, error) {
	if d.grants == nil {
		return "", nil
	}
	g, err := d.grants.Resolve(ctx, userID, orgID)
	if err != nil {
		return "", err
	}
	if !g.Active || g.OrganizationID != orgID {
		return "user_permission", nil
	}
	for _, c := range []rbac.Capability{rbac.BuySmartOrderView, rbac.BuySmartOrderRun} {
		keys := rbac.RequiredKeys(g.Scope, c)
		if len(keys) == 0 || !g.CanAny(keys...) {
			return "user_permission", nil
		}
	}
	return "", nil
}

// smartOrderMappingStep is the wizard step (column mapping) the draft resumes at.
const smartOrderMappingStep = 2

// startOptions are the website form's defaults: the organization's saved profile
// (criteria, tolerance, default quantity, saving products, match score and
// language), and AI matching only when it would work and the profile has it on.
// The form's own rule is the same: the box is checked when the Gateway and the
// organization's AI key are available and the profile enabled it.
func (d *erpSmartOrderDrafter) startOptions(ctx context.Context, req erp.SmartOrderDraftRequest, filename string) (smartorder.StartOptions, error) {
	profile, err := d.runs.Profile(ctx, req.OrganizationID)
	if err != nil {
		return smartorder.StartOptions{}, err
	}
	if profile == nil {
		profile = &smartorder.Profile{}
	}
	return smartorder.StartOptions{
		UserID: req.UserID, OrganizationID: req.OrganizationID, BranchID: req.BranchID, Filename: filename,
		Criteria: profile.Criteria, TolerancePct: profile.TolerancePct, DefaultQuantity: profile.DefaultQuantity,
		UseSavingProducts: profile.UseSavingProducts, UseAIMatching: profile.UseAIMatching && d.aiAvailable(ctx, req.OrganizationID),
		MinMatchScore: profile.MinMatchScore, MatchLanguage: profile.MatchLanguage,
	}, nil
}

// aiAvailable mirrors UIHandler.smartOrderAIState: a reachable Gateway and an AI
// key on the organization.
func (d *erpSmartOrderDrafter) aiAvailable(ctx context.Context, orgID int64) bool {
	if d.ai == nil || !d.ai.Enabled() || d.orgs == nil {
		return false
	}
	o, err := d.orgs.GetOrganization(ctx, orgID)
	return err == nil && o != nil && o.AIVirtualKey != ""
}

// branchRefusal repeats the website's delivery-branch checks
// (ui.smartOrderBranchRefusal): the branch exists, belongs to the buyer, has a
// location and has institutional works. It returns the reason, or "" when the
// branch can be used.
func (d *erpSmartOrderDrafter) branchRefusal(ctx context.Context, orgID, branchID int64) string {
	if branchID <= 0 {
		return "branch_unusable"
	}
	if d.orgs == nil {
		return ""
	}
	branch, err := d.orgs.GetBranch(database.AsSystem(ctx), branchID)
	if err != nil || branch == nil || branch.OrganizationID != orgID {
		return "branch_unusable"
	}
	if (branch.Latitude == nil || branch.Longitude == nil) && (branch.CityID == nil || *branch.CityID <= 0) {
		return "branch_no_location"
	}
	hasWorks, err := d.orgs.BranchHasInstitutionalWorks(database.AsSystem(ctx), branchID)
	if err != nil {
		d.log.WarnContext(ctx, "erp smart order: could not read the branch's institutional works", "branch_id", branchID, "error", err)
		return ""
	}
	if !hasWorks {
		return "branch_no_institutional_works"
	}
	return ""
}

// The headers are the website's sample template, except the quantity header: the
// sample's "الكمية المطلوبة" is not guessed as quantity by the mapping step, plain
// "الكمية" is. The test pins that every column is guessed.
const (
	smartOrderHeaderName     = "اسم الصنف / الدواء"
	smartOrderHeaderSKU      = "كود الصنف (SKU)"
	smartOrderHeaderBarcode  = "الباركود الدولي"
	smartOrderHeaderQuantity = "الكمية"
)

// smartOrderCSV renders the items as a UTF-8 CSV with a BOM, one row per item in
// the order sent. A column that no item fills is left out, so the mapping step
// never offers an empty column.
func smartOrderCSV(items []erp.SmartOrderItem) ([]byte, error) {
	var hasName, hasSKU, hasBarcode bool
	for _, it := range items {
		hasName = hasName || it.ProductName != ""
		hasSKU = hasSKU || it.SKU != ""
		hasBarcode = hasBarcode || it.Barcode != ""
	}
	var header []string
	if hasName {
		header = append(header, smartOrderHeaderName)
	}
	if hasSKU {
		header = append(header, smartOrderHeaderSKU)
	}
	if hasBarcode {
		header = append(header, smartOrderHeaderBarcode)
	}
	header = append(header, smartOrderHeaderQuantity)

	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, it := range items {
		var row []string
		if hasName {
			row = append(row, it.ProductName)
		}
		if hasSKU {
			row = append(row, it.SKU)
		}
		if hasBarcode {
			row = append(row, it.Barcode)
		}
		row = append(row, strconv.Itoa(it.Quantity))
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// smartOrderFilename is the file name shown in the buyer's history: the name the
// plugin sent, cleaned to letters, digits, spaces, dots, dashes and underscores,
// or a fixed name when none is usable.
func smartOrderFilename(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '_':
			b.WriteRune(r)
		case r == '.':
			b.WriteRune('-')
		}
	}
	base := strings.Trim(strings.Join(strings.Fields(b.String()), " "), "-_ ")
	if base == "" {
		base = "erp-smart-order"
	}
	if runes := []rune(base); len(runes) > 80 {
		base = string(runes[:80])
	}
	return base + ".csv"
}
