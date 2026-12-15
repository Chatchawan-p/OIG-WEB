package dto

import "time"

type AuthUser struct {
	ID                string `json:"id" example:"usr_0123456789abcdef"`
	DiscordID         string `json:"discordId" example:"123456789012345678"`
	PoliceID          string `json:"policeId,omitempty"`
	HasPasskey        bool   `json:"hasPasskey"`
	HasPassword       bool   `json:"hasPassword"`
	PasswordMinLength int    `json:"passwordMinLength" example:"8"`
	// PasswordExpiresAt is set while the password is a temporary one issued by an Owner; it stops working then.
	PasswordExpiresAt *time.Time   `json:"passwordExpiresAt,omitempty"`
	Name              string       `json:"name" example:"Inspector General"`
	Avatar            string       `json:"avatar,omitempty"`
	Role              string       `json:"role" enums:"Owner,Screener,Admin,Guest"`
	Permissions       []Permission `json:"permissions"`
	IsAuthorized      bool         `json:"isAuthorized" example:"true"`
}

type AuthToken struct {
	AccessToken string   `json:"accessToken"`
	TokenType   string   `json:"tokenType" example:"Bearer"`
	ExpiresIn   int64    `json:"expiresIn" example:"900"`
	User        AuthUser `json:"user"`
}

type PoliceIDRequest struct {
	PoliceID *string `json:"policeId" example:"1234"`
}

// TemporaryPassword is returned once, when an Owner issues it. It is not stored in readable form.
type TemporaryPassword struct {
	Password  string    `json:"password" example:"Xk7mQ2pRt9Wz"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// RemovePasskeyRequest carries the current password when the account has one.
type RemovePasskeyRequest struct {
	CurrentPassword string `json:"currentPassword,omitempty"`
}

type PasswordLoginRequest struct {
	PoliceID string `json:"policeId" binding:"required" example:"0012"`
	Password string `json:"password" binding:"required"`
}

type SetPasswordRequest struct {
	Password        string `json:"password" binding:"required"`
	CurrentPassword string `json:"currentPassword,omitempty"`
}

type PasskeyOptions struct {
	PublicKey map[string]any `json:"publicKey"`
}

type PasskeyCredential struct {
	ID                      string         `json:"id"`
	RawID                   string         `json:"rawId"`
	Type                    string         `json:"type" example:"public-key"`
	Response                map[string]any `json:"response"`
	ClientExtensionResults  map[string]any `json:"clientExtensionResults,omitempty"`
	AuthenticatorAttachment string         `json:"authenticatorAttachment,omitempty"`
}
