package stf

import (
	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/terraform"
	"github.com/spf13/cobra"
)

var (
	initUpgrade       bool
	initDirs          []string
	initReconfigure   bool
	initMigrateState  bool
	initBackendConfig []string // Support multiple -backend-config flags
	initBackend       bool
	initForceCopy     bool
	initGet           bool
	initFromModule    string
)

// initCmd defines a subcommand that initializes Terraform.
var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize Terraform",
	Long: `Initialize a Terraform working directory.
		   This command performs several initialization steps including:
        		- Download and install provider plugins
				- Initialize backend configuration
				- Download and install modules
				- Set up workspace configuration`,
	SilenceUsage: true,
	Args:         rejectExpandedGlob,
	RunE: func(cmd *cobra.Command, args []string) error {
		opts := configs.InitOptions{
			Upgrade:       initUpgrade,
			UseAI:         useAI,
			Reconfigure:   initReconfigure,
			MigrateState:  initMigrateState,
			BackendConfig: initBackendConfig,
			Backend:       initBackend,
			ForceCopy:     initForceCopy,
			Get:           initGet,
			FromModule:    initFromModule,
		}
		return eachDir(initDirs, false, func(dir string) error {
			opts.Dir = dir
			return terraform.InitWithOptions(opts)
		})
	},
	Example: `
 # Basic initialization
  smurf stf init

  # Several directories: repeat --dir, or quote a glob
  smurf stf init --dir='infra/*'

  # Initialize with backend configuration file
  smurf stf init --backend-config=backend.hcl

  # Initialize with multiple backend config files
  smurf stf init --backend-config=backend.hcl --backend-config=prod-backend.hcl

  # Reconfigure backend (ignore existing config)
  smurf stf init --reconfigure

  # Migrate state to new backend (Terraform asks before it copies)
  smurf stf init --migrate-state

  # Migrate state without questions, for example in CI
  smurf stf init --migrate-state --force-copy

  # Initialize from module source
  smurf stf init --from-module=github.com/terraform-aws-modules/terraform-aws-vpc

  # Skip downloading modules
  smurf stf init --get=false
`,
}

func init() {
	// Basic flags
	initCmd.Flags().BoolVar(&initUpgrade, "upgrade", false, "Upgrade installed modules and plugins")
	initCmd.Flags().StringArrayVar(&initDirs, "dir", []string{"."}, "Directory containing Terraform files (can be repeated, or a quoted glob such as 'infra/*')")
	initCmd.Flags().BoolVar(&useAI, "ai", false, "Enable AI help mode (requires OPENAI_API_KEY)")

	// Backend configuration flags
	initCmd.Flags().BoolVar(&initReconfigure, "reconfigure", false, "Reconfigure backend, ignoring existing configuration")
	initCmd.Flags().BoolVar(&initMigrateState, "migrate-state", false, "Migrate existing state to new backend (without a terminal, add --force-copy). Cannot be used with --reconfigure")
	initCmd.Flags().StringArrayVar(&initBackendConfig, "backend-config", []string{}, "Path to backend configuration file (can be used multiple times)")
	initCmd.Flags().BoolVar(&initBackend, "backend", true, "Configure backend (disable with --backend=false)")
	initCmd.Flags().BoolVar(&initForceCopy, "force-copy", false, "Migrate existing state to new backend and answer yes to every question about copying it")

	// Module and plugin flags
	initCmd.Flags().BoolVar(&initGet, "get", true, "Download and install modules")
	initCmd.Flags().StringVar(&initFromModule, "from-module", "", "Copy the source module into the target directory")

	// Add command to parent
	stfCmd.AddCommand(initCmd)
}
