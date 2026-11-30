package repository

import (
	"context"
	"time"

	"github.com/oig-police/oig-web/internal/model"
)

// LegacyBundle is a set of documents converted from the legacy Google Sheet export.
// Every document carries a deterministic ID, so importing the same bundle twice is safe.
type LegacyBundle struct {
	ImportedAt    time.Time
	Users         []model.User
	Members       []model.PoliceMember
	NameHistory   []model.NameHistory
	PenaltyTypes  []model.PenaltyType
	Penalties     []model.Penalty
	Rules         []model.PenaltyRule
	Announcements []model.Announcement
	Audits        []model.AuditLog
}

// LegacyCount reports how many documents of one kind were written or already present.
type LegacyCount struct {
	Inserted int
	Skipped  int
}

type LegacyResult map[string]LegacyCount

// LegacyImportRepository bulk-loads a LegacyBundle. Documents that collide with an existing
// unique key are skipped, never overwritten. Only the MongoDB store implements it.
type LegacyImportRepository interface {
	ImportLegacy(ctx context.Context, bundle LegacyBundle) (LegacyResult, error)
}
