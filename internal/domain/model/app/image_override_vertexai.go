package app

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	vertexAIDefaultBaseURL  = "https://aiplatform.googleapis.com"
	vertexAIDefaultLocation = "global"
	vertexAIApiVersion      = "v1beta1"
	vertexAITokenURL        = "https://oauth2.googleapis.com/token"
	vertexAIScope           = "https://www.googleapis.com/auth/cloud-platform"
)

var (
	vertexLocationPattern = regexp.MustCompile(`^[a-z0-9-]+$`)
	vertexProjectPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

type vertexServiceAccount struct {
	Type        string `json:"type"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	ProjectID   string `json:"project_id"`
}

type vertexImageAuth struct {
	serviceAccount *vertexServiceAccount
	apiKey         string
	project        string
	location       string
}

type vertexAccessTokenEntry struct {
	token     string
	expiresAt time.Time
}

func vertexInvalidCredentials(info *runtimeErrorInfo, message string) *Error {
	out := info.err(ErrorKindCredentialsInvalid, message, nil)
	out.ErrorType = providers.ErrorInvalidVertexCredentials
	return out
}

func vertexDefaultBaseURL(project, location string) string {
	if project == "" {
		return vertexAIDefaultBaseURL
	}
	switch location {
	case "", "global":
		return vertexAIDefaultBaseURL
	case "us", "eu":
		return "https://aiplatform." + location + ".rep.googleapis.com"
	default:
		return "https://" + location + "-aiplatform.googleapis.com"
	}
}

func vertexModelPath(model string) string {
	if strings.HasPrefix(model, "publishers/") ||
		strings.HasPrefix(model, "projects/") ||
		strings.HasPrefix(model, "models/") {
		return model
	}
	if strings.Contains(model, "/") {
		parts := strings.Split(model, "/")
		if len(parts) >= 2 {
			return "publishers/" + parts[0] + "/models/" + parts[1]
		}
	}
	return "publishers/google/models/" + model
}

func vertexImageEndpoint(
	baseURL string,
	project string,
	location string,
	model string,
	imagen bool,
) (string, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return "", errors.New("gemini: model is required")
	}
	if strings.Contains(model, "..") ||
		strings.ContainsAny(model, "?&#\\\r\n\t ") {
		return "", fmt.Errorf("gemini: invalid model %q", model)
	}
	modelPath := vertexModelPath(model)
	if project != "" && location != "" && !strings.HasPrefix(modelPath, "projects/") {
		modelPath = "projects/" + project + "/locations/" + location + "/" + modelPath
	}
	action := "generateContent"
	if imagen {
		action = "predict"
	}
	return normalizeTrailingSlashes(baseURL) + "/" + vertexAIApiVersion + "/" +
		modelPath + ":" + action, nil
}

func prepareVertexImageAuth(
	cred model.Credential,
	info *runtimeErrorInfo,
) (*vertexImageAuth, string, *Error) {
	apiKey := strings.TrimSpace(cred.APIKey)
	trimmed := strings.TrimSpace(apiKey)
	var serviceAccount *vertexServiceAccount
	if strings.HasPrefix(trimmed, "{") {
		var parsed vertexServiceAccount
		if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil ||
			parsed.Type != "service_account" ||
			strings.TrimSpace(parsed.ClientEmail) == "" ||
			strings.TrimSpace(parsed.PrivateKey) == "" ||
			strings.TrimSpace(parsed.ProjectID) == "" {
			return nil, "", vertexInvalidCredentials(
				info,
				"Expected VertexAI service account credentials",
			)
		}
		serviceAccount = &parsed
	}
	project := strings.TrimSpace(cred.Project)
	if project == "" && serviceAccount != nil {
		project = strings.TrimSpace(serviceAccount.ProjectID)
	}
	location := strings.TrimSpace(cred.Region)
	if location == "" {
		location = vertexAIDefaultLocation
	}
	if !vertexLocationPattern.MatchString(location) {
		return nil, "", vertexInvalidCredentials(info, "Invalid VertexAI region")
	}
	if project != "" &&
		(!vertexProjectPattern.MatchString(project) || strings.Contains(project, "..")) {
		return nil, "", vertexInvalidCredentials(info, "Invalid VertexAI project")
	}
	prepared := &vertexImageAuth{
		serviceAccount: serviceAccount,
		apiKey:         apiKey,
		project:        project,
		location:       location,
	}
	return prepared, vertexDefaultBaseURL(project, location), nil
}

func (g *ImageGenerator) createVertexAIImage(
	ctx context.Context,
	req CreateImageRequest,
	manifest providers.Provider,
	span trace.Span,
	secrets *[]string,
) (*CreateImageResponse, *Error) {
	info := newImageOverrideInfo(manifest, req, secrets)
	var prepared *vertexImageAuth
	cfg, err := g.setupImageOverrideWithDefaults(
		ctx,
		span,
		req,
		manifest,
		&info,
		secrets,
		normalizeTrailingSlashes,
		func(cred model.Credential, info *runtimeErrorInfo) (string, *Error) {
			auth, baseURL, prepErr := prepareVertexImageAuth(cred, info)
			if prepErr != nil {
				return "", prepErr
			}
			prepared = auth
			return baseURL, nil
		},
	)
	if err != nil {
		return nil, err
	}
	if prepared == nil {
		return nil, info.err(ErrorKindInvalidInput, "Vertex AI auth is not initialized", nil)
	}

	target := &googleImageTarget{
		vertex: true,
		endpoint: func(requestModel string, imagen bool) (string, error) {
			return vertexImageEndpoint(
				cfg.baseURL,
				prepared.project,
				prepared.location,
				requestModel,
				imagen,
			)
		},
		auth: func(
			ctx context.Context,
			headers http.Header,
			info *runtimeErrorInfo,
		) *Error {
			if headers.Get("Authorization") != "" || headers.Get("x-goog-api-key") != "" {
				return nil
			}
			if prepared.serviceAccount == nil {
				headers.Set("x-goog-api-key", prepared.apiKey)
				return nil
			}
			token := strings.TrimSpace(cfg.cred.AccessToken)
			if token == "" {
				var tokenErr *Error
				token, tokenErr = g.vertexAccessToken(ctx, info, prepared.serviceAccount)
				if tokenErr != nil {
					return tokenErr
				}
				info.secrets = append(append([]string(nil), info.secrets...), token)
			}
			headers.Set("Authorization", "Bearer "+token)
			return nil
		},
	}

	routingModel := strings.TrimSpace(req.Model)
	requestModel := g.resolveImageMappedModelID(routingModel)
	if override := strings.TrimSpace(req.RequestModel); override != "" {
		requestModel = override
	}
	if !strings.HasSuffix(routingModel, ":image") {
		return g.generateGoogleImagenImage(
			ctx, info, cfg, manifest, req.Params, requestModel, target,
		)
	}
	return g.generateGoogleChatImage(
		ctx, info, cfg, manifest, req.Params, requestModel, target,
	)
}

func parseVertexPrivateKey(raw string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(raw))
	if block == nil {
		return nil, errors.New("invalid private key PEM")
	}
	if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		key, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("private key is not RSA")
		}
		return key, nil
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, errors.New("invalid private key")
}

func (g *ImageGenerator) vertexAccessToken(
	ctx context.Context,
	info *runtimeErrorInfo,
	serviceAccount *vertexServiceAccount,
) (string, *Error) {
	tokenURL := strings.TrimSpace(g.vertexTokenURL)
	if tokenURL == "" {
		tokenURL = vertexAITokenURL
	}
	cacheKey := fmt.Sprintf(
		"%x",
		sha256.Sum256([]byte(
			serviceAccount.ClientEmail+"\x00"+
				serviceAccount.PrivateKey+"\x00"+
				tokenURL,
		)),
	)
	g.vertexTokenMu.Lock()
	if entry, ok := g.vertexTokens[cacheKey]; ok &&
		entry.token != "" &&
		time.Now().Before(entry.expiresAt) {
		g.vertexTokenMu.Unlock()
		return entry.token, nil
	}
	g.vertexTokenMu.Unlock()

	privateKey, keyErr := parseVertexPrivateKey(serviceAccount.PrivateKey)
	if keyErr != nil {
		return "", vertexInvalidCredentials(
			info,
			"Invalid VertexAI service account credentials",
		)
	}
	now := time.Now()
	headerJSON, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claimsJSON, _ := json.Marshal(map[string]any{
		"iss":   serviceAccount.ClientEmail,
		"scope": vertexAIScope,
		"aud":   tokenURL,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	})
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(signingInput))
	signature, signErr := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if signErr != nil {
		return "", vertexInvalidCredentials(
			info,
			"Invalid VertexAI service account credentials",
		)
	}
	assertion := signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)

	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
	form.Set("assertion", assertion)
	headers := make(http.Header)
	headers.Set("Content-Type", "application/x-www-form-urlencoded")
	headers.Set("Accept", "application/json")
	headers.Set("User-Agent", lobeUserAgent)
	injectTraceparent(ctx, headers)
	tokenInfo := *info
	tokenInfo.secrets = append(append([]string(nil), info.secrets...), assertion)
	response, reqErr := g.executeImageOverrideRequest(
		ctx,
		"POST",
		tokenURL,
		[]byte(form.Encode()),
		headers,
		tokenInfo,
	)
	if reqErr != nil {
		if reqErr.Kind == ErrorKindCanceled || reqErr.Kind == ErrorKindSSRFBlocked {
			return "", reqErr
		}
		out := vertexInvalidCredentials(&tokenInfo, "Failed to obtain Vertex AI access token")
		out.Err = reqErr
		return "", out
	}
	status, header, payload, readErr := g.readImageOverrideResponse(ctx, response, tokenInfo)
	if readErr != nil {
		if readErr.Kind == ErrorKindCanceled || readErr.Kind == ErrorKindSSRFBlocked {
			return "", readErr
		}
		out := vertexInvalidCredentials(&tokenInfo, "Failed to obtain Vertex AI access token")
		out.Err = readErr
		return "", out
	}
	if status < 200 || status >= 300 {
		return "", newImageOverrideError(
			tokenInfo,
			ErrorKindCredentialsInvalid,
			providers.ErrorInvalidVertexCredentials,
			fmt.Sprintf("Failed to obtain Vertex AI access token (HTTP %d)", status),
			status,
			"",
			"",
			imageOverrideRequestID(header),
			payload,
		)
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(payload, &parsed); err != nil ||
		strings.TrimSpace(parsed.AccessToken) == "" {
		return "", vertexInvalidCredentials(
			&tokenInfo,
			"Failed to obtain Vertex AI access token",
		)
	}
	expiresIn := parsed.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 3600
	}
	g.vertexTokenMu.Lock()
	g.vertexTokens[cacheKey] = vertexAccessTokenEntry{
		token:     parsed.AccessToken,
		expiresAt: time.Now().Add(time.Duration(expiresIn) * time.Second),
	}
	g.vertexTokenMu.Unlock()
	return parsed.AccessToken, nil
}
