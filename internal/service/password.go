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
	DefaultPasswordMinLength      = 15
	passwordMaxLength             = 128
	passwordSaltSize              = 16
	passwordDigestSize            = 32
	passwordHashVersion      byte = 1
	passwordHashSize              = 1 + passwordSaltSize + passwordDigestSize
	passwordWindow                = 15 * time.Minute
	passwordIPLimit               = 120
	passwordAccountLimit          = 10
)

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
	if !verified || user.Role == model.RoleGuest {
		return AuthResult{}, apperror.ErrUnauthorized
	}
	return s.auth.issue(user)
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
		if !s.validPasswordLength(currentPassword) {
			return AuthResult{}, incorrectCurrentPassword()
		}
		if err := s.allowAttempts(ctx, actor.PoliceID, clientIP); err != nil {
			return AuthResult{}, err
		}
		verified, err := s.verify(ctx, currentPassword, actor.PasswordHash)
		if err != nil {
			return AuthResult{}, err
		}
		if !verified {
			return AuthResult{}, incorrectCurrentPassword()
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
	updated.PasswordHash = hash
	result, err := s.auth.issue(updated)
	if err != nil {
		return AuthResult{}, err
	}
	if err := s.users.SavePassword(ctx, actor, hash, audit); err != nil {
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
