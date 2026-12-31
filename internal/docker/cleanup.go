package docker

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/distribution/reference"
	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"golang.org/x/sync/errgroup"
	"oras.land/oras-go/v2/errdef"
	"oras.land/oras-go/v2/registry/remote"
	"oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/credentials"
	"oras.land/oras-go/v2/registry/remote/retry"
)

// CleanupOptions says which images of a repository may go. An image goes only
// if no rule keeps it.
type CleanupOptions struct {
	Repository string
	Keep       int           // the newest images, always kept
	OlderThan  time.Duration // younger images are kept
	KeepTags   []string      // patterns such as "v*"
	InUse      []string      // image references that run somewhere
	Delete     bool          // without it, nothing is deleted
}

// CleanupImage is one image with all its tags.
type CleanupImage struct {
	Digest  string     `json:"digest"`
	Tags    []string   `json:"tags"`
	Created *time.Time `json:"created,omitempty"`
	// Reason says why the image is kept.
	Reason string `json:"reason,omitempty"`

	// children are the images of the single platforms.
	children []string
}

// CleanupReport is the outcome of a cleanup.
type CleanupReport struct {
	Repository string         `json:"repository"`
	Deleted    bool           `json:"deleted"`
	Remove     []CleanupImage `json:"remove"`
	Keep       []CleanupImage `json:"keep"`
}

const (
	maxManifestSize = 8 << 20
	registryWorkers = 8
)

// attachedTag matches the tags under which cosign and others store what belongs
// to an image, such as its signature.
var attachedTag = regexp.MustCompile(`^sha256-[0-9a-f]{64}`)

// Cleanup finds the images that no rule keeps, and deletes them if asked to.
func Cleanup(ctx context.Context, opts CleanupOptions) (*CleanupReport, error) {
	named, err := cleanupRepository(opts.Repository)
	if err != nil {
		return nil, err
	}
	if err := opts.validate(); err != nil {
		return nil, err
	}
	repo, remove, err := openRegistry(ctx, named)
	if err != nil {
		return nil, err
	}

	images, err := listImages(ctx, repo)
	if err != nil {
		return nil, err
	}
	tags, digests, err := inUse(ctx, repo, named, opts.InUse)
	if err != nil {
		return nil, err
	}
	report := opts.choose(images, tags, digests, time.Now())
	report.Repository = named.Name()
	if !opts.Delete || len(report.Remove) == 0 {
		return report, nil
	}

	// ponytail: a tag pushed between the listing and here can lose its image if
	// it reuses an old one. Registries offer no way to lock a repository.
	for step := range 2 {
		// Computed again for the second step: the platforms of an image that the
		// registry refused to delete have to stay.
		refused, err := remove(ctx, report.digestsToRemove(digests)[step])
		report.keepRefused(refused)
		if err != nil {
			return report, fmt.Errorf("not every image was deleted: %w", err)
		}
	}
	report.Deleted = len(report.Remove) > 0
	return report, nil
}

// keepRefused moves the images that the registry does not let go to the kept ones.
// ponytail: a refused platform whose image is gone stays without a tag, unreported.
func (r *CleanupReport) keepRefused(refused map[string]string) {
	r.Remove = slices.DeleteFunc(r.Remove, func(img CleanupImage) bool {
		reason, ok := refused[img.Digest]
		if ok {
			img.Reason = reason
			r.Keep = append(r.Keep, img)
		}
		return ok
	})
}

func (o CleanupOptions) validate() error {
	if o.Keep < 0 || o.OlderThan < 0 {
		return errors.New("--keep and --older-than cannot be negative")
	}
	if o.Keep == 0 && o.OlderThan == 0 {
		return errors.New("--keep 0 without --older-than would remove every image")
	}
	for _, pattern := range o.KeepTags {
		if _, err := path.Match(pattern, ""); err != nil {
			return fmt.Errorf("invalid --keep-tag %q: %w", pattern, err)
		}
	}
	return nil
}

func cleanupRepository(name string) (reference.Named, error) {
	named, err := reference.ParseNormalizedNamed(name)
	if err != nil {
		return nil, fmt.Errorf("invalid repository %q: %w", name, err)
	}
	if !reference.IsNameOnly(named) {
		return nil, fmt.Errorf("%q names one image: leave out the tag, a cleanup is for the whole repository", name)
	}
	switch host := reference.Domain(named); {
	case host == "docker.io":
		return nil, errors.New("cleanup does not support Docker Hub, whose registry cannot delete images: remove tags on hub.docker.com")
	case isGoogleRegistry(host):
		return nil, errors.New("cleanup does not support Google registries: set a cleanup policy in Artifact Registry instead")
	}
	return named, nil
}

// choose applies the rules. usedTags and usedDigests are what runs somewhere.
func (o CleanupOptions) choose(images []CleanupImage, usedTags, usedDigests map[string]bool, now time.Time) *CleanupReport {
	slices.SortFunc(images, newestFirst)
	for i := range images {
		images[i].Reason = o.reasonToKeep(images[i], i, usedTags, usedDigests, now)
	}
	keepParts(images, usedDigests)

	report := &CleanupReport{Remove: []CleanupImage{}, Keep: []CleanupImage{}}
	for _, img := range images {
		if img.Reason == "" {
			report.Remove = append(report.Remove, img)
		} else {
			report.Keep = append(report.Keep, img)
		}
	}
	return report
}

// newestFirst orders images, with those of unknown age at the end.
func newestFirst(a, b CleanupImage) int {
	if a.Created == nil || b.Created == nil {
		return cmp.Or(cmp.Compare(boolInt(a.Created == nil), boolInt(b.Created == nil)), cmp.Compare(a.Digest, b.Digest))
	}
	return cmp.Or(b.Created.Compare(*a.Created), cmp.Compare(a.Digest, b.Digest))
}

// keepParts keeps the images that are one platform of an image that stays,
// because a tag can point to those too.
func keepParts(images []CleanupImage, usedDigests map[string]bool) {
	needed := maps.Clone(usedDigests)
	for _, img := range images {
		if img.Reason != "" {
			markNeeded(needed, img)
		}
	}
	// Keeping one can make further ones needed, so repeat until nothing is added.
	for again := true; again; {
		again = false
		for i := range images {
			if images[i].Reason == "" && needed[images[i].Digest] {
				images[i].Reason = "part of an image that is kept"
				markNeeded(needed, images[i])
				again = true
			}
		}
	}
}

func markNeeded(needed map[string]bool, img CleanupImage) {
	needed[img.Digest] = true
	for _, c := range img.children {
		needed[c] = true
	}
}

// reasonToKeep returns why an image stays, or "". position counts from the
// newest image.
func (o CleanupOptions) reasonToKeep(img CleanupImage, position int, usedTags, usedDigests map[string]bool, now time.Time) string {
	isUsed := func(d string) bool { return usedDigests[d] }
	switch {
	case slices.ContainsFunc(img.Tags, func(t string) bool { return usedTags[t] }) || isUsed(img.Digest) || slices.ContainsFunc(img.children, isUsed):
		return "in use"
	case slices.ContainsFunc(img.Tags, attachedTag.MatchString):
		return "belongs to another image"
	case img.Created == nil:
		return "age unknown"
	case slices.ContainsFunc(img.Tags, o.keepsTag):
		return "tag is protected"
	case position < o.Keep:
		return fmt.Sprintf("one of the newest %d", o.Keep)
	case now.Sub(*img.Created) < o.OlderThan:
		return "not old enough"
	}
	return ""
}

func (o CleanupOptions) keepsTag(tag string) bool {
	return slices.ContainsFunc(o.KeepTags, func(pattern string) bool {
		ok, _ := path.Match(pattern, tag) // validated
		return ok
	})
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// digestsToRemove lists what to delete in two steps: images with several
// platforms, then the rest. Registries refuse to delete what another image still
// refers to.
func (r *CleanupReport) digestsToRemove(used map[string]bool) [][]string {
	seen := maps.Clone(used)
	for _, img := range r.Keep {
		markNeeded(seen, img)
	}
	steps := make([][]string, 2)
	add := func(step int, d string) {
		if !seen[d] {
			seen[d] = true
			steps[step] = append(steps[step], d)
		}
	}
	for _, img := range r.Remove {
		if len(img.children) > 0 {
			add(0, img.Digest)
		}
	}
	for _, img := range r.Remove {
		add(1, img.Digest)
		for _, c := range img.children {
			add(1, c)
		}
	}
	return steps
}

// listImages returns every tagged image of the repository.
func listImages(ctx context.Context, repo *remote.Repository) ([]CleanupImage, error) {
	var tags []string
	if err := repo.Tags(ctx, "", func(page []string) error {
		tags = append(tags, page...)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("cannot list the tags of %s: %w", repo.Reference, err)
	}

	found := make([]*CleanupImage, len(tags))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(registryWorkers)
	for i, tag := range tags {
		group.Go(func() error {
			img, err := readImage(ctx, repo, tag)
			if errors.Is(err, errdef.ErrNotFound) {
				return nil // deleted since the listing
			}
			if err != nil {
				return fmt.Errorf("cannot read %s:%s: %w", repo.Reference, tag, err)
			}
			img.Tags = []string{tag}
			found[i] = img
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}

	byDigest := map[string]int{}
	var images []CleanupImage
	for _, img := range found {
		if img == nil {
			continue
		}
		if i, ok := byDigest[img.Digest]; ok {
			images[i].Tags = append(images[i].Tags, img.Tags...)
			continue
		}
		byDigest[img.Digest] = len(images)
		images = append(images, *img)
	}
	return images, nil
}

// readImage reads the manifest behind a tag or digest, and when it was built.
func readImage(ctx context.Context, repo *remote.Repository, ref string) (*CleanupImage, error) {
	desc, body, err := fetchManifest(ctx, repo, ref)
	if err != nil {
		return nil, err
	}
	img := &CleanupImage{Digest: desc.Digest.String()}

	var index ocispec.Index
	if err := json.Unmarshal(body, &index); err != nil {
		return nil, fmt.Errorf("invalid manifest: %w", err)
	}
	if len(index.Manifests) == 0 {
		img.Created, err = created(ctx, repo, body)
		return img, err
	}
	for _, m := range index.Manifests {
		img.children = append(img.children, m.Digest.String())
	}
	// "unknown" is how buildx marks an attestation, which has no useful date.
	first := slices.IndexFunc(index.Manifests, func(m ocispec.Descriptor) bool {
		return m.Platform == nil || m.Platform.OS != "unknown"
	})
	if first < 0 {
		return img, nil
	}
	_, body, err = fetchManifest(ctx, repo, img.children[first])
	if errors.Is(err, errdef.ErrNotFound) {
		return img, nil // a partial copy, whose age stays unknown
	}
	if err != nil {
		return nil, err
	}
	img.Created, err = created(ctx, repo, body)
	return img, err
}

func fetchManifest(ctx context.Context, repo *remote.Repository, ref string) (ocispec.Descriptor, []byte, error) {
	desc, rc, err := repo.Manifests().FetchReference(ctx, ref)
	if err != nil {
		return desc, nil, err
	}
	defer func() { _ = rc.Close() }()
	body, err := io.ReadAll(io.LimitReader(rc, maxManifestSize))
	if err != nil {
		return desc, nil, err
	}
	if digest.FromBytes(body) != desc.Digest {
		return desc, nil, fmt.Errorf("the content does not match digest %s", desc.Digest)
	}
	return desc, body, nil
}

// created returns when an image was built, or nil if it does not say. Things
// that are no image have no date, such as a build cache or a chart. Some tools
// write 1970 or the year 1 to make builds reproducible.
func created(ctx context.Context, repo *remote.Repository, manifest []byte) (*time.Time, error) {
	var m ocispec.Manifest
	if err := json.Unmarshal(manifest, &m); err != nil {
		return nil, fmt.Errorf("invalid manifest: %w", err)
	}
	switch m.Config.MediaType {
	case ocispec.MediaTypeImageConfig, "application/vnd.docker.container.image.v1+json":
	default:
		return nil, nil
	}
	if m.Config.Size > maxManifestSize {
		return nil, nil
	}
	rc, err := repo.Blobs().Fetch(ctx, m.Config)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	var config struct {
		Created *time.Time `json:"created"`
	}
	if err := json.NewDecoder(io.LimitReader(rc, maxManifestSize)).Decode(&config); err != nil {
		return nil, fmt.Errorf("invalid image configuration: %w", err)
	}
	if config.Created == nil || config.Created.Year() < 2000 {
		return nil, nil
	}
	return config.Created, nil
}

// inUse returns the tags and digests of this repository among images. A digest
// that no tag points to any more is looked up, to protect its platforms too.
func inUse(ctx context.Context, repo *remote.Repository, named reference.Named, images []string) (tags, digests map[string]bool, err error) {
	tags, digests = map[string]bool{}, map[string]bool{}
	for _, image := range images {
		// Clusters that run on Docker report docker-pullable://name@digest.
		if _, name, ok := strings.Cut(image, "://"); ok {
			image = name
		}
		ref, err := reference.ParseNormalizedNamed(image)
		if err != nil || ref.Name() != named.Name() {
			continue
		}
		ref = reference.TagNameOnly(ref) // adds "latest" where nothing is given
		if tagged, ok := ref.(reference.Tagged); ok {
			tags[tagged.Tag()] = true
		}
		if digested, ok := ref.(reference.Digested); ok {
			digests[digested.Digest().String()] = true
		}
	}
	for d := range maps.Clone(digests) {
		platforms, err := platformsOf(ctx, repo, d)
		if err != nil {
			return nil, nil, fmt.Errorf("cannot read the running image %s: %w", d, err)
		}
		for _, platform := range platforms {
			digests[platform] = true
		}
	}
	return tags, digests, nil
}

// platformsOf returns the digests of the images that a multi-platform image
// consists of. One that is not in the registry has none.
func platformsOf(ctx context.Context, repo *remote.Repository, image string) ([]string, error) {
	_, body, err := fetchManifest(ctx, repo, image)
	if errors.Is(err, errdef.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var index ocispec.Index
	if err := json.Unmarshal(body, &index); err != nil {
		return nil, fmt.Errorf("invalid manifest: %w", err)
	}
	var digests []string
	for _, m := range index.Manifests {
		digests = append(digests, m.Digest.String())
	}
	return digests, nil
}

// remover deletes images by digest. One that is already gone is no error. It
// returns the ones that the registry never deletes, with the reason.
type remover func(ctx context.Context, digests []string) (refused map[string]string, err error)

// openRegistry connects to the registry of a repository. Listing works the same
// everywhere. AWS and GitHub delete only through their own API.
func openRegistry(ctx context.Context, named reference.Named) (*remote.Repository, remover, error) {
	repo, err := remote.NewRepository(named.Name())
	if err != nil {
		return nil, nil, err
	}
	host := reference.Domain(named)
	repo.PlainHTTP = isLocal(host)
	client := &auth.Client{Client: retry.DefaultClient, Cache: auth.NewCache()}
	repo.Client = client

	switch {
	case strings.Contains(host, ".dkr.ecr."):
		api, login, err := ecrLogin(ctx, host)
		if err != nil {
			return nil, nil, err
		}
		client.Credential = auth.StaticCredential(host, auth.Credential{Username: login.Username, Password: login.Password})
		return repo, ecrRemover(api, reference.Path(named)), nil
	case host == "ghcr.io":
		user, token := os.Getenv("GITHUB_USERNAME"), os.Getenv("GITHUB_TOKEN")
		if user == "" || token == "" {
			return nil, nil, errors.New("GITHUB_USERNAME and GITHUB_TOKEN are required for GHCR")
		}
		client.Credential = auth.StaticCredential(host, auth.Credential{Username: user, Password: token})
		return repo, ghcrRemover("https://api.github.com", token, reference.Path(named)), nil
	}

	store, err := credentials.NewStoreFromDocker(credentials.StoreOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("cannot read the Docker login: %w", err)
	}
	client.Credential = credentials.Credential(store)
	return repo, registryRemover(repo), nil
}

// isLocal reports whether Docker would talk plain HTTP to the host by default.
func isLocal(host string) bool {
	name, _, _ := strings.Cut(host, ":")
	return name == "localhost" || strings.HasPrefix(name, "127.")
}

func registryRemover(repo *remote.Repository) remover {
	return func(ctx context.Context, digests []string) (map[string]string, error) {
		var errs []error
		for _, d := range digests {
			desc, err := repo.Resolve(ctx, d)
			if err == nil {
				err = repo.Manifests().Delete(ctx, desc)
			}
			if err != nil && !errors.Is(err, errdef.ErrNotFound) {
				errs = append(errs, fmt.Errorf("%s: %w", d, err))
			}
		}
		return nil, errors.Join(errs...)
	}
}
