package repository

import (
	"regexp"
	"testing"
)

func TestUnitPatternMatchesLegacySpellings(t *testing.T) {
	cases := []struct {
		filter, unit string
		want         bool
	}{
		{"DOA", "D.O.A", true},
		{"DOA", "d.o.a.", true},
		{"DOA", "DOA", true},
		{"DOA", "SWAT, D.O.A", true},
		{"DOA", "PARADOA", false},
		{"S.W.A.T", "SWAT", true},
		{"S.W.A.T", "-", false},
		{"จเรตำรวจ", "ผู้บัญชาการตำรวจ", false},
		{"จเรตำรวจ", "จเรตำรวจ / DOA", true},
		{"Detective", "Detective Bureau", false},
	}
	for _, tt := range cases {
		got := regexp.MustCompile(UnitPattern(tt.filter)).MatchString(tt.unit)
		if got != tt.want {
			t.Errorf("filter %q vs unit %q = %v, want %v", tt.filter, tt.unit, got, tt.want)
		}
	}
	if UnitPattern(" . ") != "" || UnitPattern("") != "" {
		t.Fatal("blank filters must not produce a pattern")
	}
}
