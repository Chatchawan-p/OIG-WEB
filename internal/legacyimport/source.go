// Package legacyimport converts the CSV export of the legacy Google Sheet into documents for
// the REST API's MongoDB collections. It performs no I/O against MongoDB itself.
package legacyimport

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Row is one CSV record keyed by its header names.
type Row map[string]string

// Source holds the raw rows of every legacy sheet.
type Source struct {
	Users         []Row
	Members       []Row
	NameHistory   []Row
	PenaltyTypes  []Row
	Penalties     []Row
	Rules         []Row
	Announcements []Row
	AuditLogs     []Row
}

// LoadSource reads the eight sheet exports from dir. File names end with " - <Sheet>.csv",
// as produced by Google Sheets "Download as CSV".
func LoadSource(dir string) (Source, error) {
	read := func(sheet string) ([]Row, error) { return readSheet(dir, sheet) }
	var (
		src Source
		err error
	)
	for _, load := range []struct {
		sheet string
		dst   *[]Row
	}{
		{"Users", &src.Users}, {"PoliceMembers", &src.Members}, {"NameHistory", &src.NameHistory},
		{"PenaltyTypes", &src.PenaltyTypes}, {"Penalties", &src.Penalties}, {"PenaltyCatalog", &src.Rules},
		{"Announcements", &src.Announcements}, {"AuditLogs", &src.AuditLogs},
	} {
		if *load.dst, err = read(load.sheet); err != nil {
			return Source{}, err
		}
	}
	return src, nil
}

func readSheet(dir, sheet string) ([]Row, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read directory: %w", err)
	}
	suffix := " - " + sheet + ".csv"
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), suffix) {
			return parseCSVFile(filepath.Join(dir, entry.Name()))
		}
	}
	return nil, fmt.Errorf("sheet %q not found in %s (expected a file ending %q)", sheet, dir, suffix)
}

func parseCSVFile(path string) ([]Row, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", filepath.Base(path), err)
	}
	if len(records) == 0 {
		return nil, nil
	}
	header := records[0]
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\xef\xbb\xbf")
	}
	rows := make([]Row, 0, len(records)-1)
	for _, record := range records[1:] {
		row := Row{}
		empty := true
		for i, name := range header {
			value := ""
			if i < len(record) {
				value = record[i]
			}
			if strings.TrimSpace(value) != "" {
				empty = false
			}
			row[strings.TrimSpace(name)] = value
		}
		if !empty {
			rows = append(rows, row)
		}
	}
	return rows, nil
}
