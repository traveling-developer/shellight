package terminal

import "testing"

func TestGhosttySupported(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    bool
	}{
		{"1.3.0", true},
		{"1.3.1", true},
		{"1.4", true},
		{"1.4.1-dev", true},
		{"2.0.0", true},
		{"1.2.3", false},
		{"1.2", false},
		{"0.9.0", false},
		{"1.2-beta", false},
		{"unknown", true},
		{"tip", true},
	} {
		if got := ghosttySupported(tc.version); got != tc.want {
			t.Errorf("ghosttySupported(%q) = %v, want %v", tc.version, got, tc.want)
		}
	}
}
