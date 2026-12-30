package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/docker"
	"github.com/clouddrove/smurf/internal/helm"
	"github.com/clouddrove/smurf/internal/result"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var deployCmd = &cobra.Command{
	Use:   "deploy",
	Short: "Deploy builds and pushes Docker image as per smurf.yaml, then optionally runs Helm deploy.",
	Long: `Deploy reads smurf.yaml and runs the full pipeline: build the Docker image,
push it to whichever registry is enabled (awsECR, dockerHub, ghcrRepo, or gcpRepo),
and then, if selm.deployHelm is true, install or upgrade the Helm release with the
new image repository and tag.

Use --timeout to control how long the push and Helm operations are allowed to run.`,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := result.ValidateFormat(deployOutputFormat); err != nil {
			return err
		}
		if deployOutputFormat == "json" {
			return result.Run("deploy", func() (any, error) {
				return runDeploy()
			})
		}
		_, err := runDeploy()
		return err
	},
	Example: `
  # Run the full build, push, and Helm deploy pipeline using smurf.yaml
  smurf deploy

  # Override the timeout for push and Helm operations (in seconds)
  smurf deploy --timeout 900

  # One JSON document on stdout, for scripts and AI agents (logs go to stderr)
  smurf deploy -o json
`,
}

// deployTimeout backs the deploy command's own --timeout flag.
var deployTimeout int

// deployOutputFormat backs deploy's --output flag.
var deployOutputFormat string

// deployUseAI backs deploy's --ai flag. deploy is the pipeline most worth
// explaining when it breaks, since a failure can come from a build, any of
// four registries, or the Helm release, and it previously passed false to
// every internal call so AI could never fire anywhere inside it.
var deployUseAI bool

// deployReport says how far the pipeline got. On failure, a missing image means
// the build or push failed, and a present one means the release step did.
type deployReport struct {
	Image   string              `json:"image,omitempty"`
	Release *helm.ReleaseReport `json:"release,omitempty"`
}

func runDeploy() (*deployReport, error) {
	report := &deployReport{}

	// Resolved once here and passed down explicitly. Nothing shares a
	// package-level timeout any more, so the value a helper receives is
	// always the one this command was given.
	deployTimeoutDuration := time.Duration(deployTimeout) * time.Second

	cfg, err := configs.LoadConfig(configs.FileName)
	if err != nil {
		return report, err
	}

	if cfg.Sdkr.ImageName == "" {
		return report, fmt.Errorf("no image name provided in smurf.yaml or CLI argument")
	}

	var imageRepo, imageTag string

	switch {
	case cfg.Sdkr.AwsECR:
		imageRepo, imageTag, err = handleECRPush(cfg)
	case cfg.Sdkr.DockerHub:
		imageRepo, imageTag, err = handleDockerHubPush(cfg, deployTimeoutDuration)
	case cfg.Sdkr.GHCRRepo:
		imageRepo, imageTag, err = handleGHCRPush(cfg, deployTimeoutDuration)
	case cfg.Sdkr.GCPRepo:
		imageRepo, imageTag, err = handleGCPPush(cfg)
	default:
		pterm.Warning.Println("No registry selected (awsECR/dockerHub/ghcrRepo/gcpRepo). Skipping image push.")
	}

	if err != nil {
		return report, err
	}

	if imageRepo != "" {
		report.Image = imageRepo + ":" + imageTag
	}

	if cfg.Selm.HelmDeploy {
		err := handleHelmDeploy(cfg, imageRepo, imageTag, deployTimeoutDuration)
		// Only JSON output reads the report, and building it calls the cluster.
		if deployOutputFormat == "json" {
			releaseName, namespace := helmTarget(cfg)
			report.Release = helm.NewReleaseReport(namespace, releaseName)
		}
		if err != nil {
			return report, err
		}
	}

	return report, nil
}

func init() {
	deployCmd.Flags().IntVar(&deployTimeout, "timeout", 600, "Timeout in seconds for push and Helm operations")
	deployCmd.Flags().BoolVar(&deployUseAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	deployCmd.Flags().StringVarP(&deployOutputFormat, "output", "o", "table", "output format (table|json)")
	_ = deployCmd.RegisterFlagCompletionFunc("output", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"table", "json"}, cobra.ShellCompDirectiveDefault
	})
	RootCmd.AddCommand(deployCmd)
}

func buildImageWithOpts(imageName, tag string) error {
	opts, err := prepareDockerBuild()
	if err != nil {
		return err
	}
	return docker.Build(imageName, tag, opts, deployUseAI)
}

func prepareDockerBuild() (docker.BuildOptions, error) {
	contextDir := configs.ContextDir
	if contextDir == "" {
		if wd, err := os.Getwd(); err == nil {
			contextDir = wd
		}
	}
	dockerfilePath := configs.DockerfilePath
	if dockerfilePath == "" {
		dockerfilePath = filepath.Join(contextDir, "Dockerfile")
	}

	buildArgs, err := configs.ParseCLIBuildArgs(configs.BuildArgs)
	if err != nil {
		return docker.BuildOptions{}, err
	}

	return docker.BuildOptions{
		ContextDir:     contextDir,
		DockerfilePath: dockerfilePath,
		NoCache:        configs.NoCache,
		BuildArgs:      buildArgs,
		Target:         configs.Target,
		Platform:       configs.Platform,
		Timeout:        time.Duration(configs.BuildTimeout) * time.Second,
	}, nil
}

func maybeCleanup(image string) {
	if configs.DeleteAfterPush {
		_ = docker.RemoveImage(image, deployUseAI)
		pterm.Info.Printf("🧹 Deleted local image: %s\n", image)
	}
}

func handleECRPush(cfg *configs.Config) (string, string, error) {
	pterm.Info.Println("📦 Handling AWS ECR push...")

	accountID, region, repo, tag, err := configs.ParseEcrImageRef(cfg.Sdkr.ImageName)
	if err != nil {
		return "", "", err
	}
	if tag == "" {
		tag = "latest"
	}

	localImage := fmt.Sprintf("%s:%s", repo, tag)
	pterm.Info.Printf("🔧 Building local image %s\n", localImage)
	if err := buildImageWithOpts(repo, tag); err != nil {
		return "", "", err
	}

	fullRemote := fmt.Sprintf("%s.dkr.ecr.%s.amazonaws.com/%s:%s", accountID, region, repo, tag)
	pterm.Info.Printf("🚀 Pushing to ECR: %s\n", fullRemote)

	if err := docker.PushImageToECR(fullRemote, region, repo, deployUseAI); err != nil {
		return "", "", err
	}

	pterm.Success.Printf("✅ Successfully pushed to ECR: %s\n", fullRemote)
	maybeCleanup(localImage)

	return fmt.Sprintf("%s.dkr.ecr.%s.amazonaws.com/%s", accountID, region, repo), tag, nil
}

func handleDockerHubPush(cfg *configs.Config, timeout time.Duration) (string, string, error) {
	pterm.Info.Println("📦 Handling DockerHub push...")

	imageName := cfg.Sdkr.ImageName
	repo, tag := imageName, "latest"
	if parts := strings.SplitN(imageName, ":", 2); len(parts) == 2 {
		repo, tag = parts[0], parts[1]
	}

	envVars := map[string]string{}
	if os.Getenv("DOCKER_USERNAME") == "" && cfg.Sdkr.DockerUsername != "" {
		envVars["DOCKER_USERNAME"] = cfg.Sdkr.DockerUsername
	}
	if os.Getenv("DOCKER_PASSWORD") == "" && cfg.Sdkr.DockerPassword != "" {
		envVars["DOCKER_PASSWORD"] = cfg.Sdkr.DockerPassword
	}
	if len(envVars) > 0 {
		if err := configs.ExportEnvironmentVariables(envVars); err != nil {
			return "", "", err
		}
	}

	pterm.Info.Printf("🔧 Building Docker image %s:%s\n", repo, tag)
	if err := buildImageWithOpts(repo, tag); err != nil {
		return "", "", err
	}

	fullImage := fmt.Sprintf("%s:%s", repo, tag)
	pterm.Info.Printf("🚀 Pushing image %s\n", fullImage)

	if err := docker.PushImage(docker.PushOptions{
		ImageName: fullImage,
		Timeout:   timeout,
	}, deployUseAI); err != nil {
		return "", "", err
	}

	pterm.Success.Printf("✅ Successfully pushed to DockerHub: %s\n", fullImage)
	maybeCleanup(fullImage)

	return repo, tag, nil
}

func handleGHCRPush(cfg *configs.Config, timeout time.Duration) (string, string, error) {
	pterm.Info.Println("📦 Handling GHCR push...")

	imageName := cfg.Sdkr.ImageName
	if !strings.HasPrefix(imageName, "ghcr.io/") {
		return "", "", errors.New("GHCR image must start with 'ghcr.io/'")
	}

	repo, tag := imageName, "latest"
	if parts := strings.SplitN(imageName, ":", 2); len(parts) == 2 {
		repo, tag = parts[0], parts[1]
	}

	ghcrEnvVars := map[string]string{}
	if os.Getenv("GITHUB_USERNAME") == "" && cfg.Sdkr.GithubUsername != "" {
		ghcrEnvVars["GITHUB_USERNAME"] = cfg.Sdkr.GithubUsername
	}
	if os.Getenv("GITHUB_TOKEN") == "" && cfg.Sdkr.GithubToken != "" {
		ghcrEnvVars["GITHUB_TOKEN"] = cfg.Sdkr.GithubToken
	}
	if len(ghcrEnvVars) > 0 {
		if err := configs.ExportEnvironmentVariables(ghcrEnvVars); err != nil {
			return "", "", err
		}
	}

	pterm.Info.Printf("🔧 Building GHCR image %s:%s\n", repo, tag)
	if err := buildImageWithOpts(repo, tag); err != nil {
		return "", "", err
	}

	fullImage := fmt.Sprintf("%s:%s", repo, tag)
	pterm.Info.Printf("🚀 Pushing %s to GHCR...\n", fullImage)

	if err := docker.PushToGHCR(docker.PushOptions{
		ImageName: fullImage,
		Timeout:   timeout,
	}, deployUseAI); err != nil {
		return "", "", err
	}

	pterm.Success.Printf("✅ Successfully pushed to GHCR: %s\n", fullImage)
	maybeCleanup(fullImage)

	return repo, tag, nil
}

func handleGCPPush(cfg *configs.Config) (string, string, error) {
	pterm.Info.Println("📦 Handling GCP push...")

	imageName := cfg.Sdkr.ImageName
	repo, tag := imageName, "latest"

	// Parse tag
	if parts := strings.SplitN(imageName, ":", 2); len(parts) == 2 {
		repo, tag = parts[0], parts[1]
	}

	// Validate GCP Registry
	if !strings.HasPrefix(repo, "gcr.io/") && !strings.Contains(repo, "-docker.pkg.dev/") {
		return "", "", fmt.Errorf("invalid GCP registry. Must be gcr.io/ or *.pkg.dev")
	}

	// Extract local build image name
	localRepo := repo
	if strings.Contains(repo, "/") {
		parts := strings.Split(repo, "/")
		localRepo = parts[len(parts)-1]
	}

	// Build local image
	localImageRef := fmt.Sprintf("%s:%s", localRepo, tag)
	pterm.Info.Printf("🔧 Building image %s\n", localImageRef)
	if err := buildImageWithOpts(localRepo, tag); err != nil {
		return "", "", err
	}

	// FULL GCP image reference
	fullRemote := fmt.Sprintf("%s:%s", repo, tag)
	pterm.Info.Printf("🔖 Tagging image: %s → %s\n", localImageRef, fullRemote)

	// Tag
	tagOpts := docker.TagOptions{Source: localImageRef, Target: fullRemote}
	if err := docker.TagImage(tagOpts, deployUseAI); err != nil {
		return "", "", fmt.Errorf("failed to tag image: %w", err)
	}

	// PUSH using GCP-specific function (like ECR does 🎯)
	if err := docker.PushImageToGCR(configs.ProjectID, fullRemote, deployUseAI); err != nil {
		return "", "", err
	}

	pterm.Success.Printf("✅ Successfully pushed to GCP: %s\n", fullRemote)
	maybeCleanup(localImageRef)

	// Return repository + tag like ECR function does
	return repo, tag, nil
}

// helmTarget resolves the release name and namespace a deploy acts on.
func helmTarget(cfg *configs.Config) (releaseName, namespace string) {
	releaseName, namespace = cfg.Selm.ReleaseName, cfg.Selm.Namespace
	if releaseName == "" && cfg.Selm.ChartName != "" {
		releaseName = filepath.Base(cfg.Selm.ChartName)
	}
	if namespace == "" {
		namespace = "default"
	}
	return releaseName, namespace
}

func handleHelmDeploy(data *configs.Config, imageRepo, imageTag string, timeout time.Duration) error {
	pterm.Info.Println("Starting Helm deployment...")

	if strings.Contains(imageRepo, ":") {
		parts := strings.SplitN(imageRepo, ":", 2)
		imageRepo = parts[0]
		pterm.Info.Printf("🧹 Cleaned image repo: %s (removed internal tag)\n", imageRepo)
	}

	releaseName, namespace := helmTarget(data)
	chartPath := data.Selm.ChartName
	if releaseName == "" || chartPath == "" {
		return errors.New("release name or chart path missing in config")
	}

	valuesFilePath, err := getValuesFilePath(data.Selm, chartPath)
	if err != nil {
		return err
	}

	if imageRepo != "" && imageTag != "" {
		if err := updateValuesYamlFile(valuesFilePath, imageRepo, imageTag); err != nil {
			return fmt.Errorf("failed to update values.yaml: %v", err)
		}
		pterm.Success.Println("✅ Updated values.yaml with new image details")
	}

	timeoutDuration := timeout
	valuesFiles := helmValuesFiles(chartPath, valuesFilePath)

	exists, err := helm.HelmReleaseExists(releaseName, namespace, configs.Debug, deployUseAI)
	if err != nil {
		return err
	}

	if !exists {
		pterm.Info.Printf("Installing Helm release %s...\n", releaseName)
		return helm.HelmInstall(
			releaseName,
			chartPath,
			namespace,
			valuesFiles,
			timeoutDuration,
			configs.Atomic,
			configs.Debug,
			configs.Set,
			configs.SetLiteral,
			"",
			"",
			true,
			false,
		)
	}

	pterm.Info.Printf("Upgrading Helm release %s...\n", releaseName)
	return helm.HelmUpgrade(
		releaseName,
		chartPath,
		namespace,
		configs.Set,
		valuesFiles,
		configs.SetLiteral,
		true,
		configs.Atomic,
		timeoutDuration,
		configs.Debug,
		"",
		"",
		true,
		3,
		false,
		false,
		false, // verify readiness
	)
}

// helmValuesFiles returns the values files to pass to Helm. Helm reads the
// chart's own values.yaml by itself; any other file, such as selm.fileName, has
// to be passed or the image just written into it is never deployed.
func helmValuesFiles(chartPath, valuesFilePath string) []string {
	if filepath.Clean(valuesFilePath) == filepath.Join(chartPath, "values.yaml") {
		return configs.File
	}
	return append([]string{valuesFilePath}, configs.File...)
}

// updateValuesYamlFile updates image.repository and image.tag fields in values.yaml safely.
func updateValuesYamlFile(valuesFilePath, imageRepo, imageTag string) error {
	if imageRepo == "" && imageTag == "" {
		pterm.Warning.Println("⚠️ No imageRepo or imageTag provided, skipping values.yaml update.")
		return nil
	}

	pterm.Info.Printf("🔧 Updating values.yaml: %s\n", valuesFilePath)

	file, err := os.Open(valuesFilePath)
	if err != nil {
		return fmt.Errorf("failed to open values.yaml: %v", err)
	}
	defer file.Close()

	var updatedLines []string
	inImageSection := false
	repoUpdated, tagUpdated := false, false

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)

		// detect "image:" section
		if strings.HasPrefix(trimmed, "image:") {
			inImageSection = true
			updatedLines = append(updatedLines, line)
			continue
		}

		if inImageSection {
			// repository line
			if strings.HasPrefix(trimmed, "repository:") && imageRepo != "" {
				indent := strings.Repeat(" ", len(line)-len(strings.TrimLeft(line, " ")))
				line = fmt.Sprintf("%srepository: %s", indent, imageRepo)
				repoUpdated = true
			}

			// tag line
			if strings.HasPrefix(trimmed, "tag:") && imageTag != "" {
				indent := strings.Repeat(" ", len(line)-len(strings.TrimLeft(line, " ")))
				line = fmt.Sprintf("%stag: \"%s\"", indent, imageTag)
				tagUpdated = true
			}

			// exit image section if next top-level key found
			if trimmed != "" && !strings.HasPrefix(trimmed, "#") &&
				!strings.HasPrefix(trimmed, "repository:") &&
				!strings.HasPrefix(trimmed, "tag:") &&
				!strings.HasPrefix(line, " ") {
				inImageSection = false
			}
		}

		updatedLines = append(updatedLines, line)
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("error reading values.yaml: %v", err)
	}

	// if repository/tag not found, append new image section
	if !repoUpdated || !tagUpdated {
		updatedLines = append(updatedLines, "")
		updatedLines = append(updatedLines, "image:")
		if !repoUpdated && imageRepo != "" {
			updatedLines = append(updatedLines, fmt.Sprintf("  repository: %s", imageRepo))
		}
		if !tagUpdated && imageTag != "" {
			updatedLines = append(updatedLines, fmt.Sprintf("  tag: \"%s\"", imageTag))
		}
	}

	// write back
	output := strings.Join(updatedLines, "\n")
	if err := os.WriteFile(valuesFilePath, []byte(output), 0644); err != nil {
		return fmt.Errorf("failed to write updated values.yaml: %v", err)
	}

	pterm.Success.Printf("✅ Updated values.yaml successfully:\n  repository: %s\n  tag: %s\n", imageRepo, imageTag)
	return nil
}

// Helper function to get values file path
func getValuesFilePath(selmConfig configs.SelmConfig, chartPath string) (string, error) {
	// If fileName is provided in config, use it
	if selmConfig.FileName != "" {
		// Check if it's an absolute path
		if filepath.IsAbs(selmConfig.FileName) {
			if _, err := os.Stat(selmConfig.FileName); err == nil {
				return selmConfig.FileName, nil
			}
		}

		// If it's relative, check if it exists relative to current directory
		if _, err := os.Stat(selmConfig.FileName); err == nil {
			return selmConfig.FileName, nil
		}

		// If not found, try relative to chart path
		chartDir := filepath.Dir(chartPath)
		potentialPath := filepath.Join(chartDir, selmConfig.FileName)
		if _, err := os.Stat(potentialPath); err == nil {
			return potentialPath, nil
		}

		// Try the path as is (might be relative to current working directory)
		return selmConfig.FileName, nil
	}

	// Default values.yaml in chart directory
	chartDir := filepath.Dir(chartPath)
	defaultValuesPath := filepath.Join(chartDir, "values.yaml")
	if _, err := os.Stat(defaultValuesPath); err == nil {
		return defaultValuesPath, nil
	}

	// If chart is a directory, look for values.yaml inside it
	if info, err := os.Stat(chartPath); err == nil && info.IsDir() {
		defaultValuesPath := filepath.Join(chartPath, "values.yaml")
		if _, err := os.Stat(defaultValuesPath); err == nil {
			return defaultValuesPath, nil
		}
	}

	return "", fmt.Errorf("could not find values.yaml file. Please specify fileName in config")
}
