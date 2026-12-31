package configs

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"

	"gopkg.in/yaml.v2"
)

// EnvironmentName returns the chosen environment, or "" for none. The --env
// flag wins over SMURF_ENV.
func EnvironmentName() string {
	if Environment != "" {
		return Environment
	}
	return os.Getenv("SMURF_ENV")
}

// LoadOptionalConfig is LoadConfig for commands that also work without a
// smurf.yaml. Choosing an environment makes the file required.
func LoadOptionalConfig(filePath string) (*Config, error) {
	if _, err := os.Stat(filePath); errors.Is(err, fs.ErrNotExist) && EnvironmentName() == "" {
		return &Config{}, nil
	}
	return LoadConfig(filePath)
}

// overlay keeps a YAML section undecoded. Decoding it onto a filled struct then
// changes only the fields it names, whatever their value.
type overlay func(interface{}) error

func (o *overlay) UnmarshalYAML(unmarshal func(interface{}) error) error {
	*o = unmarshal
	return nil
}

// applyTo changes the fields of config that the environment names.
func (o overlay) applyTo(config *Config) error {
	var over struct {
		Sdkr overlay `yaml:"sdkr"`
		Selm overlay `yaml:"selm"`
		Stf  overlay `yaml:"stf"`
	}
	if err := o(&over); err != nil {
		return err
	}
	if over.Sdkr != nil {
		if err := over.Sdkr(&config.Sdkr); err != nil {
			return err
		}
	}
	if over.Selm != nil {
		if err := over.Selm(&config.Selm); err != nil {
			return err
		}
	}
	if over.Stf == nil {
		return nil
	}
	// Variables are merged by name. "vars: {}" removes those of the base.
	base := config.Stf.Vars
	config.Stf.Vars = nil
	err := over.Stf(&config.Stf)
	switch own := config.Stf.Vars; {
	case own == nil:
		config.Stf.Vars = base
	case len(own) > 0:
		merged := map[string]string{}
		maps.Copy(merged, base)
		maps.Copy(merged, own)
		config.Stf.Vars = merged
	}
	return err
}

// applyEnvironment lays the named environment over config. The stf and
// environments sections are read strictly, because a misspelled field would
// otherwise leave the base value in place without a word.
func applyEnvironment(data []byte, config *Config, name string) error {
	var sections struct {
		Stf          interface{} `yaml:"stf"`
		Environments interface{} `yaml:"environments"`
	}
	if err := yaml.Unmarshal(data, &sections); err != nil {
		return fmt.Errorf("unable to unmarshal the yaml file %w", err)
	}

	var file struct {
		Stf          StfConfig              `yaml:"stf"`
		Environments map[string]overlay     `yaml:"environments"`
		Rest         map[string]interface{} `yaml:",inline"`
	}
	if sections.Stf != nil || sections.Environments != nil {
		if err := yaml.UnmarshalStrict(data, &file); err != nil {
			return fmt.Errorf("invalid %s: %w", FileName, err)
		}
	}

	if name == "" {
		return nil
	}
	if len(file.Environments) == 0 {
		return fmt.Errorf("unknown environment %q: %s defines no environments", name, FileName)
	}
	environment, ok := file.Environments[name]
	if !ok {
		return fmt.Errorf("unknown environment %q: %s defines %s", name, FileName,
			strings.Join(slices.Sorted(maps.Keys(file.Environments)), ", "))
	}
	if environment == nil { // "prod:" with nothing under it
		return nil
	}

	err := environment.applyTo(config)
	if err != nil {
		return fmt.Errorf("invalid environment %q in %s: %w", name, FileName, err)
	}
	return nil
}

// VarAssignments returns the variables as NAME=VALUE, sorted by name. A
// TF_VAR_name in the environment wins over smurf.yaml, as every environment
// variable does. It has to be passed on, because Terraform ranks TF_VAR_name
// below the -var this becomes.
func (s StfConfig) VarAssignments() []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(s.Vars)) {
		value := s.Vars[name]
		if fromEnv, ok := os.LookupEnv("TF_VAR_" + name); ok {
			value = fromEnv
		}
		out = append(out, name+"="+value)
	}
	return out
}
