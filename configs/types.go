package configs

// types for SDKR
var (
	DockerfilePath   string
	NoCache          bool
	BuildArgs        []string
	Target           string
	Platform         string
	ContextDir       string
	BuildTimeout     int
	SubscriptionID   string
	ResourceGroup    string
	RegistryName     string
	ConfirmAfterPush bool
	DeleteAfterPush  bool
	ProjectID        string
	Region           string
	Repository       string
	UseGCR           bool
)

// types for SELM
var (
	Directory       string
	File            []string
	Namespace       string
	Atomic          bool
	Debug           bool
	Set             []string
	SetLiteral      []string
	Force           bool
	Wait            bool
	CaFile          string // --ca-file
	CertFile        string // --cert-file
	KeyFile         string // --key-file
	Password        string // --password
	RepoURL         string // --repo
	Username        string // --username
	Verify          bool   // --verify
	Version         string // --version
	HelmConfigDir   string
	Destination     string
	Untar           bool
	UntarDir        string
	Keyring         string
	Insecure        bool
	PlainHttp       bool
	PassCredentials bool
	Devel           bool
	Prov            bool
)

// Config struct to hold the configuration for the SDKR and SELM
var FileName = "smurf.yaml"

// Environment is the --env flag. Read it through EnvironmentName, which falls
// back to SMURF_ENV.
var Environment string

// Config struct to hold the configuration for the SDKR, SELM and STF
type Config struct {
	Sdkr SdkrConfig `yaml:"sdkr"`
	Selm SelmConfig `yaml:"selm"`
	Stf  StfConfig  `yaml:"stf"`
	// DependsOn names the directories of the services to deploy before this one.
	DependsOn []string `yaml:"dependsOn"`
}

// types for SDKR in the config file
type SdkrConfig struct {
	DockerPassword               string            `yaml:"docker_password"`
	DockerUsername               string            `yaml:"docker_username"`
	GithubUsername               string            `yaml:"github_username"`
	GithubToken                  string            `yaml:"github_token"`
	ProvisionAcrRegistryName     string            `yaml:"provisionAcrRegistryName"`
	ProvisionAcrResourceGroup    string            `yaml:"provisionAcrResourceGroup"`
	ProvisionAcrSubscriptionID   string            `yaml:"provisionAcrSubscriptionID"`
	ProvisionGcrProjectID        string            `yaml:"provisionGcrProjectID"`
	GoogleApplicationCredentials string            `yaml:"google_application_credentials"`
	ImageName                    string            `yaml:"imageName"`
	TargetImageTag               string            `yaml:"targetImageTag"`
	AwsAccessKey                 string            `yaml:"awsAccessKey"`
	AwsSecretKey                 string            `yaml:"awsSecretKey"`
	AwsRegion                    string            `yaml:"awsRegion"`
	Dockerfile                   string            `yaml:"dockerfile"`
	Cache                        string            `yaml:"cache"`
	Context                      string            `yaml:"context"`
	Target                       string            `yaml:"target"`
	Platform                     string            `yaml:"platform"`
	BuildArgs                    map[string]string `yaml:"buildArgs"`
	AwsECR                       bool              `yaml:"awsECR"`
	DockerHub                    bool              `yaml:"dockerHub"`
	Registry                     bool              `yaml:"registry"` // the one in ImageName
	GHCRRepo                     bool              `yaml:"ghcrRepo"`
	GCPRepo                      bool              `yaml:"gcpRepo"`
}

// types for SELM in the config file
type SelmConfig struct {
	HelmDeploy  bool   `yaml:"deployHelm"`
	ReleaseName string `yaml:"releaseName"`
	Namespace   string `yaml:"namespace"`
	ChartName   string `yaml:"chartName"`
	FileName    string `yaml:"fileName"`
	// ValuesFiles are applied after FileName, such as one with secrets.
	ValuesFiles []string `yaml:"valuesFiles"`
	Revision    int      `yaml:"revision"`
	Atomic      bool     `yaml:"atomic"`
	// Kustomize is the directory of a component that changes the rendered chart.
	Kustomize string `yaml:"kustomize"`
	// ImageDigest deploys the digest of the pushed image together with its tag.
	ImageDigest bool `yaml:"imageDigest"`
	// UpdateCRDs also updates the definitions in the crds directory of the chart.
	UpdateCRDs bool `yaml:"updateCRDs"`
}

// types for STF in the config file
type StfConfig struct {
	// Tool is terraform (the default) or tofu.
	Tool     string            `yaml:"tool"`
	Dir      string            `yaml:"dir"`
	VarFiles []string          `yaml:"varFiles"`
	Vars     map[string]string `yaml:"vars"`
	// DependsOn names, for a directory, the ones to apply before it.
	DependsOn map[string][]string `yaml:"dependsOn"`
}

// InitOptions represents all options for Terraform init
type InitOptions struct {
	Dir           string
	Upgrade       bool
	UseAI         bool
	Reconfigure   bool
	MigrateState  bool
	BackendConfig []string
	Backend       bool
	ForceCopy     bool
	Get           bool
	FromModule    string
}
