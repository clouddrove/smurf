package terraform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/clouddrove/smurf/internal/ci"
	"github.com/clouddrove/smurf/internal/redact"
	"github.com/clouddrove/smurf/internal/result"
)

// DirReport is the outcome of one directory when several run in one command.
type DirReport struct {
	Dir    string      `json:"dir"`
	Status string      `json:"status"`
	Report *PlanReport `json:"report,omitempty"`
	Error  string      `json:"error,omitempty"`

	err  error
	text string
}

// DirReports is the JSON data of a command that ran several directories.
type DirReports struct {
	Directories []DirReport `json:"directories"`
	// Unchanged are the directories that --changed-since skipped.
	Unchanged []string `json:"unchanged,omitempty"`
}

// SeveralDirs reports whether --dir asks for several directories: it was given
// more than once, or holds a glob. The shape of the JSON depends on this and
// not on how many directories match, so that adding one breaks no script.
func SeveralDirs(patterns []string) bool {
	return len(patterns) != 1 || isGlob(patterns[0])
}

func isGlob(pattern string) bool {
	if !strings.ContainsAny(pattern, "*?[") {
		return false
	}
	_, err := os.Stat(pattern) // a directory can really be called "a[1]"
	return err != nil
}

// ExpandDirs resolves globs to the directories that contain .tf files. A
// directory named twice runs once, or the two runs would fight over its state.
func ExpandDirs(patterns []string) ([]string, error) {
	var dirs []string
	seen := map[string]bool{}
	add := func(dir string) error {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return fmt.Errorf("failed to resolve %s: %w", dir, err)
		}
		if !seen[abs] {
			seen[abs] = true
			dirs = append(dirs, filepath.Clean(dir))
		}
		return nil
	}

	for _, pattern := range patterns {
		if !isGlob(pattern) {
			if err := add(pattern); err != nil {
				return nil, err
			}
			continue
		}
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid pattern %q: %w", pattern, err)
		}
		found := false
		for _, match := range matches {
			// .terraform holds copies of modules, which are not roots.
			if slices.Contains(strings.Split(filepath.ToSlash(match), "/"), ".terraform") || !hasTerraformFiles(match) {
				continue
			}
			found = true
			if err := add(match); err != nil {
				return nil, err
			}
		}
		if !found {
			return nil, fmt.Errorf("no directory with .tf files matches %q", pattern)
		}
	}
	return dirs, nil
}

func hasTerraformFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
		return !e.IsDir() && filepath.Ext(e.Name()) == ".tf"
	})
}

// PlanDirs plans several directories, at most parallel at a time, and reports
// whether any has changes. opts.Dir is ignored. With asText it prints each
// directory as one block, in order.
func PlanDirs(ctx context.Context, patterns []string, opts PlanOptions, parallel int, asText, useAI bool) (*DirReports, bool, error) {
	if opts.Out != "" {
		return nil, false, errors.New("--out saves the plan of one directory, and cannot be used with several or with --changed-since")
	}
	reports, err := runDirs(ctx, patterns, opts, parallel, asText, useAI, func(r DirReport) {
		out := &CustomColorWriter{Buffer: &bytes.Buffer{}, Writer: os.Stdout}
		_, _ = out.Write([]byte(r.text))
	})
	if reports == nil {
		return nil, false, err
	}
	reports.publishSummary("plan")
	hasChanges, hasDestructions := reports.totals()
	if err == nil {
		// After a failure the answer is unknown, and false would be a promise.
		publishPlanOutputs(hasChanges, hasDestructions)
	}
	return reports, hasChanges, err
}

// DriftDirs is DetectDrift for several directories.
func DriftDirs(ctx context.Context, patterns []string, opts PlanOptions, parallel int, asText, useAI bool) (*DirReports, error) {
	reports, err := runDirs(ctx, patterns, opts, parallel, asText, useAI, func(r DirReport) {
		printDrift(r.Report)
	})
	if reports != nil {
		reports.publishSummary("drift")
	}
	return reports, err
}

// runDirs runs a plan in every directory. A failure does not stop the others;
// the returned error names all directories that failed. With asText it prints
// one block per directory, in order, and calls show for those that succeeded.
func runDirs(ctx context.Context, patterns []string, opts PlanOptions, parallel int, asText, useAI bool, show func(DirReport)) (*DirReports, error) {
	if parallel < 1 {
		return nil, fmt.Errorf("--parallel must be at least 1, got %d", parallel)
	}
	dirs, err := ExpandDirs(patterns)
	if err != nil {
		return nil, err
	}
	var unchanged []string
	if opts.ChangedSince != "" {
		if dirs, unchanged, err = changedDirs(ctx, dirs, opts.VarFiles, opts.ChangedSince); err != nil {
			return nil, err
		}
	}
	if asText && len(unchanged) > 0 {
		Info("Not changed since %s, skipped: %s", opts.ChangedSince, strings.Join(unchanged, ", "))
	}
	if asText && len(dirs) > 0 {
		Step("Running Terraform plan, up to %d at a time, in: %s", parallel, strings.Join(dirs, ", "))
	}

	slots := make(chan struct{}, parallel)
	done := make([]chan DirReport, len(dirs))
	for i, dir := range dirs {
		done[i] = make(chan DirReport, 1)
		go func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			o := opts
			o.Dir = dir
			done[i] <- planDir(ctx, o, asText)
		}()
	}

	reports := &DirReports{Directories: []DirReport{}, Unchanged: unchanged}
	for i := range done {
		r := <-done[i]
		reports.Directories = append(reports.Directories, r)
		if asText {
			fmt.Printf("\n=== %s ===\n", r.Dir)
		}
		if r.err != nil {
			if asText {
				Error("%v", r.err)
			} else {
				_, _ = fmt.Fprintf(os.Stderr, "%s: %v\n", r.Dir, r.err)
			}
			ai.AIExplainError(useAI, r.err.Error())
		} else if asText {
			show(r)
		}
	}
	if asText {
		fmt.Println()
		for _, r := range reports.Directories {
			row := r.counts()
			Info("%s: %s to create, %s to update, %s to replace, %s to delete, %s", r.Dir, row[0], row[1], row[2], row[3], row[4])
		}
	}
	return reports, reports.err()
}

func planDir(ctx context.Context, opts PlanOptions, withText bool) DirReport {
	r := DirReport{Dir: opts.Dir, Status: result.StatusOK}
	tf, err := newTerraform(opts.Dir)
	if err == nil {
		r.Report, r.text, err = planChanges(ctx, tf, opts, withText)
	}
	if err != nil {
		r.Status, r.err = result.StatusError, err
		r.Error = redact.Secrets(withoutValues(err.Error()))
	}
	return r
}

// sourceLine matches a line that Terraform quotes from a file, "   6: value = var.v".
var sourceLine = regexp.MustCompile(`(?m)^ *\d+: .*\n?`)

// withoutValues drops the source lines Terraform quotes, because any file can be
// named as a variable file or module, even one that holds credentials. It also
// cuts every diagnostic where Terraform starts to list the values behind a
// failed expression, because the explanation below repeats them:
//
//	  on main.tf line 6, in output "n":
//	   6:   value = tonumber(var.v)
//	    ├────────────────
//	    │ var.v is "hunter2"
//
//	cannot convert "hunter2" to number
func withoutValues(text string) string {
	diagnostics := strings.Split(sourceLine.ReplaceAllString(text, ""), "\nError: ")
	for i, d := range diagnostics {
		if before, _, found := strings.Cut(d, "├"); found {
			diagnostics[i] = strings.TrimSpace(before) + "\n(values left out, see the log)\n"
		}
	}
	return strings.TrimSpace(strings.Join(diagnostics, "\nError: "))
}

func (d *DirReports) totals() (hasChanges, hasDestructions bool) {
	for _, r := range d.Directories {
		if r.Report != nil {
			hasChanges = hasChanges || r.Report.HasChanges
			hasDestructions = hasDestructions || r.Report.destroys()
		}
	}
	return hasChanges, hasDestructions
}

func (d *DirReports) err() error {
	var failed []string
	for _, r := range d.Directories {
		if r.err != nil {
			failed = append(failed, r.Dir)
		}
	}
	if len(failed) == 0 {
		return nil
	}
	return fmt.Errorf("%d of %d directories failed: %s", len(failed), len(d.Directories), strings.Join(failed, ", "))
}

// counts returns create, update, replace, delete and the outcome.
func (r DirReport) counts() []string {
	if r.Report == nil {
		return []string{"?", "?", "?", "?", "failed"}
	}
	outcome := "no changes"
	if r.Report.HasChanges {
		outcome = "changes"
	}
	s := r.Report.Summary
	return []string{strconv.Itoa(s.Create), strconv.Itoa(s.Update), strconv.Itoa(s.Replace), strconv.Itoa(s.Delete), outcome}
}

func (d *DirReports) publishSummary(kind string) {
	if ci.SummaryEnabled() {
		ci.Summary(d.summary(kind))
	}
}

// summary shows every directory in one table, then the details of those that
// have any. Errors stay in the log, because Terraform quotes values in them.
func (d *DirReports) summary(kind string) string {
	icon := "✅"
	if hasChanges, hasDestructions := d.totals(); hasDestructions {
		icon = "⚠️"
	} else if hasChanges {
		icon = "📝"
	}
	if d.err() != nil {
		icon = "❌"
	}

	var rows [][]string
	var details strings.Builder
	for _, r := range d.Directories {
		rows = append(rows, append([]string{"`" + r.Dir + "`"}, r.counts()...))
		switch {
		case r.Report == nil:
			fmt.Fprintf(&details, "\n### `%s`\n\nFailed. The error is in the log.\n", r.Dir)
		case r.Report.HasChanges:
			fmt.Fprintf(&details, "\n### `%s`\n\n%s", r.Dir, changesTable(r.Report))
		}
	}
	table, skipped := "No directory changed.\n", ""
	if len(rows) > 0 {
		table = ci.Table([]string{"Directory", "Create", "Update", "Replace", "Delete", "Result"}, rows)
	}
	if len(d.Unchanged) > 0 {
		skipped = "\nSkipped, because nothing changed: `" + strings.Join(d.Unchanged, "`, `") + "`\n"
	}
	return fmt.Sprintf("## %s Terraform %s by directory\n\n", icon, kind) +
		table + details.String() + skipped
}
