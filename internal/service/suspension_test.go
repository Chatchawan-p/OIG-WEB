package service

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository/memory"
)

// suspend records a suspension penalty with the given duration; fixedTime is "now" at that moment.
func suspend(t *testing.T, service *PenaltyService, command PenaltyCommand) PenaltyCreation {
	t.Helper()
	command.PoliceID, command.ActionTypeIDs, command.Reason = "P-001", []string{"PT003"}, "Reason"
	command.Evidence = []EvidenceUpload{{Name: "proof.png", Reader: bytes.NewReader(testPNG)}}
	created, err := service.Create(context.Background(), ownerUser(), command)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	return created
}

// statusAt reads the member as the roster would at the given instant.
func statusAt(t *testing.T, store *memory.Store, at time.Time) string {
	t.Helper()
	if err := syncSuspensions(context.Background(), store, at); err != nil {
		t.Fatal(err)
	}
	return store.Members["mem_1"].EmploymentStatus
}

func bangkokDay(offset int) string {
	return fixedTime().In(time.FixedZone("Asia/Bangkok", 7*60*60)).AddDate(0, 0, offset).Format("2006-01-02")
}

func TestSuspensionFollowsItsPeriod(t *testing.T) {
	months := 2
	for name, command := range map[string]PenaltyCommand{
		"months":     {DurationType: "months", Months: &months},
		"date range": {DurationType: "date_range", StartDate: bangkokDay(0), EndDate: bangkokDay(10)},
	} {
		t.Run(name, func(t *testing.T) {
			service, store := penaltyFixture(t)
			created := suspend(t, service, command)
			if !created.Suspended {
				t.Fatal("member was not suspended")
			}
			end := *created.Penalty.ExpiresAt
			if got := statusAt(t, store, end.Add(-time.Second)); got != model.EmploymentSuspended {
				t.Fatalf("status before the end = %s", got)
			}
			if got := statusAt(t, store, end); got != model.EmploymentActive {
				t.Fatalf("status at the end = %s", got)
			}
			audits := len(store.Audits)
			statusAt(t, store, end.Add(time.Hour))
			if len(store.Audits) != audits || store.Audits[audits-1].ActorID != "system" {
				t.Fatalf("restore must be audited once by the system: %#v", store.Audits)
			}
		})
	}
}

func TestPermanentSuspensionEndsOnlyByPardon(t *testing.T) {
	service, store := penaltyFixture(t)
	created := suspend(t, service, PenaltyCommand{DurationType: "permanent"})
	if got := statusAt(t, store, fixedTime().AddDate(50, 0, 0)); got != model.EmploymentSuspended {
		t.Fatalf("permanent suspension ended by itself: %s", got)
	}
	if _, err := service.Pardon(context.Background(), ownerUser(), created.Penalty.PenaltyID, "reviewed"); err != nil {
		t.Fatal(err)
	}
	if got := store.Members["mem_1"].EmploymentStatus; got != model.EmploymentActive {
		t.Fatalf("status after pardon = %s", got)
	}
}

func TestLongestOverlappingSuspensionHoldsTheMember(t *testing.T) {
	service, store := penaltyFixture(t)
	short := suspend(t, service, PenaltyCommand{DurationType: "date_range", StartDate: bangkokDay(0), EndDate: bangkokDay(3)})
	long := suspend(t, service, PenaltyCommand{DurationType: "date_range", StartDate: bangkokDay(0), EndDate: bangkokDay(9)})
	if got := statusAt(t, store, *short.Penalty.ExpiresAt); got != model.EmploymentSuspended {
		t.Fatalf("restored while another suspension is active: %s", got)
	}
	if got := statusAt(t, store, *long.Penalty.ExpiresAt); got != model.EmploymentActive {
		t.Fatalf("status after both ended = %s", got)
	}
}

func TestFutureSuspensionStartsOnItsDateAndPastOneChangesNothing(t *testing.T) {
	service, store := penaltyFixture(t)
	future := suspend(t, service, PenaltyCommand{DurationType: "date_range", StartDate: bangkokDay(5), EndDate: bangkokDay(8)})
	past := suspend(t, service, PenaltyCommand{DurationType: "date_range", StartDate: bangkokDay(-20), EndDate: bangkokDay(-10)})
	if future.Suspended || past.Suspended || store.Members["mem_1"].EmploymentStatus != model.EmploymentActive {
		t.Fatalf("suspended outside the period: %s", store.Members["mem_1"].EmploymentStatus)
	}
	if got := statusAt(t, store, *future.Penalty.StartsAt); got != model.EmploymentSuspended {
		t.Fatalf("status on the start date = %s", got)
	}
	if got := statusAt(t, store, *future.Penalty.ExpiresAt); got != model.EmploymentActive {
		t.Fatalf("status after the period = %s", got)
	}
}

func TestManualStatusIsNeverAutoRestored(t *testing.T) {
	service, store := penaltyFixture(t)
	created := suspend(t, service, PenaltyCommand{DurationType: "date_range", StartDate: bangkokDay(0), EndDate: bangkokDay(3)})
	for _, manual := range []string{model.EmploymentDismissed, model.EmploymentSuspended} {
		if _, err := store.UpdateMemberStatusWithAudit(context.Background(), "mem_1", manual, fixedTime(), model.AuditLog{}); err != nil {
			t.Fatal(err)
		}
		if got := statusAt(t, store, *created.Penalty.ExpiresAt); got != manual {
			t.Fatalf("manual status %s became %s", manual, got)
		}
	}
}
