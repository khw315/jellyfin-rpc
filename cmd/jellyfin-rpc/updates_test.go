//go:build !noupdates

package main

import "testing"

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"2.2.0", "2.1.0", true},
		{"v2.2.0", "2.1.0", true},
		{"1.10.0", "1.9.0", true},
		{"2.1.0", "2.1.0", false},
		{"2.0.0", "2.1.0", false},
		{"invalid", "2.1.0", false},
		{"2.2.0-rc1", "2.1.0", true},
	}
	for _, tc := range cases {
		if got := isNewerVersion(tc.latest, tc.current); got != tc.want {
			t.Errorf("isNewerVersion(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}
}
