package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/modules/org"
	"github.com/moqasem061-dot/dawa24/internal/modules/smartorder"
	"github.com/moqasem061-dot/dawa24/internal/modules/smartorder/pipeline"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
)

// TestSmartOrderCSVIsFullyAutoMapped proves the mapping step needs no manual
// change: every column the file carries is guessed, and the header row is the
// first one.
func TestSmartOrderCSVIsFullyAutoMapped(t *testing.T) {
	name, sku, barcode := "Panadol Extra 24 tab", "PX24", "6221024000123"
	cases := []struct {
		label string
		items []erp.SmartOrderItem
		want  []string
	}{
		{"all columns", []erp.SmartOrderItem{{ProductName: name, SKU: sku, Barcode: barcode, Quantity: 3}, {ProductName: "Augmentin 1g", Quantity: 12}},
			[]string{"product_name", "sku", "barcode", "quantity"}},
		{"arabic names", []erp.SmartOrderItem{{ProductName: "بنادول إكسترا 24 قرص", Quantity: 2}, {ProductName: "كونجستال 20 قرص", Quantity: 1}},
			[]string{"product_name", "quantity"}},
		{"barcodes only", []erp.SmartOrderItem{{Barcode: barcode, Quantity: 3}, {Barcode: "6221142003322", Quantity: 5}},
			[]string{"barcode", "quantity"}},
		{"skus only", []erp.SmartOrderItem{{SKU: sku, Quantity: 3}, {SKU: "AUG-1G", Quantity: 5}},
			[]string{"sku", "quantity"}},
		{"name and barcode", []erp.SmartOrderItem{{ProductName: name, Barcode: barcode, Quantity: 3}},
			[]string{"product_name", "barcode", "quantity"}},
	}
	for _, c := range cases {
		content, err := smartOrderCSV(c.items)
		if err != nil {
			t.Fatalf("%s: %v", c.label, err)
		}
		if !strings.HasPrefix(string(content), "\xEF\xBB\xBF") {
			t.Fatalf("%s: no UTF-8 BOM", c.label)
		}
		parsed, err := pipeline.Inspect(content, smartOrderFilename(""))
		if err != nil {
			t.Fatalf("%s: inspect: %v", c.label, err)
		}
		if parsed.HeaderRow != 0 {
			t.Errorf("%s: header row = %d, want 0", c.label, parsed.HeaderRow)
		}
		got := map[string]bool{}
		for _, key := range parsed.Detected {
			got[key] = true
		}
		if len(parsed.Detected) != len(c.want) {
			t.Errorf("%s: detected %v, want exactly %v", c.label, parsed.Detected, c.want)
		}
		for _, key := range c.want {
			if !got[key] {
				t.Errorf("%s: %s not guessed (detected %v, headers %v)", c.label, key, parsed.Detected, parsed.Headers)
			}
		}
	}
}

func TestSmartOrderCSVKeepsValues(t *testing.T) {
	content, err := smartOrderCSV([]erp.SmartOrderItem{{ProductName: `Syrup, "forte"`, Barcode: "0123456789012", Quantity: 7}})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(string(content), "\xEF\xBB\xBF")), "\n")
	if len(lines) != 2 || lines[1] != `"Syrup, ""forte""",0123456789012,7` {
		t.Fatalf("csv = %q", lines)
	}
}

func TestSmartOrderFilename(t *testing.T) {
	cases := map[string]string{
		"":                       "erp-smart-order.csv",
		"Weekly order":           "Weekly order.csv",
		"../../etc/passwd":       "etcpasswd.csv",
		"طلب الأسبوع":            "طلب الأسبوع.csv",
		"report.2026.xlsx":       "report-2026-xlsx.csv",
		strings.Repeat("a", 200): strings.Repeat("a", 80) + ".csv",
	}
	for in, want := range cases {
		if got := smartOrderFilename(in); got != want {
			t.Errorf("smartOrderFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

type fakeERPRuns struct {
	profile  smartorder.Profile
	started  []smartorder.StartOptions
	files    map[int64][]byte
	fileName string
	startErr error
	saveErr  error
}

func (f *fakeERPRuns) Profile(context.Context, int64) (*smartorder.Profile, error) {
	p := f.profile
	return &p, nil
}

func (f *fakeERPRuns) Start(_ context.Context, o smartorder.StartOptions) (*smartorder.Run, error) {
	if f.startErr != nil {
		return nil, f.startErr
	}
	f.started = append(f.started, o)
	return &smartorder.Run{ID: 31, PublicID: "pub-31", RunNumber: "SO-2026-000031", OrganizationID: o.OrganizationID, Status: smartorder.StatusDraft,
		CurrentStep: 1, CreatedAt: time.Date(2026, 11, 24, 9, 30, 0, 0, time.UTC)}, nil
}

func (f *fakeERPRuns) SaveFile(_ context.Context, runID, _ int64, filename string, content []byte) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	if f.files == nil {
		f.files = map[int64][]byte{}
	}
	f.files[runID], f.fileName = content, filename
	return nil
}

type fakeERPOrgs struct {
	branch *org.Branch
	works  bool
	aiKey  string
}

func (f *fakeERPOrgs) GetBranch(context.Context, int64) (*org.Branch, error) { return f.branch, nil }
func (f *fakeERPOrgs) BranchHasInstitutionalWorks(context.Context, int64) (bool, error) {
	return f.works, nil
}
func (f *fakeERPOrgs) GetOrganization(context.Context, int64) (*org.Organization, error) {
	return &org.Organization{AIVirtualKey: f.aiKey}, nil
}

type fakeERPAI bool

func (a fakeERPAI) Enabled() bool { return bool(a) }

type fakeERPGrants struct {
	grant rbac.Grant
	err   error
}

func (f fakeERPGrants) Resolve(context.Context, int64, int64) (rbac.Grant, error) {
	return f.grant, f.err
}

func TestERPDrafterRequiresUserPermission(t *testing.T) {
	view := rbac.BuySmartOrderView.KeyFor(rbac.ScopePharmacy)
	run := rbac.BuySmartOrderRun.KeyFor(rbac.ScopePharmacy)
	grant := func(active bool, orgID int64, keys ...string) rbac.Grant {
		return rbac.Grant{UserID: 5, OrganizationID: orgID, Active: active, Scope: rbac.ScopePharmacy, Permissions: rbac.NewSet(keys)}
	}
	cases := []struct {
		label string
		g     rbac.Grant
		ok    bool
	}{
		{"view and run", grant(true, 7, view, run), true},
		{"view only", grant(true, 7, view), false},
		{"run only", grant(true, 7, run), false},
		{"nothing", grant(true, 7), false},
		{"inactive user", grant(false, 7, view, run), false},
		{"other organization", grant(true, 99, view, run), false},
	}
	for _, c := range cases {
		runs := &fakeERPRuns{}
		d := newERPDrafter(runs, &fakeERPOrgs{branch: usableBranch(), works: true}, false)
		d.grants = fakeERPGrants{grant: c.g}
		_, err := d.Draft(context.Background(), draftRequest())
		var e *erp.Error
		if c.ok {
			if err != nil || len(runs.started) != 1 {
				t.Errorf("%s: err = %v, started %d", c.label, err, len(runs.started))
			}
			continue
		}
		if !errors.As(err, &e) || e.Code != "ERP_SMART_ORDER_NOT_ALLOWED" || e.Status != 403 || e.Details["reason"] != "user_permission" || len(runs.started) != 0 {
			t.Errorf("%s: err = %v, started %d", c.label, err, len(runs.started))
		}
	}
}

func newERPDrafter(runs *fakeERPRuns, orgs *fakeERPOrgs, ai fakeERPAI) *erpSmartOrderDrafter {
	return &erpSmartOrderDrafter{runs: runs, orgs: orgs, ai: ai, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func usableBranch() *org.Branch {
	city := int64(3)
	return &org.Branch{ID: 41, OrganizationID: 7, CityID: &city}
}

func draftRequest() erp.SmartOrderDraftRequest {
	return erp.SmartOrderDraftRequest{OrganizationID: 7, UserID: 5, BranchID: 41, Name: "Weekly order",
		Items: []erp.SmartOrderItem{{ProductName: "Panadol Extra 24 tab", Barcode: "6221024000123", Quantity: 3}}}
}

func TestERPDrafterParksDraftWithProfileDefaults(t *testing.T) {
	runs := &fakeERPRuns{profile: smartorder.Profile{TolerancePct: 7.5, DefaultQuantity: 2, UseSavingProducts: true, UseAIMatching: true, MatchLanguage: "ar",
		Criteria: []smartorder.Criterion{smartorder.CriterionLowestPrice}}}
	d := newERPDrafter(runs, &fakeERPOrgs{branch: usableBranch(), works: true, aiKey: "key"}, true)
	draft, err := d.Draft(context.Background(), draftRequest())
	if err != nil {
		t.Fatal(err)
	}
	if draft.PublicID != "pub-31" || draft.RunNumber != "SO-2026-000031" || draft.State != "draft" || draft.Step != 2 {
		t.Fatalf("draft = %+v", draft)
	}
	o := runs.started[0]
	if o.UserID != 5 || o.OrganizationID != 7 || o.BranchID != 41 || o.TolerancePct != 7.5 || o.DefaultQuantity != 2 || !o.UseSavingProducts || !o.UseAIMatching ||
		o.MatchLanguage != "ar" || len(o.Criteria) != 1 || o.Filename != "Weekly order.csv" {
		t.Fatalf("start options = %+v", o)
	}
	if runs.fileName != "Weekly order.csv" || !strings.Contains(string(runs.files[31]), "6221024000123") {
		t.Fatalf("stored file = %q %q", runs.fileName, runs.files[31])
	}
}

func TestERPDrafterAIOnlyWhenAvailable(t *testing.T) {
	for _, c := range []struct {
		label   string
		profile bool
		ai      fakeERPAI
		key     string
		want    bool
	}{
		{"profile off", false, true, "key", false},
		{"gateway down", true, false, "key", false},
		{"no org key", true, true, "", false},
		{"all on", true, true, "key", true},
	} {
		runs := &fakeERPRuns{profile: smartorder.Profile{UseAIMatching: c.profile}}
		d := newERPDrafter(runs, &fakeERPOrgs{branch: usableBranch(), works: true, aiKey: c.key}, c.ai)
		if _, err := d.Draft(context.Background(), draftRequest()); err != nil {
			t.Fatalf("%s: %v", c.label, err)
		}
		if got := runs.started[0].UseAIMatching; got != c.want {
			t.Errorf("%s: UseAIMatching = %v, want %v", c.label, got, c.want)
		}
	}
}

func TestERPDrafterRefusesUnusableBranch(t *testing.T) {
	cases := map[string]*fakeERPOrgs{
		"branch_unusable":               {branch: nil, works: true},
		"branch_no_location":            {branch: &org.Branch{ID: 41, OrganizationID: 7}, works: true},
		"branch_no_institutional_works": {branch: usableBranch(), works: false},
	}
	other := usableBranch()
	other.OrganizationID = 99
	cases["branch_unusable "] = &fakeERPOrgs{branch: other, works: true}
	for reason, orgs := range cases {
		runs := &fakeERPRuns{}
		_, err := newERPDrafter(runs, orgs, false).Draft(context.Background(), draftRequest())
		var e *erp.Error
		if !errors.As(err, &e) || e.Code != "ERP_SMART_ORDER_NOT_ALLOWED" || e.Status != 403 || e.Details["reason"] != strings.TrimSpace(reason) {
			t.Errorf("%s: err = %v", reason, err)
		}
		if len(runs.started) != 0 {
			t.Errorf("%s: a run was started", reason)
		}
	}
}

func TestERPDrafterReportsStorageFailure(t *testing.T) {
	runs := &fakeERPRuns{saveErr: errors.New("db down")}
	_, err := newERPDrafter(runs, &fakeERPOrgs{branch: usableBranch(), works: true}, false).Draft(context.Background(), draftRequest())
	var e *erp.Error
	if !errors.As(err, &e) || e.Code != "ERP_INTERNAL" {
		t.Fatalf("err = %v", err)
	}
}
