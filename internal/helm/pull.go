package helm

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/registry"
	"k8s.io/client-go/rest"
)

func Pull(chartRef, version, destination string, untar bool, untarDir string,
	verify bool, keyring string, repoURL string, username string, password string,
	certFile string, keyFile string, caFile string, insecure bool, plainHttp bool,
	passCredentials bool, devel bool, prov bool, helmConfigDir string, useAI bool) error {

	pterm.Info.Printfln("Pulling chart: %s", chartRef)

	// Get Helm settings
	settings := getHelmSettingsPull(helmConfigDir)

	// Ensure destination directory exists
	if err := os.MkdirAll(destination, 0755); err != nil {
		pterm.Error.Printfln("✗ Failed to create destination directory: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("failed to create destination directory: %v", err)
	}

	actionConfig, err := newActionConfig(settings, settings.Namespace(), false)
	if err != nil {
		pterm.Error.Printfln("✗ Failed to initialize Helm action config: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("failed to initialize Helm action config: %v", err)
	}

	// Create pull action
	pull := action.NewPull(action.WithConfig(actionConfig))
	pull.Settings = settings
	pull.Version = version
	pull.DestDir = destination
	pull.Untar = untar
	pull.UntarDir = untarDir
	pull.Verify = verify
	pull.Keyring = keyring
	pull.RepoURL = repoURL
	pull.Username = username
	pull.Password = password
	pull.CertFile = certFile
	pull.KeyFile = keyFile
	pull.CaFile = caFile
	pull.InsecureSkipTLSVerify = insecure
	pull.PlainHTTP = plainHttp
	pull.PassCredentialsAll = passCredentials
	pull.Devel = devel

	if registry.IsOCI(chartRef) {
		client, err := pullRegistryClient(settings, chartRef, username, password, certFile, keyFile, caFile, insecure, plainHttp, passCredentials)
		if err != nil {
			pterm.Error.Printfln("✗ Failed to set up the registry client: %v", err)
			return fmt.Errorf("failed to set up the registry client: %w", err)
		}
		pull.SetRegistryClient(client)
	}

	// Handle --prov flag (download provenance without verification)
	if prov && !verify {
		pull.Verify = false
		// We'll handle the provenance file check after download
	}

	// Execute the pull
	result, err := pull.Run(chartRef)
	if err != nil {
		pterm.Error.Printfln("✗ Failed to pull chart: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("failed to pull chart: %v", err)
	}

	// Handle success message based on untar option
	if untar {
		pterm.Success.Printfln("✓ Successfully pulled and untarred chart: %s", filepath.Base(result))
	} else {
		pterm.Success.Printfln("✓ Successfully pulled chart: %s", filepath.Base(result))
	}

	pterm.Info.Printfln("  Location: %s", result)

	// Handle provenance file if --prov was specified without --verify
	if prov && !verify {
		provFile := result + ".prov"
		if _, err := os.Stat(provFile); err == nil {
			pterm.Success.Printfln("✓ Provenance file downloaded: %s", filepath.Base(provFile))
			ai.AIExplainError(useAI, err.Error())
		} else {
			pterm.Info.Println("No provenance file found for this chart")
		}
	}

	// Show version if specified
	if version != "" {
		pterm.Info.Printfln("  Version: %s", version)
	}

	// Show verification status
	if verify {
		pterm.Success.Println("  Verification: ✓ Chart verified successfully")
	}

	return nil
}

// pullRegistryClient applies the connection flags of "selm pull" to a registry.
func pullRegistryClient(settings *cli.EnvSettings, chartRef, username, password, certFile, keyFile, caFile string, insecure, plainHTTP, passCredentials bool) (*registry.Client, error) {
	var opts []registry.ClientOption
	if username != "" || password != "" {
		// Only the chart's own host gets the login, unless asked otherwise.
		host, _, _ := strings.Cut(strings.TrimPrefix(chartRef, oci), "/")
		login := registry.ClientOptBasicAuthForHost(host, username, password)
		if passCredentials {
			login = registry.ClientOptBasicAuthAllHosts(username, password)
		}
		opts = append(opts, login)
	}
	if plainHTTP {
		opts = append(opts, registry.ClientOptPlainHTTP())
	}
	if certFile != "" || keyFile != "" || caFile != "" || insecure {
		httpClient, err := rest.HTTPClientFor(&rest.Config{TLSClientConfig: rest.TLSClientConfig{
			Insecure: insecure, CertFile: certFile, KeyFile: keyFile, CAFile: caFile,
		}})
		if err != nil {
			return nil, err
		}
		opts = append(opts, registry.ClientOptHTTPClient(httpClient))
	}
	return newOCIClient(settings, opts...)
}

// Helper function to get Helm settings
func getHelmSettingsPull(helmConfigDir string) *cli.EnvSettings {
	settings := cli.New()
	if helmConfigDir != "" {
		// Use custom helm config directory if provided
		settings.RepositoryConfig = filepath.Join(helmConfigDir, "repositories.yaml")
		settings.RepositoryCache = filepath.Join(helmConfigDir, "cache")
		settings.RegistryConfig = filepath.Join(helmConfigDir, "registry.json")
	}
	return settings
}
