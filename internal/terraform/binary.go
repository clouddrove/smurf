package terraform

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Tool is stf.tool of smurf.yaml, "terraform" or "tofu". SMURF_STF_TOOL wins
// over it. Without both, it is terraform, or OpenTofu where only that is installed.
var Tool string

// findBinary returns the path of the program that every command runs.
func findBinary() (string, error) {
	switch tool := cmp.Or(os.Getenv("SMURF_STF_TOOL"), Tool); tool {
	case "":
	case "terraform", "tofu":
		return exec.LookPath(tool)
	default:
		return "", fmt.Errorf("unknown Terraform tool %q, want terraform or tofu", tool)
	}
	path, err := exec.LookPath("terraform")
	if errors.Is(err, exec.ErrNotFound) {
		if tofu, tofuErr := exec.LookPath("tofu"); tofuErr == nil {
			return tofu, nil
		}
	}
	return path, err
}

// isCode reports whether a file is Terraform or OpenTofu code.
func isCode(name string) bool {
	ext := filepath.Ext(name)
	return ext == ".tf" || ext == ".tofu"
}
