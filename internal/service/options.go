package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/authz"
	"github.com/oig-police/oig-web/internal/model"
)

// Option list kinds. Each is a list of choices the member forms offer.
const (
	OptionRank          = "rank"
	OptionMedicalPrefix = "medicalPrefix"
	OptionDepartment    = "department"
	OptionUnit          = "unit"
	// OptionGenerationRange lists the ranges of the roster's "generation range" filter ("1-50", "201+").
	OptionGenerationRange = "generationRange"
	// OptionEmploymentStatus lists the extra employment statuses the Owner adds beside the three built-in ones
	// (รับราชการ, พักราชการ, ปลดราชการ). Each entry says whether it means the person has left service.
	OptionEmploymentStatus = "employmentStatus"
	// OptionDisciplineLevel holds the display names of the four discipline levels, by position: 0, 1, 2 and 3 or
	// more active yellow cards. The levels themselves are derived from the card count and cannot be added or removed.
	OptionDisciplineLevel = "disciplineLevel"
)

// disciplineLevelCount is the fixed number of discipline levels (0, 1, 2, 3+ cards).
const disciplineLevelCount = 4

const (
	maxOptionItems = 100
	// maxOptionImageBytes caps the decoded size of one image. The frontend sends 96 px emblems, a few KB each.
	maxOptionImageBytes = 32 << 10
)

type optionSpec struct {
	Kind      string
	Label     string
	MaxLength int
	Defaults  []string
	// Validate, when set, returns a message for a name this kind does not accept.
	Validate func(name string) string
}

var optionSpecs = []optionSpec{
	{OptionRank, "ยศ", 100, []string{
		"พล.ต.อ.", "Agent", "พล.ต.ท.", "พล.ต.ต.", "พ.ต.อ.", "พ.ต.ท.", "พ.ต.ต.", "ร.ต.อ.", "ร.ต.ท.",
		"ร.ต.ต.", "ด.ต.", "จ.ส.ต.", "ส.ต.อ.", "ส.ต.ท.", "ส.ต.ต.", "ว่าที่.สิบตรี", "นร.ตร.",
	}, nil},
	{OptionMedicalPrefix, "คำนำหน้า", 100, []string{"นพ.", "พญ."}, nil},
	{OptionDepartment, "สังกัด", 200, DefaultDepartments, nil},
	{OptionUnit, "หน่วย", 200, []string{"DOA", "Detective", "Paramedic", "S.W.A.T", "จเรตำรวจ"}, nil},
	// Keep appending here: optionSpecs[2] (department) is addressed by index.
	{OptionGenerationRange, "ช่วงรุ่น", 20, []string{"1-50", "51-100", "101-200", "201+"}, validateGenerationRange},
	{OptionEmploymentStatus, "สถานะปฏิบัติงาน", 50, []string{}, validateEmploymentStatusName},
	{OptionDisciplineLevel, "สถานะวินัย", 20, []string{"ปกติ", "ใบเหลือง", "ใบส้ม", "ใบแดง"}, nil},
}

// builtInEmploymentLabels are the names of the three built-in statuses, as stored and as the forms show them.
var builtInEmploymentLabels = []string{model.EmploymentActive, model.EmploymentSuspended, model.EmploymentDismissed, "รับราชการอยู่"}

// validateEmploymentStatusName refuses the built-in statuses, which can be neither added again nor removed.
func validateEmploymentStatusName(name string) string {
	for _, builtIn := range builtInEmploymentLabels {
		if strings.EqualFold(name, builtIn) {
			return "is a built-in status"
		}
	}
	return ""
}

var generationRangePattern = regexp.MustCompile(`^(\d{1,6})(?:(\+)|-(\d{1,6}))?$`)

// validateGenerationRange accepts the forms the roster filter understands, in canonical spelling:
// "N", "min-max" (max >= min) or "min+", every number at least 1.
func validateGenerationRange(name string) string {
	match := generationRangePattern.FindStringSubmatch(name)
	if match == nil {
		return `must be a generation ("12"), a range ("1-50") or an open range ("201+")`
	}
	minimum, _ := strconv.Atoi(match[1])
	if minimum < 1 {
		return "generations start at 1"
	}
	if match[3] != "" {
		if maximum, _ := strconv.Atoi(match[3]); maximum < minimum {
			return "the maximum must be greater than or equal to the minimum"
		}
	}
	return ""
}

// reservedOptions are the "none" placeholders the forms add themselves.
var reservedOptions = []string{"-", "ไม่ระบุ", "ไม่มี"}

func findOptionSpec(kind string) (optionSpec, bool) {
	for _, spec := range optionSpecs {
		if spec.Kind == kind {
			return spec, true
		}
	}
	return optionSpec{}, false
}

type OptionListView struct {
	Kind     string
	Label    string
	Revision int64
	Items    []model.OptionItem
	Defaults []string
}

// loadOptionList returns the saved list, or the built-in defaults at revision zero.
func (s *AdminService) loadOptionList(ctx context.Context, spec optionSpec) (model.OptionList, error) {
	saved, err := s.options.FindOptionList(ctx, spec.Kind)
	if errors.Is(err, apperror.ErrNotFound) {
		items := make([]model.OptionItem, 0, len(spec.Defaults))
		for _, name := range spec.Defaults {
			items = append(items, model.OptionItem{Name: name})
		}
		return model.OptionList{Kind: spec.Kind, Items: items}, nil
	}
	return saved, err
}

func optionView(spec optionSpec, item model.OptionList) OptionListView {
	items := item.Items
	if items == nil {
		items = []model.OptionItem{}
	}
	return OptionListView{Kind: spec.Kind, Label: spec.Label, Revision: item.Revision, Items: items, Defaults: slices.Clone(spec.Defaults)}
}

func (s *AdminService) ListOptions(ctx context.Context, actor model.User) ([]OptionListView, error) {
	if !s.policy.Allows(ctx, actor.Role, authz.ReadMetadata) {
		return nil, apperror.ErrForbidden
	}
	views := make([]OptionListView, 0, len(optionSpecs))
	for _, spec := range optionSpecs {
		item, err := s.loadOptionList(ctx, spec)
		if err != nil {
			return nil, err
		}
		views = append(views, optionView(spec, item))
	}
	return views, nil
}

// OptionItemChange edits one existing entry, found by Name. A nil NewName keeps the name and a nil Image keeps
// the stored image; an empty Image removes it.
type OptionItemChange struct {
	Name    string
	NewName *string
	Image   *string
	// Ends, when set, changes whether an employment status means the person left service.
	Ends *bool
}

// OptionListChange is a partial update: only the entries that changed travel, not the whole list.
// Removals run first, then updates, then additions (appended). Order, when set, is the complete final order.
type OptionListChange struct {
	Remove []string
	Update []OptionItemChange
	Add    []model.OptionItem
	Order  []string
}

func (c OptionListChange) empty() bool {
	return len(c.Remove) == 0 && len(c.Update) == 0 && len(c.Add) == 0 && len(c.Order) == 0
}

// UpdateOptionList replaces one list with the supplied complete list.
func (s *AdminService) UpdateOptionList(ctx context.Context, actor model.User, kind string, items []model.OptionItem, revision int64) (OptionListView, error) {
	if actor.Role != model.RoleOwner {
		return OptionListView{}, apperror.ErrForbidden
	}
	spec, ok := findOptionSpec(kind)
	if !ok {
		return OptionListView{}, apperror.ErrNotFound
	}
	if items == nil || revision < 0 {
		return OptionListView{}, apperror.ErrInvalid
	}
	cleaned, err := cleanOptionItems(spec, items)
	if err != nil {
		return OptionListView{}, err
	}
	previous, err := s.loadOptionList(ctx, spec)
	if err != nil {
		return OptionListView{}, err
	}
	return s.saveOptionList(ctx, actor, spec, previous, cleaned, revision)
}

// PatchOptionList applies a partial change to the stored list.
func (s *AdminService) PatchOptionList(ctx context.Context, actor model.User, kind string, change OptionListChange, revision int64) (OptionListView, error) {
	if actor.Role != model.RoleOwner {
		return OptionListView{}, apperror.ErrForbidden
	}
	spec, ok := findOptionSpec(kind)
	if !ok {
		return OptionListView{}, apperror.ErrNotFound
	}
	if change.empty() || revision < 0 {
		return OptionListView{}, apperror.ErrInvalid
	}
	previous, err := s.loadOptionList(ctx, spec)
	if err != nil {
		return OptionListView{}, err
	}
	if previous.Revision != revision {
		return OptionListView{}, apperror.ErrConflict
	}
	next, err := applyOptionChange(previous.Items, change)
	if err != nil {
		return OptionListView{}, err
	}
	cleaned, err := cleanOptionItems(spec, next)
	if err != nil {
		return OptionListView{}, err
	}
	return s.saveOptionList(ctx, actor, spec, previous, cleaned, revision)
}

func (s *AdminService) saveOptionList(ctx context.Context, actor model.User, spec optionSpec, previous model.OptionList, cleaned []model.OptionItem, revision int64) (OptionListView, error) {
	if previous.Revision != revision {
		return OptionListView{}, apperror.ErrConflict
	}
	if slices.Equal(previous.Items, cleaned) {
		return optionView(spec, previous), nil
	}
	if spec.Kind == OptionEmploymentStatus {
		if err := s.ensureStatusesUnused(ctx, previous.Items, cleaned); err != nil {
			return OptionListView{}, err
		}
	}
	now := s.now().UTC()
	item := model.OptionList{Kind: spec.Kind, Items: cleaned, Revision: revision + 1, UpdatedAt: now}
	audit, err := newAudit(actor, "options.changed", "option_list", spec.Kind, optionChangeDescription(spec, previous.Items, cleaned), now)
	if err != nil {
		return OptionListView{}, err
	}
	if err := s.options.SaveOptionListWithAudit(ctx, item, revision, audit); err != nil {
		return OptionListView{}, err
	}
	return optionView(spec, item), nil
}

// applyOptionChange returns the list after the change, without validating names (cleanOptionItems does that).
func applyOptionChange(current []model.OptionItem, change OptionListChange) ([]model.OptionItem, error) {
	items := slices.Clone(current)
	validation := &apperror.ValidationError{}
	find := func(name string) int {
		name = strings.ToLower(strings.TrimSpace(name))
		return slices.IndexFunc(items, func(item model.OptionItem) bool { return strings.ToLower(item.Name) == name })
	}
	for i, name := range change.Remove {
		index := find(name)
		if index < 0 {
			validation.Add(fmt.Sprintf("remove[%d]", i), "is not in the list")
			continue
		}
		items = slices.Delete(items, index, index+1)
	}
	// Updates are matched against the names as they are now, before any of them is applied, so renames
	// such as A->B together with B->A resolve correctly.
	targets := make([]int, len(change.Update))
	claimed := map[int]struct{}{}
	for i, edit := range change.Update {
		index := find(edit.Name)
		if _, twice := claimed[index]; index >= 0 && twice {
			validation.Add(fmt.Sprintf("update[%d].name", i), "is listed more than once")
			index = -1
		} else if index < 0 {
			validation.Add(fmt.Sprintf("update[%d].name", i), "is not in the list")
		}
		claimed[index] = struct{}{}
		targets[i] = index
	}
	for i, edit := range change.Update {
		index := targets[i]
		if index < 0 {
			continue
		}
		if edit.NewName != nil {
			items[index].Name = *edit.NewName
		}
		if edit.Image != nil {
			items[index].Image = *edit.Image
		}
		if edit.Ends != nil {
			items[index].Ends = *edit.Ends
		}
	}
	items = append(items, change.Add...)
	if len(change.Order) > 0 && validation.OrNil() == nil {
		if len(change.Order) != len(items) {
			validation.Add("order", "must list every entry exactly once")
		} else {
			ordered := make([]model.OptionItem, 0, len(items))
			for i, name := range change.Order {
				index := find(name)
				if index < 0 || slices.ContainsFunc(ordered, func(item model.OptionItem) bool { return item.Name == items[index].Name }) {
					validation.Add(fmt.Sprintf("order[%d]", i), "must name each entry exactly once")
					break
				}
				ordered = append(ordered, items[index])
			}
			items = ordered
		}
	}
	if err := validation.OrNil(); err != nil {
		return nil, err
	}
	return items, nil
}

func cleanOptionItems(spec optionSpec, items []model.OptionItem) ([]model.OptionItem, error) {
	if len(items) > maxOptionItems {
		return nil, &apperror.ValidationError{Details: []apperror.FieldError{{Field: "items", Message: fmt.Sprintf("must contain at most %d entries", maxOptionItems)}}}
	}
	validation := &apperror.ValidationError{}
	cleaned := make([]model.OptionItem, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for i, raw := range items {
		field := fmt.Sprintf("items[%d]", i)
		name, err := trimLimited(raw.Name, spec.MaxLength)
		switch {
		case err != nil || name == "":
			validation.Add(field+".name", fmt.Sprintf("is required and must not exceed %d characters", spec.MaxLength))
			continue
		case slices.Contains(reservedOptions, name):
			validation.Add(field+".name", "is reserved for the empty choice")
			continue
		}
		if spec.Validate != nil {
			if message := spec.Validate(name); message != "" {
				validation.Add(field+".name", message)
				continue
			}
		}
		key := strings.ToLower(name)
		if _, dup := seen[key]; dup {
			validation.Add(field+".name", "must be unique")
			continue
		}
		seen[key] = struct{}{}
		image := strings.TrimSpace(raw.Image)
		if spec.Kind == OptionDisciplineLevel {
			image = "" // level names carry no images: the cards' colours are fixed by their meaning
		}
		if image != "" {
			if message := checkOptionImage(image); message != "" {
				validation.Add(field+".image", message)
				continue
			}
		}
		cleaned = append(cleaned, model.OptionItem{Name: name, Image: image, Ends: raw.Ends && spec.Kind == OptionEmploymentStatus})
	}
	if err := validation.OrNil(); err != nil {
		return nil, err
	}
	if spec.Kind == OptionDisciplineLevel && len(cleaned) != disciplineLevelCount {
		return nil, &apperror.ValidationError{Details: []apperror.FieldError{{Field: "items", Message: fmt.Sprintf("must name exactly %d discipline levels (0, 1, 2 and 3 or more cards) in that order", disciplineLevelCount)}}}
	}
	return cleaned, nil
}

// checkOptionImage accepts only small raster data URLs whose bytes match the declared type.
// SVG is refused because it can carry script.
func checkOptionImage(dataURL string) string {
	const marker = ";base64,"
	cut := strings.Index(dataURL, marker)
	if !strings.HasPrefix(dataURL, "data:image/") || cut < 0 {
		return "must be a PNG, WebP or JPEG data URL"
	}
	mime := dataURL[len("data:"):cut]
	raw, err := base64.StdEncoding.DecodeString(dataURL[cut+len(marker):])
	if err != nil {
		return "is not valid base64"
	}
	if len(raw) == 0 || len(raw) > maxOptionImageBytes {
		return fmt.Sprintf("must be between 1 byte and %d KB", maxOptionImageBytes>>10)
	}
	var ok bool
	switch mime {
	case "image/png":
		ok = bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n"))
	case "image/jpeg":
		ok = bytes.HasPrefix(raw, []byte{0xFF, 0xD8, 0xFF})
	case "image/webp":
		ok = len(raw) > 12 && bytes.HasPrefix(raw, []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP"))
	default:
		return "must be a PNG, WebP or JPEG data URL"
	}
	if !ok {
		return "does not match its declared image type"
	}
	return ""
}

func optionChangeDescription(spec optionSpec, before, after []model.OptionItem) string {
	old := make(map[string]model.OptionItem, len(before))
	for _, item := range before {
		old[item.Name] = item
	}
	kept := make(map[string]struct{}, len(after))
	var added, removed, images, retyped []string
	for _, item := range after {
		kept[item.Name] = struct{}{}
		previous, existed := old[item.Name]
		switch {
		case !existed:
			added = append(added, item.Name)
		case previous.Image != item.Image:
			images = append(images, item.Name)
		case previous.Ends != item.Ends:
			retyped = append(retyped, item.Name)
		}
	}
	for _, item := range before {
		if _, ok := kept[item.Name]; !ok {
			removed = append(removed, item.Name)
		}
	}
	parts := []string{}
	if len(added) > 0 {
		parts = append(parts, "เพิ่ม "+strings.Join(added, ", "))
	}
	if len(removed) > 0 {
		parts = append(parts, "ลบ "+strings.Join(removed, ", "))
	}
	if len(images) > 0 {
		parts = append(parts, "เปลี่ยนรูป "+strings.Join(images, ", "))
	}
	if len(retyped) > 0 {
		parts = append(parts, "เปลี่ยนชนิด "+strings.Join(retyped, ", "))
	}
	if len(parts) == 0 {
		parts = append(parts, "จัดลำดับใหม่")
	}
	return shortText(fmt.Sprintf("ปรับตัวเลือก%s (%s)", spec.Label, strings.Join(parts, "; ")), 500)
}
