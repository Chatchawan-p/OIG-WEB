package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/evidence"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/platform/id"
	"github.com/oig-police/oig-web/internal/repository"
)

type RuleCommand struct {
	Name        string
	Category    string
	Fine        string
	Jail        string
	Description string
}

type AdminService struct {
	permissions   repository.RolePermissionRepository
	options       repository.OptionRepository
	users         repository.UserRepository
	catalog       repository.CatalogRepository
	audits        repository.AuditRepository
	metadata      repository.MetadataRepository
	announcements repository.AnnouncementRepository
	members       repository.MemberRepository
	policy        *authz.Policy
	now           Clock
	// images stores files uploaded with announcements; nil means uploads are unavailable.
	images evidence.Storage
}

// WithImageStorage enables announcement image uploads.
func (s *AdminService) WithImageStorage(storage evidence.Storage) *AdminService {
	s.images = storage
	return s
}

func NewAdminService(store repository.Store, policy *authz.Policy, now Clock) *AdminService {
	return &AdminService{permissions: store, options: store, users: store, catalog: store, audits: store, metadata: store, announcements: store, members: store, policy: policy, now: now}
}

func validateRule(command RuleCommand) (RuleCommand, error) {
	validation := &apperror.ValidationError{}
	fields := []struct {
		name  string
		value *string
		max   int
		req   bool
	}{
		{"name", &command.Name, 300, true}, {"category", &command.Category, 200, true},
		{"fine", &command.Fine, 200, false}, {"jail", &command.Jail, 200, false}, {"description", &command.Description, 4000, false},
	}
	for _, field := range fields {
		value, err := trimLimited(*field.value, field.max)
		*field.value = value
		if err != nil || (field.req && value == "") {
			message := fmt.Sprintf("must not exceed %d characters", field.max)
			if field.req {
				message = fmt.Sprintf("is required and must not exceed %d characters", field.max)
			}
			validation.Add(field.name, message)
		}
	}
	return command, validation.OrNil()
}

func (s *AdminService) ListRules(ctx context.Context, actor model.User) ([]model.PenaltyRule, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.ReadCatalog) {
		return nil, apperror.ErrForbidden
	}
	return s.catalog.ListPenaltyRules(ctx)
}

func (s *AdminService) CreateRule(ctx context.Context, actor model.User, command RuleCommand) (model.PenaltyRule, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.WriteCatalog) {
		return model.PenaltyRule{}, apperror.ErrForbidden
	}
	command, err := validateRule(command)
	if err != nil {
		return model.PenaltyRule{}, err
	}
	ruleID, err := id.New("rul")
	if err != nil {
		return model.PenaltyRule{}, err
	}
	now := s.now()
	rule := model.PenaltyRule{RuleID: ruleID, Name: command.Name, Category: command.Category, Fine: command.Fine, Jail: command.Jail, Description: command.Description, CreatedAt: now, UpdatedAt: now}
	audit, err := newAudit(actor, "penalty_rule.created", "penalty_rule", ruleID, "เพิ่มกฎลงตาราง: "+rule.Name, now)
	if err != nil {
		return model.PenaltyRule{}, err
	}
	if err := s.catalog.CreatePenaltyRuleWithAudit(ctx, rule, audit); err != nil {
		return model.PenaltyRule{}, err
	}
	return rule, nil
}

func (s *AdminService) UpdateRule(ctx context.Context, actor model.User, ruleID string, command RuleCommand) (model.PenaltyRule, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.WriteCatalog) {
		return model.PenaltyRule{}, apperror.ErrForbidden
	}
	command, err := validateRule(command)
	if err != nil {
		return model.PenaltyRule{}, err
	}
	now := s.now()
	rule := model.PenaltyRule{RuleID: ruleID, Name: command.Name, Category: command.Category, Fine: command.Fine, Jail: command.Jail, Description: command.Description, UpdatedAt: now}
	audit, err := newAudit(actor, "penalty_rule.updated", "penalty_rule", ruleID, "แก้ไขกฎ: "+rule.Name, now)
	if err != nil {
		return model.PenaltyRule{}, err
	}
	updated, err := s.catalog.UpdatePenaltyRuleWithAudit(ctx, rule, audit)
	if err != nil {
		return model.PenaltyRule{}, err
	}
	return updated, nil
}

func (s *AdminService) DeleteRule(ctx context.Context, actor model.User, ruleID string) error {
	if !s.policy.Allows(ctx, actor.Role, authz.WriteCatalog) {
		return apperror.ErrForbidden
	}
	now := s.now()
	audit, err := newAudit(actor, "penalty_rule.deleted", "penalty_rule", ruleID, "ลบกฎออกจากตาราง (ID: "+ruleID+")", now)
	if err != nil {
		return err
	}
	return s.catalog.DeletePenaltyRuleWithAudit(ctx, ruleID, audit)
}

func (s *AdminService) ListUsers(ctx context.Context, actor model.User, page repository.Page) ([]model.User, int64, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.ReadUsers) {
		return nil, 0, apperror.ErrForbidden
	}
	users, total, err := s.users.ListUsers(ctx, page)
	if actor.Role != model.RoleOwner {
		for i := range users {
			users[i].PoliceID, users[i].PasswordExpiresAt, users[i].Passkey = "", nil, nil
		}
	}
	return users, total, err
}

func parseRole(value string) (model.Role, bool) {
	switch model.Role(strings.TrimSpace(value)) {
	case model.RoleOwner, model.RoleScreener, model.RoleAdmin, model.RoleGuest:
		return model.Role(strings.TrimSpace(value)), true
	default:
		return "", false
	}
}

func (s *AdminService) UpdateUserRole(ctx context.Context, actor model.User, targetID, roleValue string) (model.User, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.WriteUserRoles) {
		return model.User{}, apperror.ErrForbidden
	}
	role, ok := parseRole(roleValue)
	if !ok {
		return model.User{}, &apperror.ValidationError{Details: []apperror.FieldError{{Field: "role", Message: "must be Screener, Admin, or Guest"}}}
	}
	target, err := s.users.FindUserByID(ctx, targetID)
	if err != nil {
		return model.User{}, err
	}
	if !target.Active() {
		return model.User{}, apperror.ErrNotFound
	}
	if !s.policy.CanChangeRole(actor, target, role) {
		return model.User{}, apperror.ErrForbidden
	}
	now := s.now()
	audit, err := newAudit(actor, "user.role_changed", "user", targetID, fmt.Sprintf("เปลี่ยนยศของ %s (%s) จาก %s เป็น %s", target.DisplayName, target.DiscordID, target.Role, role), now)
	if err != nil {
		return model.User{}, err
	}
	updated, err := s.users.UpdateUserRoleWithAudit(ctx, targetID, role, now, audit)
	if actor.Role != model.RoleOwner {
		updated.PoliceID, updated.PasswordExpiresAt, updated.Passkey = "", nil, nil
	}
	return updated, err
}

func (s *AdminService) RenameUser(ctx context.Context, actor model.User, targetID, displayName string) (model.User, error) {
	if actor.Role != model.RoleOwner {
		return model.User{}, apperror.ErrForbidden
	}
	name, err := trimLimited(displayName, 100)
	if err != nil || name == "" {
		return model.User{}, &apperror.ValidationError{Details: []apperror.FieldError{{Field: "name", Message: "must contain 1 to 100 characters"}}}
	}
	target, err := s.users.FindUserByID(ctx, targetID)
	if err != nil {
		return target, err
	}
	if !target.Active() {
		return model.User{}, apperror.ErrNotFound
	}
	if target.DisplayName == name {
		return target, nil
	}
	audit, err := newAudit(actor, "user.name_changed", "user", targetID, fmt.Sprintf("เปลี่ยนชื่อบัญชีจาก %q เป็น %q", target.DisplayName, name), s.now())
	if err != nil {
		return model.User{}, err
	}
	return s.users.RenameUserWithAudit(ctx, target, name, audit)
}

// DeactivateUser closes an account (Owner only). The account disappears from sign-in at once: its Police ID and
// credentials are removed and every open session is revoked. The record, its Discord ID and its name stay so
// audit history remains readable, and the same Discord ID can be added again later to open it again.
// Owners can never be closed here (as with role changes), and nobody can close their own account.
func (s *AdminService) DeactivateUser(ctx context.Context, actor model.User, targetID string) error {
	if actor.Role != model.RoleOwner {
		return apperror.ErrForbidden
	}
	target, err := s.users.FindUserByID(ctx, targetID)
	if err != nil {
		return err
	}
	if !target.Active() {
		return apperror.ErrNotFound
	}
	if target.UserID == actor.UserID || target.Role == model.RoleOwner {
		return apperror.ErrForbidden
	}
	now := s.now().UTC()
	description := fmt.Sprintf("ปิดบัญชี %s (%s) ยศ %s", target.DisplayName, target.DiscordID, target.Role)
	if target.PoliceID != "" {
		description += fmt.Sprintf(" และถอน Police ID %s กับข้อมูลเข้าสู่ระบบ", target.PoliceID)
	}
	audit, err := newAudit(actor, "user.deactivated", "user", target.UserID, description, now)
	if err != nil {
		return err
	}
	return s.users.DeactivateUserWithAudit(ctx, target, now, audit)
}

// ReactivateUser opens a closed account again (Owner only) with the given role, Guest when empty. It starts
// without a Police ID, password or Passkey; an Owner links the Police ID again.
func (s *AdminService) ReactivateUser(ctx context.Context, actor model.User, targetID, roleValue string) (model.User, error) {
	if actor.Role != model.RoleOwner {
		return model.User{}, apperror.ErrForbidden
	}
	role := model.RoleGuest
	if strings.TrimSpace(roleValue) != "" {
		parsed, ok := parseRole(roleValue)
		if !ok || !s.policy.CanChangeRole(actor, model.User{Role: model.RoleGuest}, parsed) {
			return model.User{}, &apperror.ValidationError{Details: []apperror.FieldError{{Field: "role", Message: "must be Screener, Admin, or Guest"}}}
		}
		role = parsed
	}
	target, err := s.users.FindUserByID(ctx, targetID)
	if err != nil {
		return model.User{}, err
	}
	if target.Active() {
		return model.User{}, apperror.ErrConflict
	}
	return s.reactivate(ctx, actor, target, repository.UserReactivation{Role: role})
}

func (s *AdminService) reactivate(ctx context.Context, actor model.User, target model.User, change repository.UserReactivation) (model.User, error) {
	if actor.Role != model.RoleOwner {
		return model.User{}, apperror.ErrForbidden
	}
	now := s.now().UTC()
	audit, err := newAudit(actor, "user.reactivated", "user", target.UserID, fmt.Sprintf("เปิดบัญชี %s (%s) กลับมาเป็น %s", target.DisplayName, target.DiscordID, change.Role), now)
	if err != nil {
		return model.User{}, err
	}
	return s.users.ReactivateUserWithAudit(ctx, target.UserID, change, now, audit)
}

func (s *AdminService) ListAuditLogs(ctx context.Context, actor model.User, filter repository.AuditFilter) ([]model.AuditLog, int64, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.ReadAudit) {
		return nil, 0, apperror.ErrForbidden
	}
	return s.audits.ListAuditLogs(ctx, filter)
}

func (s *AdminService) Departments(ctx context.Context, actor model.User) ([]string, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.ReadMetadata) {
		return nil, apperror.ErrForbidden
	}
	stored, err := s.metadata.ListDepartments(ctx)
	if err != nil {
		return nil, err
	}
	// The Owner-managed departments keep their configured order; any other department that members
	// already carry follows alphabetically. "-" is the "none" placeholder, never a department.
	configured, err := s.loadOptionList(ctx, optionSpecs[2])
	if err != nil {
		return nil, err
	}
	extras := make([]string, 0, len(stored))
	for _, department := range uniqueStrings(stored) {
		if department != "-" {
			extras = append(extras, department)
		}
	}
	sort.Strings(extras)
	names := make([]string, 0, len(configured.Items)+len(extras))
	for _, item := range configured.Items {
		names = append(names, item.Name)
	}
	return uniqueStrings(append(names, extras...)), nil
}

// DefaultDepartments are the departments the legacy forms always offered.
var DefaultDepartments = []string{
	"นครบาล - Metropolitant",
	"กองบินตำรวจ",
	"กองบังคับการศึกษา - P.E.D",
	"เชอร์รีฟ - Sheriff",
	"สำนักงานสอบสวนกลาง - F.I.B",
}

// placeholderNamePrefix marks users added by Discord ID before they ever logged in.
const placeholderNamePrefix = "User ID: "

var discordIDPattern = regexp.MustCompile(`^[0-9]{17,20}$`)

type CreateUserCommand struct {
	DiscordID   string
	Role        string
	DisplayName string
	PoliceID    string
}

// CreateUser provisions a Discord-backed account under the role hierarchy.
// Only an Owner can link a Police ID when creating the account.
func (s *AdminService) CreateUser(ctx context.Context, actor model.User, command CreateUserCommand) (model.User, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.WriteUserRoles) {
		return model.User{}, apperror.ErrForbidden
	}
	policeID := strings.TrimSpace(command.PoliceID)
	if policeID != "" && actor.Role != model.RoleOwner {
		return model.User{}, apperror.ErrForbidden
	}
	validation := &apperror.ValidationError{}
	discordID := strings.TrimSpace(command.DiscordID)
	if !discordIDPattern.MatchString(discordID) {
		validation.Add("discordId", "must be a Discord user ID of 17 to 20 digits")
	}
	role, ok := parseRole(command.Role)
	if !ok {
		validation.Add("role", "must be Screener, Admin, or Guest")
	}
	displayName, err := trimLimited(command.DisplayName, 100)
	if err != nil {
		validation.Add("name", err.Error())
	}
	if policeID != "" && !policeIDPattern.MatchString(policeID) {
		validation.Details = append(validation.Details, invalidPoliceID().Details...)
	}
	if err := validation.OrNil(); err != nil {
		return model.User{}, err
	}
	if !s.policy.CanChangeRole(actor, model.User{Role: model.RoleGuest}, role) {
		return model.User{}, apperror.ErrForbidden
	}
	managedName := displayName != ""
	// Adding a Discord ID that belongs to a closed account opens that account again (same stable user ID, so its
	// audit history stays attached) instead of failing on the unique Discord ID.
	if existing, err := s.users.FindUserByDiscordID(ctx, discordID); err == nil && !existing.Active() {
		if actor.Role != model.RoleOwner {
			return model.User{}, apperror.ErrConflict // only an Owner can open a closed account
		}
		return s.reactivate(ctx, actor, existing, repository.UserReactivation{Role: role, DisplayName: displayName, DisplayNameManaged: managedName, PoliceID: policeID})
	} else if err != nil && !errors.Is(err, apperror.ErrNotFound) {
		return model.User{}, err
	}
	if !managedName {
		displayName = placeholderNamePrefix + discordID
	}
	userID, err := id.New("usr")
	if err != nil {
		return model.User{}, err
	}
	now := s.now()
	user := model.User{UserID: userID, DiscordID: discordID, PoliceID: policeID, DisplayName: displayName, DisplayNameManaged: managedName, Role: role, CreatedAt: now, UpdatedAt: now}
	description := fmt.Sprintf("เพิ่มยศให้ %s (%s) เป็น %s", displayName, discordID, role)
	if policeID != "" {
		description += " พร้อมผูก Police ID สำหรับเข้าสู่ระบบ"
	}
	audit, err := newAudit(actor, "user.created", "user", userID, description, now)
	if err != nil {
		return model.User{}, err
	}
	if err := s.users.CreateUserWithAudit(ctx, user, audit); err != nil {
		return model.User{}, err
	}
	return user, nil
}
