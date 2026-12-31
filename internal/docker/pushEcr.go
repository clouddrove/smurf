package docker

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/awserr"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/ecr"
	"github.com/aws/aws-sdk-go/service/ecr/ecriface"
	"github.com/clouddrove/smurf/internal/ai"
	"github.com/docker/docker/api/types/registry"
	"github.com/docker/docker/client"
)

type ECRLogger struct {
	startTime time.Time
}

func NewECRLogger() *ECRLogger {
	return &ECRLogger{startTime: time.Now()}
}

func (l *ECRLogger) logStep(message string) {
	fmt.Printf("%s[%s] %s %s%s%s\n",
		colorBlue,
		time.Since(l.startTime).Round(time.Millisecond),
		"→",
		colorCyan,
		message,
		colorReset)
}

func (l *ECRLogger) logSuccess(message string) {
	fmt.Printf("%s[%s] %s %s%s%s\n",
		colorGreen,
		time.Since(l.startTime).Round(time.Millisecond),
		"✓",
		colorGreen,
		message,
		colorReset)
}

func (l *ECRLogger) logError(message string, err error) {
	fmt.Printf("%s[%s] %s %s%s: %v%s\n",
		colorRed,
		time.Since(l.startTime).Round(time.Millisecond),
		"✗",
		colorRed,
		message,
		err,
		colorReset)
}

// PushImageToECR pushes an image to the ECR registry in its name, and creates
// the repository if it does not exist yet.
func PushImageToECR(opts PushOptions, region, repositoryName string, useAI bool) error {
	logger := NewECRLogger()
	logger.logStep("Starting image push to ECR")

	ctx, cancel := timeoutContext(opts.Timeout)
	defer cancel()

	sess, err := session.NewSession(&aws.Config{Region: aws.String(region)})
	if err != nil {
		err = fmt.Errorf("failed to create AWS session: %w", err)
	} else {
		err = pushToECR(ctx, logger, ecr.New(sess), opts.ImageName, repositoryName)
	}
	if err != nil {
		logger.logError("Push to ECR failed", err)
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	link := fmt.Sprintf("https://%s.console.aws.amazon.com/ecr/repositories/%s", region, repositoryName)
	logger.logSuccess(fmt.Sprintf("View in console: %s%s%s", colorCyan, link, colorReset))
	return nil
}

func pushToECR(ctx context.Context, logger *ECRLogger, ecrClient ecriface.ECRAPI, imageName, repositoryName string) error {
	auth, err := ecrAuth(ctx, ecrClient)
	if err != nil {
		return err
	}
	// The credentials decide which account AWS answers for. Compare before
	// anything is created there.
	if host, own := extractServerAddress(imageName), ecrRegistryHost(auth.ServerAddress); host != own {
		return fmt.Errorf("the image is for registry %s, but the AWS credentials are for %s: use credentials for the account in the image name, or change the image name", host, own)
	}
	if err := ensureECRRepository(ctx, logger, ecrClient, repositoryName); err != nil {
		return err
	}

	cli, err := client.NewClientWithOpts(clientOpts()...)
	if err != nil {
		return fmt.Errorf("failed to create Docker client: %w", err)
	}
	defer func() { _ = cli.Close() }()

	authStr, err := encodeAuthToBase64(auth)
	if err != nil {
		return fmt.Errorf("failed to encode auth config: %w", err)
	}
	return pushImage(cli, ctx, imageName, authStr)
}

// ensureECRRepository creates the repository if it does not exist.
func ensureECRRepository(ctx context.Context, logger *ECRLogger, ecrClient ecriface.ECRAPI, name string) error {
	_, err := ecrClient.DescribeRepositoriesWithContext(ctx, &ecr.DescribeRepositoriesInput{
		RepositoryNames: []*string{aws.String(name)},
	})
	if err == nil {
		return nil
	}
	if aerr, ok := err.(awserr.Error); !ok || aerr.Code() != ecr.ErrCodeRepositoryNotFoundException {
		return fmt.Errorf("failed to describe ECR repositories: %w", err)
	}
	if _, err := ecrClient.CreateRepositoryWithContext(ctx, &ecr.CreateRepositoryInput{
		RepositoryName: aws.String(name),
	}); err != nil {
		return fmt.Errorf("failed to create ECR repository: %w", err)
	}
	logger.logSuccess(fmt.Sprintf("Created ECR repository: %s%s%s", colorCyan, name, colorReset))
	return nil
}

// ecrAuth returns the login for the registry of the AWS credentials in use.
func ecrAuth(ctx context.Context, ecrClient ecriface.ECRAPI) (registry.AuthConfig, error) {
	out, err := ecrClient.GetAuthorizationTokenWithContext(ctx, &ecr.GetAuthorizationTokenInput{})
	if err != nil {
		return registry.AuthConfig{}, fmt.Errorf("failed to get ECR authorization token: %w", err)
	}
	if len(out.AuthorizationData) == 0 {
		return registry.AuthConfig{}, fmt.Errorf("no authorization data received from ECR")
	}
	data := out.AuthorizationData[0]
	token, err := base64.StdEncoding.DecodeString(aws.StringValue(data.AuthorizationToken))
	if err != nil {
		return registry.AuthConfig{}, fmt.Errorf("failed to decode authorization token: %w", err)
	}
	username, password, err := splitECRCredentials(string(token))
	if err != nil {
		return registry.AuthConfig{}, err
	}
	return registry.AuthConfig{
		Username:      username,
		Password:      password,
		ServerAddress: aws.StringValue(data.ProxyEndpoint),
	}, nil
}

// splitECRCredentials splits the decoded ECR authorization token, which AWS
// returns as "user:password".
//
// SplitN with a limit of two matters: a password may itself contain a colon,
// and splitting on every colon would truncate it into an authentication
// failure that looks like a permissions problem.
func splitECRCredentials(token string) (username, password string, err error) {
	parts := strings.SplitN(token, ":", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid authorization token format")
	}
	return parts[0], parts[1], nil
}

// ecrRegistryHost turns the proxy endpoint AWS returns into the host used in
// an image reference. The endpoint arrives as a URL; an image reference cannot
// carry the scheme.
func ecrRegistryHost(proxyEndpoint string) string {
	host := strings.TrimPrefix(proxyEndpoint, "https://")
	host = strings.TrimPrefix(host, "http://")
	return strings.TrimSuffix(host, "/")
}
