package docker

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/clouddrove/smurf/internal/utils"
	"github.com/distribution/reference"
	"github.com/pterm/pterm"
)

const (
	// cacheTag is used when the cache reference has no tag of its own.
	cacheTag = "buildcache"
	// cacheBuilder is created when the current builder cannot export a cache.
	cacheBuilder = "smurf"
)

var (
	cachedStep  = regexp.MustCompile(`^#\d+ CACHED$`)
	exportCache = regexp.MustCompile(`^(#\d+) exporting cache`)
)

// buildOutput is what the progress of a build says about it.
type buildOutput struct {
	cached      int    // steps that came from a cache
	reason      string // the final error, which says more than the exit status
	cacheFailed bool   // the registry cache could not be written
	exportStep  string // the step that writes the cache, such as #14
}

// useBuildKit decides which builder runs. BuildKit is the default wherever
// buildx is installed, and the classic builder covers machines without it.
func useBuildKit(ctx context.Context, opts BuildOptions) (bool, error) {
	if opts.Classic {
		if opts.Cache != "" {
			return false, errors.New("a registry cache needs BuildKit, so it cannot be used with --buildkit=false")
		}
		return false, nil
	}
	if utils.Command(ctx, "docker", "buildx", "version").Run() == nil {
		return true, nil
	}
	if opts.BuildKit || opts.Cache != "" {
		return false, errors.New("BuildKit needs the docker CLI with the buildx plugin, see https://docs.docker.com/go/buildx/")
	}
	return false, nil
}

// cacheRef returns the full reference that holds the build cache of image. The
// cache is stored as its own image, so it must never share the image's name.
func cacheRef(cache, image string) (string, error) {
	named, err := reference.ParseNormalizedNamed(cache)
	if err != nil {
		return "", fmt.Errorf("invalid cache reference %q: %w", cache, err)
	}
	if reference.IsNameOnly(named) {
		if named, err = reference.WithTag(named, cacheTag); err != nil {
			return "", err
		}
	}
	ref := named.String()
	// Some commands build under a short local name and add the registry when
	// they push, so a match on the end of the reference counts as well.
	if ref == image || strings.HasSuffix(ref, "/"+image) {
		return "", fmt.Errorf("the cache %s would overwrite the image, give it another tag such as :%s", ref, cacheTag)
	}
	return ref, nil
}

// buildxArgs returns the arguments for docker that build image with BuildKit.
func buildxArgs(image, ref, builder string, opts BuildOptions) []string {
	args := []string{"buildx", "build", "--progress=plain", "--load", "--tag", image, "--file", opts.DockerfilePath}
	if builder != "" {
		args = append(args, "--builder", builder)
	}
	if ref != "" {
		args = append(args,
			"--cache-from", "type=registry,ref="+ref,
			// ECR accepts only the image manifest form. A cache that cannot be
			// written costs time on the next build, so it does not fail this one.
			"--cache-to", "type=registry,ref="+ref+",mode=max,image-manifest=true,oci-mediatypes=true,ignore-error=true")
	}
	if opts.NoCache {
		args = append(args, "--no-cache")
	}
	// The classic builder always looked for a newer base image. Keep that, but
	// let an explicit --buildkit use a base image that exists only locally.
	if !opts.BuildKit {
		args = append(args, "--pull")
	}
	if opts.Target != "" {
		args = append(args, "--target", opts.Target)
	}
	if opts.Platform != "" {
		args = append(args, "--platform", opts.Platform)
	}
	for _, k := range sortedKeys(opts.BuildArgs) {
		args = append(args, "--build-arg", k+"="+opts.BuildArgs[k])
	}
	for _, k := range sortedKeys(opts.Labels) {
		args = append(args, "--label", k+"="+opts.Labels[k])
	}
	return append(args, opts.ContextDir)
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// builderForCache returns the builder to use for a registry cache. The default
// "docker" driver cannot always export one, so smurf creates a container
// builder the first time. An empty name means the current builder is fine.
func builderForCache(ctx context.Context) (string, error) {
	out, err := utils.Command(ctx, "docker", "buildx", "inspect").Output()
	if err == nil && builderDriver(string(out)) != "docker" {
		return "", nil
	}
	if utils.Command(ctx, "docker", "buildx", "inspect", cacheBuilder).Run() == nil {
		return cacheBuilder, nil
	}
	pterm.Info.Printfln("Creating the buildx builder %q, which can store the cache in a registry", cacheBuilder)
	out, err = utils.Command(ctx, "docker", "buildx", "create", "--name", cacheBuilder, "--driver", "docker-container").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("could not create a buildx builder: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return cacheBuilder, nil
}

func builderDriver(inspect string) string {
	for _, line := range strings.Split(inspect, "\n") {
		if v, ok := strings.CutPrefix(line, "Driver:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// buildWithBuildKit runs the build and returns how many steps came from cache.
func buildWithBuildKit(ctx context.Context, image string, opts BuildOptions) (int, error) {
	var ref, builder string
	if opts.Cache != "" {
		var err error
		if ref, err = cacheRef(opts.Cache, image); err != nil {
			return 0, err
		}
		if builder, err = builderForCache(ctx); err != nil {
			return 0, err
		}
		pterm.Info.Printfln("Build cache: %s", ref)
	}

	cmd := utils.Command(ctx, "docker", buildxArgs(image, ref, builder, opts)...)
	// Keep the result a plain image, as the classic builder made it. Some
	// services, AWS Lambda for example, reject one with attestations attached.
	cmd.Env = append(os.Environ(), "BUILDX_NO_DEFAULT_ATTESTATIONS=1")

	// The docker CLI runs buildx as a child, which would outlive a plain kill.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 10 * time.Second

	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	done := make(chan buildOutput)
	go func() { done <- printBuildOutput(pr) }()

	err := cmd.Run()
	_ = pw.Close()
	out := <-done
	switch {
	case ctx.Err() != nil:
		return out.cached, fmt.Errorf("build stopped: %w", ctx.Err())
	case err != nil && out.reason != "":
		return out.cached, errors.New(out.reason)
	case err == nil && out.cacheFailed:
		pterm.Warning.Printfln("The image is built, but its cache was not saved to %s. Check that docker is logged in to that registry and may push there.", ref)
	}
	return out.cached, err
}

// printBuildOutput copies BuildKit's progress and reads what it says.
func printBuildOutput(r io.Reader) buildOutput {
	var out buildOutput
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadString('\n')
		if text := strings.TrimRight(line, "\r\n"); text != "" {
			fmt.Println(out.read(text))
		}
		if err != nil {
			return out
		}
	}
}

// read takes in one line of progress and returns it with its color.
func (o *buildOutput) read(line string) string {
	if cachedStep.MatchString(line) {
		o.cached++
		return green(line)
	}
	if m := exportCache.FindStringSubmatch(line); m != nil {
		o.exportStep = m[1]
	}
	if !strings.Contains(line, "ERROR") {
		return line
	}
	if msg, ok := strings.CutPrefix(line, "ERROR: "); ok {
		o.reason = strings.TrimPrefix(msg, "failed to build: ")
	}
	if o.exportStep != "" && strings.HasPrefix(line, o.exportStep+" ERROR") {
		o.cacheFailed = true
	}
	return red(line)
}
