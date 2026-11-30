package legacyimport

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository"
)

const (
	// ImportActor labels records whose original author is not recorded in the legacy sheet.
	ImportActor = "legacy_import"
	// SystemActor is the actor of the audit record describing the import itself.
	SystemActor = "system:legacy-import"
)

var (
	bangkok   = time.FixedZone("ICT", 7*3600)
	discordRe = regexp.MustCompile(`^\d{17,20}$`)
	amountRe  = regexp.MustCompile(`\(\$\s*([\d,]+)\)`)
	splitRe   = regexp.MustCompile(`\s*\+\s*|\s*,\s*`)
	pardonRe  = regexp.MustCompile(`(?s)^อภัยโทษ (\S+) \((.*)\) เหตุผล: (.*)$`)
	renameRe  = regexp.MustCompile(`^เปลี่ยนชื่อ (\S+) จาก`)
)

// Existing describes what the target database already holds, so imported records attach to
// it instead of duplicating it.
type Existing struct {
	UsersByDiscord    map[string]model.User
	MembersByPoliceID map[string]model.PoliceMember
	TypesByName       map[string]model.PenaltyType
}

// Expected is the legacy sheet's own penalty tally for a member, used to cross-check the
// counts the API recalculates after the import.
type Expected struct{ Yellow, Total int }

// Plan is the converted bundle plus everything worth telling the operator.
type Plan struct {
	Bundle   repository.LegacyBundle
	Warnings []string
	Expected map[string]Expected
}

type auditEntry struct {
	at      time.Time
	actor   string
	action  string
	details string
	used    bool
}

type builder struct {
	now      time.Time
	existing Existing
	plan     *Plan
	seen     map[string]int

	userByDiscord map[string]string
	userByName    map[string]string
	typeByName    map[string]string
	memberByPID   map[string]string
	memberGen     map[string]int
	audits        []*auditEntry
}

func (b *builder) warn(format string, args ...any) {
	b.plan.Warnings = append(b.plan.Warnings, fmt.Sprintf(format, args...))
}

// stableID derives a repeatable resource ID. Rows that are byte-identical get a distinct
// occurrence number, so re-importing the same export always yields the same IDs.
func (b *builder) stableID(prefix string, parts ...string) string {
	key := prefix + "\x1f" + strings.Join(parts, "\x1f")
	b.seen[key]++
	sum := sha256.Sum256([]byte(key + "\x1f#" + strconv.Itoa(b.seen[key])))
	return prefix + "_" + hex.EncodeToString(sum[:])[:32]
}

// Build converts the sheets into a bundle. It never writes anywhere.
func Build(src Source, existing Existing, now time.Time) (Plan, error) {
	plan := Plan{Expected: map[string]Expected{}}
	b := &builder{
		now: now.UTC(), existing: existing, plan: &plan, seen: map[string]int{},
		userByDiscord: map[string]string{}, userByName: map[string]string{}, typeByName: map[string]string{},
		memberByPID: map[string]string{}, memberGen: map[string]int{},
	}
	plan.Bundle.ImportedAt = b.now

	b.loadAudits(src.AuditLogs)
	b.buildUsers(src.Users)
	b.buildTypes(src.PenaltyTypes)
	b.buildMembers(src.Members)
	b.buildNameHistory(src.NameHistory)
	if err := b.buildPenalties(src.Penalties); err != nil {
		return Plan{}, err
	}
	b.buildRules(src.Rules)
	b.buildAnnouncements(src.Announcements)
	b.buildAudits()
	return plan, nil
}

func parseTime(value string) (time.Time, error) {
	t, err := time.ParseInLocation("2/1/2006, 15:4:5", strings.TrimSpace(value), bangkok)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

func dash(value string) string {
	value = strings.TrimSpace(value)
	if value == "-" {
		return ""
	}
	return value
}

func (b *builder) actorFor(discordID string) string {
	discordID = strings.TrimSpace(discordID)
	if id, ok := b.userByDiscord[discordID]; ok {
		return id
	}
	if discordID == "" {
		return ImportActor
	}
	return "legacy:" + discordID
}

func (b *builder) loadAudits(rows []Row) {
	for _, row := range rows {
		at, err := parseTime(row["Timestamp"])
		if err != nil {
			b.warn("audit row skipped: bad timestamp %q", row["Timestamp"])
			continue
		}
		b.audits = append(b.audits, &auditEntry{at: at, actor: strings.TrimSpace(row["Punisher_Discord_ID"]), action: strings.TrimSpace(row["Action"]), details: row["Details"]})
	}
}

func (b *builder) buildUsers(rows []Row) {
	for _, row := range rows {
		discord := strings.TrimSpace(row["Discord_ID"])
		name := strings.TrimSpace(row["Name"])
		if !discordRe.MatchString(discord) {
			b.warn("user %q skipped: invalid Discord ID %q", name, discord)
			continue
		}
		if existing, ok := b.existing.UsersByDiscord[discord]; ok {
			b.userByDiscord[discord] = existing.UserID
			b.userByName[name] = existing.UserID
			continue
		}
		role := model.Role(strings.TrimSpace(row["Role"]))
		switch role {
		case model.RoleOwner, model.RoleAdmin, model.RoleScreener, model.RoleGuest:
		default:
			b.warn("user %q has unknown role %q; imported as Guest", name, role)
			role = model.RoleGuest
		}
		id := b.stableID("usr", discord)
		b.userByDiscord[discord] = id
		b.userByName[name] = id
		b.plan.Bundle.Users = append(b.plan.Bundle.Users, model.User{UserID: id, DiscordID: discord, DisplayName: name, Role: role, CreatedAt: b.now, UpdatedAt: b.now})
	}
}

func (b *builder) buildTypes(rows []Row) {
	for _, row := range rows {
		name := strings.TrimSpace(row["TypeName"])
		legacyID := strings.TrimSpace(row["TypeID"])
		if name == "" {
			continue
		}
		if existing, ok := b.existing.TypesByName[name]; ok {
			b.typeByName[name] = existing.TypeID
			continue
		}
		id := b.stableID("pty", legacyID, name)
		b.typeByName[name] = id
		// BehaviorSet stays false so behavior keeps following the legacy name rules until an
		// administrator configures it in the settings page.
		b.plan.Bundle.PenaltyTypes = append(b.plan.Bundle.PenaltyTypes, model.PenaltyType{TypeID: id, LegacyID: legacyID, Name: name, CreatedAt: b.now, CreatedBy: ImportActor})
	}
}

func (b *builder) buildMembers(rows []Row) {
	for _, row := range rows {
		pid := strings.TrimSpace(row["Police_ID"])
		name := strings.TrimSpace(row["Full_Name"])
		generation, err := strconv.Atoi(strings.TrimSpace(row["Generation"]))
		if pid == "" || name == "" || err != nil || generation < 1 {
			b.warn("member row skipped: police ID %q name %q generation %q", pid, name, row["Generation"])
			continue
		}
		status := strings.TrimSpace(row["Employment_Status"])
		switch status {
		case model.EmploymentActive, model.EmploymentSuspended, model.EmploymentDismissed:
		default:
			b.warn("member %s has unknown status %q; imported as %s", pid, status, model.EmploymentActive)
			status = model.EmploymentActive
		}
		yellow, _ := strconv.Atoi(strings.TrimSpace(row["Yellow_Card_Status"]))
		total, _ := strconv.Atoi(strings.TrimSpace(row["TotalPenalties"]))
		b.plan.Expected[pid] = Expected{Yellow: yellow, Total: total}

		if existing, ok := b.existing.MembersByPoliceID[pid]; ok {
			b.memberByPID[pid] = existing.MemberID
			b.memberGen[pid] = existing.Generation
			continue
		}
		id := b.stableID("mem", pid)
		b.memberByPID[pid] = id
		b.memberGen[pid] = generation
		b.plan.Bundle.Members = append(b.plan.Bundle.Members, model.PoliceMember{
			MemberID: id, PoliceID: pid, Generation: generation, FullName: name, EmploymentStatus: status,
			Department: dash(row["Department"]), Unit: dash(row["Unit"]), CreatedAt: b.now, UpdatedAt: b.now,
		})
	}
}

func (b *builder) renameActor(pid string, at time.Time) string {
	for _, entry := range b.audits {
		if entry.action != "UPDATE_NAME" {
			continue
		}
		match := renameRe.FindStringSubmatch(entry.details)
		if match == nil || match[1] != pid {
			continue
		}
		if diff := entry.at.Sub(at); diff >= -5*time.Second && diff <= 5*time.Second {
			return b.actorFor(entry.actor)
		}
	}
	return ImportActor
}

func (b *builder) buildNameHistory(rows []Row) {
	for _, row := range rows {
		pid := strings.TrimSpace(row["Police_ID"])
		memberID, ok := b.memberByPID[pid]
		if !ok {
			b.warn("name history for unknown police ID %q skipped", pid)
			continue
		}
		at, err := parseTime(row["Date_Changed"])
		if err != nil {
			b.warn("name history for %s skipped: bad date %q", pid, row["Date_Changed"])
			continue
		}
		generation, _ := strconv.Atoi(strings.TrimSpace(row["Generation_Changed"]))
		if generation < 1 {
			generation = b.memberGen[pid]
		}
		oldName, newName := strings.TrimSpace(row["Old_Name"]), strings.TrimSpace(row["New_Name"])
		b.plan.Bundle.NameHistory = append(b.plan.Bundle.NameHistory, model.NameHistory{
			HistoryID: b.stableID("nhs", pid, row["Date_Changed"], oldName, newName), MemberID: memberID, PoliceID: pid,
			OldName: oldName, NewName: newName, Generation: generation, ChangedAt: at, ChangedBy: b.renameActor(pid, at),
		})
	}
}

// parseActions splits a legacy ActionType cell such as
// "ใบเหลือง + เปรียบเทียบปรับ ($10,000,000), ตักเตือน" into type names and the fine amount.
func parseActions(raw string) (names []string, fine *int64, extraAmounts int) {
	amounts := amountRe.FindAllStringSubmatch(raw, -1)
	if len(amounts) > 0 {
		if value, err := strconv.ParseInt(strings.ReplaceAll(amounts[0][1], ",", ""), 10, 64); err == nil {
			fine = &value
		}
		extraAmounts = len(amounts) - 1
	}
	seen := map[string]bool{}
	for _, part := range splitRe.Split(amountRe.ReplaceAllString(raw, ""), -1) {
		part = strings.TrimSpace(part)
		if part != "" && !seen[part] {
			seen[part] = true
			names = append(names, part)
		}
	}
	return names, fine, extraAmounts
}

// renamedTypes maps penalty type names that were deleted and re-created under a corrected name
// in the legacy system. The audit log shows "ทำเอกสาร" was deleted on 18/10/2026 16:38 and
// "ทำงานเอกสาร" added one minute later, while older penalties still carry the first spelling.
var renamedTypes = map[string]string{"ทำเอกสาร": "ทำงานเอกสาร"}

func normalizeActions(raw string) string { return strings.Join(strings.Fields(raw), " ") }

func (b *builder) matchPardon(pid, actions string, created time.Time) *auditEntry {
	for _, entry := range b.audits {
		if entry.used || entry.action != "PARDON_PENALTY" || entry.at.Before(created) {
			continue
		}
		match := pardonRe.FindStringSubmatch(entry.details)
		if match != nil && match[1] == pid && normalizeActions(match[2]) == normalizeActions(actions) {
			entry.used = true
			return entry
		}
	}
	return nil
}

func (b *builder) buildPenalties(rows []Row) error {
	for _, row := range rows {
		pid := strings.TrimSpace(row["Police_ID"])
		memberID, ok := b.memberByPID[pid]
		if !ok {
			b.warn("penalty for unknown police ID %q skipped", pid)
			continue
		}
		created, err := parseTime(row["Start_Date"])
		if err != nil {
			b.warn("penalty for %s skipped: bad date %q", pid, row["Start_Date"])
			continue
		}
		rawActions := strings.TrimSpace(row["ActionType"])
		names, fine, extra := parseActions(rawActions)
		if len(names) == 0 {
			b.warn("penalty for %s at %s skipped: no action type", pid, row["Start_Date"])
			continue
		}
		if extra > 0 {
			b.warn("penalty for %s at %s lists %d fine amounts; only the first is kept", pid, row["Start_Date"], extra+1)
		}
		ids := make([]string, 0, len(names))
		missing := ""
		for i, name := range names {
			id, ok := b.typeByName[name]
			if !ok {
				if current, renamed := renamedTypes[name]; renamed {
					id, ok = b.typeByName[current]
					names[i] = current
				}
			}
			if !ok {
				missing = name
				break
			}
			ids = append(ids, id)
		}
		if missing != "" {
			b.warn("penalty for %s at %s skipped: penalty type %q does not exist", pid, row["Start_Date"], missing)
			continue
		}

		penalty := model.Penalty{
			PenaltyID: b.stableID("pen", pid, row["Start_Date"], rawActions, row["Reason"]), MemberID: memberID, PoliceID: pid,
			PenaltyTypeIDs: ids, PenaltyTypeNames: names, Reason: strings.TrimSpace(row["Reason"]),
			FineAmount: fine, CreatedBy: b.actorFor(row["Punisher_Discord_ID"]), CreatedAt: created, StartsAt: &created,
		}
		if url := strings.TrimSpace(row["Image_Drive_URL"]); strings.HasPrefix(url, "https://") {
			penalty.LegacyEvidenceURL = url
		} else if url != "" {
			b.warn("penalty for %s at %s: evidence link ignored (not https)", pid, row["Start_Date"])
		}

		switch kind := strings.TrimSpace(row["Type"]); kind {
		case "ถาวร":
			penalty.DurationType = model.DurationPermanent
		case "ระบุเดือน":
			penalty.DurationType = model.DurationMonths
		default:
			b.warn("penalty for %s at %s skipped: unknown duration type %q", pid, row["Start_Date"], kind)
			continue
		}

		expiry := strings.TrimSpace(row["Expiry_Date"])
		switch {
		case strings.HasPrefix(expiry, "อภัยโทษ"):
			reason := dash(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(expiry, "อภัยโทษ"), " ("), ")"))
			pardonedAt, pardonedBy := created, ImportActor
			if entry := b.matchPardon(pid, rawActions, created); entry != nil {
				pardonedAt, pardonedBy = entry.at, b.actorFor(entry.actor)
			} else {
				b.warn("pardoned penalty for %s at %s has no matching audit entry; pardon time set to creation time", pid, row["Start_Date"])
			}
			penalty.PardonedAt, penalty.PardonedBy, penalty.PardonReason = &pardonedAt, pardonedBy, reason
		case expiry == "ถาวร" || expiry == "":
		default:
			if at, err := parseTime(expiry); err == nil {
				penalty.ExpiresAt = &at
			} else {
				b.warn("penalty for %s at %s: unreadable expiry %q ignored", pid, row["Start_Date"], expiry)
			}
		}
		b.plan.Bundle.Penalties = append(b.plan.Bundle.Penalties, penalty)
	}
	return nil
}

func (b *builder) buildRules(rows []Row) {
	for _, row := range rows {
		name := strings.TrimSpace(row["RuleName"])
		if name == "" {
			continue
		}
		id := strings.TrimSpace(row["RuleID"])
		if id == "" {
			id = b.stableID("rul", name, row["Category"])
		}
		b.plan.Bundle.Rules = append(b.plan.Bundle.Rules, model.PenaltyRule{
			RuleID: id, Name: name, Category: strings.TrimSpace(row["Category"]), Fine: strings.TrimSpace(row["Fine"]),
			Jail: strings.TrimSpace(row["Jail"]), Description: strings.TrimSpace(row["Description"]), CreatedAt: b.now, UpdatedAt: b.now,
		})
	}
}

func (b *builder) buildAnnouncements(rows []Row) {
	for _, row := range rows {
		id := strings.TrimSpace(row["ID"])
		title := strings.TrimSpace(row["Title"])
		at, err := parseTime(row["CreatedAt"])
		if id == "" || title == "" || err != nil {
			b.warn("announcement %q skipped: missing ID/title or bad date", title)
			continue
		}
		var images []string
		for _, url := range strings.Split(row["ImageUrls"], ",") {
			if url = strings.TrimSpace(url); strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") {
				images = append(images, url)
			}
		}
		author := strings.TrimSpace(row["AuthorName"])
		authorID := b.userByName[author]
		if authorID == "" {
			authorID = ImportActor
		}
		role := model.Role(strings.TrimSpace(row["AuthorRole"]))
		if role == "" {
			role = model.RoleOwner
		}
		b.plan.Bundle.Announcements = append(b.plan.Bundle.Announcements, model.Announcement{
			AnnouncementID: id, Title: title, Content: row["Content"], ImageURLs: images,
			AuthorID: authorID, AuthorName: author, AuthorRole: role, CreatedAt: at,
		})
	}
}

func (b *builder) buildAudits() {
	for _, entry := range b.audits {
		b.plan.Bundle.Audits = append(b.plan.Bundle.Audits, model.AuditLog{
			AuditID: b.stableID("aud", entry.at.Format(time.RFC3339), entry.actor, entry.action, entry.details),
			ActorID: b.actorFor(entry.actor), Action: "legacy." + entry.action, ResourceType: "legacy_sheet",
			Description: entry.details, CreatedAt: entry.at,
		})
	}
	bundle := &b.plan.Bundle
	summary := fmt.Sprintf("นำเข้าข้อมูลจากระบบเดิม: ผู้ใช้ %d, เจ้าหน้าที่ %d, ประวัติชื่อ %d, ประเภทบทลงโทษ %d, บทลงโทษที่ลงแล้ว %d, ฐานบทลงโทษ %d, ประกาศ %d, ประวัติการทำงาน %d",
		len(bundle.Users), len(bundle.Members), len(bundle.NameHistory), len(bundle.PenaltyTypes), len(bundle.Penalties), len(bundle.Rules), len(bundle.Announcements), len(b.audits))
	bundle.Audits = append(bundle.Audits, model.AuditLog{
		AuditID: b.stableID("aud", "import-summary"), ActorID: SystemActor, Action: "legacy.IMPORT",
		ResourceType: "legacy_sheet", Description: summary, CreatedAt: b.now,
	})
}
