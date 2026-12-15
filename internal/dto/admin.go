package dto

import "time"

type PenaltyRuleRequest struct {
	Name        string `json:"name" binding:"required"`
	Category    string `json:"category" binding:"required"`
	Fine        string `json:"fine"`
	Jail        string `json:"jail"`
	Description string `json:"description"`
}

type PenaltyRule struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Category    string    `json:"category"`
	Fine        string    `json:"fine"`
	Jail        string    `json:"jail"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type User struct {
	ID        string `json:"id"`
	DiscordID string `json:"discordId"`
	PoliceID  string `json:"policeId,omitempty"`
	Name      string `json:"name"`
	Avatar    string `json:"avatar,omitempty"`
	Role      string `json:"role"`
	// DeactivatedAt is set for a closed account. Closed accounts stay in the list so audit entries keep their names.
	DeactivatedAt *time.Time `json:"deactivatedAt,omitempty"`
	// HasPasskey is shown to Owners so they can tell who could use a Passkey reset.
	HasPasskey bool `json:"hasPasskey,omitempty"`
	// TemporaryPasswordExpiresAt is shown to Owners while the account's password is a temporary one.
	TemporaryPasswordExpiresAt *time.Time `json:"temporaryPasswordExpiresAt,omitempty"`
	CreatedAt                  time.Time  `json:"createdAt"`
	UpdatedAt                  time.Time  `json:"updatedAt"`
}

// ReactivateUserRequest opens a closed account again. Role defaults to Guest, which holds no permissions.
type ReactivateUserRequest struct {
	Role string `json:"role,omitempty" enums:"Screener,Admin,Guest"`
}

type UpdateRoleRequest struct {
	Role string `json:"role" binding:"required" enums:"Screener,Admin,Guest"`
}

type RenameUserRequest struct {
	Name string `json:"name" binding:"required" example:"Officer Name"`
}

type CreateUserRequest struct {
	DiscordID string `json:"discordId" binding:"required" example:"123456789012345678"`
	Role      string `json:"role" binding:"required" enums:"Screener,Admin,Guest"`
	Name      string `json:"name,omitempty" example:"Officer Name"`
	PoliceID  string `json:"policeId,omitempty" example:"0012"`
}

type UserList struct {
	Items      []User     `json:"items"`
	Pagination Pagination `json:"pagination"`
}

type AuditLog struct {
	ID           string    `json:"id"`
	ActorID      string    `json:"actorId"`
	Action       string    `json:"action"`
	ResourceType string    `json:"resourceType"`
	ResourceID   string    `json:"resourceId"`
	Description  string    `json:"description"`
	CreatedAt    time.Time `json:"createdAt"`
}

type AuditLogList struct {
	Items      []AuditLog `json:"items"`
	Pagination Pagination `json:"pagination"`
}

type Departments struct {
	Items []string `json:"items"`
}

type CreateAnnouncementRequest struct {
	Title     string   `json:"title" binding:"required" example:"Training schedule"`
	Content   string   `json:"content" example:"Details of the announcement"`
	ImageURLs []string `json:"imageUrls,omitempty" example:"https://example.com/image.png"`
}

type Announcement struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Content    string    `json:"content"`
	ImageURLs  []string  `json:"imageUrls"`
	AuthorID   string    `json:"authorId"`
	AuthorName string    `json:"authorName"`
	AuthorRole string    `json:"authorRole"`
	CreatedAt  time.Time `json:"createdAt"`
}

type AnnouncementList struct {
	Items      []Announcement `json:"items"`
	Pagination Pagination     `json:"pagination"`
}
