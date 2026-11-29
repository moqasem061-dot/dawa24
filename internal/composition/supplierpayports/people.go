package supplierpayports

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/moqasem061-dot/dawa24/internal/modules/identity"
	"github.com/moqasem061-dot/dawa24/internal/modules/notifications"
	"github.com/moqasem061-dot/dawa24/internal/modules/org"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/mailer"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
)

// Directory finds the members of an organization who hold a permission. It
// resolves permissions the same way the notification dispatcher in the UI does,
// and fails closed: a member whose permissions cannot be read is left out.
type Directory struct {
	Org      *org.Service
	Resolver *rbac.Resolver
	Identity *identity.Service
	Log      *slog.Logger
}

var _ supplierpay.Directory = Directory{}

// MembersWith lists active members who are the organization's owner or hold permission.
func (d Directory) MembersWith(ctx context.Context, organizationID int64, permission string) ([]supplierpay.Person, error) {
	// AsSystem: this runs from a request and from the worker, and reads the
	// members of one named organization on its behalf; the caller already holds
	// the right to change that organization's payment account.
	sys := database.AsSystem(ctx)
	if organizationID == 0 {
		return d.staffWith(sys, permission)
	}
	members, err := d.Org.ListMembers(sys, organizationID)
	if err != nil {
		return nil, err
	}
	var out []supplierpay.Person
	seen := map[int64]bool{}
	for _, m := range members {
		if m == nil || m.UserID <= 0 || !m.IsActive || seen[m.UserID] || m.RoleKey == "org_courier" {
			continue
		}
		grant, err := d.Resolver.Resolve(sys, m.UserID, organizationID)
		if err != nil {
			d.Log.WarnContext(ctx, "supplierpay: cannot resolve a member's permissions", "user_id", m.UserID, "error", err)
			continue
		}
		if !grant.Active || !(grant.IsOrgOwner || grant.Can(permission)) {
			continue
		}
		seen[m.UserID] = true
		p := supplierpay.Person{UserID: m.UserID}
		if u, err := d.Identity.AdminGetUser(sys, m.UserID); err == nil && u != nil {
			p.Email = u.Email
		}
		out = append(out, p)
	}
	return out, nil
}

func (d Directory) staffWith(ctx context.Context, permission string) ([]supplierpay.Person, error) {
	ids, err := d.Identity.ListStaffUserIDs(ctx)
	if err != nil {
		return nil, err
	}
	var people []supplierpay.Person
	for _, id := range ids {
		grant, err := d.Resolver.Resolve(ctx, id, 0)
		if err != nil {
			return nil, err
		}
		if !grant.Active || !grant.Can(permission) {
			continue
		}
		user, err := d.Identity.AdminGetUser(ctx, id)
		if err != nil {
			return nil, err
		}
		people = append(people, supplierpay.Person{UserID: id, Email: user.Email})
	}
	return people, nil
}

// Notifier writes in-app notifications and, when asked, a bilingual email.
type Notifier struct {
	Notifications *notifications.Service
	Mail          mailer.Mailer
	Org           *org.Service
	Log           *slog.Logger
}

var _ supplierpay.Notifier = Notifier{}

// Notify renders the event in both languages. The in-app row is Arabic (the
// feed's language); the email carries Arabic and English together because the
// recipient's language is not known here.
func (n Notifier) Notify(ctx context.Context, x supplierpay.Notice) error {
	evt, ok := notifications.GetEvent(notifications.EventKey(x.Event))
	if !ok {
		return fmt.Errorf("supplierpay: unknown notification event %q", x.Event)
	}
	titleAr, bodyAr := evt.Render("ar", x.Vars)
	titleEn, bodyEn := evt.Render("en", x.Vars)
	perm := x.Permission
	if perm == "" {
		perm = evt.RequiredPermission
	}
	sys := database.AsSystem(ctx)
	if n.Org != nil && x.OrganizationID > 0 {
		if o, err := n.Org.GetOrganization(sys, x.OrganizationID); err == nil && o != nil {
			if scope, ok := rbac.TenantScopeFor(string(o.Type)); ok {
				perm = rbac.Default().ScopedKey(perm, scope)
			}
		}
	}
	var orgPtr *int64
	if x.OrganizationID > 0 {
		orgID := x.OrganizationID
		orgPtr = &orgID
	}
	var firstErr error
	if _, err := n.Notifications.Send(sys, notifications.SendInput{
		UserID: x.UserID, OrganizationID: orgPtr, Channel: notifications.ChannelInApp,
		Recipient: fmt.Sprintf("user-%d", x.UserID), Title: titleAr, Body: bodyAr, RequiredPermission: perm,
	}); err != nil {
		firstErr = err
	}
	if x.Email != "" && n.Mail != nil {
		subject := titleAr + " | " + titleEn
		body := bodyAr + "\n\n" + bodyEn
		if err := n.Mail.SendNotification(ctx, x.Email, subject, body, "", "ar"); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
