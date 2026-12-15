// Package memory provides an isolated repository implementation for unit and HTTP tests.
package memory

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository"
)

type Store struct {
	rolePermissions  map[model.Role]model.RolePermissions
	optionLists      map[string]model.OptionList
	mu               sync.RWMutex
	Users            map[string]model.User
	Members          map[string]model.PoliceMember
	Penalties        map[string]model.Penalty
	Types            map[string]model.PenaltyType
	Rules            map[string]model.PenaltyRule
	History          []model.NameHistory
	Audits           []model.AuditLog
	News             []model.Announcement
	passkeyLogins    map[string]time.Time
	passwordAttempts map[string]int
}

func New() *Store {
	return &Store{Users: map[string]model.User{}, Members: map[string]model.PoliceMember{}, Penalties: map[string]model.Penalty{}, Types: map[string]model.PenaltyType{}, Rules: map[string]model.PenaltyRule{}}
}

func (s *Store) SeedUsers(items ...model.User) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range items {
		s.Users[item.UserID] = item
	}
}

func (s *Store) SeedMembers(items ...model.PoliceMember) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range items {
		s.Members[item.MemberID] = item
	}
}

func (s *Store) SeedPenaltyTypes(items ...model.PenaltyType) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range items {
		s.Types[item.TypeID] = item
	}
}

func (s *Store) FindUserByID(_ context.Context, userID string) (model.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	user, ok := s.Users[userID]
	if !ok {
		return model.User{}, apperror.ErrNotFound
	}
	return user, nil
}

func (s *Store) FindUserByDiscordID(_ context.Context, discordID string) (model.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, user := range s.Users {
		if user.DiscordID == discordID {
			return user, nil
		}
	}
	return model.User{}, apperror.ErrNotFound
}

func (s *Store) ListUsers(_ context.Context, page repository.Page) ([]model.User, int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]model.User, 0, len(s.Users))
	for _, user := range s.Users {
		items = append(items, user)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Role != items[j].Role {
			return items[i].Role < items[j].Role
		}
		if items[i].DisplayName != items[j].DisplayName {
			return items[i].DisplayName < items[j].DisplayName
		}
		return items[i].UserID < items[j].UserID
	})
	return paginate(items, page), int64(len(items)), nil
}

func (s *Store) UpdateUserRoleWithAudit(_ context.Context, userID string, role model.Role, now time.Time, audit model.AuditLog) (model.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[userID]
	if !ok {
		return model.User{}, apperror.ErrNotFound
	}
	user.Role, user.UpdatedAt = role, now
	s.Users[userID] = user
	s.Audits = append(s.Audits, audit)
	return user, nil
}

func (s *Store) RenameUserWithAudit(_ context.Context, expected model.User, name string, audit model.AuditLog) (model.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[expected.UserID]
	if !ok || user.DisplayName != expected.DisplayName {
		return model.User{}, apperror.ErrConflict
	}
	user.DisplayName = name
	user.DisplayNameManaged = true
	user.UpdatedAt = audit.CreatedAt
	s.Users[user.UserID] = user
	s.Audits = append(s.Audits, audit)
	return user, nil
}

func (s *Store) UpdateUserDiscordIDWithAudit(_ context.Context, userID, newDiscordID string, now time.Time, audit model.AuditLog) (model.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[userID]
	if !ok {
		return model.User{}, apperror.ErrNotFound
	}
	for _, existing := range s.Users {
		if existing.UserID != userID && existing.DiscordID == newDiscordID {
			return model.User{}, apperror.ErrConflict
		}
	}
	user.DiscordID = newDiscordID
	user.PoliceID = ""
	user.Passkey = nil
	user.PasskeyIDHash = ""
	user.PasswordHash, user.PasswordExpiresAt = nil, nil
	user.UpdatedAt = now
	user.TokenVersion++
	s.Users[userID] = user
	s.Audits = append(s.Audits, audit)
	return user, nil
}

func (s *Store) IncrementTokenVersion(_ context.Context, userID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[userID]
	if !ok {
		return apperror.ErrNotFound
	}
	user.TokenVersion++
	user.UpdatedAt = now
	s.Users[userID] = user
	return nil
}

func (s *Store) UpdateUserProfile(_ context.Context, expected model.User, displayName, avatarURL string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[expected.UserID]
	if !ok || user.DiscordID != expected.DiscordID {
		return apperror.ErrNotFound
	}
	if displayName != expected.DisplayName {
		if user.DisplayName != expected.DisplayName || user.DisplayNameManaged {
			return apperror.ErrConflict
		}
		user.DisplayName = displayName
	}
	user.AvatarURL, user.UpdatedAt = avatarURL, now
	s.Users[user.UserID] = user
	return nil
}

func (s *Store) CreateUserWithAudit(_ context.Context, user model.User, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.Users {
		if existing.UserID == user.UserID || existing.DiscordID == user.DiscordID || (user.PoliceID != "" && existing.PoliceID == user.PoliceID) {
			return apperror.ErrConflict
		}
	}
	s.Users[user.UserID] = user
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) CountUsersByRoles(_ context.Context, roles ...model.Role) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(roles) == 0 {
		return int64(len(s.Users)), nil
	}
	roleSet := make(map[model.Role]bool, len(roles))
	for _, r := range roles {
		roleSet[r] = true
	}
	var count int64
	for _, user := range s.Users {
		if roleSet[user.Role] {
			count++
		}
	}
	return count, nil
}

func (s *Store) ListMembers(_ context.Context, filter repository.MemberFilter) ([]model.PoliceMember, int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	query := strings.ToLower(strings.TrimSpace(filter.Query))
	items := make([]model.PoliceMember, 0)
	var unitMatcher *regexp.Regexp
	if pattern := repository.UnitPattern(filter.Unit); pattern != "" {
		unitMatcher = regexp.MustCompile(pattern)
	}
	for _, member := range s.Members {
		if unitMatcher != nil && !unitMatcher.MatchString(member.Unit) {
			continue
		}
		if member.DeletedAt != nil || (filter.EmploymentStatus != "" && member.EmploymentStatus != filter.EmploymentStatus) || (filter.Department != "" && member.Department != filter.Department) {
			continue
		}
		if filter.GenerationMin != nil && member.Generation < *filter.GenerationMin || filter.GenerationMax != nil && member.Generation > *filter.GenerationMax {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(strings.Join([]string{member.PoliceID, member.FullName, member.Rank, member.MedicalPrefix, member.Department, member.Unit}, " ")), query) && !s.historyMatches(member.MemberID, query) {
			continue
		}
		if filter.Discipline != "" {
			matches := filter.Discipline == "0" && member.PenaltyCount == 0 || filter.Discipline == "1" && member.PenaltyCount == 1 || filter.Discipline == "2" && member.PenaltyCount == 2 || filter.Discipline == "3" && member.PenaltyCount >= 3
			if !matches {
				continue
			}
		}
		items = append(items, member)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Generation != items[j].Generation {
			return items[i].Generation < items[j].Generation
		}
		if items[i].PoliceID != items[j].PoliceID {
			return items[i].PoliceID < items[j].PoliceID
		}
		return items[i].MemberID < items[j].MemberID
	})
	return paginate(items, filter.Page), int64(len(items)), nil
}

// historyMatches reports whether a previous or current name in the member's name
// history contains the lower-cased query (legacy roster search covered old names).
func (s *Store) historyMatches(memberID, query string) bool {
	for _, item := range s.History {
		if item.MemberID == memberID && (strings.Contains(strings.ToLower(item.OldName), query) || strings.Contains(strings.ToLower(item.NewName), query)) {
			return true
		}
	}
	return false
}

func (s *Store) FindMemberByID(_ context.Context, memberID string) (model.PoliceMember, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	member, ok := s.Members[memberID]
	if !ok || member.DeletedAt != nil {
		return model.PoliceMember{}, apperror.ErrNotFound
	}
	return member, nil
}

func (s *Store) FindMemberByPoliceID(_ context.Context, policeID string) (model.PoliceMember, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, member := range s.Members {
		if member.PoliceID == policeID && member.DeletedAt == nil {
			return member, nil
		}
	}
	return model.PoliceMember{}, apperror.ErrNotFound
}

func (s *Store) policeIDExists(policeID, exceptMemberID string) bool {
	for _, member := range s.Members {
		if member.PoliceID == policeID && member.MemberID != exceptMemberID {
			return true
		}
	}
	return false
}

func (s *Store) CreateMemberWithAudit(_ context.Context, member model.PoliceMember, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.Members[member.MemberID]; exists || s.policeIDExists(member.PoliceID, "") {
		return apperror.ErrConflict
	}
	s.Members[member.MemberID] = member
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) BulkCreateMembersWithAudit(_ context.Context, members []model.PoliceMember, audits []model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]struct{}{}
	for _, member := range members {
		if _, exists := s.Members[member.MemberID]; exists || s.policeIDExists(member.PoliceID, "") {
			return apperror.ErrConflict
		}
		if _, duplicate := seen[member.PoliceID]; duplicate {
			return apperror.ErrConflict
		}
		seen[member.PoliceID] = struct{}{}
	}
	for _, member := range members {
		s.Members[member.MemberID] = member
	}
	s.Audits = append(s.Audits, audits...)
	return nil
}

func (s *Store) UpdateMemberWithHistoryAndAudit(_ context.Context, member model.PoliceMember, history *model.NameHistory, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.Members[member.MemberID]
	if !ok || existing.DeletedAt != nil {
		return apperror.ErrNotFound
	}
	if existing.PoliceID != member.PoliceID {
		if s.policeIDExists(member.PoliceID, member.MemberID) {
			return apperror.ErrConflict
		}
		for id, penalty := range s.Penalties {
			if penalty.MemberID == member.MemberID {
				penalty.PoliceID = member.PoliceID
				s.Penalties[id] = penalty
			}
		}
		for i := range s.History {
			if s.History[i].MemberID == member.MemberID {
				s.History[i].PoliceID = member.PoliceID
			}
		}
	}
	// Penalty counters are owned by the penalty workflow, never by profile edits.
	member.PenaltyCount, member.TotalPenalties = existing.PenaltyCount, existing.TotalPenalties
	s.Members[member.MemberID] = member
	if history != nil {
		s.History = append(s.History, *history)
	}
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) UpdateMemberStatusWithAudit(_ context.Context, memberID, status string, now time.Time, audit model.AuditLog) (model.PoliceMember, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	member, ok := s.Members[memberID]
	if !ok || member.DeletedAt != nil {
		return model.PoliceMember{}, apperror.ErrNotFound
	}
	member.EmploymentStatus, member.SuspendedFrom, member.UpdatedAt = status, "", now
	s.Members[memberID] = member
	s.Audits = append(s.Audits, audit)
	return member, nil
}

func (s *Store) SoftDeleteMemberWithAudit(_ context.Context, memberID string, now time.Time, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	member, ok := s.Members[memberID]
	if !ok || member.DeletedAt != nil {
		return apperror.ErrNotFound
	}
	member.DeletedAt, member.UpdatedAt = &now, now
	s.Members[memberID] = member
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) ListNameHistory(_ context.Context, memberID string) ([]model.NameHistory, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]model.NameHistory, 0)
	for _, item := range s.History {
		if item.MemberID == memberID {
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ChangedAt.After(items[j].ChangedAt) })
	return items, nil
}

func (s *Store) ListPenaltyTypes(_ context.Context) ([]model.PenaltyType, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]model.PenaltyType, 0, len(s.Types))
	for _, item := range s.Types {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

func (s *Store) FindPenaltyTypesByIdentifiers(_ context.Context, identifiers []string) ([]model.PenaltyType, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]struct{}{}
	items := make([]model.PenaltyType, 0)
	for _, identifier := range identifiers {
		for _, item := range s.Types {
			if item.TypeID == identifier || item.LegacyID == identifier || item.Name == identifier {
				if _, ok := seen[item.TypeID]; !ok {
					seen[item.TypeID] = struct{}{}
					items = append(items, item)
				}
			}
		}
	}
	return items, nil
}

func (s *Store) CreatePenaltyTypeWithAudit(_ context.Context, item model.PenaltyType, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.Types {
		if existing.TypeID == item.TypeID || existing.Name == item.Name {
			return apperror.ErrConflict
		}
	}
	s.Types[item.TypeID] = item
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) UpdatePenaltyTypeBehaviorWithAudit(_ context.Context, typeID string, behavior model.PenaltyBehavior, audit model.AuditLog) (model.PenaltyType, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.Types[typeID]
	if !ok {
		return model.PenaltyType{}, apperror.ErrNotFound
	}
	item.Behavior, item.BehaviorSet = behavior, true
	s.Types[typeID] = item
	s.Audits = append(s.Audits, audit)
	return item, nil
}

func (s *Store) DeletePenaltyTypeWithAudit(_ context.Context, typeID string, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.Types[typeID]; !ok {
		return apperror.ErrNotFound
	}
	for _, penalty := range s.Penalties {
		for _, referenced := range penalty.PenaltyTypeIDs {
			if referenced == typeID {
				return apperror.ErrConflict
			}
		}
	}
	delete(s.Types, typeID)
	s.Audits = append(s.Audits, audit)
	return nil
}

// counts returns the active yellow-card count and the cumulative unpardoned total.
func (s *Store) counts(memberID string, now time.Time) (int, int) {
	yellow, total := 0, 0
	for _, penalty := range s.Penalties {
		if penalty.MemberID != memberID {
			continue
		}
		if penalty.IsActiveYellowCard(now) {
			yellow++
		}
		if penalty.CountsTowardTotal() {
			total++
		}
	}
	return yellow, total
}

func (s *Store) CreatePenaltyWithAudit(_ context.Context, penalty model.Penalty, audit model.AuditLog, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.Penalties[penalty.PenaltyID]; ok {
		return 0, apperror.ErrConflict
	}
	member, ok := s.Members[penalty.MemberID]
	if !ok || member.DeletedAt != nil {
		return 0, apperror.ErrNotFound
	}
	s.Penalties[penalty.PenaltyID] = penalty
	count, total := s.counts(penalty.MemberID, now)
	member.PenaltyCount, member.TotalPenalties, member.UpdatedAt = count, total, now
	s.Members[member.MemberID] = member
	s.Audits = append(s.Audits, audit)
	return count, nil
}

func (s *Store) FindPenaltyByID(_ context.Context, penaltyID string) (model.Penalty, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	penalty, ok := s.Penalties[penaltyID]
	if !ok {
		return model.Penalty{}, apperror.ErrNotFound
	}
	return penalty, nil
}

func (s *Store) FindPenaltyByEvidenceID(_ context.Context, evidenceID string) (model.Penalty, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, penalty := range s.Penalties {
		for _, file := range penalty.EvidenceFiles() {
			if file.ID == evidenceID {
				return penalty, nil
			}
		}
	}
	return model.Penalty{}, apperror.ErrNotFound
}

func (s *Store) ListMemberPenalties(_ context.Context, memberID string) ([]model.Penalty, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]model.Penalty, 0)
	for _, penalty := range s.Penalties {
		if penalty.MemberID == memberID {
			items = append(items, penalty)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	return items, nil
}

func (s *Store) PardonPenaltyWithAudit(_ context.Context, penaltyID, actorID, reason string, now time.Time, audit model.AuditLog) (model.Penalty, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	penalty, ok := s.Penalties[penaltyID]
	if !ok {
		return model.Penalty{}, 0, apperror.ErrNotFound
	}
	if penalty.PardonedAt != nil {
		return model.Penalty{}, 0, apperror.ErrConflict
	}
	penalty.PardonedAt, penalty.PardonedBy, penalty.PardonReason = &now, actorID, reason
	s.Penalties[penaltyID] = penalty
	count, total := s.counts(penalty.MemberID, now)
	member := s.Members[penalty.MemberID]
	member.PenaltyCount, member.TotalPenalties, member.UpdatedAt = count, total, now
	s.Members[member.MemberID] = member
	s.Audits = append(s.Audits, audit)
	return penalty, count, nil
}

func (s *Store) RecalculateMemberPenaltyCount(_ context.Context, memberID string, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	member, ok := s.Members[memberID]
	if !ok || member.DeletedAt != nil {
		return 0, apperror.ErrNotFound
	}
	count, total := s.counts(memberID, now)
	member.PenaltyCount, member.TotalPenalties = count, total
	s.Members[memberID] = member
	return count, nil
}

func (s *Store) RecalculateAllPenaltyCounts(_ context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, member := range s.Members {
		if member.DeletedAt == nil {
			member.PenaltyCount, member.TotalPenalties = s.counts(id, now)
			s.Members[id] = member
		}
	}
	return nil
}

func (s *Store) ListPenaltyRules(_ context.Context) ([]model.PenaltyRule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]model.PenaltyRule, 0, len(s.Rules))
	for _, item := range s.Rules {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Category != items[j].Category {
			return items[i].Category < items[j].Category
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}

func (s *Store) CreatePenaltyRuleWithAudit(_ context.Context, rule model.PenaltyRule, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.Rules[rule.RuleID]; ok {
		return apperror.ErrConflict
	}
	s.Rules[rule.RuleID] = rule
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) UpdatePenaltyRuleWithAudit(_ context.Context, rule model.PenaltyRule, audit model.AuditLog) (model.PenaltyRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.Rules[rule.RuleID]
	if !ok {
		return model.PenaltyRule{}, apperror.ErrNotFound
	}
	rule.CreatedAt = existing.CreatedAt
	s.Rules[rule.RuleID] = rule
	s.Audits = append(s.Audits, audit)
	return rule, nil
}

func (s *Store) DeletePenaltyRuleWithAudit(_ context.Context, ruleID string, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.Rules[ruleID]; !ok {
		return apperror.ErrNotFound
	}
	delete(s.Rules, ruleID)
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) ListAuditLogs(_ context.Context, filter repository.AuditFilter) ([]model.AuditLog, int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := append([]model.AuditLog(nil), s.Audits...)
	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	return paginate(items, filter.Page), int64(len(items)), nil
}

func (s *Store) ListDepartments(_ context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]struct{}{}
	for _, member := range s.Members {
		if member.DeletedAt == nil && strings.TrimSpace(member.Department) != "" {
			seen[member.Department] = struct{}{}
		}
	}
	items := make([]string, 0, len(seen))
	for item := range seen {
		items = append(items, item)
	}
	sort.Strings(items)
	return items, nil
}

func (s *Store) ListAnnouncements(_ context.Context, page repository.Page) ([]model.Announcement, int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := append([]model.Announcement(nil), s.News...)
	sort.Slice(items, func(i, j int) bool {
		if !items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].CreatedAt.After(items[j].CreatedAt)
		}
		return items[i].AnnouncementID > items[j].AnnouncementID
	})
	return paginate(items, page), int64(len(items)), nil
}

func (s *Store) CreateAnnouncementWithAudit(_ context.Context, item model.Announcement, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.News {
		if existing.AnnouncementID == item.AnnouncementID {
			return apperror.ErrConflict
		}
	}
	s.News = append(s.News, item)
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) DeleteAnnouncementWithAudit(_ context.Context, announcementID string, audit model.AuditLog) (model.Announcement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, existing := range s.News {
		if existing.AnnouncementID == announcementID {
			s.News = append(s.News[:i], s.News[i+1:]...)
			s.Audits = append(s.Audits, audit)
			return existing, nil
		}
	}
	return model.Announcement{}, apperror.ErrNotFound
}

func (s *Store) FindAnnouncementByImageID(_ context.Context, imageID string) (model.Announcement, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, item := range s.News {
		for _, image := range item.Images {
			if image.ID == imageID {
				return item, nil
			}
		}
	}
	return model.Announcement{}, apperror.ErrNotFound
}

func paginate[T any](items []T, page repository.Page) []T {
	start := (page.Number - 1) * page.Limit
	if start < 0 || start >= len(items) {
		return []T{}
	}
	end := start + page.Limit
	if end > len(items) {
		end = len(items)
	}
	return items[start:end]
}

var _ repository.Store = (*Store)(nil)

func (s *Store) DeactivateUserWithAudit(_ context.Context, expected model.User, now time.Time, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[expected.UserID]
	if !ok || user.DeactivatedAt != nil || user.TokenVersion != expected.TokenVersion {
		return apperror.ErrConflict
	}
	user.DeactivatedAt = &now
	user.PoliceID, user.Passkey, user.PasskeyIDHash, user.PasswordHash, user.PasswordExpiresAt = "", nil, "", nil, nil
	user.TokenVersion++
	user.UpdatedAt = now
	s.Users[user.UserID] = user
	s.Audits = append(s.Audits, audit)
	return nil
}

func (s *Store) ReactivateUserWithAudit(_ context.Context, userID string, change repository.UserReactivation, now time.Time, audit model.AuditLog) (model.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.Users[userID]
	if !ok {
		return model.User{}, apperror.ErrNotFound
	}
	if user.DeactivatedAt == nil {
		return model.User{}, apperror.ErrConflict
	}
	if change.PoliceID != "" {
		for _, other := range s.Users {
			if other.UserID != userID && other.PoliceID == change.PoliceID {
				return model.User{}, apperror.ErrConflict
			}
		}
		user.PoliceID = change.PoliceID
	}
	if change.DisplayName != "" {
		user.DisplayName, user.DisplayNameManaged = change.DisplayName, change.DisplayNameManaged
	}
	user.Role = change.Role
	user.DeactivatedAt = nil
	user.TokenVersion++
	user.UpdatedAt = now
	s.Users[userID] = user
	s.Audits = append(s.Audits, audit)
	return user, nil
}
