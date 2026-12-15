package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository"
	"golang.org/x/crypto/argon2"
)

const (
	DefaultPasswordMinLength      = 8
	passwordMaxLength             = 128
	passwordSaltSize              = 16
	passwordDigestSize            = 32
	passwordHashVersion      byte = 1
	passwordHashSize              = 1 + passwordSaltSize + passwordDigestSize
	passwordWindow                = 15 * time.Minute
	passwordIPLimit               = 120
	passwordAccountLimit          = 10

	// TemporaryPasswordLifetime is how long a temporary password issued by an Owner keeps working.
	TemporaryPasswordLifetime = 7 * 24 * time.Hour
	temporaryPasswordLength   = 12
	// No 0/O, 1/l/I: the password is read from a screen and typed by hand.
	temporaryPasswordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
)

// TemporaryPassword is shown to the Owner once, when it is issued. Only its hash is stored.
type TemporaryPassword struct {
	Password  string
	ExpiresAt time.Time
}

type PasswordService struct {
	users     repository.PasswordRepository
	auth      *AuthService
	hashSlots chan struct{}
	minLength int
}

func NewPasswordService(users repository.PasswordRepository, auth *AuthService, allowShortTestPasswords bool) *PasswordService {
	minLength := DefaultPasswordMinLength
	if allowShortTestPasswords {
		minLength = 1
	}
	return &PasswordService{users: users, auth: auth, hashSlots: make(chan struct{}, 4), minLength: minLength}
}

func (s *PasswordService) MinLength() int { return s.minLength }

func (s *PasswordService) Login(ctx context.Context, policeID, password, clientIP string) (AuthResult, error) {
	policeID = strings.TrimSpace(policeID)
	if !policeIDPattern.MatchString(policeID) {
		return AuthResult{}, invalidPoliceID()
	}
	if !s.validPasswordLength(password) {
		return AuthResult{}, apperror.ErrUnauthorized
	}
	if err := s.allowAttempts(ctx, policeID, clientIP); err != nil {
		return AuthResult{}, err
	}
	user, err := s.users.FindUserByPoliceID(ctx, policeID)
	if err != nil && !errors.Is(err, apperror.ErrNotFound) {
		return AuthResult{}, err
	}
	verified, err := s.verify(ctx, password, user.PasswordHash)
	if err != nil {
		return AuthResult{}, err
	}
	if !verified || user.Role == model.RoleGuest || s.temporaryPasswordExpired(user) {
		return AuthResult{}, apperror.ErrUnauthorized
	}
	return s.auth.issue(user)
}

// temporaryPasswordExpired reports whether the account's password was temporary and its time is over.
func (s *PasswordService) temporaryPasswordExpired(user model.User) bool {
	return user.PasswordExpiresAt != nil && !s.auth.now().Before(*user.PasswordExpiresAt)
}

// IssueTemporary replaces a user's password with a random temporary one (Owner only). It works for the
// accounts that can sign in with a password: an active, linked, non-Guest account other than an Owner. Open
// sessions of the account end. The user signs in with Police ID and this password until it expires, and
// changes it themselves with Set, which makes the new password permanent.
func (s *PasswordService) IssueTemporary(ctx context.Context, actor model.User, targetID string) (TemporaryPassword, error) {
	if actor.Role != model.RoleOwner {
		return TemporaryPassword{}, apperror.ErrForbidden
	}
	target, err := s.users.FindUserByID(ctx, targetID)
	if err != nil {
		return TemporaryPassword{}, err
	}
	if !target.Active() {
		return TemporaryPassword{}, apperror.ErrNotFound
	}
	if target.UserID == actor.UserID || target.Role == model.RoleOwner {
		return TemporaryPassword{}, apperror.ErrForbidden
	}
	if target.PoliceID == "" || target.Role == model.RoleGuest {
		return TemporaryPassword{}, &apperror.ValidationError{Details: []apperror.FieldError{{Field: "userId", Message: "must have a linked Police ID and a role other than Guest"}}}
	}
	password, err := newTemporaryPassword()
	if err != nil {
		return TemporaryPassword{}, err
	}
	hash, err := s.newHash(ctx, password)
	if err != nil {
		return TemporaryPassword{}, err
	}
	now := s.auth.now()
	expires := now.Add(TemporaryPasswordLifetime).UTC()
	description := fmt.Sprintf("ออกรหัสผ่านชั่วคราวให้ %s (%s) ใช้ได้ถึง %s และยกเลิกเซสชันเดิม", target.DisplayName, target.DiscordID, expires.In(time.FixedZone("ICT", 7*60*60)).Format("2006-01-02 15:04"))
	audit, err := newAudit(actor, "user.temporary_password_issued", "user", target.UserID, description, now)
	if err != nil {
		return TemporaryPassword{}, err
	}
	if err := s.users.SaveTemporaryPassword(ctx, target, hash, expires, audit); err != nil {
		return TemporaryPassword{}, err
	}
	return TemporaryPassword{Password: password, ExpiresAt: expires}, nil
}

func newTemporaryPassword() (string, error) {
	alphabet := temporaryPasswordAlphabet
	// Discard bytes that would make some characters more likely than others.
	limit := 256 - 256%len(alphabet)
	password := make([]byte, 0, temporaryPasswordLength)
	buffer := make([]byte, 32)
	for len(password) < temporaryPasswordLength {
		if _, err := rand.Read(buffer); err != nil {
			return "", err
		}
		for _, b := range buffer {
			if int(b) < limit && len(password) < temporaryPasswordLength {
				password = append(password, alphabet[int(b)%len(alphabet)])
			}
		}
	}
	return string(password), nil
}

func (s *PasswordService) Set(ctx context.Context, actor model.User, currentPassword, password, clientIP string) (AuthResult, error) {
	if actor.PoliceID == "" || actor.Role == model.RoleGuest {
		return AuthResult{}, apperror.ErrForbidden
	}
	if !s.validPasswordLength(password) || strings.TrimSpace(password) == "" {
		message := fmt.Sprintf("must contain %d to %d characters and cannot be blank", s.minLength, passwordMaxLength)
		return AuthResult{}, &apperror.ValidationError{Details: []apperror.FieldError{{Field: "password", Message: message}}}
	}

	action, description := "auth.password_set", "ตั้งรหัสผ่านสำหรับเข้าสู่ระบบ"
	if len(actor.PasswordHash) != 0 {
		if err := s.checkCurrentPassword(ctx, actor, currentPassword, clientIP); err != nil {
			return AuthResult{}, err
		}
		action, description = "auth.password_changed", "เปลี่ยนรหัสผ่านสำหรับเข้าสู่ระบบ"
	}

	hash, err := s.newHash(ctx, password)
	if err != nil {
		return AuthResult{}, err
	}
	audit, err := newAudit(actor, action, "user", actor.UserID, description, s.auth.now())
	if err != nil {
		return AuthResult{}, err
	}
	updated := actor
	if len(actor.PasswordHash) != 0 {
		updated.TokenVersion++
	}
	updated.PasswordHash, updated.PasswordExpiresAt = hash, nil
	result, err := s.auth.issue(updated)
	if err != nil {
		return AuthResult{}, err
	}
	if err := s.users.SavePassword(ctx, actor, hash, audit); err != nil {
		return AuthResult{}, err
	}
	return result, nil
}

// checkCurrentPassword proves the person at the keyboard knows the account's password before a sensitive change.
// A temporary password past its expiry counts as wrong.
func (s *PasswordService) checkCurrentPassword(ctx context.Context, actor model.User, currentPassword, clientIP string) error {
	if !s.validPasswordLength(currentPassword) {
		return incorrectCurrentPassword()
	}
	if err := s.allowAttempts(ctx, actor.PoliceID, clientIP); err != nil {
		return err
	}
	verified, err := s.verify(ctx, currentPassword, actor.PasswordHash)
	if err != nil {
		return err
	}
	if !verified || s.temporaryPasswordExpired(actor) {
		return incorrectCurrentPassword()
	}
	return nil
}

// RemovePasskey lets a signed-in user delete their own Passkey so they can register a new one (for example when
// it no longer works on this site). An account with a password must supply it, so a borrowed or left-open session
// cannot swap the Passkey. Other sessions of the account end; the returned session replaces the current one.
func (s *PasswordService) RemovePasskey(ctx context.Context, actor model.User, currentPassword, clientIP string) (AuthResult, error) {
	if actor.PoliceID == "" || actor.Role == model.RoleGuest {
		return AuthResult{}, apperror.ErrForbidden
	}
	if len(actor.Passkey) == 0 {
		return AuthResult{}, apperror.ErrNotFound
	}
	if len(actor.PasswordHash) != 0 {
		if err := s.checkCurrentPassword(ctx, actor, currentPassword, clientIP); err != nil {
			return AuthResult{}, err
		}
	}
	audit, err := newAudit(actor, "auth.passkey_removed", "user", actor.UserID, "ลบ Passkey ของตัวเอง", s.auth.now())
	if err != nil {
		return AuthResult{}, err
	}
	updated := actor
	updated.Passkey, updated.PasskeyIDHash = nil, ""
	updated.TokenVersion++
	result, err := s.auth.issue(updated)
	if err != nil {
		return AuthResult{}, err
	}
	if err := s.users.RemovePasskey(ctx, actor, audit); err != nil {
		return AuthResult{}, err
	}
	return result, nil
}

func (s *PasswordService) validPasswordLength(password string) bool {
	if len(password) > passwordMaxLength*utf8.UTFMax || !utf8.ValidString(password) {
		return false
	}
	length := utf8.RuneCountInString(password)
	return length >= s.minLength && length <= passwordMaxLength
}

func incorrectCurrentPassword() error {
	return &apperror.ValidationError{Details: []apperror.FieldError{{Field: "currentPassword", Message: "current password is incorrect"}}}
}

func (s *PasswordService) allowAttempts(ctx context.Context, policeID, clientIP string) error {
	if ip, err := netip.ParseAddr(clientIP); err == nil {
		ip = ip.Unmap()
		clientIP = ip.String()
		if ip.Is6() {
			clientIP = netip.PrefixFrom(ip, 64).Masked().String()
		}
	}
	windowStart := s.auth.now().Truncate(passwordWindow)
	expires := windowStart.Add(2 * passwordWindow)
	for _, bucket := range []struct {
		value string
		limit int
	}{
		{"ip:" + clientIP, passwordIPLimit},
		{"account:" + policeID, passwordAccountLimit},
	} {
		// Keep raw IPs and Police IDs out of the temporary attempt collection.
		mac := hmac.New(sha256.New, s.auth.jwtSecret)
		mac.Write([]byte("password-attempt:" + bucket.value + ":" + strconv.FormatInt(windowStart.Unix(), 10)))
		allowed, err := s.users.UsePasswordAttempt(ctx, hex.EncodeToString(mac.Sum(nil)), expires, bucket.limit)
		if err != nil {
			return err
		}
		if !allowed {
			return apperror.ErrRateLimited
		}
	}
	return nil
}

func (s *PasswordService) newHash(ctx context.Context, password string) ([]byte, error) {
	hash := make([]byte, passwordHashSize)
	hash[0] = passwordHashVersion
	salt := hash[1 : 1+passwordSaltSize]
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	digest, err := s.derive(ctx, password, salt)
	if err != nil {
		return nil, err
	}
	copy(hash[1+passwordSaltSize:], digest)
	return hash, nil
}

func (s *PasswordService) verify(ctx context.Context, password string, hash []byte) (bool, error) {
	valid := len(hash) == passwordHashSize && hash[0] == passwordHashVersion
	if !valid {
		// Run the same derivation for unknown, disabled, and unenrolled accounts.
		hash = make([]byte, passwordHashSize)
	}
	calculated, err := s.derive(ctx, password, hash[1:1+passwordSaltSize])
	if err != nil {
		return false, err
	}
	match := subtle.ConstantTimeCompare(calculated, hash[1+passwordSaltSize:]) == 1
	return valid && match, nil
}

func (s *PasswordService) derive(ctx context.Context, password string, salt []byte) ([]byte, error) {
	select {
	case s.hashSlots <- struct{}{}:
		defer func() { <-s.hashSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		return nil, apperror.ErrRateLimited
	}
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, passwordDigestSize), nil
}
