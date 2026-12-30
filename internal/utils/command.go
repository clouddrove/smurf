package utils

import (
	"context"
	"os/exec"
)

// Command prepares an external tool such as helm or trivy, resolved to its
// absolute path first. A missing tool, or one that would be picked up from the
// current directory, is reported when the command runs, so callers handle one
// error as they do with exec.Command.
func Command(ctx context.Context, tool string, args ...string) *exec.Cmd {
	path, err := exec.LookPath(tool)
	cmd := exec.CommandContext(ctx, path, args...) // #nosec G204 -- callers pass a fixed tool name
	if err != nil {
		cmd.Err = err
	}
	return cmd
}
