package terraform

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/hashicorp/terraform-exec/tfexec"
)

// CustomFormatter handles the formatting process and error logging
type CustomFormatter struct {
	tf      *tfexec.Terraform
	workDir string
}

// NewCustomFormatter creates a new formatter instance
func NewCustomFormatter(tf *tfexec.Terraform, workDir string) *CustomFormatter {
	return &CustomFormatter{tf: tf, workDir: workDir}
}

// findTerraformFiles finds all `.tf` files in the given directory
func (cf *CustomFormatter) findTerraformFiles(root string, recursive bool) ([]string, error) {
	var files []string

	walkFn := func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if !info.IsDir() && strings.HasSuffix(path, ".tf") && !strings.HasPrefix(filepath.Base(path), ".") {
			absPath, err := filepath.Abs(path)
			if err != nil {
				return err
			}
			files = append(files, absPath)
		}

		// Like terraform fmt, leave hidden directories alone: .terraform holds
		// downloaded modules.
		if info.IsDir() && path != root && (!recursive || strings.HasPrefix(info.Name(), ".")) {
			return filepath.SkipDir
		}

		return nil
	}

	if err := filepath.Walk(root, walkFn); err != nil {
		return nil, err
	}
	return files, nil
}

// FormatWithDetails performs Terraform formatting with rich logging
func (cf *CustomFormatter) FormatWithDetails(ctx context.Context, dir string, recursive bool) error {
	Info("Starting Terraform formatting process...")

	files, err := cf.findTerraformFiles(dir, recursive)
	if err != nil {
		Error("Failed to find Terraform files: %v", err)
		return fmt.Errorf("error finding Terraform files: %w", err)
	}

	if len(files) == 0 {
		Warn("No Terraform (.tf) files found in the directory.")
		return nil
	}

	formatted, failed, processedCount := cf.formatFiles(ctx, files)
	if len(formatted) > 0 {
		fmt.Println("\nFormatted the following files:")
		for i, file := range formatted {
			fmt.Printf("  %d. %s\n", i+1, CyanText(cf.relative(file)))
		}
		Success("\nFormatted %d file(s).", len(formatted))
	} else if failed == 0 && processedCount == len(files) {
		Success("No Terraform files need formatting.")
	}

	if failed > 0 {
		return fmt.Errorf("failed to format %d of %d files", failed, len(files))
	}
	if processedCount < len(files) {
		return fmt.Errorf("timeout reached after %d of %d files", processedCount, len(files))
	}
	return nil
}

// formatFiles returns the files it changed, how many failed, and how many it got
// to before the time ran out.
func (cf *CustomFormatter) formatFiles(ctx context.Context, files []string) (formatted []string, failed, processed int) {
	for _, file := range files {
		changed, err := cf.formatFile(ctx, file)
		if err != nil && ctx.Err() != nil {
			break
		}
		processed++
		if err != nil {
			Error("Failed to format %s: %v", cf.relative(file), strings.TrimSpace(err.Error()))
			failed++
		} else if changed {
			formatted = append(formatted, file)
		}
	}
	return formatted, failed, processed
}

// formatFile rewrites file in canonical format and reports whether it changed.
func (cf *CustomFormatter) formatFile(ctx context.Context, file string) (bool, error) {
	info, err := os.Stat(file)
	if err != nil {
		return false, err
	}
	content, err := os.ReadFile(file) // #nosec G304 -- a file found under the directory the user named
	if err != nil {
		return false, err
	}

	var output bytes.Buffer
	if err := cf.tf.Format(ctx, bytes.NewReader(content), &output); err != nil {
		return false, err
	}
	if bytes.Equal(content, output.Bytes()) {
		return false, nil
	}
	return true, os.WriteFile(file, output.Bytes(), info.Mode())
}

func (cf *CustomFormatter) relative(file string) string {
	if rel, err := filepath.Rel(cf.workDir, file); err == nil {
		return rel
	}
	return file
}

// GetFmtTerraform initializes and returns a Terraform executor
func GetFmtTerraform() (*tfexec.Terraform, error) {
	workDir, err := os.Getwd()
	if err != nil {
		Error("Failed to get working directory: %v", err)
		return nil, fmt.Errorf("failed to get working directory: %w", err)
	}

	terraformPath, err := exec.LookPath("terraform")
	if err != nil {
		Error("Terraform executable not found: %v", err)
		return nil, fmt.Errorf("terraform executable not found: %w", err)
	}

	tf, err := tfexec.NewTerraform(workDir, terraformPath)
	if err != nil {
		Error("Failed to create Terraform executor: %v", err)
		return nil, fmt.Errorf("failed to create Terraform executor: %w", err)
	}

	return tf, nil
}

// Format applies canonical formatting to the Terraform files under dir with an
// optional timeout. An empty dir means the current directory.
func Format(dir string, recursive bool, timeout time.Duration) error {
	tf, err := GetFmtTerraform()
	if err != nil {
		return err
	}

	workDir, err := os.Getwd()
	if err != nil {
		Error("Failed to get working directory: %v", err)
		return fmt.Errorf("failed to get working directory: %w", err)
	}

	if dir == "" {
		dir = "."
	}

	// Fail on a missing or non-directory target rather than reporting "no
	// Terraform files found", which reads as a clean run. A CI job passing
	// --dir with a typo would otherwise look like it had nothing to format.
	info, err := os.Stat(dir)
	if err != nil {
		Error("Failed to read directory %s: %v", dir, err)
		return fmt.Errorf("failed to read directory %s: %w", dir, err)
	}
	if !info.IsDir() {
		Error("%s is not a directory", dir)
		return fmt.Errorf("%s is not a directory", dir)
	}

	formatter := NewCustomFormatter(tf, workDir)

	// Create context with timeout if specified
	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
		defer cancel()

		Info("Formatting with timeout: %v", timeout)
	}

	return formatter.FormatWithDetails(ctx, dir, recursive)
}
