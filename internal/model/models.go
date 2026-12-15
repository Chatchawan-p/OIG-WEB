// Package model defines MongoDB persistence documents. API DTOs must not expose ObjectIDs.
package model

import (
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

type Role string

const (
	RoleOwner    Role = "Owner"
	RoleScreener Role = "Screener"
	RoleAdmin    Role = "Admin"
	RoleGuest    Role = "Guest"
)

// Employment statuses confirmed from the legacy Apps Script and UI.
const (
	EmploymentActive    = "รับราชการ"
	EmploymentSuspended = "พักราชการ"
	EmploymentDismissed = "ปลดราชการ"
)

// Penalty type name markers used by the legacy rules. Legacy code classifies a
// penalty by substring matches on the action title, so the same markers apply here.
const (
	MarkerYellowCard = "ใบเหลือง"
	MarkerRedCard    = "ใบแดง"
	MarkerSuspension = "พักราชการ"
	MarkerFine       = "เปรียบเทียบปรับ"
)

type User struct {
	ID            primitive.ObjectID `bson:"_id,omitempty"`
	UserID        string             `bson:"user_id"`
	DiscordID     string             `bson:"discord_id"`
	PoliceID      string             `bson:"police_id,omitempty"`
	Passkey       []byte             `bson:"passkey,omitempty"`
	PasskeyIDHash string             `bson:"passkey_id_hash,omitempty"`
	PasswordHash  []byte             `bson:"password_hash,omitempty"`
	// PasswordExpiresAt is set only while the password is a temporary one issued by an Owner: it stops working
	// then. Choosing a new password clears it.
	PasswordExpiresAt  *time.Time `bson:"password_expires_at,omitempty"`
	DisplayName        string     `bson:"display_name"`
	DisplayNameManaged bool       `bson:"display_name_managed,omitempty"`
	AvatarURL          string     `bson:"avatar_url,omitempty"`
	Role               Role       `bson:"role"`
	TokenVersion       int64      `bson:"token_version"`
	// DeactivatedAt is set when an Owner closed the account. A closed account keeps its Discord ID and name so
	// audit history stays readable, but has no credentials, no Police ID and can neither sign in nor hold a session.
	DeactivatedAt *time.Time `bson:"deactivated_at,omitempty"`
	CreatedAt     time.Time  `bson:"created_at"`
	UpdatedAt     time.Time  `bson:"updated_at"`
}

// Active reports whether the account can sign in.
func (u User) Active() bool { return u.DeactivatedAt == nil }

type RolePermissions struct {
	Role        Role      `bson:"_id"`
	Permissions []string  `bson:"permissions"`
	Revision    int64     `bson:"revision"`
	UpdatedAt   time.Time `bson:"updated_at"`
}

// OptionItem is one choice. Image is an optional small data URL (PNG, WebP or JPEG).
type OptionItem struct {
	Name  string `bson:"name"`
	Image string `bson:"image,omitempty"`
	// Ends is used only by the employment status list: true when the status means the person has left
	// service, false when they are still working.
	Ends bool `bson:"ends,omitempty"`
}

// OptionList is an Owner-managed list of choices offered in the member forms.
type OptionList struct {
	Kind      string       `bson:"_id"`
	Items     []OptionItem `bson:"items"`
	Revision  int64        `bson:"revision"`
	UpdatedAt time.Time    `bson:"updated_at"`
}

type PoliceMember struct {
	ID            primitive.ObjectID `bson:"_id,omitempty"`
	MemberID      string             `bson:"member_id"`
	PoliceID      string             `bson:"police_id"`
	Generation    int                `bson:"generation"`
	Rank          string             `bson:"rank,omitempty"`
	MedicalPrefix string             `bson:"medical_prefix,omitempty"`
	FullName      string             `bson:"full_name"`
	// PenaltyCount is the number of active (unpardoned, unexpired) yellow-card penalties.
	PenaltyCount int `bson:"penalty_count"`
	// TotalPenalties is the number of unpardoned penalties, including expired ones.
	TotalPenalties   int    `bson:"total_penalties"`
	EmploymentStatus string `bson:"employment_status"`
	// SuspendedFrom is set only while a penalty (not a person) holds the member in พักราชการ: it is the status to
	// return to when the last suspension penalty ends. A manual status change clears it.
	SuspendedFrom string     `bson:"suspended_from,omitempty"`
	Department    string     `bson:"department,omitempty"`
	Unit          string     `bson:"unit,omitempty"`
	CreatedAt     time.Time  `bson:"created_at"`
	UpdatedAt     time.Time  `bson:"updated_at"`
	DeletedAt     *time.Time `bson:"deleted_at,omitempty"`
}

type NameHistory struct {
	ID         primitive.ObjectID `bson:"_id,omitempty"`
	HistoryID  string             `bson:"history_id"`
	MemberID   string             `bson:"member_id"`
	PoliceID   string             `bson:"police_id"`
	OldName    string             `bson:"old_name"`
	NewName    string             `bson:"new_name"`
	Generation int                `bson:"generation"`
	ChangedAt  time.Time          `bson:"changed_at"`
	ChangedBy  string             `bson:"changed_by"`
}

type DurationType string

const (
	DurationPermanent DurationType = "permanent"
	DurationMonths    DurationType = "months"
	DurationDateRange DurationType = "date_range"
)

type Penalty struct {
	ID               primitive.ObjectID `bson:"_id,omitempty"`
	PenaltyID        string             `bson:"penalty_id"`
	MemberID         string             `bson:"member_id"`
	PoliceID         string             `bson:"police_id"`
	PenaltyTypeIDs   []string           `bson:"penalty_type_ids"`
	PenaltyTypeNames []string           `bson:"penalty_type_names"`
	Reason           string             `bson:"reason"`
	DurationType     DurationType       `bson:"duration_type"`
	DurationMonths   *int               `bson:"duration_months,omitempty"`
	StartsAt         *time.Time         `bson:"starts_at,omitempty"`
	ExpiresAt        *time.Time         `bson:"expires_at,omitempty"`
	EvidenceID       string             `bson:"evidence_id,omitempty"`
	EvidencePath     string             `bson:"evidence_path,omitempty"`
	EvidenceType     string             `bson:"evidence_type,omitempty"`
	EvidenceName     string             `bson:"evidence_name,omitempty"`
	// Evidence holds every image attached to the penalty. Penalties recorded before several images
	// were allowed keep their single image in the four evidence_* fields above; use EvidenceFiles.
	Evidence []EvidenceFile `bson:"evidence,omitempty"`
	// LegacyEvidenceURL is an external https image link carried over from the legacy sheet.
	// Penalties created by this API never set it; they use EvidenceID instead.
	LegacyEvidenceURL string        `bson:"legacy_evidence_url,omitempty"`
	FineAmount        *int64        `bson:"fine_amount,omitempty"`
	Flags             *PenaltyFlags `bson:"flags,omitempty"`
	CreatedBy         string        `bson:"created_by"`
	CreatedAt         time.Time     `bson:"created_at"`
	PardonedAt        *time.Time    `bson:"pardoned_at,omitempty"`
	PardonedBy        string        `bson:"pardoned_by,omitempty"`
	PardonReason      string        `bson:"pardon_reason,omitempty"`
	// SuspensionPending marks a suspension penalty that starts in the future and has not been applied yet.
	SuspensionPending bool `bson:"suspension_pending,omitempty"`
}

// EvidenceFile is one stored evidence image. Path says where the bytes live (local disk or Google Drive)
// and is never exposed through the API.
type EvidenceFile struct {
	ID   string `bson:"id"`
	Path string `bson:"path"`
	Type string `bson:"type"`
	Name string `bson:"name"`
}

// EvidenceFiles returns every stored evidence image, including the single image of an older penalty.
func (p Penalty) EvidenceFiles() []EvidenceFile {
	if len(p.Evidence) > 0 {
		return p.Evidence
	}
	if p.EvidenceID != "" {
		return []EvidenceFile{{ID: p.EvidenceID, Path: p.EvidencePath, Type: p.EvidenceType, Name: p.EvidenceName}}
	}
	return nil
}

func (p Penalty) IsPermanent() bool { return p.DurationType == DurationPermanent }

func (p Penalty) IsActive(at time.Time) bool {
	if p.PardonedAt != nil {
		return false
	}
	if p.StartsAt != nil && at.Before(*p.StartsAt) {
		return false
	}
	if p.IsPermanent() {
		return true
	}
	return p.ExpiresAt != nil && at.Before(*p.ExpiresAt)
}

func (p Penalty) hasMarker(markers ...string) bool {
	for _, name := range p.PenaltyTypeNames {
		for _, marker := range markers {
			if strings.Contains(name, marker) {
				return true
			}
		}
	}
	return false
}

// IsYellowCard reports whether the penalty counts as a yellow card. Penalties created with
// configurable penalty types carry a snapshot of the flags; older ones fall back to the
// legacy name markers.
func (p Penalty) IsYellowCard() bool {
	if p.Flags != nil {
		return p.Flags.CountsAsYellowCard
	}
	return p.hasMarker(MarkerYellowCard)
}

// IsActiveYellowCard reports whether the penalty currently counts as a yellow card.
func (p Penalty) IsActiveYellowCard(at time.Time) bool { return p.IsYellowCard() && p.IsActive(at) }

// CountsTowardTotal reports whether the penalty is included in the member's
// cumulative total. Legacy counts every unpardoned penalty, even expired ones.
func (p Penalty) CountsTowardTotal() bool { return p.PardonedAt == nil }

// IsPermanentDisciplinary reports an active-for-warning permanent yellow/red card.
func (p Penalty) IsPermanentDisciplinary() bool {
	if p.Flags != nil {
		return p.IsPermanent() && p.Flags.SeriousWarning
	}
	return p.IsPermanent() && p.hasMarker(MarkerYellowCard, MarkerRedCard)
}

// IsSuspension reports whether the penalty orders suspension from duty.
func (p Penalty) IsSuspension() bool {
	if p.Flags != nil {
		return p.Flags.SuspendsMember
	}
	return p.hasMarker(MarkerSuspension)
}

// PenaltyBehavior is what an administrator configures per penalty type. It replaces the
// legacy rule of recognising behavior from words inside the type's name.
type PenaltyBehavior struct {
	// RequiresFine asks for a fine amount when the type is selected.
	RequiresFine bool `bson:"requires_fine"`
	// HasDuration asks for a duration (permanent, months, or date range).
	HasDuration bool `bson:"has_duration"`
	// CountsAsYellowCard counts the penalty toward the member's active yellow cards.
	CountsAsYellowCard bool `bson:"counts_as_yellow_card"`
	// SeriousWarning raises the serious-discipline warning when the penalty is permanent.
	SeriousWarning bool `bson:"serious_warning"`
	// SuspendsMember moves an active member to พักราชการ when the penalty is recorded.
	SuspendsMember bool `bson:"suspends_member"`
}

// PenaltyFlags is the snapshot of the behavior a penalty was created with, so later changes
// to a type's configuration never rewrite history.
type PenaltyFlags struct {
	CountsAsYellowCard bool `bson:"counts_as_yellow_card"`
	SeriousWarning     bool `bson:"serious_warning"`
	SuspendsMember     bool `bson:"suspends_member"`
}

type PenaltyType struct {
	ID       primitive.ObjectID `bson:"_id,omitempty"`
	TypeID   string             `bson:"type_id"`
	LegacyID string             `bson:"legacy_id,omitempty"`
	Name     string             `bson:"name"`
	// Behavior is only authoritative when BehaviorSet is true; types created before the
	// configuration existed infer their behavior from the name as the legacy system did.
	Behavior    PenaltyBehavior `bson:"behavior"`
	BehaviorSet bool            `bson:"behavior_set"`
	CreatedAt   time.Time       `bson:"created_at"`
	CreatedBy   string          `bson:"created_by"`
}

// InferBehavior reproduces the legacy name-based rules.
func InferBehavior(name string) PenaltyBehavior {
	yellow := strings.Contains(name, MarkerYellowCard)
	red := strings.Contains(name, MarkerRedCard)
	suspension := strings.Contains(name, MarkerSuspension)
	return PenaltyBehavior{
		RequiresFine:       strings.Contains(name, MarkerFine),
		HasDuration:        yellow || red || suspension,
		CountsAsYellowCard: yellow,
		SeriousWarning:     yellow || red,
		SuspendsMember:     suspension,
	}
}

// EffectiveBehavior returns the configured behavior, or the legacy inference for old types.
func (t PenaltyType) EffectiveBehavior() PenaltyBehavior {
	if t.BehaviorSet {
		return t.Behavior
	}
	return InferBehavior(t.Name)
}

type PenaltyRule struct {
	ID          primitive.ObjectID `bson:"_id,omitempty"`
	RuleID      string             `bson:"rule_id"`
	Name        string             `bson:"name"`
	Category    string             `bson:"category"`
	Fine        string             `bson:"fine"`
	Jail        string             `bson:"jail"`
	Description string             `bson:"description,omitempty"`
	CreatedAt   time.Time          `bson:"created_at"`
	UpdatedAt   time.Time          `bson:"updated_at"`
}

// Announcement is a news item shown on the home board. Only Owners publish them.
type Announcement struct {
	ID             primitive.ObjectID `bson:"_id,omitempty"`
	AnnouncementID string             `bson:"announcement_id"`
	Title          string             `bson:"title"`
	Content        string             `bson:"content"`
	ImageURLs      []string           `bson:"image_urls,omitempty"`
	// Images are files uploaded with the announcement and stored by the evidence storage.
	Images     []EvidenceFile `bson:"images,omitempty"`
	AuthorID   string         `bson:"author_id"`
	AuthorName string         `bson:"author_name"`
	AuthorRole Role           `bson:"author_role"`
	CreatedAt  time.Time      `bson:"created_at"`
}

type AuditLog struct {
	ID           primitive.ObjectID `bson:"_id,omitempty"`
	AuditID      string             `bson:"audit_id"`
	ActorID      string             `bson:"actor_id"`
	Action       string             `bson:"action"`
	ResourceType string             `bson:"resource_type"`
	ResourceID   string             `bson:"resource_id"`
	Description  string             `bson:"description"`
	CreatedAt    time.Time          `bson:"created_at"`
}
