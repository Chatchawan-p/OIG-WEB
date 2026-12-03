package dto

import (
	"testing"
	"time"

	"github.com/oig-police/oig-web/internal/model"
)

func TestPenaltyEvidenceURL(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		item model.Penalty
		want string
	}{
		{"stored evidence goes through the API", model.Penalty{EvidenceID: "evd_1", LegacyEvidenceURL: "https://example.com/a.png"}, "/api/v1/evidence/evd_1"},
		{"legacy https link is passed through", model.Penalty{LegacyEvidenceURL: "https://example.com/a.png"}, "https://example.com/a.png"},
		{"legacy non-https link is never exposed", model.Penalty{LegacyEvidenceURL: "http://example.com/a.png"}, ""},
		{"no evidence", model.Penalty{}, ""},
	}
	for _, c := range cases {
		if got := PenaltyFromModel(c.item, now).EvidenceURL; got != c.want {
			t.Errorf("%s: EvidenceURL = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPenaltyEvidenceListKeepsOrderAndFirstImageForOlderClients(t *testing.T) {
	now := time.Now()
	item := model.Penalty{Evidence: []model.EvidenceFile{{ID: "evd_a"}, {ID: "evd_b"}, {ID: "evd_c"}}}
	view := PenaltyFromModel(item, now)
	if len(view.Evidence) != 3 || view.Evidence[1].URL != "/api/v1/evidence/evd_b" || view.Evidence[2].ID != "evd_c" {
		t.Fatalf("Evidence = %#v", view.Evidence)
	}
	if view.EvidenceID != "evd_a" || view.EvidenceURL != "/api/v1/evidence/evd_a" {
		t.Fatalf("first image fields = %q %q", view.EvidenceID, view.EvidenceURL)
	}
	legacy := PenaltyFromModel(model.Penalty{LegacyEvidenceURL: "https://example.com/a.png"}, now)
	if len(legacy.Evidence) != 1 || legacy.Evidence[0].URL != "https://example.com/a.png" || legacy.Evidence[0].ID != "" {
		t.Fatalf("legacy Evidence = %#v", legacy.Evidence)
	}
	if got := PenaltyFromModel(model.Penalty{}, now).Evidence; len(got) != 0 {
		t.Fatalf("no evidence must list nothing, got %#v", got)
	}
}
