package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository"
	"github.com/oig-police/oig-web/internal/repository/memory"
)

func fixedTime() time.Time { return time.Date(2026, 10, 9, 9, 0, 0, 0, time.UTC) }

func ownerUser() model.User { return model.User{UserID: "usr_owner", Role: model.RoleOwner} }

func TestMemberCreationDuplicateAndAudit(t *testing.T) {
	store := memory.New()
	service := NewMemberService(store, authz.New(), fixedTime)
	command := MemberCommand{PoliceID: "670001", Generation: 67, FullName: "Officer One", Department: "OIG"}
	member, err := service.Create(context.Background(), ownerUser(), command)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if member.EmploymentStatus != defaultEmploymentStatus || len(store.Audits) != 1 {
		t.Fatalf("unexpected member/audit: %#v audits=%d", member, len(store.Audits))
	}
	_, err = service.Create(context.Background(), ownerUser(), command)
	if !errors.Is(err, apperror.ErrConflict) {
		t.Fatalf("duplicate Create() error = %v", err)
	}
}

func TestBulkCreateIsAtomicForRequestDuplicates(t *testing.T) {
	store := memory.New()
	service := NewMemberService(store, authz.New(), fixedTime)
	_, err := service.BulkCreate(context.Background(), ownerUser(), []MemberCommand{
		{PoliceID: "670001", Generation: 67, FullName: "One"},
		{PoliceID: "670001", Generation: 68, FullName: "Two"},
	})
	var validation *apperror.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("BulkCreate() error = %v", err)
	}
	if len(store.Members) != 0 || len(store.Audits) != 0 {
		t.Fatal("invalid bulk request wrote partial state")
	}
}

func TestMemberUpdateCreatesServerDerivedNameHistory(t *testing.T) {
	store := memory.New()
	store.SeedMembers(model.PoliceMember{MemberID: "mem_1", PoliceID: "P-001", Generation: 1, FullName: "Old Name", EmploymentStatus: defaultEmploymentStatus})
	service := NewMemberService(store, authz.New(), fixedTime)
	newName := "New Name"
	updated, err := service.Update(context.Background(), ownerUser(), "mem_1", MemberPatch{FullName: &newName})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if updated.FullName != newName || len(store.History) != 1 || store.History[0].OldName != "Old Name" || store.History[0].ChangedBy != ownerUser().UserID {
		t.Fatalf("unexpected history: %#v", store.History)
	}
}

func TestMemberStatusAndFilters(t *testing.T) {
	store := memory.New()
	store.SeedMembers(
		model.PoliceMember{MemberID: "m1", PoliceID: "P1", Generation: 1, FullName: "Alpha", Department: "A", EmploymentStatus: defaultEmploymentStatus},
		model.PoliceMember{MemberID: "m2", PoliceID: "P2", Generation: 2, FullName: "Beta", Department: "B", EmploymentStatus: defaultEmploymentStatus},
	)
	service := NewMemberService(store, authz.New(), fixedTime)
	updated, err := service.UpdateStatus(context.Background(), ownerUser(), "m2", "ปลดราชการ")
	if err != nil || updated.EmploymentStatus != "ปลดราชการ" {
		t.Fatalf("UpdateStatus() = %#v, %v", updated, err)
	}
	min, max := 1, 1
	items, total, err := service.List(context.Background(), ownerUser(), repository.MemberFilter{Query: "alp", Department: "A", GenerationMin: &min, GenerationMax: &max, Page: repository.Page{Number: 1, Limit: 20}})
	if err != nil || total != 1 || len(items) != 1 || items[0].MemberID != "m1" {
		t.Fatalf("List() = %#v, total=%d, err=%v", items, total, err)
	}
}

func TestSuspendedStatusIsAccepted(t *testing.T) {
	store := memory.New()
	store.SeedMembers(model.PoliceMember{MemberID: "m1", PoliceID: "P1", Generation: 1, FullName: "Alpha", EmploymentStatus: defaultEmploymentStatus})
	service := NewMemberService(store, authz.New(), fixedTime)
	updated, err := service.UpdateStatus(context.Background(), ownerUser(), "m1", model.EmploymentSuspended)
	if err != nil || updated.EmploymentStatus != model.EmploymentSuspended {
		t.Fatalf("UpdateStatus() = %#v, %v", updated, err)
	}
	if _, err := service.UpdateStatus(context.Background(), ownerUser(), "m1", "unknown"); err == nil {
		t.Fatal("unknown status must be rejected")
	}
}

func TestPoliceIDChangeCascadesAndRejectsDuplicates(t *testing.T) {
	store := memory.New()
	store.SeedMembers(
		model.PoliceMember{MemberID: "m1", PoliceID: "P1", Generation: 1, FullName: "Alpha", EmploymentStatus: defaultEmploymentStatus},
		model.PoliceMember{MemberID: "m2", PoliceID: "P2", Generation: 1, FullName: "Beta", EmploymentStatus: defaultEmploymentStatus},
	)
	store.Penalties["pen_1"] = model.Penalty{PenaltyID: "pen_1", MemberID: "m1", PoliceID: "P1"}
	store.History = append(store.History, model.NameHistory{HistoryID: "nam_1", MemberID: "m1", PoliceID: "P1", OldName: "Old Alpha", NewName: "Alpha"})
	service := NewMemberService(store, authz.New(), fixedTime)

	taken := "P2"
	if _, err := service.Update(context.Background(), ownerUser(), "m1", MemberPatch{PoliceID: &taken}); !errors.Is(err, apperror.ErrConflict) {
		t.Fatalf("duplicate Police ID error = %v, want conflict", err)
	}
	next := "P9"
	if _, err := service.Update(context.Background(), ownerUser(), "m1", MemberPatch{PoliceID: &next}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if store.Penalties["pen_1"].PoliceID != "P9" || store.History[0].PoliceID != "P9" {
		t.Fatal("Police ID change did not cascade to penalties and name history")
	}
	last := store.Audits[len(store.Audits)-1]
	if last.Action != "member.police_id_changed" {
		t.Fatalf("audit action = %s", last.Action)
	}
}

func TestRosterSearchMatchesPreviousNames(t *testing.T) {
	store := memory.New()
	store.SeedMembers(model.PoliceMember{MemberID: "m1", PoliceID: "P1", Generation: 1, FullName: "New Name", EmploymentStatus: defaultEmploymentStatus})
	store.History = append(store.History, model.NameHistory{HistoryID: "nam_1", MemberID: "m1", OldName: "Former Name", NewName: "New Name"})
	service := NewMemberService(store, authz.New(), fixedTime)
	items, _, err := service.List(context.Background(), ownerUser(), repository.MemberFilter{Query: "former", Page: repository.Page{Number: 1, Limit: 10}})
	if err != nil || len(items) != 1 {
		t.Fatalf("List() = %#v, %v", items, err)
	}
}

func TestMemberDeleteRestrictedToOwnerAndAdmin(t *testing.T) {
	store := memory.New()
	store.SeedMembers(model.PoliceMember{MemberID: "m1", PoliceID: "P1", Generation: 1, FullName: "Alpha", EmploymentStatus: defaultEmploymentStatus})
	service := NewMemberService(store, authz.New(), fixedTime)
	if err := service.Delete(context.Background(), model.User{UserID: "s", Role: model.RoleScreener}, "m1"); !errors.Is(err, apperror.ErrForbidden) {
		t.Fatalf("Screener Delete() error = %v, want forbidden", err)
	}
	if err := service.Delete(context.Background(), model.User{UserID: "a", Role: model.RoleAdmin}, "m1"); err != nil {
		t.Fatalf("Admin Delete() error = %v", err)
	}
}

func TestAuditDescriptionsAreReadableThai(t *testing.T) {
	store := memory.New()
	store.SeedMembers(model.PoliceMember{MemberID: "m1", PoliceID: "6701", Generation: 67, FullName: "Eric Bishop", EmploymentStatus: defaultEmploymentStatus})
	service := NewMemberService(store, authz.New(), fixedTime)
	if _, err := service.UpdateStatus(context.Background(), ownerUser(), "m1", model.EmploymentSuspended); err != nil {
		t.Fatal(err)
	}
	newName := "Eric B."
	if _, err := service.Update(context.Background(), ownerUser(), "m1", MemberPatch{FullName: &newName}); err != nil {
		t.Fatal(err)
	}
	want := []string{"เปลี่ยนสถานะ 6701 จาก รับราชการ เป็น พักราชการ", "เปลี่ยนชื่อ 6701 จาก Eric Bishop เป็น Eric B."}
	for i, description := range want {
		if store.Audits[i].Description != description {
			t.Fatalf("audit[%d] = %q, want %q", i, store.Audits[i].Description, description)
		}
	}
}

func TestBulkCreateRejectsMoreThanTheLimit(t *testing.T) {
	store := memory.New()
	service := NewMemberService(store, authz.New(), fixedTime)
	commands := make([]MemberCommand, MaxBulkMembers+1)
	for i := range commands {
		commands[i] = MemberCommand{PoliceID: fmt.Sprintf("%d", 670000+i), Generation: 67, FullName: "Person"}
	}
	var validation *apperror.ValidationError
	if _, err := service.BulkCreate(context.Background(), ownerUser(), commands); !errors.As(err, &validation) {
		t.Fatalf("BulkCreate() with %d members error = %v, want validation error", len(commands), err)
	}
	if created, err := service.BulkCreate(context.Background(), ownerUser(), commands[:MaxBulkMembers]); err != nil || len(created) != MaxBulkMembers {
		t.Fatalf("BulkCreate() at the limit = %d members, %v", len(created), err)
	}
}

func TestMemberUpdateWithUnchangedValuesWritesNothing(t *testing.T) {
	store := memory.New()
	store.SeedMembers(model.PoliceMember{MemberID: "m1", PoliceID: "P1", Generation: 3, FullName: "Alpha", Department: "OIG", EmploymentStatus: defaultEmploymentStatus})
	service := NewMemberService(store, authz.New(), fixedTime)
	same, department := "Alpha", "OIG"
	if _, err := service.Update(context.Background(), ownerUser(), "m1", MemberPatch{FullName: &same, Department: &department}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if len(store.Audits) != 0 || len(store.History) != 0 {
		t.Fatalf("unchanged update wrote audits=%d history=%d", len(store.Audits), len(store.History))
	}
	changed := "Beta"
	if _, err := service.Update(context.Background(), ownerUser(), "m1", MemberPatch{FullName: &changed, Department: &department}); err != nil || len(store.Audits) != 1 {
		t.Fatalf("changed update: audits=%d err=%v", len(store.Audits), err)
	}
}

func TestNewMembersNeedAShortGenerationAndASixDigitPoliceID(t *testing.T) {
	store := memory.New()
	service := NewMemberService(store, authz.New(), fixedTime)
	bad := []MemberCommand{
		{PoliceID: "670001", Generation: 1000, FullName: "Person"},
		{PoliceID: "670001", Generation: 0, FullName: "Person"},
		{PoliceID: "6701", Generation: 67, FullName: "Person"},
		{PoliceID: "6700012", Generation: 67, FullName: "Person"},
		{PoliceID: "67000A", Generation: 67, FullName: "Person"},
		{PoliceID: "", Generation: 67, FullName: "Person"},
	}
	for _, command := range bad {
		var validation *apperror.ValidationError
		if _, err := service.Create(context.Background(), ownerUser(), command); !errors.As(err, &validation) {
			t.Fatalf("Create(%+v) error = %v, want validation error", command, err)
		}
		if _, err := service.BulkCreate(context.Background(), ownerUser(), []MemberCommand{command}); !errors.As(err, &validation) {
			t.Fatalf("BulkCreate(%+v) error = %v, want validation error", command, err)
		}
	}
	if len(store.Members) != 0 {
		t.Fatalf("rejected commands created %d members", len(store.Members))
	}
	if _, err := service.Create(context.Background(), ownerUser(), MemberCommand{PoliceID: "670001", Generation: 999, FullName: "Person"}); err != nil {
		t.Fatalf("Create() at the limits error = %v", err)
	}
	// Existing members with older, shorter IDs stay editable.
	store.SeedMembers(model.PoliceMember{MemberID: "old", PoliceID: "5001", Generation: 50, FullName: "Old", EmploymentStatus: defaultEmploymentStatus})
	name := "Old Name"
	if _, err := service.Update(context.Background(), ownerUser(), "old", MemberPatch{FullName: &name}); err != nil {
		t.Fatalf("Update() of a legacy member error = %v", err)
	}
}
