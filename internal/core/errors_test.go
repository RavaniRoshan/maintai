package core

import (
	"errors"
	"fmt"
	"testing"
)

func TestExitCodeOf(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"nil error", nil, ExitOK},
		{"invalid input", InvalidInput("bad_yaml", "duplicate key"), ExitInvalidInput},
		{"missing capability", MissingCapability("missing_db", "postgres unavailable"), ExitMissingCapability},
		{"auth denied", AuthDenied("untrusted_actor", "actor not permitted"), ExitAuthDenied},
		{"resource limit", ResourceLimit("budget_exhausted", "taskSeconds exceeded"), ExitResourceLimit},
		{"blocked", Blocked("suite_tampered", "assertion removed"), ExitBlocked},
		{"uncertain", Uncertain("remote_timeout", "PR creation response unknown"), ExitUncertain},
		{"wrapped error", fmt.Errorf("outer: %w", Blocked("x", "y")), ExitBlocked},
		{"plain error defaults to blocked", errors.New("unexpected"), ExitBlocked},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExitCodeOf(tt.err); got != tt.want {
				t.Fatalf("ExitCodeOf() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestRedactSecrets(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "github token and bearer",
			input: "Authorization: Bearer ghp_1234567890abcdef1234567890abcdef1234 failed",
			want:  "Authorization: Bearer [REDACTED] failed",
		},
		{
			name:  "openai style key",
			input: "using key sk-proj-abc123XYZ9876543210 here",
			want:  "using key [REDACTED] here",
		},
		{
			name:  "url basic auth",
			input: "postgres://postgres:supersecret@localhost:5432/app",
			want:  "postgres://postgres:[REDACTED]@localhost:5432/app",
		},
		{
			name:  "clean string unchanged",
			input: "pytest exited with 1 on test_pagination",
			want:  "pytest exited with 1 on test_pagination",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Redact(tt.input); got != tt.want {
				t.Fatalf("Redact(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestClockUTC(t *testing.T) {
	clk := RealClock{}
	now := clk.Now()
	if now.Location().String() != "UTC" {
		t.Fatalf("expected UTC location, got %s", now.Location())
	}
}
