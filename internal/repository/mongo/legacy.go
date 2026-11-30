package mongo

import (
	"context"
	"errors"
	"fmt"

	"github.com/oig-police/oig-web/internal/repository"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const legacyInsertChunk = 500

var _ repository.LegacyImportRepository = (*Store)(nil)

// ImportLegacy loads a legacy bundle with unordered inserts so one duplicate never blocks the
// rest. Duplicates (any unique key) are skipped and reported; existing documents are never
// modified. Derived member penalty counts are recalculated at the end.
func (s *Store) ImportLegacy(ctx context.Context, bundle repository.LegacyBundle) (repository.LegacyResult, error) {
	result := repository.LegacyResult{}
	steps := []struct {
		name string
		col  *mongo.Collection
		docs []any
	}{
		{"users", s.users(), toAny(bundle.Users)},
		{"penalty_types", s.penaltyTypes(), toAny(bundle.PenaltyTypes)},
		{"members", s.members(), toAny(bundle.Members)},
		{"name_history", s.history(), toAny(bundle.NameHistory)},
		{"penalties", s.penalties(), toAny(bundle.Penalties)},
		{"rules", s.catalog(), toAny(bundle.Rules)},
		{"announcements", s.announcements(), toAny(bundle.Announcements)},
		{"audit_logs", s.audits(), toAny(bundle.Audits)},
	}
	for _, step := range steps {
		inserted, skipped, err := insertSkippingDuplicates(ctx, step.col, step.docs)
		result[step.name] = repository.LegacyCount{Inserted: inserted, Skipped: skipped}
		if err != nil {
			return result, fmt.Errorf("import %s: %w", step.name, err)
		}
	}
	if err := s.RecalculateAllPenaltyCounts(ctx, bundle.ImportedAt); err != nil {
		return result, fmt.Errorf("recalculate penalty counts: %w", err)
	}
	return result, nil
}

func toAny[T any](items []T) []any {
	docs := make([]any, len(items))
	for i := range items {
		docs[i] = items[i]
	}
	return docs
}

func insertSkippingDuplicates(ctx context.Context, col *mongo.Collection, docs []any) (inserted, skipped int, err error) {
	for start := 0; start < len(docs); start += legacyInsertChunk {
		end := min(start+legacyInsertChunk, len(docs))
		chunk := docs[start:end]
		_, insertErr := col.InsertMany(ctx, chunk, options.InsertMany().SetOrdered(false))
		duplicates := 0
		if insertErr != nil {
			var bulk mongo.BulkWriteException
			if !errors.As(insertErr, &bulk) || bulk.WriteConcernError != nil {
				return inserted, skipped, insertErr
			}
			for _, writeErr := range bulk.WriteErrors {
				if writeErr.Code != 11000 {
					return inserted, skipped, insertErr
				}
				duplicates++
			}
		}
		inserted += len(chunk) - duplicates
		skipped += duplicates
	}
	return inserted, skipped, nil
}
