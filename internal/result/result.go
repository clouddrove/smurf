// Package result prints one machine-readable JSON document describing what a
// command did, for pipelines and AI agents that should not have to parse
// terminal output.
package result

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/pterm/pterm"

	"github.com/clouddrove/smurf/internal/redact"
)

// SchemaVersion changes only when a field is removed or changes meaning.
// Adding a field does not bump it.
const SchemaVersion = 1

const (
	StatusOK    = "ok"
	StatusError = "error"
)

// Document is the shape every command prints.
type Document struct {
	SchemaVersion int    `json:"schema_version"`
	Command       string `json:"command"`
	Status        string `json:"status"`
	Data          any    `json:"data,omitempty"`
	Error         string `json:"error,omitempty"`
}

// New builds a document. Data is kept on failure because partial results, such
// as which pods are unhealthy, are what explains the failure. Error text is
// redacted since it can embed credentials from the underlying tool.
func New(command string, data any, err error) Document {
	doc := Document{SchemaVersion: SchemaVersion, Command: command, Status: StatusOK, Data: data}
	if err != nil {
		doc.Status = StatusError
		doc.Error = redact.Secrets(err.Error())
	}
	return doc
}

// ValidateFormat rejects anything other than the supported --output values, so
// a typo fails instead of silently printing text a caller cannot parse.
func ValidateFormat(format string) error {
	if format != "table" && format != "json" {
		return fmt.Errorf("unsupported output format %q: use table or json", format)
	}
	return nil
}

// Run executes fn and writes its document to stdout, returning fn's error so
// the exit code is unchanged.
//
// Stdout is pointed at stderr and deliberately not restored. Progress lines
// are printed all over internal/, and --ai prints its explanation after the
// command returns; either would corrupt the document. The process is about to
// exit, so only tests need the original back.
func Run(command string, fn func() (any, error)) error {
	out := os.Stdout
	os.Stdout = os.Stderr
	pterm.SetDefaultOutput(os.Stderr)

	data, err := fn()
	if writeErr := Write(out, New(command, data, err)); writeErr != nil && err == nil {
		return writeErr
	}
	return err
}

// Write encodes doc as indented JSON.
func Write(w io.Writer, doc Document) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}
