package sdkr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/docker"
	"github.com/clouddrove/smurf/internal/helm"
	"github.com/clouddrove/smurf/internal/result"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var (
	cleanupKeep           int
	cleanupOlderThan      string
	cleanupKeepTags       []string
	cleanupDelete         bool
	cleanupKubeContexts   []string
	cleanupNoClusterCheck bool
	cleanupOutputFormat   string
)

var cleanupCmd = &cobra.Command{
	Use:   "cleanup [REPOSITORY]",
	Short: "Remove old images from a registry, except those in use.",
	Long: `Cleanup lists the images of a repository that no rule keeps. It deletes them
only with --delete, and that cannot be undone.

These images always stay:
  - images that a Kubernetes cluster uses, also in earlier revisions of a
    Deployment, in a CronJob or in something scaled to zero
  - the newest ones (--keep)
  - images with a protected tag (--keep-tag)
  - images younger than --older-than
  - anything whose age is unknown, such as a build cache, a chart or a signature

It looks at the current cluster of the kubeconfig. If images of the repository
run in several clusters, name all of them with --kube-context.`,
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := result.ValidateFormat(cleanupOutputFormat); err != nil {
			return err
		}
		if cleanupOutputFormat == "json" {
			return result.Run("sdkr cleanup", func() (any, error) {
				report, err := runCleanup(cmd.Context(), args)
				if report == nil {
					return nil, err
				}
				return report, err
			})
		}
		report, err := runCleanup(cmd.Context(), args)
		if report != nil {
			printCleanup(report)
		}
		return err
	},
	Example: `
smurf sdkr cleanup ghcr.io/my-org/my-app
# Lists what would be removed, and deletes nothing

smurf sdkr cleanup ghcr.io/my-org/my-app --keep 20 --older-than 30d --keep-tag 'v*' --delete

smurf sdkr cleanup ghcr.io/my-org/my-app --kube-context staging --kube-context production --delete
# Keeps what runs in either cluster

smurf sdkr cleanup -o json
# Takes the repository from imageName in smurf.yaml
`,
}

func runCleanup(ctx context.Context, args []string) (*docker.CleanupReport, error) {
	repository, err := cleanupTarget(args)
	if err != nil {
		return nil, err
	}
	olderThan, err := parseAge(cleanupOlderThan)
	if err != nil {
		return nil, err
	}
	inUse, err := imagesInClusters(ctx)
	if err != nil {
		return nil, err
	}
	return docker.Cleanup(ctx, docker.CleanupOptions{
		Repository: repository, Keep: cleanupKeep, OlderThan: olderThan,
		KeepTags: cleanupKeepTags, InUse: inUse, Delete: cleanupDelete,
	})
}

// cleanupTarget returns the repository to clean up, and makes the credentials of
// smurf.yaml available.
func cleanupTarget(args []string) (string, error) {
	cfg, err := configs.LoadOptionalConfig(configs.FileName)
	if err != nil {
		return "", err
	}
	if err := configs.ExportMissing(map[string]string{
		"GITHUB_USERNAME": cfg.Sdkr.GithubUsername,
		"GITHUB_TOKEN":    cfg.Sdkr.GithubToken,
	}); err != nil {
		return "", err
	}
	if len(args) == 1 {
		return args[0], nil
	}
	if cfg.Sdkr.ImageName == "" {
		return "", fmt.Errorf("name a repository, or set sdkr.imageName in %s", configs.FileName)
	}
	repository, _, err := configs.ParseImage(cfg.Sdkr.ImageName)
	return repository, err
}

// imagesInClusters returns the images that must stay. If a cluster cannot be
// read, deleting stops: an image that is missing here would be lost.
func imagesInClusters(ctx context.Context) ([]string, error) {
	if cleanupNoClusterCheck {
		if len(cleanupKubeContexts) > 0 {
			return nil, errors.New("--kube-context and --no-cluster-check exclude each other")
		}
		pterm.Warning.WithWriter(os.Stderr).Println("No cluster is checked, so images that are in use can be listed.")
		return nil, nil
	}
	contexts := cleanupKubeContexts
	if len(contexts) == 0 {
		contexts = []string{""}
	}
	var images []string
	for _, c := range contexts {
		found, name, err := helm.ImagesInUse(ctx, c)
		switch {
		case err == nil:
			pterm.Info.WithWriter(os.Stderr).Printfln("Images that the cluster %q uses are kept.", name)
			images = append(images, found...)
		case cleanupDelete:
			return nil, fmt.Errorf("cannot tell which images the cluster %q uses, so nothing was deleted. Use --no-cluster-check if no cluster runs them: %w", name, err)
		default:
			pterm.Warning.WithWriter(os.Stderr).Printfln("Cannot read the cluster %q, so images that are in use can be listed: %v", name, err)
		}
	}
	return images, nil
}

// parseAge reads a duration such as 30d or 12h.
func parseAge(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n >= 0 && n <= 36500 {
			return time.Duration(n) * 24 * time.Hour, nil
		}
	} else if d, err := time.ParseDuration(s); err == nil && d >= 0 {
		return d, nil
	}
	return 0, fmt.Errorf("invalid --older-than %q: use days or hours, such as 30d or 12h", s)
}

func printCleanup(r *docker.CleanupReport) {
	rows := pterm.TableData{{"Tags", "Built", "Digest", "Result"}}
	add := func(images []docker.CleanupImage, outcome string) {
		for _, img := range images {
			built := "unknown"
			if img.Created != nil {
				built = img.Created.UTC().Format("2006-01-02 15:04")
			}
			text := outcome
			if img.Reason != "" {
				text = "keep: " + img.Reason
			}
			rows = append(rows, []string{strings.Join(img.Tags, ", "), built, img.Digest[:min(len(img.Digest), 19)], text})
		}
	}
	add(r.Keep, "")
	outcome := "remove"
	if r.Deleted {
		outcome = "removed"
	}
	add(r.Remove, outcome)
	_ = pterm.DefaultTable.WithHasHeader().WithData(rows).Render()

	switch {
	case len(r.Remove) == 0:
		pterm.Success.Printfln("Nothing to remove from %s.", r.Repository)
	case r.Deleted:
		pterm.Success.Printfln("Removed %d of %d images from %s.", len(r.Remove), len(r.Remove)+len(r.Keep), r.Repository)
	case !cleanupDelete:
		pterm.Info.Printfln("%d of %d images would be removed from %s. Nothing was deleted. Add --delete to do it.", len(r.Remove), len(r.Remove)+len(r.Keep), r.Repository)
	}
}

func init() {
	flags := cleanupCmd.Flags()
	flags.IntVar(&cleanupKeep, "keep", 10, "How many of the newest images to keep")
	flags.StringVar(&cleanupOlderThan, "older-than", "", "Remove only images built longer ago than this, for example 30d or 12h")
	flags.StringArrayVar(&cleanupKeepTags, "keep-tag", []string{}, "Keep images with a tag that matches this pattern, for example 'v*' (can be repeated)")
	flags.BoolVar(&cleanupDelete, "delete", false, "Delete the images. Without it they are only listed")
	flags.StringArrayVar(&cleanupKubeContexts, "kube-context", []string{}, "Keep the images that this cluster of the kubeconfig uses (can be repeated, default: the current one)")
	flags.BoolVar(&cleanupNoClusterCheck, "no-cluster-check", false, "Do not look for images that are in use")
	flags.StringVarP(&cleanupOutputFormat, "output", "o", "table", "output format (table|json)")
	flags.BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	_ = cleanupCmd.RegisterFlagCompletionFunc("output", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return []string{"table", "json"}, cobra.ShellCompDirectiveDefault
	})
	sdkrCmd.AddCommand(cleanupCmd)
}
