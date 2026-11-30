// Command import-legacy loads the CSV export of the legacy Google Sheet into MongoDB.
//
// It runs as a dry run unless -confirm is given, only targets development or test
// environments, never overwrites existing documents, and is safe to run again.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/oig-police/oig-web/internal/apperror"
	"github.com/oig-police/oig-web/internal/config"
	"github.com/oig-police/oig-web/internal/database/mongodb"
	"github.com/oig-police/oig-web/internal/legacyimport"
	"github.com/oig-police/oig-web/internal/model"
	"github.com/oig-police/oig-web/internal/repository"
	repositorymongo "github.com/oig-police/oig-web/internal/repository/mongo"
)

func main() {
	var (
		dir     string
		confirm bool
		envFile string
	)
	flag.StringVar(&dir, "dir", "", "Directory holding the exported legacy CSV files (required)")
	flag.BoolVar(&confirm, "confirm", false, "Write to the database. Without it the command only reports what it would do")
	flag.StringVar(&envFile, "env-file", ".env.local,.env", "Comma-separated env files to load in order")
	flag.Parse()
	if dir == "" {
		fail("-dir is required")
	}

	_ = config.LoadEnvFiles(strings.Split(envFile, ",")...)
	cfg, err := config.Load()
	if err != nil {
		fail("configuration error: %v", err)
	}
	if cfg.AppEnv != "development" && cfg.AppEnv != "test" {
		fail("security error: legacy import is forbidden in the %q environment", cfg.AppEnv)
	}

	src, err := legacyimport.LoadSource(dir)
	if err != nil {
		fail("%v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	db, err := mongodb.Connect(ctx, cfg.MongoURI, cfg.MongoDatabase)
	if err != nil {
		fail("MongoDB connection failed: %v", err)
	}
	defer func() { _ = db.Disconnect(context.Background()) }()
	store := repositorymongo.New(db)
	fmt.Printf("Target database: %s\n", cfg.MongoDatabase)

	existing, err := loadExisting(ctx, store, src)
	if err != nil {
		fail("reading existing data: %v", err)
	}
	plan, err := legacyimport.Build(src, existing, time.Now().UTC())
	if err != nil {
		fail("%v", err)
	}
	printPlan(plan, existing)

	if !confirm {
		fmt.Println("\nDRY RUN: nothing was written. Re-run with -confirm to import.")
		return
	}

	if err := db.EnsureIndexes(ctx); err != nil {
		fail("ensuring indexes failed: %v", err)
	}
	result, err := store.ImportLegacy(ctx, plan.Bundle)
	printResult(result)
	if err != nil {
		fail("import stopped: %v (safe to re-run; finished parts are skipped)", err)
	}
	verify(ctx, store, plan)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func loadExisting(ctx context.Context, store *repositorymongo.Store, src legacyimport.Source) (legacyimport.Existing, error) {
	existing := legacyimport.Existing{
		UsersByDiscord: map[string]model.User{}, MembersByPoliceID: map[string]model.PoliceMember{}, TypesByName: map[string]model.PenaltyType{},
	}
	discordIDs := map[string]bool{}
	for _, row := range src.Users {
		discordIDs[strings.TrimSpace(row["Discord_ID"])] = true
	}
	for _, row := range src.AuditLogs {
		discordIDs[strings.TrimSpace(row["Punisher_Discord_ID"])] = true
	}
	for _, row := range src.Penalties {
		discordIDs[strings.TrimSpace(row["Punisher_Discord_ID"])] = true
	}
	for id := range discordIDs {
		if id == "" {
			continue
		}
		user, err := store.FindUserByDiscordID(ctx, id)
		if err == nil {
			existing.UsersByDiscord[id] = user
		} else if !errors.Is(err, apperror.ErrNotFound) {
			return existing, err
		}
	}
	types, err := store.ListPenaltyTypes(ctx)
	if err != nil {
		return existing, err
	}
	for _, item := range types {
		existing.TypesByName[item.Name] = item
	}
	for page := 1; ; page++ {
		members, total, err := store.ListMembers(ctx, repository.MemberFilter{Page: repository.Page{Number: page, Limit: 500}})
		if err != nil {
			return existing, err
		}
		for _, member := range members {
			existing.MembersByPoliceID[member.PoliceID] = member
		}
		if len(members) == 0 || int64(page*500) >= total {
			break
		}
	}
	return existing, nil
}

func printPlan(plan legacyimport.Plan, existing legacyimport.Existing) {
	b := plan.Bundle
	fmt.Println("\nConverted from CSV (documents already present are skipped on import):")
	rows := []struct {
		label string
		count int
		note  string
	}{
		{"users", len(b.Users), ""},
		{"members", len(b.Members), fmt.Sprintf("%d police IDs already in the database", len(existing.MembersByPoliceID))},
		{"name history", len(b.NameHistory), ""},
		{"penalty types", len(b.PenaltyTypes), fmt.Sprintf("%d names already in the database are reused", len(existing.TypesByName))},
		{"penalties", len(b.Penalties), ""},
		{"penalty rules", len(b.Rules), ""},
		{"announcements", len(b.Announcements), ""},
		{"audit logs", len(b.Audits), "includes 1 import summary"},
	}
	for _, row := range rows {
		fmt.Printf("  %-14s %5d  %s\n", row.label, row.count, row.note)
	}
	if len(plan.Warnings) > 0 {
		fmt.Printf("\nWarnings (%d):\n", len(plan.Warnings))
		for _, w := range plan.Warnings {
			fmt.Println("  -", w)
		}
	}
}

func printResult(result repository.LegacyResult) {
	fmt.Println("\nImport result:")
	names := make([]string, 0, len(result))
	for name := range result {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Printf("  %-14s inserted %5d  skipped (already present) %5d\n", name, result[name].Inserted, result[name].Skipped)
	}
}

// verify compares the API's recalculated counts with the legacy sheet's own tallies.
func verify(ctx context.Context, store *repositorymongo.Store, plan legacyimport.Plan) {
	mismatches := []string{}
	checked := 0
	for page := 1; ; page++ {
		members, total, err := store.ListMembers(ctx, repository.MemberFilter{Page: repository.Page{Number: page, Limit: 500}})
		if err != nil {
			fmt.Println("\nVerification skipped:", err)
			return
		}
		for _, member := range members {
			want, ok := plan.Expected[member.PoliceID]
			if !ok {
				continue
			}
			checked++
			if member.PenaltyCount != want.Yellow || member.TotalPenalties != want.Total {
				mismatches = append(mismatches, fmt.Sprintf("%s: yellow %d (sheet %d), total %d (sheet %d)", member.PoliceID, member.PenaltyCount, want.Yellow, member.TotalPenalties, want.Total))
			}
		}
		if len(members) == 0 || int64(page*500) >= total {
			break
		}
	}
	fmt.Printf("\nVerification: %d members checked against the sheet's penalty tallies; %d differ.\n", checked, len(mismatches))
	for _, line := range mismatches {
		fmt.Println("  -", line)
	}
}
