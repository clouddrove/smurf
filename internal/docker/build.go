package docker

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/docker/docker/api/types/build"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/jsonmessage"
	"github.com/moby/patternmatcher"
	"github.com/moby/patternmatcher/ignorefile"
)

func color(code, msg string) string { return "\033[" + code + "m" + msg + "\033[0m" }
func green(msg string) string       { return color("32", msg) }
func red(msg string) string         { return color("31", msg) }
func cyan(msg string) string        { return color("36", msg) }
func blue(msg string) string        { return color("34", msg) }
func magenta(msg string) string     { return color("35", msg) }
func bold(msg string) string        { return color("1", msg) }

// Step tracker with enhanced error coloring
type stepTracker struct {
	current int
	total   int
	start   time.Time
}

func newStepTracker(total int) *stepTracker {
	return &stepTracker{
		total: total,
		start: time.Now(),
	}
}

func (st *stepTracker) logStep(msg string) {
	st.current++
	fmt.Printf("\n%s %s\n", cyan(fmt.Sprintf("STEP %d/%d:", st.current, st.total)), bold(msg))
}

func (st *stepTracker) completeStep(success bool, msg string) {
	elapsed := time.Since(st.start).Round(time.Millisecond)

	if success {
		fmt.Printf("%s %s (%s)\n", green("✓"), msg, cyan(elapsed.String()))
	} else {
		// Make entire failed step red including timestamp
		fullMsg := fmt.Sprintf("✗ %s (%s)", msg, elapsed.String())
		fmt.Printf("%s\n", red(fullMsg))
	}
	st.start = time.Now()
}

func printDivider() {
	fmt.Println(green("⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯⎯"))
}

func printBuildSummary(inspect image.InspectResponse, fullImageName string) {
	printDivider()
	fmt.Printf("%s %s\n\n", green(bold("✓ BUILD SUCCESS")), magenta(fmt.Sprintf("%s [%.12s]", fullImageName, strings.TrimPrefix(inspect.ID, "sha256:"))))

	fmt.Printf("%s %s\n", blue("▸ Platform:"), strings.TrimSuffix(inspect.Os+"/"+inspect.Architecture+"/"+inspect.Variant, "/"))

	createdTime, err := time.Parse(time.RFC3339Nano, inspect.Created)
	if err == nil {
		fmt.Printf("%s %s\n", blue("▸ Created:"), createdTime.Format("2006-01-02 15:04:05"))
	} else {
		fmt.Printf("%s %s\n", blue("▸ Created:"), inspect.Created)
	}

	fmt.Printf("%s %.2f MB\n", blue("▸ Size:"), float64(inspect.Size)/1024/1024)
	fmt.Printf("%s %d\n", blue("▸ Layers:"), len(inspect.RootFS.Layers))

	if len(inspect.Config.Labels) > 0 {
		fmt.Printf("\n%s\n", blue("Labels:"))
		for k, v := range inspect.Config.Labels {
			fmt.Printf("  %s: %s\n", cyan(k), v)
		}
	}

	printDivider()
}

func Build(imageName, tag string, opts BuildOptions, useAI bool) error {
	ctx, cancel := timeoutContext(opts.Timeout)
	defer cancel()

	buildKit, err := useBuildKit(ctx, opts)
	if err != nil {
		return err
	}
	steps, build := 3, classicBuild
	if buildKit {
		steps, build = 2, buildKitBuild // BuildKit reads the context and .dockerignore itself
	}
	tracker := newStepTracker(steps)

	fullImageName := fmt.Sprintf("%s:%s", imageName, tag)
	if err := connectAndBuild(ctx, tracker, fullImageName, opts, build); err != nil {
		// The caller prints the error itself.
		tracker.completeStep(false, "Build failed")
		ai.AIExplainError(useAI, err.Error())
		return err
	}
	return nil
}

type builder func(ctx context.Context, cli *client.Client, tracker *stepTracker, image string, opts BuildOptions) error

func connectAndBuild(ctx context.Context, tracker *stepTracker, image string, opts BuildOptions, build builder) error {
	tracker.logStep("Initializing build...")
	cli, err := client.NewClientWithOpts(clientOpts()...)
	if err != nil {
		return fmt.Errorf("failed to create the Docker client: %w", err)
	}
	defer cli.Close()

	// Only for information. If Docker cannot be reached, the build says so.
	if version, err := cli.ServerVersion(ctx); err == nil {
		tracker.completeStep(true, fmt.Sprintf("Connected to Docker [version: %s, API: %s]", version.Version, version.APIVersion))
	}

	if err := build(ctx, cli, tracker, image, opts); err != nil {
		return err
	}
	inspect, err := cli.ImageInspect(ctx, image)
	if err != nil {
		return fmt.Errorf("failed to inspect the image: %w", err)
	}
	printBuildSummary(inspect, image)
	return nil
}

func buildKitBuild(ctx context.Context, _ *client.Client, tracker *stepTracker, image string, opts BuildOptions) error {
	tracker.logStep("Running Docker build with BuildKit...")
	cached, err := buildWithBuildKit(ctx, image, opts)
	if err != nil {
		return fmt.Errorf("build failed: %w", err)
	}
	tracker.completeStep(true, fmt.Sprintf("Docker build completed successfully [steps from cache: %d]", cached))
	return nil
}

func classicBuild(ctx context.Context, cli *client.Client, tracker *stepTracker, image string, opts BuildOptions) error {
	if err := checkPlatform(opts.Platform); err != nil {
		return err
	}
	dockerfile, err := filepath.Rel(opts.ContextDir, opts.DockerfilePath)
	if err != nil {
		return fmt.Errorf("invalid Dockerfile path: %w", err)
	}

	tracker.logStep("Creating build context...")
	ignored, err := readDockerignore(opts.ContextDir, opts.DockerfilePath)
	if err != nil {
		return err
	}
	excludes := slices.Concat(opts.Excludes, ignored)
	if len(excludes) > 0 {
		fmt.Printf("%s Excluding: %s\n", blue("ℹ"), strings.Join(excludes, ", "))
	}
	buildCtx, size, err := createTarball(opts.ContextDir, excludes)
	if err != nil {
		return err
	}
	defer func() {
		_ = buildCtx.Close()
		_ = os.Remove(buildCtx.Name())
	}()
	tracker.completeStep(true, fmt.Sprintf("Build context created [%.1f MB]", float64(size)/1024/1024))

	buildArgs := make(map[string]*string, len(opts.BuildArgs))
	for name, value := range opts.BuildArgs {
		buildArgs[name] = &value
	}

	tracker.logStep("Running Docker build...")
	resp, err := cli.ImageBuild(ctx, buildCtx, build.ImageBuildOptions{
		Tags:        []string{image},
		Dockerfile:  filepath.ToSlash(dockerfile),
		NoCache:     opts.NoCache,
		Remove:      true,
		BuildArgs:   buildArgs,
		Target:      opts.Target,
		Platform:    opts.Platform,
		Version:     build.BuilderV1,
		BuildID:     fmt.Sprintf("build-%d", time.Now().Unix()),
		PullParent:  true,
		NetworkMode: "default",
		Labels:      opts.Labels,
	})
	if err != nil {
		return fmt.Errorf("build failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := printDaemonOutput(resp.Body); err != nil {
		return fmt.Errorf("build failed: %w", err)
	}
	tracker.completeStep(true, "Docker build completed successfully")
	return nil
}

// checkPlatform accepts os/arch and os/arch/variant, such as linux/arm/v7.
func checkPlatform(platform string) error {
	if platform == "" {
		return nil
	}
	parts := strings.Split(platform, "/")
	if len(parts) < 2 || len(parts) > 3 || slices.Contains(parts, "") {
		return fmt.Errorf("invalid platform %q: use os/arch or os/arch/variant, such as linux/amd64 or linux/arm/v7", platform)
	}
	return nil
}

// printDaemonOutput shows what the daemon reports, and returns the error if the
// build ended with one.
func printDaemonOutput(body io.Reader) error {
	decoder := json.NewDecoder(body)
	for {
		var msg jsonmessage.JSONMessage
		if err := decoder.Decode(&msg); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if msg.Error != nil {
			return msg.Error
		}
		if strings.Contains(strings.ToLower(msg.Stream), "error") {
			msg.Stream = red(msg.Stream)
		}
		fmt.Print(msg.Stream)
	}
}

// readDockerignore returns the exclude patterns for a build. Like the docker
// CLI, a <Dockerfile>.dockerignore beside the Dockerfile wins over the
// .dockerignore at the root of the context.
func readDockerignore(contextDir, dockerfilePath string) ([]string, error) {
	for _, path := range []string{dockerfilePath + ".dockerignore", filepath.Join(contextDir, ".dockerignore")} {
		f, err := os.Open(path) // #nosec G304 G122 -- the user's own build context
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("failed to open %s: %w", path, err)
		}
		patterns, err := ignorefile.ReadAll(f)
		_ = f.Close()
		if err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", path, err)
		}

		// Excluding the Dockerfile keeps it out of COPY, but the daemon still
		// needs both files in the context and drops them itself.
		if rel, err := filepath.Rel(contextDir, dockerfilePath); err == nil && len(patterns) > 0 {
			patterns = append(patterns, "!"+filepath.ToSlash(rel), "!.dockerignore")
		}
		return patterns, nil
	}
	return nil, nil
}

// createTarball packs the build context into a temporary file, ready to be read,
// and returns its size. The caller removes the file.
func createTarball(srcDir string, excludePatterns []string) (*os.File, int64, error) {
	matcher, err := patternmatcher.New(excludePatterns)
	if err != nil {
		return nil, 0, fmt.Errorf("invalid exclude pattern: %w", err)
	}
	file, err := os.CreateTemp("", "docker-build-context-")
	if err != nil {
		return nil, 0, fmt.Errorf("failed to create a file for the build context: %w", err)
	}
	size, err := writeTarball(file, srcDir, matcher)
	if err != nil {
		_ = file.Close()
		_ = os.Remove(file.Name())
		return nil, 0, fmt.Errorf("failed to pack the build context %s: %w", srcDir, err)
	}
	return file, size, nil
}

func writeTarball(file *os.File, srcDir string, matcher *patternmatcher.PatternMatcher) (int64, error) {
	tw := tar.NewWriter(file)
	err := filepath.Walk(srcDir, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil || rel == "." {
			return err
		}
		excluded, err := matcher.MatchesOrParentMatches(rel)
		if err != nil {
			return err
		}
		if !excluded {
			return addToTarball(tw, path, rel, fi)
		}
		// A later "!" pattern can bring back a file inside an excluded
		// directory, so only skip the whole directory without those.
		if fi.IsDir() && !matcher.Exclusions() {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if err := tw.Close(); err != nil {
		return 0, err
	}
	size, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err
	}
	_, err = file.Seek(0, io.SeekStart)
	return size, err
}

func addToTarball(tw *tar.Writer, path, name string, fi os.FileInfo) error {
	linkTarget := ""
	if fi.Mode()&os.ModeSymlink != 0 {
		var err error
		if linkTarget, err = os.Readlink(path); err != nil {
			return err
		}
	}
	hdr, err := tar.FileInfoHeader(fi, linkTarget)
	if err != nil {
		return err
	}
	hdr.Name = filepath.ToSlash(name)
	if err := tw.WriteHeader(hdr); err != nil || !fi.Mode().IsRegular() {
		return err
	}
	f, err := os.Open(path) // #nosec G304 G122 -- the user's own build context
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(tw, f)
	return err
}
