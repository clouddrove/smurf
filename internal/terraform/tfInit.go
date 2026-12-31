package terraform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/ai"
	"github.com/hashicorp/terraform-exec/tfexec"
	"github.com/pterm/pterm"
	"golang.org/x/term"
)

// CustomLogger handles formatted output for Terraform operations
type CustomLogger struct {
	writer io.Writer
}

// Write formats the output of Terraform operations for better readability
// by the user. It formats the output for download, provider installation,
// and initialization messages.
// Write formats terraform output for readability (download, init, providers)
func (l *CustomLogger) Write(p []byte) (n int, err error) {
	msg := string(p)

	switch {
	case strings.Contains(msg, "Downloading"):
		parts := strings.Fields(msg)
		if len(parts) >= 5 {
			Info("Downloading %s %s for %s...",
				pterm.Cyan(parts[1]),
				pterm.Yellow(parts[2]),
				pterm.Cyan(strings.TrimSpace(parts[4])))
		} else {
			Info("Downloading: %s", strings.TrimSpace(msg))
		}
		return len(p), nil

	case strings.Contains(msg, "Installing"):
		Info("Installing provider: %s", pterm.Cyan(strings.TrimPrefix(msg, "Installing ")))
		return len(p), nil

	case strings.Contains(msg, "Reusing"):
		Info("%s", strings.TrimSpace(msg))
		return len(p), nil

	case strings.Contains(msg, "Initializing"):
		if strings.Contains(msg, "backend") {
			Info("Initializing backend...")
		} else if strings.Contains(msg, "modules") {
			Info("Initializing modules...")
		} else if strings.Contains(msg, "provider") {
			Info("Initializing provider plugins...")
		}
		return len(p), nil

	case strings.Contains(msg, "successfully initialized"):
		Success("Infrastructure successfully initialized!")
		Info("You may now begin working with Smurf. Run `smurf stf plan` to review changes.")
		return len(p), nil

	case strings.Contains(msg, "Backend reinitialization required"):
		Warning("Backend configuration changed. Run with --reconfigure or --migrate-state")
		return len(p), nil

	case strings.Contains(msg, "migrate state"):
		Info("State migration may be required. Use --migrate-state to proceed.")
		return len(p), nil
	}

	return l.writer.Write(p)
}

// InitWithOptions initializes Terraform with all available options
func InitWithOptions(opts configs.InitOptions) error {
	if opts.Reconfigure && opts.MigrateState {
		return errors.New("--reconfigure and --migrate-state cannot be used together: " +
			"--reconfigure ignores the old backend, --migrate-state copies its state to the new one")
	}

	// Get Terraform client
	tf, err := GetTerraform(opts.Dir)
	if err != nil {
		Error("Failed to initialize Terraform client: %v", err)
		ai.AIExplainError(opts.UseAI, err.Error())
		return err
	}

	// tfexec asks for the version before its first command and copies the JSON
	// answer to stdout. Asking now caches it, before stdout is connected.
	if _, _, err := tf.Version(context.Background(), false); err != nil {
		return fmt.Errorf("failed to read the Terraform version: %w", err)
	}

	// Setup logging
	logger := &CustomLogger{writer: os.Stdout}
	tf.SetStdout(logger)
	tf.SetStderr(logger)

	// Show working directory
	workingDir := "."
	if opts.Dir != "" {
		workingDir = opts.Dir
	}
	Info("Starting infrastructure initialization in %s", workingDir)
	if opts.FromModule != "" {
		Info("Initializing from module: %s", opts.FromModule)
	}

	run := func() error { return tf.Init(context.Background(), initOptions(opts)...) }
	if opts.MigrateState && !opts.ForceCopy {
		run = func() error { return migrateInit(opts) }
	}

	if err := runInitWithRetry(run); err != nil {
		reportInitError(err)
		ai.AIExplainError(opts.UseAI, err.Error())
		return err
	}

	// Display success message with backend info
	displayBackendInfo(opts)

	return nil
}

func initOptions(opts configs.InitOptions) []tfexec.InitOption {
	options := []tfexec.InitOption{
		tfexec.Upgrade(opts.Upgrade),
		tfexec.Backend(opts.Backend),
		tfexec.Get(opts.Get),
		tfexec.Reconfigure(opts.Reconfigure),
		// Terraform takes -force-copy as -migrate-state with every question answered yes.
		tfexec.ForceCopy(opts.ForceCopy),
		tfexec.FromModule(opts.FromModule),
	}
	for _, config := range opts.BackendConfig {
		options = append(options, tfexec.BackendConfig(config))
	}
	return options
}

// migrateInit runs init with -migrate-state, which tfexec does not offer.
// Terraform asks before it copies state, so it gets the terminal if there is one.
func migrateInit(opts configs.InitOptions) error {
	interactive := term.IsTerminal(int(os.Stdin.Fd()))
	args := []string{
		"init", "-no-color", "-migrate-state",
		fmt.Sprintf("-input=%t", interactive),
		fmt.Sprintf("-backend=%t", opts.Backend),
		fmt.Sprintf("-get=%t", opts.Get),
		fmt.Sprintf("-upgrade=%t", opts.Upgrade),
	}
	if opts.FromModule != "" {
		args = append(args, "-from-module="+opts.FromModule)
	}
	for _, config := range opts.BackendConfig {
		args = append(args, "-backend-config="+config)
	}

	var stderr bytes.Buffer
	cmd := terraformCmd(opts.Dir, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "interactive input is disabled") {
			return errors.New("terraform asks before it copies state and there is no terminal to answer on: " +
				"add --force-copy to copy the state without questions")
		}
		return fmt.Errorf("%w\n%s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func reportInitError(err error) {
	switch {
	case strings.Contains(err.Error(), "Backend configuration changed"):
		Error("Backend configuration has changed")
		Info("Use --reconfigure to accept the new configuration, or")
		Info("Use --migrate-state to migrate existing state to the new backend")
	case strings.Contains(err.Error(), "state lock"):
		Error("Failed to acquire state lock")
		Info("Check if another process is holding the lock")
	default:
		Error("Initialization failed: %v", err)
	}
}

// runInitWithRetry executes terraform init with retry logic for lock conflicts
func runInitWithRetry(run func() error) error {
	maxRetries := 3
	retryDelay := 2 * time.Second

	for i := 0; i < maxRetries; i++ {
		err := run()
		if err == nil {
			return nil
		}

		// Retry on lock conflicts
		if strings.Contains(err.Error(), "state lock") && i < maxRetries-1 {
			Warning("State lock detected, retrying in %v... (attempt %d/%d)", retryDelay, i+2, maxRetries)
			time.Sleep(retryDelay)
			retryDelay *= 2 // Exponential backoff
			continue
		}

		return err
	}

	return fmt.Errorf("max retries exceeded")
}

// displayBackendInfo shows information about the configured backend
func displayBackendInfo(opts configs.InitOptions) {
	Success("Terraform backend and providers successfully initialized.")

	// Show backend configuration info if available
	if len(opts.BackendConfig) > 0 {
		Info("Using backend configuration files:")
		for _, config := range opts.BackendConfig {
			Info("  • %s", config)
		}
	}

	if opts.Reconfigure {
		Info("Backend reconfigured (existing state preserved)")
	} else if opts.MigrateState || opts.ForceCopy {
		Info("State migration finished. Terraform copies state only if the backend changed.")
	}

	// Provide next steps
	Info("\nNext steps:")
	Info("  1. Review infrastructure changes: smurf stf plan")
	Info("  2. Apply infrastructure changes: smurf stf apply")
	Info("  3. Check resource state: smurf stf state-list")
}

// Init - Simplified version for backward compatibility
func Init(dir string, upgrade, useAI bool) error {
	return InitWithOptions(configs.InitOptions{
		Dir:     dir,
		Upgrade: upgrade,
		UseAI:   useAI,
		Backend: true,
		Get:     true,
	})
}
