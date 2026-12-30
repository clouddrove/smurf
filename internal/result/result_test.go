package result

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/pterm/pterm"
)

// capture runs fn with stdout and stderr replaced and returns what reached stdout.
func capture(t *testing.T, fn func()) string {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = w, null
	t.Cleanup(func() {
		os.Stdout, os.Stderr = oldOut, oldErr
		pterm.SetDefaultOutput(oldOut)
		_ = null.Close()
	})
	fn()
	_ = w.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRun_StdoutHoldsOnlyTheDocument(t *testing.T) {
	want := errors.New(`login failed: password="hunter2"`)
	var got error
	out := capture(t, func() {
		got = Run("stf plan", func() (any, error) {
			fmt.Println("progress")
			pterm.Info.Println("more progress")
			return map[string]int{"add": 1}, want
		})
		fmt.Println("printed after the command, as --ai does")
	})

	if !errors.Is(got, want) {
		t.Errorf("Run returned %v, the exit code depends on the original error", got)
	}
	var doc Document
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, out)
	}
	if doc.Status != StatusError || doc.Data == nil || doc.SchemaVersion != SchemaVersion {
		t.Errorf("unexpected document: %+v", doc)
	}
	if strings.Contains(out, "hunter2") {
		t.Error("credential leaked into the document")
	}
}

func TestValidateFormat(t *testing.T) {
	for format, ok := range map[string]bool{"table": true, "json": true, "yaml": false, "": false, "JSON": false} {
		if err := ValidateFormat(format); (err == nil) != ok {
			t.Errorf("ValidateFormat(%q) = %v", format, err)
		}
	}
}
