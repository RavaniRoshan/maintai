package core

import (
	"errors"
	"fmt"
	"regexp"
)

// Exit codes specified in docs/spec/02-technical-design.md §13.
const (
	ExitOK                = 0
	ExitInvalidInput      = 2
	ExitMissingCapability = 3
	ExitAuthDenied        = 4
	ExitResourceLimit     = 5
	ExitBlocked           = 6
	ExitUncertain         = 7
)

// Error is a structured domain error mapped to a stable CLI/API exit code.
type Error struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	ExitCode  int            `json:"exitCode"`
	Retriable bool           `json:"retriable"`
	Cause     error          `json:"-"`
	Details   map[string]any `json:"details,omitempty"`
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error {
	return e.Cause
}

func newError(exitCode int, retriable bool, code, message string, cause error) *Error {
	return &Error{
		Code:      code,
		Message:   Redact(message),
		ExitCode:  exitCode,
		Retriable: retriable,
		Cause:     cause,
	}
}

// InvalidInput constructs an exit code 2 validation/configuration error.
func InvalidInput(code, message string) *Error {
	return newError(ExitInvalidInput, false, code, message, nil)
}

// MissingCapability constructs an exit code 3 prerequisite/capability error.
func MissingCapability(code, message string) *Error {
	return newError(ExitMissingCapability, false, code, message, nil)
}

// AuthDenied constructs an exit code 4 authorization error.
func AuthDenied(code, message string) *Error {
	return newError(ExitAuthDenied, false, code, message, nil)
}

// ResourceLimit constructs an exit code 5 budget/limit error.
func ResourceLimit(code, message string) *Error {
	return newError(ExitResourceLimit, false, code, message, nil)
}

// Blocked constructs an exit code 6 verification/execution blocker error.
func Blocked(code, message string) *Error {
	return newError(ExitBlocked, false, code, message, nil)
}

// Uncertain constructs an exit code 7 external state uncertainty error.
func Uncertain(code, message string) *Error {
	return newError(ExitUncertain, false, code, message, nil)
}

// WrapBlocked wraps an underlying error as Blocked.
func WrapBlocked(code, message string, cause error) *Error {
	return newError(ExitBlocked, false, code, message, cause)
}

// ExitCodeOf returns the CLI exit code corresponding to err.
func ExitCodeOf(err error) int {
	if err == nil {
		return ExitOK
	}
	var coded *Error
	if errors.As(err, &coded) && coded.ExitCode != 0 {
		return coded.ExitCode
	}
	return ExitBlocked
}

var (
	reBearer   = regexp.MustCompile(`(?i)(Bearer\s+)[^\s"']+`)
	reGitHub   = regexp.MustCompile(`\b(gh[pousr]_[A-Za-z0-9_]{16,}|github_pat_[A-Za-z0-9_]{20,})\b`)
	reAPIKey   = regexp.MustCompile(`\b(sk-(?:proj-)?[A-Za-z0-9_-]{16,})\b`)
	reBasicURL = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^/\s:@]+:)([^/\s@]+)(@)`)
)

// Redact removes known credential and token formats from text prior to persistence or display.
func Redact(s string) string {
	s = reBearer.ReplaceAllString(s, "${1}[REDACTED]")
	s = reGitHub.ReplaceAllString(s, "[REDACTED]")
	s = reAPIKey.ReplaceAllString(s, "[REDACTED]")
	s = reBasicURL.ReplaceAllString(s, "${1}[REDACTED]${3}")
	return s
}

// RedactEvidence scrubs free-text evidence fields before database or bundle persistence (§28).
func RedactEvidence(ev VerificationEvidence) VerificationEvidence {
	ev.EnvironmentRef = Redact(ev.EnvironmentRef)
	ev.WitnessRef = Redact(ev.WitnessRef)
	if len(ev.ExistingFailures) > 0 {
		out := make([]string, len(ev.ExistingFailures))
		for i, v := range ev.ExistingFailures {
			out[i] = Redact(v)
		}
		ev.ExistingFailures = out
	}
	if len(ev.NewFailures) > 0 {
		out := make([]string, len(ev.NewFailures))
		for i, v := range ev.NewFailures {
			out[i] = Redact(v)
		}
		ev.NewFailures = out
	}
	if len(ev.Gaps) > 0 {
		out := make([]string, len(ev.Gaps))
		for i, v := range ev.Gaps {
			out[i] = Redact(v)
		}
		ev.Gaps = out
	}
	return ev
}
