package docker

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/clouddrove/smurf/internal/ci"
)

// The registry reports the digest once, at the end: "v1: digest: sha256:... size: 528".
var pushedDigest = regexp.MustCompile(`digest: (sha256:[0-9a-f]{64})`)

// pushed holds the digest of every image that this process pushed.
var pushed = map[string]string{}

// PushedDigest returns the digest of an image that was just pushed, such as
// sha256:..., or nothing if the registry did not tell.
func PushedDigest(imageRef string) string { return pushed[imageRef] }

// publishDigest prints the digest of a pushed image and hands it to later CI
// steps. Deploying repo@sha256:... runs exactly this image, while a tag can be
// moved to another one. pushStream is everything the push API answered.
func publishDigest(imageRef string, pushStream []byte) {
	found := pushedDigest.FindAllSubmatch(pushStream, -1)
	if len(found) == 0 {
		return
	}
	digest := string(found[len(found)-1][1])
	pushed[imageRef] = digest
	pinned := repositoryOf(imageRef) + "@" + digest
	fmt.Printf("📦 Digest: %s\n", pinned)
	ci.Output("digest", digest)
	ci.Output("image", pinned)
}

// repositoryOf drops the tag. A colon before the last slash is a registry port.
func repositoryOf(imageRef string) string {
	if i := strings.LastIndex(imageRef, ":"); i > strings.LastIndex(imageRef, "/") {
		return imageRef[:i]
	}
	return imageRef
}
