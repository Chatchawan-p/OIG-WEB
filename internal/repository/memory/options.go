package memory

import (
	"context"
	"slices"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/model"
)

func (s *Store) FindOptionList(_ context.Context, kind string) (model.OptionList, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.optionLists[kind]
	if !ok {
		return model.OptionList{}, apperror.ErrNotFound
	}
	item.Items = slices.Clone(item.Items)
	return item, nil
}

func (s *Store) SaveOptionListWithAudit(_ context.Context, item model.OptionList, revision int64, audit model.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.optionLists[item.Kind].Revision != revision {
		return apperror.ErrConflict
	}
	if s.optionLists == nil {
		s.optionLists = make(map[string]model.OptionList)
	}
	item.Items = slices.Clone(item.Items)
	s.optionLists[item.Kind] = item
	s.Audits = append(s.Audits, audit)
	return nil
}
