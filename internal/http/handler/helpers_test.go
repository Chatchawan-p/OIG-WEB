package handler

import "testing"

func TestParseGenerationRange(t *testing.T) {
	intPtr := func(v int) *int { return &v }
	tests := []struct {
		in       string
		min, max *int
		wantErr  bool
	}{
		{in: ""},
		{in: "67", min: intPtr(67), max: intPtr(67)},
		{in: "51-100", min: intPtr(51), max: intPtr(100)},
		{in: "101+", min: intPtr(101)},
		{in: " 101+ ", min: intPtr(101)},
		{in: "100-50", wantErr: true},
		{in: "+", wantErr: true},
		{in: "0+", wantErr: true},
		{in: "a+", wantErr: true},
		{in: "1-2-3", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			min, max, err := parseGenerationRange(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if (min == nil) != (tt.min == nil) || (min != nil && *min != *tt.min) || (max == nil) != (tt.max == nil) || (max != nil && *max != *tt.max) {
				t.Fatalf("range = %v..%v, want %v..%v", min, max, tt.min, tt.max)
			}
		})
	}
}
