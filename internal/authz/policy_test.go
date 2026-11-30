package authz

import (
	"testing"

	"github.com/oig-police/oig-web/internal/model"
)

func TestCatalogWriteRestriction(t *testing.T) {
	p := New()
	if !p.Can(model.RoleOwner, WriteCatalog) || !p.Can(model.RoleAdmin, WriteCatalog) {
		t.Fatal("Owner and Admin must be able to write catalog rules")
	}
	if p.Can(model.RoleScreener, WriteCatalog) || p.Can(model.RoleGuest, WriteCatalog) {
		t.Fatal("Screener and Guest must not write catalog rules")
	}
}

func TestRoleHierarchy(t *testing.T) {
	p := New()
	owner := model.User{UserID: "owner", Role: model.RoleOwner}
	screener := model.User{UserID: "screener", Role: model.RoleScreener}
	admin := model.User{UserID: "admin", Role: model.RoleAdmin}
	guest := model.User{UserID: "guest", Role: model.RoleGuest}

	if !p.CanChangeRole(owner, admin, model.RoleScreener) {
		t.Fatal("Owner should be able to promote Admin to Screener")
	}
	if p.CanChangeRole(screener, guest, model.RoleScreener) {
		t.Fatal("Screener must not create another Screener")
	}
	if p.CanChangeRole(owner, owner, model.RoleAdmin) {
		t.Fatal("self role changes must be rejected")
	}
	if p.CanChangeRole(owner, admin, model.RoleOwner) {
		t.Fatal("Owner assignment must be out of band")
	}
}

func TestLegacyRestrictedActions(t *testing.T) {
	p := New()
	for _, action := range []Action{PardonPenalties, DeleteMembers} {
		if !p.Can(model.RoleOwner, action) || !p.Can(model.RoleAdmin, action) || p.Can(model.RoleScreener, action) || p.Can(model.RoleGuest, action) {
			t.Fatalf("%s must be limited to Owner and Admin", action)
		}
	}
	if !p.Can(model.RoleOwner, WriteAnnouncements) || p.Can(model.RoleAdmin, WriteAnnouncements) || p.Can(model.RoleScreener, WriteAnnouncements) {
		t.Fatal("only Owner may write announcements")
	}
	if !p.Can(model.RoleScreener, ReadAnnouncements) || p.Can(model.RoleGuest, ReadAnnouncements) {
		t.Fatal("authorized roles read announcements; Guest does not")
	}
}
