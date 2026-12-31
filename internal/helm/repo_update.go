package helm

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/getter"
	repo "helm.sh/helm/v4/pkg/repo/v1"
)

func Repo_Update(args []string, helmConfigDir string, useAI bool) error {
	settings := helmSettings(helmConfigDir)

	pterm.Info.Println("Hang tight while we grab the latest from your chart repositories...")

	// Load repository file
	f, err := repo.LoadFile(settings.RepositoryConfig)
	if err != nil {
		if os.IsNotExist(err) {
			pterm.Error.Println("✗ No repositories found. You must add one first")
			return errors.New("no repositories found")
		}
		pterm.Error.Printfln("✗ Failed to load repository config: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("failed to load repository config: %v", err)
	}

	for _, name := range args {
		if !f.Has(name) {
			return fmt.Errorf("no repository named %q found", name)
		}
	}
	wanted := slices.DeleteFunc(f.Repositories, func(cfg *repo.Entry) bool {
		return len(args) > 0 && !slices.Contains(args, cfg.Name)
	})
	if len(wanted) == 0 {
		pterm.Error.Println("✗ No repositories found. You must add one first.")
		return errors.New("no repositories found")
	}

	totalRepos := len(wanted)
	pterm.Info.Printfln("Updating %d chart repositor%s...", totalRepos, pluralize(totalRepos, "y", "ies"))
	start := time.Now()
	var failedRepos []string
	for _, cfg := range wanted {
		if err := updateRepo(cfg, settings); err != nil {
			pterm.Warning.Printfln("⚠ Failed to update repository %s: %v", cfg.Name, err)
			failedRepos = append(failedRepos, cfg.Name)
			continue
		}
		pterm.Success.Printfln("✓ Successfully got an update from the %s chart repository", cfg.Name)
	}

	// Final summary
	elapsed := time.Since(start).Truncate(time.Millisecond)

	// Print detailed summary
	pterm.Println()
	pterm.Info.Println("Update Summary:")
	pterm.Info.Printf("  Total Repositories: %d\n", totalRepos)
	pterm.Info.Printf("  Successfully Updated: %d\n", totalRepos-len(failedRepos))

	if len(failedRepos) > 0 {
		pterm.Warning.Printf("  Failed Repositories: %s\n", strings.Join(failedRepos, ", "))
	}

	pterm.Info.Printf("  Total Time: %v\n", elapsed)

	if len(failedRepos) > 0 {
		pterm.Warning.Printfln("⚠ Repository update completed with %d failure%s", len(failedRepos), pluralize(len(failedRepos), "", "s"))
		return fmt.Errorf("failed to update %d repositories", len(failedRepos))
	}

	pterm.Success.Printfln("✓ Repository update completed successfully")
	return nil
}

func updateRepo(cfg *repo.Entry, settings *cli.EnvSettings) error {
	r, err := repo.NewChartRepository(cfg, getter.All(settings))
	if err != nil {
		return err
	}
	r.CachePath = settings.RepositoryCache
	pterm.Info.Printfln("Fetching latest index for %s...", cfg.Name)
	_, err = r.DownloadIndexFile()
	return err
}

// Helper function to handle pluralization
func pluralize(count int, singular, plural string) string {
	if count == 1 {
		return singular
	}
	return plural
}
