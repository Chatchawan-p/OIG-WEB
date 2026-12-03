package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository/memory"
)

func addEmploymentStatuses(t *testing.T, admin *AdminService, revision int64, items ...model.OptionItem) OptionListView {
	t.Helper()
	view, err := admin.PatchOptionList(context.Background(), ownerUser(), OptionEmploymentStatus, OptionListChange{Add: items}, revision)
	if err != nil {
		t.Fatalf("adding %v: %v", items, err)
	}
	return view
}

func TestEmploymentStatusListKeepsBuiltInsAndTheEndsFlag(t *testing.T) {
	store := memory.New()
	admin := NewAdminService(store, authz.New(), fixedTime)

	view := addEmploymentStatuses(t, admin, 0, model.OptionItem{Name: "ลาออก", Ends: true}, model.OptionItem{Name: "ฝึกงาน"})
	if len(view.Items) != 2 || !view.Items[0].Ends || view.Items[1].Ends {
		t.Fatalf("items = %#v", view.Items)
	}

	for _, builtIn := range []string{"รับราชการ", "รับราชการอยู่", "พักราชการ", "ปลดราชการ"} {
		_, err := admin.PatchOptionList(context.Background(), ownerUser(), OptionEmploymentStatus, OptionListChange{Add: []model.OptionItem{{Name: builtIn}}}, view.Revision)
		var validation *apperror.ValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("%q must be refused as a built-in status, got %v", builtIn, err)
		}
	}

	ends := false
	view, err := admin.PatchOptionList(context.Background(), ownerUser(), OptionEmploymentStatus, OptionListChange{Update: []OptionItemChange{{Name: "ลาออก", Ends: &ends}}}, view.Revision)
	if err != nil || view.Items[0].Ends {
		t.Fatalf("clearing the flag = %#v, %v", view.Items, err)
	}

	// The flag means nothing for other lists and is not stored there.
	rank, err := admin.PatchOptionList(context.Background(), ownerUser(), OptionRank, OptionListChange{Add: []model.OptionItem{{Name: "ทดสอบ", Ends: true}}}, 0)
	if err != nil || rank.Items[len(rank.Items)-1].Ends {
		t.Fatalf("rank item kept the ends flag: %#v %v", rank.Items, err)
	}
}

func TestMembersCanOnlyHaveBuiltInOrAddedStatuses(t *testing.T) {
	store := memory.New()
	admin := NewAdminService(store, authz.New(), fixedTime)
	members := NewMemberService(store, authz.New(), fixedTime)
	ctx := context.Background()

	_, err := members.Create(ctx, ownerUser(), MemberCommand{PoliceID: "670001", Generation: 67, FullName: "One", EmploymentStatus: "ลาออก"})
	var validation *apperror.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("a status nobody added must be refused, got %v", err)
	}

	addEmploymentStatuses(t, admin, 0, model.OptionItem{Name: "ลาออก", Ends: true})
	member, err := members.Create(ctx, ownerUser(), MemberCommand{PoliceID: "670001", Generation: 67, FullName: "One", EmploymentStatus: "ลาออก"})
	if err != nil || member.EmploymentStatus != "ลาออก" {
		t.Fatalf("Create() = %#v, %v", member, err)
	}
	if _, err := members.UpdateStatus(ctx, ownerUser(), member.MemberID, "ลาออก"); err != nil {
		t.Fatalf("UpdateStatus() to an added status: %v", err)
	}
	if _, err := members.UpdateStatus(ctx, ownerUser(), member.MemberID, "ไม่มีอยู่จริง"); !errors.As(err, &validation) {
		t.Fatalf("UpdateStatus() to an unknown status = %v", err)
	}

	_, err = members.BulkCreate(ctx, ownerUser(), []MemberCommand{{PoliceID: "670002", Generation: 67, FullName: "Two", EmploymentStatus: "ไม่มีอยู่จริง"}})
	if !errors.As(err, &validation) || validation.Details[0].Field != "members[0].employmentStatus" {
		t.Fatalf("BulkCreate() error = %v", err)
	}
}

func TestAnAddedStatusInUseCannotBeRemovedOrRenamed(t *testing.T) {
	store := memory.New()
	admin := NewAdminService(store, authz.New(), fixedTime)
	members := NewMemberService(store, authz.New(), fixedTime)
	ctx := context.Background()

	view := addEmploymentStatuses(t, admin, 0, model.OptionItem{Name: "ลาออก", Ends: true})
	member, err := members.Create(ctx, ownerUser(), MemberCommand{PoliceID: "670001", Generation: 67, FullName: "One", EmploymentStatus: "ลาออก"})
	if err != nil {
		t.Fatal(err)
	}

	var validation *apperror.ValidationError
	_, err = admin.PatchOptionList(ctx, ownerUser(), OptionEmploymentStatus, OptionListChange{Remove: []string{"ลาออก"}}, view.Revision)
	if !errors.As(err, &validation) || !strings.Contains(validation.Details[0].Message, "still used by 1 member") {
		t.Fatalf("removing a status in use = %v", err)
	}
	renamed := "ลาออกแล้ว"
	_, err = admin.PatchOptionList(ctx, ownerUser(), OptionEmploymentStatus, OptionListChange{Update: []OptionItemChange{{Name: "ลาออก", NewName: &renamed}}}, view.Revision)
	if !errors.As(err, &validation) {
		t.Fatalf("renaming a status in use = %v", err)
	}
	// Changing what it means is fine while it is in use.
	notEnds := false
	view, err = admin.PatchOptionList(ctx, ownerUser(), OptionEmploymentStatus, OptionListChange{Update: []OptionItemChange{{Name: "ลาออก", Ends: &notEnds}}}, view.Revision)
	if err != nil {
		t.Fatalf("changing the type of a status in use = %v", err)
	}

	if _, err := members.UpdateStatus(ctx, ownerUser(), member.MemberID, model.EmploymentActive); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.PatchOptionList(ctx, ownerUser(), OptionEmploymentStatus, OptionListChange{Remove: []string{"ลาออก"}}, view.Revision); err != nil {
		t.Fatalf("removing an unused status = %v", err)
	}
}

func TestSuspensionPenaltyFollowsTheTypeOfAnAddedStatus(t *testing.T) {
	service, store := penaltyFixture(t)
	admin := NewAdminService(store, authz.New(), fixedTime)
	addEmploymentStatuses(t, admin, 0, model.OptionItem{Name: "ฝึกงาน"}, model.OptionItem{Name: "ลาออก", Ends: true})

	setStatus := func(status string) {
		member := store.Members["mem_1"]
		member.EmploymentStatus = status
		store.Members["mem_1"] = member
	}

	setStatus("ฝึกงาน")
	created, err := createPenalty(t, service, "PT003", nil)
	if err != nil || !created.Suspended || store.Members["mem_1"].EmploymentStatus != model.EmploymentSuspended {
		t.Fatalf("a member still working must be suspended: %#v status=%s err=%v", created, store.Members["mem_1"].EmploymentStatus, err)
	}

	setStatus("ลาออก")
	created, err = createPenalty(t, service, "PT003", nil)
	if err != nil || created.Suspended || store.Members["mem_1"].EmploymentStatus != "ลาออก" {
		t.Fatalf("a member who left service must not be changed: %#v status=%s err=%v", created, store.Members["mem_1"].EmploymentStatus, err)
	}
}

func TestDisciplineLevelNamesStayFourAndCarryNoImages(t *testing.T) {
	admin := NewAdminService(memory.New(), authz.New(), fixedTime)
	ctx := context.Background()
	patch := func(change OptionListChange, revision int64) (OptionListView, error) {
		return admin.PatchOptionList(ctx, ownerUser(), OptionDisciplineLevel, change, revision)
	}

	views, err := admin.ListOptions(ctx, ownerUser())
	if err != nil {
		t.Fatal(err)
	}
	var defaults []string
	for _, view := range views {
		if view.Kind == OptionDisciplineLevel {
			for _, item := range view.Items {
				defaults = append(defaults, item.Name)
			}
		}
	}
	if strings.Join(defaults, ",") != "ปกติ,ใบเหลือง,ใบส้ม,ใบแดง" {
		t.Fatalf("defaults = %v", defaults)
	}

	// Renaming keeps the four levels in place and drops any image.
	picture := "data:image/png;base64,iVBORw0KGgo="
	renamed := "ไม่มีใบ"
	view, err := patch(OptionListChange{Update: []OptionItemChange{{Name: "ปกติ", NewName: &renamed, Image: &picture}}}, 0)
	if err != nil || view.Items[0].Name != renamed || view.Items[0].Image != "" || len(view.Items) != 4 {
		t.Fatalf("rename = %#v, %v", view.Items, err)
	}

	// A level can be neither removed nor added: the list is always exactly four names.
	var validation *apperror.ValidationError
	if _, err := patch(OptionListChange{Remove: []string{"ใบแดง"}}, view.Revision); !errors.As(err, &validation) {
		t.Fatalf("removing a level must be refused, got %v", err)
	}
	if _, err := patch(OptionListChange{Add: []model.OptionItem{{Name: "ใบม่วง"}}}, view.Revision); !errors.As(err, &validation) {
		t.Fatalf("adding a level must be refused, got %v", err)
	}
	dup := "ใบส้ม"
	if _, err := patch(OptionListChange{Update: []OptionItemChange{{Name: "ใบเหลือง", NewName: &dup}}}, view.Revision); !errors.As(err, &validation) {
		t.Fatalf("two levels with one name must be refused, got %v", err)
	}
}
