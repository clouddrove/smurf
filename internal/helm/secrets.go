package helm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/clouddrove/smurf/internal/utils"
	"helm.sh/helm/v4/pkg/chart/common"
	"sigs.k8s.io/yaml"
)

// readValues reads a values file, and decrypts it in memory if SOPS encrypted it.
func readValues(path string) (map[string]interface{}, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- a values file the user names
	if err != nil {
		return nil, err
	}
	if !encryptedValues(data) {
		return common.ReadValues(data)
	}
	if ReadOnly {
		// An agent would read what a chart puts in anything but a Secret.
		return nil, errors.New("it is encrypted with SOPS, and is not decrypted for AI agents")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// ponytail: the program and not its library, which has 75 dependencies.
	plain, err := utils.Command(ctx, "sops", "decrypt", "--input-type", "yaml", "--output-type", "yaml", path).Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New("it is encrypted with SOPS, and the sops program is not installed: https://getsops.io")
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			err = errors.New(strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("sops cannot decrypt it: %w", err)
	}
	return common.ReadValues(plain)
}

// EncryptedValues reports whether SOPS encrypted a values file. Such a file must
// not be edited, because SOPS then refuses to decrypt it.
func EncryptedValues(path string) bool {
	data, err := os.ReadFile(path) // #nosec G304 -- a values file the user names
	return err == nil && encryptedValues(data)
}

func encryptedValues(data []byte) bool {
	var file struct {
		Sops struct {
			Mac string `json:"mac"`
		} `json:"sops"`
	}
	return yaml.Unmarshal(data, &file) == nil && file.Sops.Mac != ""
}
