package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository"
)

// optionFinder is the part of the option repository the member and penalty services need.
type optionFinder interface {
	FindOptionList(context.Context, string) (model.OptionList, error)
}

// employmentExtras returns the extra statuses the Owner added, or none when the list was never saved.
func employmentExtras(ctx context.Context, finder optionFinder) ([]model.OptionItem, error) {
	list, err := finder.FindOptionList(ctx, OptionEmploymentStatus)
	if errors.Is(err, apperror.ErrNotFound) {
		return nil, nil
	}
	return list.Items, err
}

func findEmploymentExtra(extras []model.OptionItem, status string) (model.OptionItem, bool) {
	index := slices.IndexFunc(extras, func(item model.OptionItem) bool { return item.Name == status })
	if index < 0 {
		return model.OptionItem{}, false
	}
	return extras[index], true
}

// employmentStatusError is nil when the status is one of the built-in three or an extra the Owner added.
func employmentStatusError(ctx context.Context, finder optionFinder, status string) error {
	switch status {
	case model.EmploymentActive, model.EmploymentSuspended, model.EmploymentDismissed:
		return nil
	}
	extras, err := employmentExtras(ctx, finder)
	if err != nil {
		return err
	}
	if _, ok := findEmploymentExtra(extras, status); ok {
		return nil
	}
	return &apperror.ValidationError{Details: []apperror.FieldError{{Field: "employmentStatus", Message: employmentStatusMessage}}}
}

// worksLikeActive reports whether a status means the person is still working, so a penalty that orders a
// suspension applies to them: the built-in รับราชการ and every extra not marked as having left service.
func worksLikeActive(ctx context.Context, finder optionFinder, status string) (bool, error) {
	if status == model.EmploymentActive {
		return true, nil
	}
	switch status {
	case model.EmploymentSuspended, model.EmploymentDismissed:
		return false, nil
	}
	extras, err := employmentExtras(ctx, finder)
	if err != nil {
		return false, err
	}
	extra, ok := findEmploymentExtra(extras, status)
	return ok && !extra.Ends, nil
}

// ensureStatusesUnused refuses to drop or rename an extra status that members still have. The members keep
// the old text, so the Owner first moves them to another status.
func (s *AdminService) ensureStatusesUnused(ctx context.Context, before, after []model.OptionItem) error {
	validation := &apperror.ValidationError{}
	for i, item := range before {
		if slices.ContainsFunc(after, func(next model.OptionItem) bool { return next.Name == item.Name }) {
			continue
		}
		_, total, err := s.members.ListMembers(ctx, repository.MemberFilter{EmploymentStatus: item.Name, Page: repository.Page{Number: 1, Limit: 1}})
		if err != nil {
			return err
		}
		if total > 0 {
			validation.Add(fmt.Sprintf("items[%d].name", i), fmt.Sprintf("status %q is still used by %d member(s); move them to another status first", strings.TrimSpace(item.Name), total))
		}
	}
	return validation.OrNil()
}
