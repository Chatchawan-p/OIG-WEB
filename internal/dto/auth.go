package dto

type AuthUser struct {
	ID                string       `json:"id" example:"usr_0123456789abcdef"`
	DiscordID         string       `json:"discordId" example:"123456789012345678"`
	PoliceID          string       `json:"policeId,omitempty"`
	HasPasskey        bool         `json:"hasPasskey"`
	HasPassword       bool         `json:"hasPassword"`
	PasswordMinLength int          `json:"passwordMinLength" example:"15"`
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
