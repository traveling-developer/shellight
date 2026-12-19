package gateway

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCLIVersion(t *testing.T) {
	tests := []struct {
		out, want string
		ok        bool
	}{
		{"openshell 0.1.12\n", "0.1.12", true},
		{"openshell 0.0.4-dev.6+g2bf9969ab\n", "0.0.4-dev.6+g2bf9969ab", true},
		{"openshell v0.1.12", "0.1.12", true},
		{"", "", false},
		{"openshell\n", "", false},
		{"other 0.1.12\n", "", false},
		{"openshell 0.1.12 extra\n", "", false},
	}
	for _, tt := range tests {
		got, err := parseCLIVersion(tt.out)
		if got != tt.want || (err == nil) != tt.ok {
			t.Errorf("parseCLIVersion(%q) = %q, %v; want %q, ok %v", tt.out, got, err, tt.want, tt.ok)
		}
	}
}

func TestCLIVersion(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		fakeCLI(t, "--version", "openshell 0.1.12\n", "", 0)
		got, err := CLIVersion(context.Background())
		if err != nil || got != "0.1.12" {
			t.Errorf("CLIVersion = %q, %v; want 0.1.12", got, err)
		}
	})
	t.Run("CLI fails", func(t *testing.T) {
		fakeCLI(t, "--version", "", "boom", 1)
		_, err := CLIVersion(context.Background())
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Errorf("err = %v, want stderr in it", err)
		}
	})
	t.Run("CLI not found", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		old := cliCandidates
		cliCandidates = []string{filepath.Join(t.TempDir(), "openshell")}
		t.Cleanup(func() { cliCandidates = old })
		_, err := CLIVersion(context.Background())
		if err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("err = %v, want not found", err)
		}
	})
}
