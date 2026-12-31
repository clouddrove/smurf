package terraform

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/clouddrove/smurf/internal/ai"
)

// terraformCmd runs the terraform found in PATH with the caller's environment,
// as tfexec does, so every command uses the same version, workspace and credentials.
func terraformCmd(dir string, args ...string) *exec.Cmd {
	path, err := exec.LookPath("terraform")
	cmd := exec.Command(path, args...) // #nosec G204 -- no shell, and the program is fixed
	if err != nil {
		cmd.Err = err // returned by Run and Output
	}
	cmd.Dir = dir
	return cmd
}

// runTerraformCommand executes a terraform command and returns output
func runTerraformCommand(dir string, args ...string) ([]byte, error) {
	cmd := terraformCmd(dir, args...)
	return cmd.Output()
}

// runTerraformCommandWithOutput executes a terraform command with real-time output
func runTerraformCommandWithOutput(dir string, args ...string) error {
	cmd := terraformCmd(dir, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

// StatePush pushes local state to remote backend
func StatePush(dir string, force, backup, lock bool, lockTimeout string, useAI bool) error {
	// Validate directory exists
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		Error("Directory does not exist: %s", dir)
		ai.AIExplainError(useAI, fmt.Sprintf("Directory not found: %s", dir))
		return fmt.Errorf("directory not found: %s", dir)
	}

	// Check if local state exists
	localStatePath := filepath.Join(dir, "terraform.tfstate")
	if _, err := os.Stat(localStatePath); os.IsNotExist(err) {
		Error("Local state file not found at %s", localStatePath)
		ai.AIExplainError(useAI, "Local state file not found")
		return fmt.Errorf("local state file not found")
	}

	// Get local state info for display
	localInfo, err := getBasicStateInfo(localStatePath)
	if err == nil {
		Info("Local state - Serial: %s, Resources: %s", localInfo["serial"], localInfo["resources"])
	}

	remoteState, err := compareWithBackend(dir, localInfo["serial"])
	if err != nil {
		Warn("No remote state found or unable to fetch: %v", err)
		if !force && !confirmAction("No remote state found. Push local state anyway?") {
			Info("Push cancelled")
			return ErrOperationCancelled
		}
	} else if backup {
		if err := backUpState(dir, remoteState); err != nil && !force {
			Error("Aborting push due to backup failure (use --force to override)")
			return fmt.Errorf("backup failed: %w", err)
		}
	}

	// Confirm push unless forced
	if !force {
		fmt.Println()
		if !confirmAction("Are you sure you want to push local state to remote backend?") {
			Info("Push cancelled")
			return ErrOperationCancelled
		}
	}

	// Execute state push
	Info("Pushing local state to remote backend...")

	if err := runTerraformCommandWithOutput(dir, statePushArgs(lock, lockTimeout)...); err != nil {
		Error("Failed to push state: %v", err)
		ai.AIExplainError(useAI, formatPushErrorMessage(err))
		return err
	}

	Success("Successfully pushed local state to remote backend")
	return nil
}

func statePushArgs(lock bool, lockTimeout string) []string {
	args := []string{"state", "push"}
	if !lock {
		args = append(args, "-lock=false")
	} else if lockTimeout != "0s" {
		args = append(args, "-lock-timeout="+lockTimeout)
	}
	return append(args, "terraform.tfstate")
}

// compareWithBackend returns the state in the backend, and warns when it is not the
// one the local state was made from.
func compareWithBackend(dir, localSerial string) ([]byte, error) {
	Info("Checking remote state...")
	data, err := pullRemoteState(dir)
	if err != nil {
		return nil, err
	}
	if remote, err := getBasicStateInfoFromData(data); err == nil {
		Info("Remote state - Serial: %s, Resources: %s", remote["serial"], remote["resources"])
		if remote["serial"] != localSerial {
			Warn("Local and remote state serials differ")
		}
	}
	return data, nil
}

func backUpState(dir string, state []byte) error {
	name := fmt.Sprintf("terraform.tfstate.backup.%d", time.Now().Unix())
	if err := os.WriteFile(filepath.Join(dir, name), state, 0600); err != nil {
		Warn("Failed to create backup: %v", err)
		return err
	}
	Info("Remote state backed up to: %s", name)
	return nil
}

// getBasicStateInfo extracts basic info from state file
func getBasicStateInfo(path string) (map[string]string, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- a file the user names
	if err != nil {
		return nil, err
	}
	return getBasicStateInfoFromData(data)
}

// getBasicStateInfoFromData extracts basic info from state data
func getBasicStateInfoFromData(data []byte) (map[string]string, error) {
	info := make(map[string]string)

	// Very simple parsing - just extract serial and count resources
	content := string(data)

	// Extract serial (simple approach)
	serial := "0"
	if idx := strings.Index(content, `"serial":`); idx != -1 {
		endIdx := strings.Index(content[idx:], ",")
		if endIdx != -1 {
			serial = strings.TrimSpace(content[idx+8 : idx+endIdx])
		}
	}
	info["serial"] = serial

	// Count resources (simple approach)
	resourceCount := strings.Count(content, `"mode":"managed"`)
	info["resources"] = fmt.Sprintf("%d", resourceCount)

	return info, nil
}

// confirmAction prompts user for confirmation
func confirmAction(message string) bool {
	reader := bufio.NewReader(os.Stdin)

	fmt.Printf("\n⚠️  %s [y/N] ", message)
	response, err := reader.ReadString('\n')
	if err != nil {
		return false
	}

	response = strings.ToLower(strings.TrimSpace(response))
	return response == "y" || response == "yes"
}

// formatPushErrorMessage creates user-friendly error messages
func formatPushErrorMessage(err error) string {
	errMsg := err.Error()

	switch {
	case strings.Contains(errMsg, "locked"):
		return "State is locked by another process. This could mean:\n" +
			"  • Another Terraform operation is in progress\n" +
			"  • A previous operation crashed without releasing the lock\n" +
			"  • Use -lock-timeout to wait for lock or 'terraform force-unlock' to manually release"

	case strings.Contains(errMsg, "serial") && strings.Contains(errMsg, "newer"):
		return "Remote state has a higher serial number (is newer). This means:\n" +
			"  • Remote state has been modified since you last pulled\n" +
			"  • Pull the latest state first: 'terraform state pull'\n" +
			"  • Use --force only if you're sure you want to override"

	case strings.Contains(errMsg, "access denied") || strings.Contains(errMsg, "permission denied"):
		return "Permission denied. Check:\n" +
			"  • Your cloud provider credentials have write access\n" +
			"  • Backend permissions (S3 bucket policy, IAM roles, etc.)\n" +
			"  • You're authenticated with the correct account"

	default:
		return fmt.Sprintf("Failed to push state: %v\n\n"+
			"Troubleshooting steps:\n"+
			"  1. Run 'terraform init' to ensure backend is configured\n"+
			"  2. Check your cloud provider credentials\n"+
			"  3. Use 'terraform state pull' to see remote state\n"+
			"  4. Consider using --force if appropriate", err)
	}
}
