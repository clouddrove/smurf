package sdkr

import (
	"os"

	"github.com/clouddrove/smurf/configs"
)

// These fill what neither a flag nor the environment sets from smurf.yaml, also
// when the image is an argument. The file is then optional.

func hubCredentialsFromConfig() error {
	data, err := configs.LoadOptionalConfig(configs.FileName)
	if err != nil {
		return err
	}
	return configs.ExportMissing(map[string]string{
		"DOCKER_USERNAME": data.Sdkr.DockerUsername,
		"DOCKER_PASSWORD": data.Sdkr.DockerPassword,
	})
}

func googleCredentialsFromConfig() error {
	if os.Getenv("GOOGLE_APPLICATION_CREDENTIALS") != "" {
		return nil
	}
	data, err := configs.LoadOptionalConfig(configs.FileName)
	if err != nil {
		return err
	}
	return configs.ExportMissing(map[string]string{
		"GOOGLE_APPLICATION_CREDENTIALS": data.Sdkr.GoogleApplicationCredentials,
	})
}

func acrRegistryFromConfig() error {
	if configs.SubscriptionID != "" && configs.ResourceGroup != "" && configs.RegistryName != "" {
		return nil
	}
	data, err := configs.LoadOptionalConfig(configs.FileName)
	if err != nil {
		return err
	}
	for flag, value := range map[*string]string{
		&configs.SubscriptionID: data.Sdkr.ProvisionAcrSubscriptionID,
		&configs.ResourceGroup:  data.Sdkr.ProvisionAcrResourceGroup,
		&configs.RegistryName:   data.Sdkr.ProvisionAcrRegistryName,
	} {
		if *flag == "" {
			*flag = value
		}
	}
	return nil
}
