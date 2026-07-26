package videolib

import (
	"fmt"
	"io"
)

// Severity describes whether a diagnostic blocks rendering.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Diagnostic is a structured validation or compilation message.
type Diagnostic struct {
	Severity Severity `json:"severity"`
	Path     string   `json:"path,omitempty"`
	Line     int      `json:"line,omitempty"`
	Column   int      `json:"column,omitempty"`
	Message  string   `json:"message"`
}

// Diagnostics is an ordered list of diagnostic messages.
type Diagnostics []Diagnostic

// HasErrors reports whether any diagnostic has error severity.
func (d Diagnostics) HasErrors() bool {
	for _, diag := range d {
		if diag.Severity == SeverityError {
			return true
		}
	}
	return false
}

// Error implements error for blocking diagnostic lists.
func (d Diagnostics) Error() string {
	if len(d) == 0 {
		return ""
	}
	return d[0].String()
}

// String returns a human-readable diagnostic.
func (d Diagnostic) String() string {
	loc := d.Path
	if d.Line > 0 {
		if loc != "" {
			loc += ":"
		}
		loc += fmt.Sprintf("%d", d.Line)
		if d.Column > 0 {
			loc += fmt.Sprintf(":%d", d.Column)
		}
	}
	if loc == "" {
		return fmt.Sprintf("%s: %s", d.Severity, d.Message)
	}
	return fmt.Sprintf("%s: %s: %s", d.Severity, loc, d.Message)
}

// WriteTo writes diagnostics one per line.
func (d Diagnostics) WriteTo(w io.Writer) error {
	for _, diag := range d {
		if _, err := fmt.Fprintln(w, diag.String()); err != nil {
			return err
		}
	}
	return nil
}

func errorDiagnostic(path, message string) Diagnostic {
	return Diagnostic{Severity: SeverityError, Path: path, Message: message}
}

func warningDiagnostic(path, message string) Diagnostic {
	return Diagnostic{Severity: SeverityWarning, Path: path, Message: message}
}
