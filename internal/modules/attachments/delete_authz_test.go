package attachments

import (
	"context"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
)

type deleteRepo struct {
	Repository
	document *Document
	deleted  bool
}

func (r *deleteRepo) GetByID(context.Context, int64) (*Document, error) { return r.document, nil }
func (r *deleteRepo) SoftDelete(context.Context, int64) error           { r.deleted = true; return nil }

// TestDeleteAuthorization covers audit M8.
func TestDeleteAuthorization(t *testing.T) {
	org := int64(11)
	other := int64(99)
	uploader := int64(5)
	manager := func() authctx.Actor {
		a := actor(org, 6)
		a.Grants([]string{"pharmacy.document.manage"})
		return a
	}
	admin := authctx.Actor{UserID: 1, Role: "admin"}

	cases := []struct {
		name  string
		doc   Document
		actor authctx.Actor
		allow bool
	}{
		{"null uploader, same org member", Document{OrganizationID: &org, DocumentType: DocAvatar}, actor(org, 6), false},
		{"null uploader, manager", Document{OrganizationID: &org, DocumentType: DocAvatar}, manager(), false},
		{"null uploader, admin", Document{OrganizationID: &org, DocumentType: DocAvatar}, admin, true},
		{"uploader deletes own image", Document{OrganizationID: &org, UserID: &uploader, DocumentType: DocProductImage}, actor(org, uploader), true},
		{"other member without permission", Document{OrganizationID: &org, UserID: &uploader, DocumentType: DocProductImage}, actor(org, 6), false},
		{"member with document.manage", Document{OrganizationID: &org, UserID: &uploader, DocumentType: DocProductImage}, manager(), true},
		{"manager of another org", Document{OrganizationID: &other, UserID: &uploader, DocumentType: DocProductImage}, manager(), false},
		{"uploader deletes own licence", Document{OrganizationID: &org, UserID: &uploader, DocumentType: DocPharmacyLicense}, actor(org, uploader), false},
		{"manager deletes licence", Document{OrganizationID: &org, UserID: &uploader, DocumentType: DocPharmacistLicense}, manager(), false},
		{"admin deletes licence", Document{OrganizationID: &org, UserID: &uploader, DocumentType: DocPharmacyLicense}, admin, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := tc.doc
			repo := &deleteRepo{document: &doc}
			err := NewService(repo, nil, nil).Delete(context.Background(), tc.actor, 1)
			if tc.allow && (err != nil || !repo.deleted) {
				t.Fatalf("expected delete allowed, err=%v deleted=%v", err, repo.deleted)
			}
			if !tc.allow && (err == nil || repo.deleted) {
				t.Fatalf("expected delete denied, err=%v deleted=%v", err, repo.deleted)
			}
		})
	}
}
