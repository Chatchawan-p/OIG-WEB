package dto

import "time"

// PenaltyBehavior is the per-type configuration that drives the penalty form and rules.
type PenaltyBehavior struct {
	RequiresFine       bool `json:"requiresFine"`
	HasDuration        bool `json:"hasDuration"`
	CountsAsYellowCard bool `json:"countsAsYellowCard"`
	SeriousWarning     bool `json:"seriousWarning"`
	SuspendsMember     bool `json:"suspendsMember"`
}

type PenaltyType struct {
	ID       string          `json:"id"`
	LegacyID string          `json:"legacyId,omitempty"`
	Name     string          `json:"name"`
	Behavior PenaltyBehavior `json:"behavior"`
}

// CreatePenaltyTypeRequest: when behavior is omitted the legacy name-based defaults are stored.
type CreatePenaltyTypeRequest struct {
	Name     string           `json:"name" binding:"required" example:"Written warning"`
	LegacyID string           `json:"legacyId,omitempty" example:"PT001"`
	Behavior *PenaltyBehavior `json:"behavior,omitempty"`
}

type UpdatePenaltyTypeRequest struct {
	Behavior PenaltyBehavior `json:"behavior"`
}

// EvidenceRef points at one evidence image. URL is an API path that needs authorization, or an external
// https link for evidence imported from the legacy system.
type EvidenceRef struct {
	ID  string `json:"id,omitempty"`
	URL string `json:"url"`
}

type Penalty struct {
	ID            string     `json:"id"`
	MemberID      string     `json:"memberId"`
	PoliceID      string     `json:"policeId"`
	ActionTypeIDs []string   `json:"actionTypeIds"`
	ActionTypes   []string   `json:"actionTypes"`
	Reason        string     `json:"reason"`
	DurationType  string     `json:"durationType" enums:"permanent,months,date_range"`
	Months        *int       `json:"months,omitempty"`
	StartDate     *time.Time `json:"startDate,omitempty"`
	ExpiryDate    *time.Time `json:"expiryDate,omitempty"`
	FineAmount    *int64     `json:"fineAmount,omitempty"`
	// Evidence lists every attached image. EvidenceID and EvidenceURL repeat the first one for older clients.
	Evidence     []EvidenceRef `json:"evidence,omitempty"`
	EvidenceID   string        `json:"evidenceId,omitempty"`
	EvidenceURL  string        `json:"evidenceUrl,omitempty"`
	CreatedBy    string        `json:"createdBy"`
	CreatedAt    time.Time     `json:"createdAt"`
	PardonedAt   *time.Time    `json:"pardonedAt,omitempty"`
	PardonedBy   string        `json:"pardonedBy,omitempty"`
	PardonReason string        `json:"pardonReason,omitempty"`
	IsActive     bool          `json:"isActive"`
	IsPermanent  bool          `json:"isPermanent"`
}

type CreatePenaltyResult struct {
	PenaltyID    string `json:"penaltyId"`
	PenaltyCount int    `json:"penaltyCount"`
	// IsPermanent is true when a permanent yellow/red card was issued (serious warning).
	IsPermanent bool `json:"isPermanent"`
	// Suspended is true when the member was moved to พักราชการ by this penalty.
	Suspended bool `json:"suspended"`
}

type PardonPenaltyRequest struct {
	Reason string `json:"reason" binding:"required" example:"Pardoned after review"`
}

type PardonPenaltyResult struct {
	Penalty      Penalty `json:"penalty"`
	PenaltyCount int     `json:"penaltyCount"`
}

type MemberSummary struct {
	Info           Member    `json:"info"`
	Penalties      []Penalty `json:"penalties"`
	SeriousWarning bool      `json:"seriousWarning"`
}
