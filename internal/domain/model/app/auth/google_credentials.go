package auth

import (
	"bytes"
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
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	googleServiceAccountType  = "service_account"
	googleAuthorizedUserType  = "authorized_user"
	googleExternalAccountType = "external_account"
	googleJWTGrantType        = "urn:ietf:params:oauth:grant-type:jwt-bearer"
	googleTokenExchangeGrant  = "urn:ietf:params:oauth:grant-type:token-exchange"
	googleAccessTokenType     = "urn:ietf:params:oauth:token-type:access_token"
)

type googleCredential struct {
	Type string

	ProjectID      string
	QuotaProjectID string
	TokenURI       string

	ClientEmail string
	PrivateKey  string

	ClientID     string
	ClientSecret string
	RefreshToken string

	Audience                       string
	SubjectTokenType               string
	TokenURL                       string
	ServiceAccountImpersonationURL string
	ImpersonationTokenLifetime     int64
	WorkforcePoolUserProject       string
	CredentialSource               *googleCredentialSource
	Scopes                         []string

	rawJSON string
}

type googleCredentialSource struct {
	File                  string
	URL                   string
	Headers               map[string]string
	FormatType            string
	SubjectTokenFieldName string
}

func (c *googleCredential) project() string {
	if c == nil {
		return ""
	}
	if value := strings.TrimSpace(c.ProjectID); value != "" {
		return value
	}
	return strings.TrimSpace(c.QuotaProjectID)
}

func parseUserVertexServiceAccount(raw string) (*googleCredential, error) {
	credential, err := parseGoogleCredential(raw)
	if err != nil ||
		credential.Type != googleServiceAccountType ||
		strings.TrimSpace(credential.ClientEmail) == "" ||
		strings.TrimSpace(credential.PrivateKey) == "" ||
		strings.TrimSpace(credential.ProjectID) == "" {
		return nil, invalid(
			providers.ErrorInvalidVertexCredentials,
			"Expected VertexAI service account credentials",
			0,
			nil,
		)
	}
	return credential, nil
}

func parseGoogleCredential(raw string) (*googleCredential, error) {
	var decoded struct {
		Type                           string `json:"type"`
		ProjectID                      string `json:"project_id"`
		QuotaProjectID                 string `json:"quota_project_id"`
		TokenURI                       string `json:"token_uri"`
		ClientEmail                    string `json:"client_email"`
		PrivateKey                     string `json:"private_key"`
		ClientID                       string `json:"client_id"`
		ClientSecret                   string `json:"client_secret"`
		RefreshToken                   string `json:"refresh_token"`
		Audience                       string `json:"audience"`
		SubjectTokenType               string `json:"subject_token_type"`
		TokenURL                       string `json:"token_url"`
		ServiceAccountImpersonationURL string `json:"service_account_impersonation_url"`
		ServiceAccountImpersonation    *struct {
			TokenLifetimeSeconds int64 `json:"token_lifetime_seconds"`
		} `json:"service_account_impersonation"`
		WorkforcePoolUserProject string `json:"workforce_pool_user_project"`
		CredentialSource         *struct {
			File    string            `json:"file"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
			Format  struct {
				Type                  string `json:"type"`
				SubjectTokenFieldName string `json:"subject_token_field_name"`
			} `json:"format"`
		} `json:"credential_source"`
		Scopes []string `json:"scopes"`
	}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, invalid(
			providers.ErrorInvalidVertexCredentials,
			"Invalid Vertex AI credential JSON",
			0,
			nil,
		)
	}

	credential := &googleCredential{
		Type:                           strings.TrimSpace(decoded.Type),
		ProjectID:                      strings.TrimSpace(decoded.ProjectID),
		QuotaProjectID:                 strings.TrimSpace(decoded.QuotaProjectID),
		TokenURI:                       strings.TrimSpace(decoded.TokenURI),
		ClientEmail:                    strings.TrimSpace(decoded.ClientEmail),
		PrivateKey:                     decoded.PrivateKey,
		ClientID:                       strings.TrimSpace(decoded.ClientID),
		ClientSecret:                   strings.TrimSpace(decoded.ClientSecret),
		RefreshToken:                   strings.TrimSpace(decoded.RefreshToken),
		Audience:                       strings.TrimSpace(decoded.Audience),
		SubjectTokenType:               strings.TrimSpace(decoded.SubjectTokenType),
		TokenURL:                       strings.TrimSpace(decoded.TokenURL),
		ServiceAccountImpersonationURL: strings.TrimSpace(decoded.ServiceAccountImpersonationURL),
		WorkforcePoolUserProject:       strings.TrimSpace(decoded.WorkforcePoolUserProject),
		Scopes:                         append([]string(nil), decoded.Scopes...),
		rawJSON:                        raw,
	}
	if decoded.ServiceAccountImpersonation != nil {
		credential.ImpersonationTokenLifetime =
			decoded.ServiceAccountImpersonation.TokenLifetimeSeconds
	}
	if decoded.CredentialSource != nil {
		credential.CredentialSource = &googleCredentialSource{
			File:                  strings.TrimSpace(decoded.CredentialSource.File),
			URL:                   strings.TrimSpace(decoded.CredentialSource.URL),
			Headers:               cloneStringMap(decoded.CredentialSource.Headers),
			FormatType:            strings.TrimSpace(decoded.CredentialSource.Format.Type),
			SubjectTokenFieldName: strings.TrimSpace(decoded.CredentialSource.Format.SubjectTokenFieldName),
		}
	}

	switch credential.Type {
	case googleServiceAccountType:
		if credential.ClientEmail == "" || credential.PrivateKey == "" {
			return nil, invalidGoogleCredential("Invalid Vertex AI service account credentials")
		}
	case googleAuthorizedUserType:
		if credential.ClientID == "" ||
			credential.ClientSecret == "" ||
			credential.RefreshToken == "" {
			return nil, invalidGoogleCredential("Invalid Vertex AI authorized-user credentials")
		}
	case googleExternalAccountType:
		if credential.Audience == "" ||
			credential.SubjectTokenType == "" ||
			credential.CredentialSource == nil {
			return nil, invalidGoogleCredential("Invalid Vertex AI external-account credentials")
		}
		source := credential.CredentialSource
		if (source.File == "") == (source.URL == "") {
			return nil, invalidGoogleCredential(
				"Invalid Vertex AI external-account credential source",
			)
		}
		if source.FormatType != "" &&
			source.FormatType != "text" &&
			source.FormatType != "json" {
			return nil, invalidGoogleCredential("Invalid Vertex AI credential source format")
		}
		if source.FormatType == "json" && source.SubjectTokenFieldName == "" {
			return nil, invalidGoogleCredential(
				"Missing subject_token_field_name for JSON credential source",
			)
		}
	default:
		return nil, invalidGoogleCredential("Unsupported Vertex AI credential type")
	}
	return credential, nil
}

func invalidGoogleCredential(message string) *Error {
	return invalid(
		providers.ErrorInvalidVertexCredentials,
		message,
		0,
		nil,
	)
}

func (m *Manager) loadVertexADC() (*googleCredential, error) {
	if m == nil {
		return nil, nil
	}
	switch {
	case m.vertexADCJSON != "":
		return parseGoogleCredential(m.vertexADCJSON)
	case m.vertexADCFile != "":
		file, err := os.Open(m.vertexADCFile)
		if err != nil {
			return nil, invalidGoogleCredential("Failed to read Vertex AI ADC credentials")
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, maxTokenResponse+1))
		if err != nil || len(data) > maxTokenResponse {
			return nil, invalidGoogleCredential("Failed to read Vertex AI ADC credentials")
		}
		return parseGoogleCredential(string(data))
	default:
		return nil, nil
	}
}

func (m *Manager) fetchGoogleToken(
	ctx context.Context,
	credential *googleCredential,
	tokenURL string,
) (string, time.Time, error) {
	switch credential.Type {
	case googleServiceAccountType:
		return m.exchangeServiceAccount(ctx, credential, tokenURL)
	case googleAuthorizedUserType:
		return m.refreshAuthorizedUser(ctx, credential, tokenURL)
	case googleExternalAccountType:
		return m.exchangeExternalAccount(ctx, credential, tokenURL)
	default:
		return "", time.Time{}, invalidGoogleCredential(
			"Unsupported Vertex AI credential type",
		)
	}
}

func (m *Manager) exchangeServiceAccount(
	ctx context.Context,
	credential *googleCredential,
	tokenURL string,
) (string, time.Time, error) {
	assertion, err := m.serviceAccountAssertion(credential, tokenURL)
	if err != nil {
		return "", time.Time{}, invalidGoogleCredential(
			"Invalid Vertex AI service account credentials",
		)
	}
	form := url.Values{}
	form.Set("grant_type", googleJWTGrantType)
	form.Set("assertion", assertion)
	return m.postGoogleToken(ctx, tokenURL, form, "", "")
}

func (m *Manager) refreshAuthorizedUser(
	ctx context.Context,
	credential *googleCredential,
	tokenURL string,
) (string, time.Time, error) {
	form := url.Values{}
	form.Set("client_id", credential.ClientID)
	form.Set("client_secret", credential.ClientSecret)
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", credential.RefreshToken)
	return m.postGoogleToken(ctx, tokenURL, form, "", "")
}

func (m *Manager) exchangeExternalAccount(
	ctx context.Context,
	credential *googleCredential,
	tokenURL string,
) (string, time.Time, error) {
	subjectToken, err := m.retrieveSubjectToken(ctx, credential.CredentialSource)
	if err != nil {
		return "", time.Time{}, err
	}

	scopes := credential.Scopes
	if len(scopes) == 0 {
		scopes = []string{vertexScope}
	}
	form := url.Values{}
	form.Set("grant_type", googleTokenExchangeGrant)
	form.Set("audience", credential.Audience)
	form.Set("scope", strings.Join(scopes, " "))
	form.Set("requested_token_type", googleAccessTokenType)
	form.Set("subject_token", subjectToken)
	form.Set("subject_token_type", credential.SubjectTokenType)
	if credential.WorkforcePoolUserProject != "" &&
		(credential.ClientID == "" || credential.ClientSecret == "") {
		options, _ := json.Marshal(map[string]string{
			"userProject": credential.WorkforcePoolUserProject,
		})
		form.Set("options", string(options))
	}

	token, expiresAt, postErr := m.postGoogleToken(
		ctx,
		tokenURL,
		form,
		credential.ClientID,
		credential.ClientSecret,
	)
	if postErr != nil {
		return "", time.Time{}, postErr
	}
	if credential.ServiceAccountImpersonationURL == "" {
		return token, expiresAt, nil
	}
	return m.impersonateServiceAccount(ctx, credential, token, scopes)
}

func (m *Manager) retrieveSubjectToken(
	ctx context.Context,
	source *googleCredentialSource,
) (string, error) {
	if source == nil {
		return "", invalidGoogleCredential("Invalid Vertex AI credential source")
	}
	var (
		data []byte
		err  error
	)
	if source.File != "" {
		file, openErr := os.Open(source.File)
		if openErr != nil {
			return "", invalidGoogleCredential("Failed to read Vertex AI credential source")
		}
		data, err = io.ReadAll(io.LimitReader(file, maxTokenResponse+1))
		_ = file.Close()
		if err != nil || len(data) > maxTokenResponse {
			return "", invalidGoogleCredential("Failed to read Vertex AI credential source")
		}
	} else {
		url, parseErr := url.Parse(source.URL)
		if parseErr != nil || url.Host == "" {
			return "", invalidGoogleCredential("Invalid Vertex AI credential source URL")
		}
		request, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, source.URL, nil)
		if reqErr != nil {
			return "", invalidGoogleCredential("Invalid Vertex AI credential source URL")
		}
		for key, value := range source.Headers {
			request.Header.Set(key, value)
		}
		if request.Header.Get("User-Agent") == "" {
			request.Header.Set("User-Agent", UserAgent)
		}
		response, doErr := m.do(ctx, request)
		if doErr != nil {
			return "", invalidGoogleCredential("Failed to fetch Vertex AI credential source")
		}
		data, err = m.readBody(response)
		if err != nil {
			return "", invalidGoogleCredential("Failed to read Vertex AI credential source")
		}
		if response.StatusCode < http.StatusOK ||
			response.StatusCode >= http.StatusMultipleChoices {
			return "", exchangeHTTPError(
				providers.ErrorInvalidVertexCredentials,
				response.StatusCode,
				"Failed to fetch Vertex AI credential source",
			)
		}
	}

	format := source.FormatType
	if format == "" {
		format = "text"
	}
	if format == "json" {
		var object map[string]any
		if err := json.Unmarshal(data, &object); err != nil {
			return "", invalidGoogleCredential("Invalid Vertex AI credential source JSON")
		}
		value, ok := object[source.SubjectTokenFieldName].(string)
		if !ok || strings.TrimSpace(value) == "" {
			return "", invalidGoogleCredential("Invalid Vertex AI subject token")
		}
		return value, nil
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", invalidGoogleCredential("Invalid Vertex AI subject token")
	}
	return token, nil
}

func (m *Manager) postGoogleToken(
	ctx context.Context,
	tokenURL string,
	form url.Values,
	clientID string,
	clientSecret string,
) (string, time.Time, error) {
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		tokenURL,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return "", time.Time{}, invalidGoogleCredential("Invalid Vertex AI token endpoint")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("User-Agent", UserAgent)
	if clientID != "" || clientSecret != "" {
		request.SetBasicAuth(clientID, clientSecret)
	}

	response, err := m.do(ctx, request)
	if err != nil {
		return "", time.Time{}, invalidGoogleCredential(
			"Failed to obtain Vertex AI access token",
		)
	}
	payload, err := m.readBody(response)
	if err != nil {
		return "", time.Time{}, invalidGoogleCredential(
			"Failed to obtain Vertex AI access token",
		)
	}
	if response.StatusCode < http.StatusOK ||
		response.StatusCode >= http.StatusMultipleChoices {
		return "", time.Time{}, exchangeHTTPError(
			providers.ErrorInvalidVertexCredentials,
			response.StatusCode,
			"Failed to obtain Vertex AI access token",
		)
	}
	return m.parseGoogleTokenResponse(payload, response.StatusCode)
}

func (m *Manager) parseGoogleTokenResponse(
	payload []byte,
	statusCode int,
) (string, time.Time, error) {
	var parsed struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := decodeTokenJSON(payload, &parsed); err != nil ||
		strings.TrimSpace(parsed.AccessToken) == "" {
		return "", time.Time{}, invalid(
			providers.ErrorInvalidVertexCredentials,
			"Failed to obtain Vertex AI access token",
			statusCode,
			nil,
		)
	}
	expiresIn := parsed.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 3600
	}
	return strings.TrimSpace(parsed.AccessToken),
		m.clock().Add(time.Duration(expiresIn) * time.Second),
		nil
}

func (m *Manager) impersonateServiceAccount(
	ctx context.Context,
	credential *googleCredential,
	token string,
	scopes []string,
) (string, time.Time, error) {
	lifetime := credential.ImpersonationTokenLifetime
	if lifetime <= 0 {
		lifetime = 3600
	}
	body, err := json.Marshal(map[string]any{
		"scope":    scopes,
		"lifetime": fmt.Sprintf("%ds", lifetime),
	})
	if err != nil {
		return "", time.Time{}, invalidGoogleCredential(
			"Failed to build Vertex AI impersonation request",
		)
	}
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		credential.ServiceAccountImpersonationURL,
		bytes.NewReader(body),
	)
	if err != nil {
		return "", time.Time{}, invalidGoogleCredential(
			"Invalid Vertex AI service-account impersonation URL",
		)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", UserAgent)

	response, err := m.do(ctx, request)
	if err != nil {
		return "", time.Time{}, invalidGoogleCredential(
			"Failed to obtain Vertex AI access token",
		)
	}
	payload, err := m.readBody(response)
	if err != nil {
		return "", time.Time{}, invalidGoogleCredential(
			"Failed to obtain Vertex AI access token",
		)
	}
	if response.StatusCode < http.StatusOK ||
		response.StatusCode >= http.StatusMultipleChoices {
		return "", time.Time{}, exchangeHTTPError(
			providers.ErrorInvalidVertexCredentials,
			response.StatusCode,
			"Failed to obtain Vertex AI access token",
		)
	}
	var parsed struct {
		AccessToken string `json:"accessToken"`
		ExpireTime  string `json:"expireTime"`
	}
	if err := decodeTokenJSON(payload, &parsed); err != nil ||
		strings.TrimSpace(parsed.AccessToken) == "" {
		return "", time.Time{}, invalidGoogleCredential(
			"Failed to obtain Vertex AI access token",
		)
	}
	expiresAt := m.clock().Add(time.Duration(lifetime) * time.Second)
	if parsed.ExpireTime != "" {
		if parsedTime, parseErr := time.Parse(time.RFC3339Nano, parsed.ExpireTime); parseErr == nil {
			expiresAt = parsedTime
		}
	}
	return strings.TrimSpace(parsed.AccessToken), expiresAt, nil
}

func (m *Manager) serviceAccountAssertion(
	credential *googleCredential,
	tokenURL string,
) (string, error) {
	privateKey, err := parseVertexPrivateKey(credential.PrivateKey)
	if err != nil {
		return "", err
	}
	now := m.clock()
	header, err := json.Marshal(struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}{Alg: "RS256", Typ: "JWT"})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(struct {
		Iss   string `json:"iss"`
		Scope string `json:"scope"`
		Aud   string `json:"aud"`
		Iat   int64  `json:"iat"`
		Exp   int64  `json:"exp"`
	}{
		Iss:   credential.ClientEmail,
		Scope: vertexScope,
		Aud:   tokenURL,
		Iat:   now.Unix(),
		Exp:   now.Add(time.Hour).Unix(),
	})
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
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

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
