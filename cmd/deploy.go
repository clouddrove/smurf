package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/changes"
	"github.com/clouddrove/smurf/internal/ci"
	"github.com/clouddrove/smurf/internal/docker"
	"github.com/clouddrove/smurf/internal/helm"
	"github.com/clouddrove/smurf/internal/result"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var deployCmd = &cobra.Command{
	Use:   "deploy",
	Short: "Deploy builds and pushes Docker image as per smurf.yaml, then optionally runs Helm deploy.",
	Long: `Deploy reads smurf.yaml and runs the full pipeline: build the Docker image,
push it to whichever registry is enabled (awsECR, dockerHub, registry, ghcrRepo, or gcpRepo),
and then, if selm.deployHelm is true, install or upgrade the Helm release with the
new image repository and tag.

Use --timeout to control how long the push and Helm operations are allowed to run.`,
	SilenceUsage: true,
	Args: func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 && len(deployDirs) > 0 {
			return fmt.Errorf("unexpected argument %q: repeat --dir, or quote the pattern as in --dir 'services/*'", args[0])
		}
		return nil
	},
	PreRunE: func(cmd *cobra.Command, args []string) error {
		if len(deployDirs) > 0 {
			return nil // each service checks its own smurf.yaml
		}
		_, err := CheckEnvironment(cmd)
		return Report(cmd, err)
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := result.ValidateFormat(deployOutputFormat); err != nil {
			return err
		}
		if deployOutputFormat == "json" {
			return result.Run("deploy", func() (any, error) {
				if len(deployDirs) > 0 {
					return runDeployServices(cmd.Context(), cmd.Flags())
				}
				return deploy(cmd)
			})
		}
		if len(deployDirs) > 0 {
			_, err := runDeployServices(cmd.Context(), cmd.Flags())
			return err
		}
		_, err := deploy(cmd)
		return err
	},
	Example: `
  # Run the full build, push, and Helm deploy pipeline using smurf.yaml
  smurf deploy

  # Use the "prod" environment of smurf.yaml
  smurf deploy --env prod

  # In a repository with several services, skip those that did not change
  smurf deploy --changed-since HEAD~1

  # Several services, each with its own smurf.yaml, two at a time
  smurf deploy --dir='services/*' --parallel 2

  # On a pull request: show what each changed service would change
  smurf deploy --dir='services/*' --changed-since origin/main --dry-run --comment

  # Override the timeout for push and Helm operations (in seconds)
  smurf deploy --timeout 900

  # One JSON document on stdout, for scripts and AI agents (logs go to stderr)
  smurf deploy -o json
`,
}

// deployDirs and deployParallel back --dir and --parallel.
var (
	deployDirs     []string
	deployParallel int
)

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
	// Skipped is true when --changed-since found nothing to deploy.
	Skipped bool `json:"skipped,omitempty"`
	// DryRun is true when nothing was done, and Changes says what would be.
	DryRun  bool             `json:"dry_run,omitempty"`
	Changes *helm.DiffReport `json:"changes,omitempty"`
}

// deployDryRun and deployComment back --dry-run and --comment.
var deployDryRun, deployComment bool

// deployChangedSince backs deploy's --changed-since flag.
var deployChangedSince string

// deploy is runDeploy, unless --changed-since finds that nothing changed.
func deploy(c *cobra.Command) (*deployReport, error) {
	run := runDeploy
	if deployDryRun {
		run = func() (*deployReport, error) { return previewDeploy(c.Context()) }
	} else if deployComment {
		return &deployReport{}, errors.New("--comment needs --dry-run")
	}
	if !c.Flags().Changed("changed-since") {
		return run()
	}
	cfg, err := configs.LoadConfig(configs.FileName)
	if err != nil {
		return &deployReport{}, err
	}
	unchanged, err := changes.Unchanged(c.Context(), deployChangedSince, deployInputs(cfg)...)
	if err != nil {
		return &deployReport{}, err
	}
	ci.Output("skipped", strconv.FormatBool(unchanged))
	if unchanged {
		pterm.Info.Printfln("Nothing changed since %s, so there is nothing to deploy.", deployChangedSince)
		return &deployReport{Skipped: true}, nil
	}
	return run()
}

// chartFileDependency matches the path of a chart that Chart.yaml takes from
// another directory.
var chartFileDependency = regexp.MustCompile(`file://([^\s"']+)`)

// deployInputs returns the local paths that decide what gets deployed. The
// first one is the build context.
func deployInputs(cfg *configs.Config) []string {
	paths := []string{"."} // where smurf.yaml is
	if s := cfg.Sdkr; s.Context != "" {
		paths = []string{s.Context, "."}
	}
	if s := cfg.Sdkr; s.Dockerfile != "" {
		paths = append(paths, filepath.Join(s.Context, s.Dockerfile))
	}
	if !cfg.Selm.HelmDeploy {
		return paths
	}
	chart := cfg.Selm.ChartName
	for _, name := range append([]string{cfg.Selm.FileName}, cfg.Selm.ValuesFiles...) {
		if values, err := findValuesFile(name, chart); err == nil {
			paths = append(paths, values)
		}
	}
	if cfg.Selm.Kustomize != "" {
		paths = append(paths, cfg.Selm.Kustomize)
	}
	if info, err := os.Stat(chart); err != nil || !info.IsDir() {
		return paths // from a repository
	}
	paths = append(paths, chart)
	body, err := os.ReadFile(filepath.Join(chart, "Chart.yaml")) // #nosec G304 -- the chart named in smurf.yaml
	if err != nil {
		return paths
	}
	for _, m := range chartFileDependency.FindAllStringSubmatch(string(body), -1) {
		paths = append(paths, filepath.Join(chart, m[1]))
	}
	return paths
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

	if enabled := enabledRegistries(cfg.Sdkr); len(enabled) > 1 {
		pterm.Warning.Printfln("%s enables more than one registry (%s). Deploy pushes to the first one only. An environment also gets the ones enabled in the base section, so set those to false in it",
			configs.FileName, strings.Join(enabled, ", "))
	}

	var imageRepo, imageTag string

	switch {
	case cfg.Sdkr.AwsECR:
		imageRepo, imageTag, err = handleECRPush(cfg, deployTimeoutDuration)
	case cfg.Sdkr.DockerHub, cfg.Sdkr.Registry:
		imageRepo, imageTag, err = handleDockerHubPush(cfg, deployTimeoutDuration)
	case cfg.Sdkr.GHCRRepo:
		imageRepo, imageTag, err = handleGHCRPush(cfg, deployTimeoutDuration)
	case cfg.Sdkr.GCPRepo:
		imageRepo, imageTag, err = handleGCPPush(cfg, deployTimeoutDuration)
	default:
		pterm.Warning.Println("No registry selected (awsECR/dockerHub/registry/ghcrRepo/gcpRepo). Skipping image push.")
	}

	if err != nil {
		return report, err
	}

	if imageRepo != "" && cfg.Selm.ImageDigest {
		digest := docker.PushedDigest(imageRepo + ":" + imageTag)
		if digest == "" {
			return report, fmt.Errorf("selm.imageDigest is set, but the registry did not return the digest of %s:%s", imageRepo, imageTag)
		}
		imageTag += "@" + digest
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

// enabledRegistries names the registry fields that are true.
func enabledRegistries(s configs.SdkrConfig) []string {
	var names []string
	for _, r := range []struct {
		name string
		on   bool
	}{{"awsECR", s.AwsECR}, {"dockerHub", s.DockerHub}, {"registry", s.Registry}, {"ghcrRepo", s.GHCRRepo}, {"gcpRepo", s.GCPRepo}} {
		if r.on {
			names = append(names, r.name)
		}
	}
	return names
}

func init() {
	deployCmd.Flags().IntVar(&deployTimeout, "timeout", 600, "Timeout in seconds for push and Helm operations")
	deployCmd.Flags().StringVar(&deployChangedSince, "changed-since", "", "Do nothing when the current directory and the chart did not change since this Git branch, tag or commit")
	deployCmd.Flags().StringArrayVar(&deployDirs, "dir", nil, "Deploy the service in this directory, which has its own smurf.yaml (can be repeated, or a quoted glob such as 'services/*')")
	deployCmd.Flags().IntVar(&deployParallel, "parallel", 1, "How many services to deploy at the same time")
	deployCmd.Flags().BoolVar(&deployDryRun, "dry-run", false, "Build and change nothing, and show what the deploy would change in the cluster")
	deployCmd.Flags().BoolVar(&deployComment, "comment", false, "With --dry-run, write the changes as a comment to the pull or merge request, and update it on the next run (GitHub Actions and GitLab CI)")
	deployCmd.Flags().BoolVar(&deployUseAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	deployCmd.Flags().StringVarP(&deployOutputFormat, "output", "o", "table", "output format (table|json)")
	_ = deployCmd.RegisterFlagCompletionFunc("output", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"table", "json"}, cobra.ShellCompDirectiveDefault
	})
	RootCmd.AddCommand(deployCmd)
}

func buildImageWithOpts(imageName, tag string) error {
	opts, err := BuildOptions()
	if err != nil {
		return err
	}
	return docker.Build(imageName, tag, opts, deployUseAI)
}

func maybeCleanup(image string) {
	if configs.DeleteAfterPush {
		_ = docker.RemoveImage(image, deployUseAI)
		pterm.Info.Printf("🧹 Deleted local image: %s\n", image)
	}
}

func handleECRPush(cfg *configs.Config, timeout time.Duration) (string, string, error) {
	pterm.Info.Println("📦 Handling AWS ECR push...")

	image := cfg.Sdkr.ImageName
	_, region, ecrRepo, _, err := configs.ParseEcrImageRef(image)
	if err != nil {
		return "", "", err
	}
	repo, tag, err := configs.ParseImage(image)
	if err != nil {
		return "", "", err
	}

	image = repo + ":" + tag // the tag may have been left out

	// Built under its full name, because that is the image the push reads.
	pterm.Info.Printf("🔧 Building image %s\n", image)
	if err := buildImageWithOpts(repo, tag); err != nil {
		return "", "", err
	}

	pterm.Info.Printf("🚀 Pushing to ECR: %s\n", image)
	if err := docker.PushImageToECR(docker.PushOptions{ImageName: image, Timeout: timeout}, region, ecrRepo, deployUseAI); err != nil {
		return "", "", err
	}

	pterm.Success.Printf("✅ Successfully pushed to ECR: %s\n", image)
	maybeCleanup(image)

	return repo, tag, nil
}

func handleDockerHubPush(cfg *configs.Config, timeout time.Duration) (string, string, error) {
	pterm.Info.Println("📦 Handling registry push...")

	imageName := cfg.Sdkr.ImageName
	repo, tag, err := configs.ParseImage(imageName)
	if err != nil {
		return "", "", err
	}

	if err := docker.CheckHubImage(imageName); err != nil {
		return "", "", err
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

	if err := docker.CheckLogin(imageName); err != nil {
		return "", "", err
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

	pterm.Success.Printf("✅ Successfully pushed: %s\n", fullImage)
	maybeCleanup(fullImage)

	return repo, tag, nil
}

func handleGHCRPush(cfg *configs.Config, timeout time.Duration) (string, string, error) {
	pterm.Info.Println("📦 Handling GHCR push...")

	imageName := cfg.Sdkr.ImageName
	if !strings.HasPrefix(imageName, "ghcr.io/") {
		return "", "", errors.New("GHCR image must start with 'ghcr.io/'")
	}

	repo, tag, err := configs.ParseImage(imageName)
	if err != nil {
		return "", "", err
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

func handleGCPPush(cfg *configs.Config, timeout time.Duration) (string, string, error) {
	pterm.Info.Println("📦 Handling GCP push...")

	imageName := cfg.Sdkr.ImageName
	repo, tag, err := configs.ParseImage(imageName)
	if err != nil {
		return "", "", err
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
	if err := docker.PushImageToGCR(docker.PushOptions{ImageName: fullRemote, Timeout: timeout}, deployUseAI); err != nil {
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

	releaseName, namespace := helmTarget(data)
	chartPath := data.Selm.ChartName
	if releaseName == "" || chartPath == "" {
		return errors.New("release name or chart path missing in config")
	}

	valuesFilePath, valuesFiles, err := helmValues(data.Selm)
	if err != nil {
		return err
	}

	helm.Kustomize, helm.UpdateCRDs = data.Selm.Kustomize, data.Selm.UpdateCRDs
	setLiteral := configs.SetLiteral
	if imageRepo != "" && imageTag != "" && helm.EncryptedValues(valuesFilePath) {
		setLiteral = append(setLiteral, imageSettings(imageRepo, imageTag)...)
	} else if imageRepo != "" && imageTag != "" {
		if err := updateValuesYamlFile(valuesFilePath, imageRepo, imageTag); err != nil {
			return fmt.Errorf("failed to update values.yaml: %v", err)
		}
		pterm.Success.Println("✅ Updated values.yaml with new image details")
	}

	timeoutDuration := timeout

	exists, err := helm.HelmReleaseExists(releaseName, namespace, configs.Debug)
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
			data.Selm.Atomic,
			configs.Debug,
			configs.Set,
			setLiteral,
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
		setLiteral,
		true,
		data.Selm.Atomic,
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

// helmValues returns the values file that gets the image, and all files to pass
// to Helm. Helm reads the chart's own values.yaml by itself; any other file, such
// as selm.fileName, has to be passed or the image in it is never deployed.
func helmValues(selm configs.SelmConfig) (main string, files []string, err error) {
	main, err = findValuesFile(selm.FileName, selm.ChartName)
	if err != nil {
		return "", nil, err
	}
	if filepath.Clean(main) != filepath.Join(selm.ChartName, "values.yaml") || helm.EncryptedValues(main) {
		files = append(files, main)
	}
	for _, name := range selm.ValuesFiles {
		path, err := findValuesFile(name, selm.ChartName)
		if err != nil {
			return "", nil, err
		}
		files = append(files, path)
	}
	return main, append(files, configs.File...), nil
}

func imageSettings(repo, tag string) []string {
	return []string{"image.repository=" + repo, "image.tag=" + tag}
}

// updateValuesYamlFile sets image.repository and image.tag in a values file.
func updateValuesYamlFile(valuesFilePath, imageRepo, imageTag string) error {
	pterm.Info.Printf("🔧 Updating values.yaml: %s\n", valuesFilePath)

	data, err := os.ReadFile(valuesFilePath) // #nosec G304 -- the values file named in the user's own smurf.yaml
	if err != nil {
		return fmt.Errorf("failed to open values.yaml: %w", err)
	}
	updated, err := setValuesImage(data, imageRepo, imageTag)
	if err != nil {
		return fmt.Errorf("%s: %w", valuesFilePath, err)
	}
	if err := os.WriteFile(valuesFilePath, updated, 0644); err != nil { // #nosec G306 G703 -- the values file of the user's own smurf.yaml; it is not secret and an existing file keeps its mode
		return fmt.Errorf("failed to write updated values.yaml: %w", err)
	}

	pterm.Success.Printf("✅ Updated values.yaml successfully:\n  repository: %s\n  tag: %s\n", imageRepo, imageTag)
	return nil
}

// setValuesImage sets repository and tag of the top-level image and leaves the
// rest alone. Encoding the parsed document again would drop blank lines and
// change the indentation, so only the lines concerned are edited. If the result
// does not mean the same, as with "image: {tag: v1}", the encoded one is used.
func setValuesImage(data []byte, repo, tag string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if doc.Kind == 0 || doc.Content[0].Tag == "!!null" {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("the values file has no keys at the top level")
	}

	fields := []valuesField{{"repository", repo, repo, 0}, {"tag", tag, `"` + tag + `"`, yaml.DoubleQuotedStyle}}
	key, image := mapEntry(root, "image")
	if key == nil {
		key, image = &yaml.Node{Kind: yaml.ScalarNode, Value: "image"}, &yaml.Node{Kind: yaml.MappingNode}
		root.Content = append(root.Content, key, image)
	}
	if image.Tag == "!!null" {
		*image = yaml.Node{Kind: yaml.MappingNode}
	}
	if image.Kind != yaml.MappingNode {
		return nil, errors.New("image must be a mapping with repository and tag")
	}
	edited := editImageLines(string(data), key, image, fields)

	for _, f := range fields {
		k, v := mapEntry(image, f.name)
		if k == nil {
			v = &yaml.Node{}
			image.Content = append(image.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: f.name}, v)
		}
		*v = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: f.value, Style: f.style, Anchor: v.Anchor, LineComment: v.LineComment}
	}
	var encoded bytes.Buffer
	enc := yaml.NewEncoder(&encoded)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}

	var want, got any
	if err := yaml.Unmarshal(encoded.Bytes(), &want); err != nil {
		return nil, err
	}
	if yaml.Unmarshal(edited, &got) == nil && reflect.DeepEqual(got, want) {
		return edited, nil
	}
	return encoded.Bytes(), nil
}

// valuesField is a field of image, with its value as plain text and as YAML.
type valuesField struct {
	name, value, yaml string
	style             yaml.Style
}

// editImageLines writes the fields into the text of a values file. Key and
// image are the nodes of the top-level image; a key without a line is new.
func editImageLines(text string, key, image *yaml.Node, fields []valuesField) []byte {
	if key.Line == 0 {
		if text != "" {
			text = strings.TrimSuffix(text, "\n") + "\n\n"
		}
		text += "image:\n"
		for _, f := range fields {
			text += "  " + f.name + ": " + f.yaml + "\n"
		}
		return []byte(text)
	}

	column := key.Column + 2
	if len(image.Content) > 0 {
		column = image.Content[0].Column
	}
	indent := strings.Repeat(" ", column-1)

	lines := strings.Split(text, "\n")
	var missing []string
	for _, f := range fields {
		line := indent + f.name + ": " + f.yaml
		k, v := mapEntry(image, f.name)
		if k == nil {
			missing = append(missing, line)
			continue
		}
		if comment := v.LineComment + k.LineComment; comment != "" {
			line += " " + comment
		}
		lines[k.Line-1] = line
	}
	return []byte(strings.Join(slices.Insert(lines, key.Line, missing...), "\n"))
}

// mapEntry returns the key and value nodes of name, or nil when there is none.
func mapEntry(mapping *yaml.Node, name string) (key, value *yaml.Node) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == name {
			return mapping.Content[i], mapping.Content[i+1]
		}
	}
	return nil, nil
}

// findValuesFile finds a values file of smurf.yaml, or without a name the
// values.yaml of the chart.
func findValuesFile(name, chartPath string) (string, error) {
	var candidates []string
	if name == "" {
		name = "values.yaml"
	} else {
		candidates = append(candidates, name)
	}
	if !filepath.IsAbs(name) {
		candidates = append(candidates, filepath.Join(chartPath, name), filepath.Join(filepath.Dir(chartPath), name))
	}
	for _, path := range candidates {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("could not find the values file, looked for %s: set selm.fileName in %s", strings.Join(candidates, ", "), configs.FileName)
}
