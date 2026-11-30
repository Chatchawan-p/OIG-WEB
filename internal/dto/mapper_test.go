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
