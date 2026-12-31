package stf

import (
	"strings"
	"testing"
)

// Terraform has no -allow-missing-config any more, so the flag always failed,
// and -config takes a directory.
func TestImport_OffersOnlyWhatTerraformAccepts(t *testing.T) {
	if importCmd.Flags().Lookup("allow-missing") != nil || strings.Contains(importCmd.Example, "allow-missing") {
		t.Error("--allow-missing cannot work")
	}
	if usage := importCmd.Flags().Lookup("config").Usage; !strings.Contains(usage, "directory") {
		t.Errorf("--config takes a directory: %q", usage)
	}
}
