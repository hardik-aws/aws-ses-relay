package main

import (
	"strings"
	"testing"
)

func TestVersionString(t *testing.T) {
	tests := []struct {
		name         string
		version      string
		commit       string
		date         string
		wantContains []string
	}{
		{
			name:         "full release metadata",
			version:      "1.0.0",
			commit:       "abc1234",
			date:         "2026-07-15T00:00:00Z",
			wantContains: []string{"aws-ses-relay", "1.0.0", "abc1234", "2026-07-15T00:00:00Z"},
		},
		{
			name:         "dev build defaults",
			version:      "dev",
			commit:       "none",
			date:         "unknown",
			wantContains: []string{"aws-ses-relay", "dev", "none", "unknown"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := versionString(tt.version, tt.commit, tt.date)
			for _, w := range tt.wantContains {
				if !strings.Contains(got, w) {
					t.Errorf("versionString(%q,%q,%q) = %q, missing %q", tt.version, tt.commit, tt.date, got, w)
				}
			}
			if strings.HasSuffix(got, "\n") {
				t.Errorf("versionString should not end with newline, got %q", got)
			}
		})
	}
}
