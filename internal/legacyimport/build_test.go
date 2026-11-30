package legacyimport

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/oig-police/oig-web/internal/model"
)

var testNow = time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

func TestParseActions(t *testing.T) {
	cases := []struct {
		raw   string
		names []string
		fine  int64
	}{
		{"ใบแดง", []string{"ใบแดง"}, 0},
		{"ใบเหลือง, ริบทรัพย์ทั้งหมด", []string{"ใบเหลือง", "ริบทรัพย์ทั้งหมด"}, 0},
		{"เปรียบเทียบปรับ ($5,000,000)", []string{"เปรียบเทียบปรับ"}, 5000000},
		{"ทำเอกสาร, รับโทษทางอาญา, เปรียบเทียบปรับ ($1,000,000)", []string{"ทำเอกสาร", "รับโทษทางอาญา", "เปรียบเทียบปรับ"}, 1000000},
		{"ใบเหลือง + เปรียบเทียบปรับ ($10,000,003) + อื่นๆ โปรดระบุในรายละเอียด", []string{"ใบเหลือง", "เปรียบเทียบปรับ", "อื่นๆ โปรดระบุในรายละเอียด"}, 10000003},
	}
	for _, c := range cases {
		names, fine, _ := parseActions(c.raw)
		if !reflect.DeepEqual(names, c.names) {
			t.Errorf("%q: names = %v, want %v", c.raw, names, c.names)
		}
		if (c.fine == 0) != (fine == nil) || (fine != nil && *fine != c.fine) {
			t.Errorf("%q: fine = %v, want %d", c.raw, fine, c.fine)
		}
	}
}

func TestParseTimeUsesBangkok(t *testing.T) {
	got, err := parseTime("7/10/2026, 9:08:56")
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 10, 7, 2, 8, 56, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func sampleSource() Source {
	return Source{
		Users:        []Row{{"Discord_ID": "187550108521332736", "Name": "Owner One", "Role": "Owner"}, {"Discord_ID": "bad", "Name": "Broken", "Role": "Admin"}},
		Members:      []Row{{"Generation": "67", "Police_ID": "6701", "Full_Name": "Eric Bishop", "Yellow_Card_Status": "1", "Employment_Status": "รับราชการ", "Department": "-", "Unit": "-", "TotalPenalties": "2"}, {"Generation": "67", "Police_ID": "6702", "Full_Name": "Peter Ked", "Employment_Status": "พักราชการ", "Department": "นครบาล", "Unit": "D.O.A"}},
		NameHistory:  []Row{{"Police_ID": "6701", "Old_Name": "A", "New_Name": "Eric Bishop", "Generation_Changed": "67", "Date_Changed": "7/10/2026, 9:08:56"}},
		PenaltyTypes: []Row{{"TypeID": "4", "TypeName": "ใบเหลือง"}, {"TypeID": "PT1", "TypeName": "เปรียบเทียบปรับ"}},
		Penalties: []Row{
			{"Police_ID": "6701", "ActionType": "ใบเหลือง + เปรียบเทียบปรับ ($10,000,000)", "Type": "ถาวร", "Reason": "r1", "Image_Drive_URL": "https://example.com/a.png", "Start_Date": "25/10/2026, 18:56:02", "Expiry_Date": "อภัยโทษ (-)", "Punisher_Discord_ID": "187550108521332736"},
			{"Police_ID": "6701", "ActionType": "ใบเหลือง", "Type": "ถาวร", "Reason": "r2", "Image_Drive_URL": "http://insecure.example/a.png", "Start_Date": "26/10/2026, 18:56:02", "Expiry_Date": "ถาวร", "Punisher_Discord_ID": "187550108521332736"},
			{"Police_ID": "9999", "ActionType": "ใบเหลือง", "Type": "ถาวร", "Start_Date": "26/10/2026, 18:56:02", "Expiry_Date": "ถาวร"},
			{"Police_ID": "6702", "ActionType": "ไม่มีประเภทนี้", "Type": "ถาวร", "Start_Date": "26/10/2026, 18:56:02", "Expiry_Date": "ถาวร"},
		},
		Rules:         []Row{{"RuleID": "R1", "RuleName": "แต่งกายผิดระเบียบ", "Category": "การแต่งกาย", "Fine": "1000000", "Jail": "0", "Description": "d"}},
		Announcements: []Row{{"ID": "ANN_1", "Title": "t", "Content": "c", "ImageUrls": "https://x/1,https://x/2", "AuthorName": "Owner One", "AuthorRole": "Owner", "CreatedAt": "29/10/2026, 9:32:30"}},
		AuditLogs: []Row{
			{"Timestamp": "7/10/2026, 9:08:57", "Punisher_Discord_ID": "187550108521332736", "Action": "UPDATE_NAME", "Details": "เปลี่ยนชื่อ 6701 จาก A เป็น Eric Bishop"},
			{"Timestamp": "25/10/2026, 18:57:00", "Punisher_Discord_ID": "187550108521332736", "Action": "PARDON_PENALTY", "Details": "อภัยโทษ 6701 (ใบเหลือง + เปรียบเทียบปรับ ($10,000,000)) เหตุผล: -"},
		},
	}
}

func TestBuildConvertsSheets(t *testing.T) {
	plan, err := Build(sampleSource(), Existing{}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	b := plan.Bundle
	if len(b.Users) != 1 || len(b.Members) != 2 || len(b.PenaltyTypes) != 2 || len(b.Penalties) != 2 || len(b.Rules) != 1 || len(b.Announcements) != 1 {
		t.Fatalf("unexpected counts: users=%d members=%d types=%d penalties=%d rules=%d announcements=%d", len(b.Users), len(b.Members), len(b.PenaltyTypes), len(b.Penalties), len(b.Rules), len(b.Announcements))
	}
	if b.Members[0].Department != "" || b.Members[1].Department != "นครบาล" {
		t.Fatalf("department dash must become empty: %+v", b.Members)
	}
	owner := b.Users[0].UserID
	if plan.Expected["6701"] != (Expected{Yellow: 1, Total: 2}) {
		t.Fatalf("expected tallies not recorded: %+v", plan.Expected)
	}

	pardoned := b.Penalties[0]
	if pardoned.PardonedAt == nil || pardoned.PardonedBy != owner || pardoned.PardonReason != "" {
		t.Fatalf("pardon must be joined from the audit entry: %+v", pardoned)
	}
	if want := time.Date(2026, 10, 25, 11, 57, 0, 0, time.UTC); !pardoned.PardonedAt.Equal(want) {
		t.Fatalf("pardoned at %v, want %v", pardoned.PardonedAt, want)
	}
	if pardoned.FineAmount == nil || *pardoned.FineAmount != 10000000 || pardoned.CreatedBy != owner || pardoned.LegacyEvidenceURL != "https://example.com/a.png" {
		t.Fatalf("penalty fields wrong: %+v", pardoned)
	}
	if b.Penalties[1].LegacyEvidenceURL != "" {
		t.Fatal("non-https evidence links must not be imported")
	}
	if b.NameHistory[0].ChangedBy != owner {
		t.Fatalf("name history actor not joined from audit: %q", b.NameHistory[0].ChangedBy)
	}
	if b.Announcements[0].AuthorID != owner || len(b.Announcements[0].ImageURLs) != 2 {
		t.Fatalf("announcement wrong: %+v", b.Announcements[0])
	}

	joined := strings.Join(plan.Warnings, "\n")
	for _, want := range []string{"invalid Discord ID", "unknown police ID \"9999\"", "does not exist"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing warning containing %q in:\n%s", want, joined)
		}
	}
}

func TestBuildMapsRenamedPenaltyType(t *testing.T) {
	src := sampleSource()
	src.PenaltyTypes = append(src.PenaltyTypes, Row{"TypeID": "PT2", "TypeName": "ทำงานเอกสาร"})
	src.Penalties = []Row{{"Police_ID": "6701", "ActionType": "ทำเอกสาร, เปรียบเทียบปรับ ($1,000,000)", "Type": "ถาวร", "Start_Date": "17/10/2026, 22:44:45", "Expiry_Date": "ถาวร"}}
	plan, err := Build(src, Existing{}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Bundle.Penalties) != 1 {
		t.Fatalf("penalty with the old type spelling must be kept; warnings: %v", plan.Warnings)
	}
	if got := plan.Bundle.Penalties[0].PenaltyTypeNames; !reflect.DeepEqual(got, []string{"ทำงานเอกสาร", "เปรียบเทียบปรับ"}) {
		t.Fatalf("names = %v", got)
	}
}

func TestBuildIsDeterministic(t *testing.T) {
	first, _ := Build(sampleSource(), Existing{}, testNow)
	second, _ := Build(sampleSource(), Existing{}, testNow.Add(time.Hour))
	ids := func(p Plan) []string {
		var out []string
		for _, m := range p.Bundle.Members {
			out = append(out, m.MemberID)
		}
		for _, pen := range p.Bundle.Penalties {
			out = append(out, pen.PenaltyID)
		}
		for _, a := range p.Bundle.Audits {
			out = append(out, a.AuditID)
		}
		return out
	}
	if !reflect.DeepEqual(ids(first), ids(second)) {
		t.Fatal("IDs must not depend on the import time")
	}
}

func TestBuildAttachesToExistingRecords(t *testing.T) {
	existing := Existing{
		MembersByPoliceID: map[string]model.PoliceMember{"6701": {MemberID: "mem_existing", PoliceID: "6701", Generation: 67}},
		TypesByName:       map[string]model.PenaltyType{"ใบเหลือง": {TypeID: "pty_existing", Name: "ใบเหลือง"}},
	}
	plan, err := Build(sampleSource(), existing, testNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, penalty := range plan.Bundle.Penalties {
		if penalty.MemberID != "mem_existing" {
			t.Fatalf("penalty must attach to the existing member, got %q", penalty.MemberID)
		}
	}
	if plan.Bundle.Penalties[1].PenaltyTypeIDs[0] != "pty_existing" {
		t.Fatalf("penalty must reuse the existing type, got %v", plan.Bundle.Penalties[1].PenaltyTypeIDs)
	}
	for _, typ := range plan.Bundle.PenaltyTypes {
		if typ.Name == "ใบเหลือง" {
			t.Fatal("an existing type must not be imported again")
		}
	}
}

func TestLoadSourceFindsSheetsBySuffix(t *testing.T) {
	dir := t.TempDir()
	for _, sheet := range []string{"Users", "PoliceMembers", "NameHistory", "PenaltyTypes", "Penalties", "PenaltyCatalog", "Announcements", "AuditLogs"} {
		content := "\xef\xbb\xbfA,B\n1,2\n"
		if err := os.WriteFile(filepath.Join(dir, "export (x) - "+sheet+".csv"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	src, err := LoadSource(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(src.Users) != 1 || src.Users[0]["A"] != "1" {
		t.Fatalf("BOM or header handling wrong: %+v", src.Users)
	}
	if _, err := LoadSource(t.TempDir()); err == nil {
		t.Fatal("a missing sheet must be reported")
	}
}
