package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	awsDefaultRegion = "us-east-1"
	awsServiceName   = "bedrock"
)

var awsRegionPattern = regexp.MustCompile(`^[a-z0-9-]+$`)

// AWSConfig describes the resolved Bedrock authentication setup.
type AWSConfig struct {
	// BearerToken is set when a Bedrock API key should be sent instead of a
	// SigV4 signature, matching the baseline API-key mode.
	BearerToken string
	Region      string
	// DefaultBaseURL is the regional Bedrock Runtime endpoint derived from
	// Region.
	DefaultBaseURL string
	// Applier signs requests with SigV4. It is nil when BearerToken is set.
	Applier Applier
}

// AWS resolves Bedrock credentials. A non-empty API key selects the baseline
// HTTP bearer mode; otherwise AccessKeyID and SecretAccessKey are required.
func (m *Manager) AWS(cred model.Credential) (AWSConfig, error) {
	region := strings.TrimSpace(cred.Region)
	if region == "" {
		region = awsDefaultRegion
	}
	if !awsRegionPattern.MatchString(region) {
		return AWSConfig{}, invalid(
			providers.ErrorInvalidBedrockCredentials,
			"Invalid AWS region",
			0,
			nil,
		)
	}

	defaultBaseURL := "https://bedrock-runtime." + region + ".amazonaws.com"
	apiKey := strings.TrimSpace(cred.APIKey)
	if apiKey != "" {
		return AWSConfig{
			BearerToken:    apiKey,
			Region:         region,
			DefaultBaseURL: defaultBaseURL,
		}, nil
	}

	accessKeyID := strings.TrimSpace(cred.AccessKeyID)
	secretAccessKey := strings.TrimSpace(cred.SecretAccessKey)
	if accessKeyID == "" && secretAccessKey == "" {
		return AWSConfig{}, missing(
			providers.ErrorInvalidBedrockCredentials,
			"Bedrock credentials are missing",
		)
	}
	if accessKeyID == "" || secretAccessKey == "" {
		return AWSConfig{}, invalid(
			providers.ErrorInvalidBedrockCredentials,
			"both AWS access key ID and secret access key are required",
			0,
			nil,
		)
	}

	sessionToken := strings.TrimSpace(cred.SessionToken)
	config := AWSConfig{
		Region:         region,
		DefaultBaseURL: defaultBaseURL,
	}
	config.Applier = ApplierFunc(func(ctx context.Context, req *http.Request) error {
		credentials := awssdk.Credentials{
			AccessKeyID:     accessKeyID,
			SecretAccessKey: secretAccessKey,
			SessionToken:    sessionToken,
		}
		if err := signAWSRequest(
			ctx,
			req,
			credentials,
			awsServiceName,
			region,
			m.clock(),
		); err != nil {
			return invalid(
				providers.ErrorInvalidBedrockCredentials,
				"failed to sign Bedrock request",
				0,
				err,
			)
		}
		return nil
	})
	return config, nil
}

func signAWSRequest(
	ctx context.Context,
	req *http.Request,
	credentials awssdk.Credentials,
	service string,
	region string,
	signingTime time.Time,
) error {
	payloadHash, err := requestPayloadHash(req)
	if err != nil {
		return err
	}
	return v4.NewSigner().SignHTTP(
		ctx,
		credentials,
		req,
		payloadHash,
		service,
		region,
		signingTime,
	)
}

func requestPayloadHash(req *http.Request) (string, error) {
	if req == nil {
		return "", errors.New("auth: nil request")
	}
	if req.Body == nil {
		sum := sha256.Sum256(nil)
		return hex.EncodeToString(sum[:]), nil
	}

	if req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			return "", err
		}
		defer body.Close()
		return hashReader(body)
	}

	body, err := io.ReadAll(req.Body)
	if err != nil {
		return "", err
	}
	if err := req.Body.Close(); err != nil {
		return "", err
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

func hashReader(reader io.Reader) (string, error) {
	hash := sha256.New()
	if _, err := io.Copy(hash, reader); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
