package service

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/evidence"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository/memory"
)

var testPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52}

func penaltyFixture(t *testing.T) (*PenaltyService, *memory.Store) {
	t.Helper()
	store := memory.New()
	store.SeedMembers(model.PoliceMember{MemberID: "mem_1", PoliceID: "P-001", Generation: 1, FullName: "Officer", EmploymentStatus: defaultEmploymentStatus})
	store.SeedPenaltyTypes(
		model.PenaltyType{TypeID: "pty_1", LegacyID: "PT001", Name: "ใบเหลือง"},
		model.PenaltyType{TypeID: "pty_2", LegacyID: "PT002", Name: "เปรียบเทียบปรับ"},
		model.PenaltyType{TypeID: "pty_3", LegacyID: "PT003", Name: "พักราชการ"},
		model.PenaltyType{TypeID: "pty_4", LegacyID: "PT004", Name: "ตักเตือน"},
	)
	storage, err := evidence.NewLocal(t.TempDir(), 1024)
	if err != nil {
		t.Fatal(err)
	}
	return NewPenaltyService(store, storage, authz.New(), fixedTime), store
}

func TestPenaltyCreationAndPardonRecalculateCount(t *testing.T) {
	service, store := penaltyFixture(t)
	created, err := service.Create(context.Background(), ownerUser(), PenaltyCommand{PoliceID: "P-001", ActionTypeIDs: []string{"PT001"}, Reason: "Misconduct", DurationType: "permanent", Evidence: []EvidenceUpload{{Name: "proof.png", Reader: bytes.NewReader(testPNG)}}})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.PenaltyCount != 1 || !created.Penalty.IsPermanent() || !created.Penalty.IsPermanentDisciplinary() || len(store.Audits) != 1 {
		t.Fatalf("unexpected creation: %#v", created)
	}
	if store.Members["mem_1"].TotalPenalties != 1 {
		t.Fatalf("TotalPenalties = %d, want 1", store.Members["mem_1"].TotalPenalties)
	}
	pardoned, err := service.Pardon(context.Background(), ownerUser(), created.Penalty.PenaltyID, "Review complete")
	if err != nil {
		t.Fatalf("Pardon() error = %v", err)
	}
	if pardoned.PenaltyCount != 0 || pardoned.Penalty.PardonedAt == nil || len(store.Audits) != 2 {
		t.Fatalf("unexpected pardon: %#v", pardoned)
	}
	if store.Members["mem_1"].TotalPenalties != 0 {
		t.Fatalf("pardoned penalty must leave the total, got %d", store.Members["mem_1"].TotalPenalties)
	}
	_, err = service.Pardon(context.Background(), ownerUser(), created.Penalty.PenaltyID, "Again")
	if !errors.Is(err, apperror.ErrConflict) {
		t.Fatalf("second Pardon() error = %v", err)
	}
}

func createPenalty(t *testing.T, service *PenaltyService, actionType string, fine *int64) (PenaltyCreation, error) {
	t.Helper()
	return service.Create(context.Background(), ownerUser(), PenaltyCommand{PoliceID: "P-001", ActionTypeIDs: []string{actionType}, Reason: "Reason", DurationType: "permanent", FineAmount: fine, Evidence: []EvidenceUpload{{Name: "proof.png", Reader: bytes.NewReader(testPNG)}}})
}

func TestOnlyYellowCardsCountTowardPenaltyCountButAllCountTowardTotal(t *testing.T) {
	service, store := penaltyFixture(t)
	fine := int64(500)
	for _, action := range []struct {
		id   string
		fine *int64
	}{{"PT004", nil}, {"PT002", &fine}} {
		created, err := createPenalty(t, service, action.id, action.fine)
		if err != nil {
			t.Fatalf("Create(%s) error = %v", action.id, err)
		}
		if created.PenaltyCount != 0 || created.Penalty.IsPermanentDisciplinary() {
			t.Fatalf("non-yellow penalty %s counted as a yellow card: %#v", action.id, created)
		}
	}
	if _, err := createPenalty(t, service, "PT001", nil); err != nil {
		t.Fatal(err)
	}
	member := store.Members["mem_1"]
	if member.PenaltyCount != 1 || member.TotalPenalties != 3 {
		t.Fatalf("counts = yellow %d total %d, want 1 and 3", member.PenaltyCount, member.TotalPenalties)
	}
}

func TestExpiredYellowCardLeavesActiveCountButStaysInTotal(t *testing.T) {
	service, store := penaltyFixture(t)
	start := fixedTime().Add(-48 * time.Hour)
	expired := fixedTime().Add(-time.Second)
	store.Penalties["pen_old"] = model.Penalty{PenaltyID: "pen_old", MemberID: "mem_1", PenaltyTypeNames: []string{"ใบเหลือง"}, DurationType: model.DurationMonths, StartsAt: &start, ExpiresAt: &expired}
	member, _, err := service.Summary(context.Background(), ownerUser(), "P-001")
	if err != nil {
		t.Fatal(err)
	}
	if member.PenaltyCount != 0 || member.TotalPenalties != 1 {
		t.Fatalf("counts = yellow %d total %d, want 0 and 1", member.PenaltyCount, member.TotalPenalties)
	}
}

func TestFinePenaltyRequiresAmount(t *testing.T) {
	service, _ := penaltyFixture(t)
	_, err := createPenalty(t, service, "PT002", nil)
	var validation *apperror.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("Create() error = %v, want validation error", err)
	}
}

func TestSuspensionPenaltyMovesActiveMemberButNeverUnDismisses(t *testing.T) {
	service, store := penaltyFixture(t)
	created, err := createPenalty(t, service, "PT003", nil)
	if err != nil || !created.Suspended || store.Members["mem_1"].EmploymentStatus != model.EmploymentSuspended {
		t.Fatalf("suspension = %#v, status=%s, err=%v", created, store.Members["mem_1"].EmploymentStatus, err)
	}
	member := store.Members["mem_1"]
	member.EmploymentStatus = model.EmploymentDismissed
	store.Members["mem_1"] = member
	created, err = createPenalty(t, service, "PT003", nil)
	if err != nil || created.Suspended || store.Members["mem_1"].EmploymentStatus != model.EmploymentDismissed {
		t.Fatalf("dismissed member was changed: %#v status=%s err=%v", created, store.Members["mem_1"].EmploymentStatus, err)
	}
}

func TestPardonRestrictedToOwnerAndAdmin(t *testing.T) {
	service, _ := penaltyFixture(t)
	created, err := createPenalty(t, service, "PT001", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Pardon(context.Background(), model.User{UserID: "usr_screener", Role: model.RoleScreener}, created.Penalty.PenaltyID, "reason")
	if !errors.Is(err, apperror.ErrForbidden) {
		t.Fatalf("Screener Pardon() error = %v, want forbidden", err)
	}
	if _, err := service.Pardon(context.Background(), model.User{UserID: "usr_admin", Role: model.RoleAdmin}, created.Penalty.PenaltyID, "reason"); err != nil {
		t.Fatalf("Admin Pardon() error = %v", err)
	}
}

func TestPenaltyValidation(t *testing.T) {
	service, _ := penaltyFixture(t)
	_, err := service.Create(context.Background(), ownerUser(), PenaltyCommand{PoliceID: "P-001", DurationType: "months"})
	var validation *apperror.ValidationError
	if !errors.As(err, &validation) || len(validation.Details) < 3 {
		t.Fatalf("Create() error = %#v", err)
	}
}

func TestPenaltyExpirationRules(t *testing.T) {
	start := fixedTime().Add(-48 * time.Hour)
	expired := fixedTime().Add(-time.Second)
	future := fixedTime().Add(time.Hour)
	tests := []struct {
		name    string
		penalty model.Penalty
		active  bool
	}{
		{name: "permanent", penalty: model.Penalty{DurationType: model.DurationPermanent, StartsAt: &start}, active: true},
		{name: "expired", penalty: model.Penalty{DurationType: model.DurationMonths, StartsAt: &start, ExpiresAt: &expired}, active: false},
		{name: "not started", penalty: model.Penalty{DurationType: model.DurationPermanent, StartsAt: &future}, active: false},
		{name: "pardoned", penalty: model.Penalty{DurationType: model.DurationPermanent, StartsAt: &start, PardonedAt: &expired}, active: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.penalty.IsActive(fixedTime()); got != tt.active {
				t.Fatalf("IsActive() = %v, want %v", got, tt.active)
			}
		})
	}
}

func TestExpiredPenaltyIsRemovedByRecalculation(t *testing.T) {
	service, store := penaltyFixture(t)
	start := fixedTime().Add(-48 * time.Hour)
	expired := fixedTime().Add(-time.Second)
	store.Penalties["pen_expired"] = model.Penalty{PenaltyID: "pen_expired", MemberID: "mem_1", PoliceID: "P-001", PenaltyTypeNames: []string{"ใบเหลือง"}, DurationType: model.DurationMonths, StartsAt: &start, ExpiresAt: &expired}
	member := store.Members["mem_1"]
	member.PenaltyCount = 99
	store.Members[member.MemberID] = member
	result, _, err := service.Summary(context.Background(), ownerUser(), "P-001")
	if err != nil {
		t.Fatal(err)
	}
	if result.PenaltyCount != 0 {
		t.Fatalf("PenaltyCount = %d, want 0", result.PenaltyCount)
	}
}

func TestConfiguredBehaviorReplacesNameMarkers(t *testing.T) {
	service, store := penaltyFixture(t)
	store.SeedPenaltyTypes(
		// Name carries no legacy marker, but the type is configured as a yellow card needing a fine.
		model.PenaltyType{TypeID: "pty_c1", Name: "Custom card", Behavior: model.PenaltyBehavior{CountsAsYellowCard: true, RequiresFine: true, HasDuration: true}, BehaviorSet: true},
		// Name looks like a yellow card, but it is explicitly configured as a plain record.
		model.PenaltyType{TypeID: "pty_c2", Name: "ใบเหลือง (บันทึกเท่านั้น)", Behavior: model.PenaltyBehavior{}, BehaviorSet: true},
	)
	if _, err := createPenalty(t, service, "pty_c1", nil); err == nil {
		t.Fatal("a type configured to require a fine must reject a missing amount")
	}
	fine := int64(100)
	created, err := createPenalty(t, service, "pty_c1", &fine)
	if err != nil || created.PenaltyCount != 1 || created.Penalty.Flags == nil || !created.Penalty.Flags.CountsAsYellowCard {
		t.Fatalf("configured yellow card = %#v, %v", created, err)
	}
	plain, err := createPenalty(t, service, "pty_c2", nil)
	if err != nil || plain.PenaltyCount != 1 || plain.Penalty.IsYellowCard() {
		t.Fatalf("name marker must not count once the type is configured: %#v, %v", plain, err)
	}
	if member := store.Members["mem_1"]; member.PenaltyCount != 1 || member.TotalPenalties != 2 {
		t.Fatalf("counts = yellow %d total %d, want 1 and 2", member.PenaltyCount, member.TotalPenalties)
	}
}

func TestChangingTypeBehaviorDoesNotRewriteExistingPenalties(t *testing.T) {
	service, store := penaltyFixture(t)
	created, err := createPenalty(t, service, "PT001", nil) // legacy yellow-card type
	if err != nil || created.PenaltyCount != 1 {
		t.Fatalf("setup = %#v, %v", created, err)
	}
	updated, err := service.UpdateTypeBehavior(context.Background(), ownerUser(), "pty_1", model.PenaltyBehavior{})
	if err != nil || !updated.BehaviorSet || updated.EffectiveBehavior().CountsAsYellowCard {
		t.Fatalf("UpdateTypeBehavior() = %#v, %v", updated, err)
	}
	// The earlier penalty keeps counting; a new one with the changed type does not.
	if _, err := createPenalty(t, service, "PT001", nil); err != nil {
		t.Fatal(err)
	}
	if member := store.Members["mem_1"]; member.PenaltyCount != 1 || member.TotalPenalties != 2 {
		t.Fatalf("counts = yellow %d total %d, want 1 and 2", member.PenaltyCount, member.TotalPenalties)
	}
	if _, err := service.UpdateTypeBehavior(context.Background(), model.User{UserID: "s", Role: model.RoleScreener}, "pty_1", model.PenaltyBehavior{}); !errors.Is(err, apperror.ErrForbidden) {
		t.Fatalf("Screener UpdateTypeBehavior() error = %v, want forbidden", err)
	}
}

func TestNewTypeDefaultsToLegacyInferenceAndBecomesExplicit(t *testing.T) {
	service, _ := penaltyFixture(t)
	created, err := service.CreateType(context.Background(), ownerUser(), "ใบแดง", "", nil)
	if err != nil || !created.BehaviorSet || !created.Behavior.HasDuration || !created.Behavior.SeriousWarning || created.Behavior.CountsAsYellowCard {
		t.Fatalf("CreateType() = %#v, %v", created, err)
	}
	explicit, err := service.CreateType(context.Background(), ownerUser(), "ฝากขัง", "", &model.PenaltyBehavior{HasDuration: true})
	if err != nil || explicit.Behavior != (model.PenaltyBehavior{HasDuration: true}) {
		t.Fatalf("explicit CreateType() = %#v, %v", explicit, err)
	}
}
