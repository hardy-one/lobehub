package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
)

type authMessage struct {
	Type          string          `json:"type"`
	Token         string          `json:"token"`
	TokenType     string          `json:"tokenType,omitempty"`
	ServerURL     string          `json:"serverUrl,omitempty"`
	ClientVersion string          `json:"clientVersion,omitempty"`
	Capabilities  json.RawMessage `json:"capabilities,omitempty"`
	UserID        string          `json:"userId,omitempty"`
	WorkspaceID   string          `json:"workspaceId,omitempty"`
	DeviceID      string          `json:"deviceId,omitempty"`
	ConnectionID  string          `json:"connectionId,omitempty"`
	Hostname      string          `json:"hostname,omitempty"`
	Platform      string          `json:"platform,omitempty"`
	Channel       string          `json:"channel,omitempty"`
}

// TicketConsumer redeems a one-use device ticket. *TicketService implements it.
type TicketConsumer interface {
	Consume(
		ctx context.Context,
		ticket, deviceID, userID, workspaceID string,
	) (*DeviceTicketGrant, bool, error)
}

// Authenticator verifies device handshakes using the shared edge authn
// verifiers. API keys, managed-device JWT, purpose-bound device JWT, OIDC user
// JWT, and one-use tickets are accepted on their respective token types.
type Authenticator struct {
	APIKeys       *authn.APIKeyVerifier
	OIDC          *authn.OIDCVerifier
	ManagedDevice *authn.ManagedDeviceVerifier
	JWKS          *authn.JWKS
	Tickets       TicketConsumer
	Clock         func() time.Time
}

func (a *Authenticator) now() time.Time {
	if a != nil && a.Clock != nil {
		return a.Clock()
	}
	return time.Now()
}

func combineValue(kind, fromTransport, fromAuth string) (string, error) {
	fromTransport = strings.TrimSpace(fromTransport)
	fromAuth = strings.TrimSpace(fromAuth)
	if fromTransport != "" && fromAuth != "" && fromTransport != fromAuth {
		return "", fmt.Errorf("%w: %s differs between transport and auth frame", ErrAmbiguousTransport, kind)
	}
	if fromTransport != "" {
		return fromTransport, nil
	}
	return fromAuth, nil
}

func mergeConnect(params ConnectParams, message authMessage) (ConnectParams, error) {
	merged := params
	var err error
	if merged.UserID, err = combineValue("user_id", params.UserID, message.UserID); err != nil {
		return ConnectParams{}, err
	}
	if merged.WorkspaceID, err = combineValue("workspace_id", params.WorkspaceID, message.WorkspaceID); err != nil {
		return ConnectParams{}, err
	}
	if merged.DeviceID, err = combineValue("device_id", params.DeviceID, message.DeviceID); err != nil {
		return ConnectParams{}, err
	}
	if merged.ConnectionID, err = combineValue("connection_id", params.ConnectionID, message.ConnectionID); err != nil {
		return ConnectParams{}, err
	}
	if merged.Hostname, err = combineValue("hostname", params.Hostname, message.Hostname); err != nil {
		return ConnectParams{}, err
	}
	if merged.Platform, err = combineValue("platform", params.Platform, message.Platform); err != nil {
		return ConnectParams{}, err
	}
	if merged.Channel, err = combineValue("channel", params.Channel, message.Channel); err != nil {
		return ConnectParams{}, err
	}
	return merged, nil
}

// Authenticate verifies a device handshake and returns the trusted identity.
func (a *Authenticator) Authenticate(
	ctx context.Context,
	message authMessage,
	params ConnectParams,
) (*Identity, error) {
	if a == nil || strings.TrimSpace(message.Token) == "" {
		return nil, ErrUnauthorized
	}
	connect, err := mergeConnect(params, message)
	if err != nil {
		return nil, err
	}
	if connect.DeviceID == "" || len(connect.DeviceID) > 64 {
		return nil, fmt.Errorf("%w: device id is missing or invalid", ErrUnauthorized)
	}

	tokenType := strings.ToLower(strings.TrimSpace(message.TokenType))
	if tokenType == "" && a.APIKeys != nil &&
		authn.ValidateAPIKeyFormat(message.Token, a.APIKeys.Prefix) {
		tokenType = "apikey"
	}
	if tokenType == "" {
		tokenType = "jwt"
	}

	var identity *Identity
	switch tokenType {
	case "apikey", "api_key", "api-key":
		identity, err = a.authenticateAPIKey(ctx, message.Token, connect)
	case "jwt":
		identity, err = a.authenticateJWT(ctx, message.Token, connect)
	case "ticket":
		identity, err = a.authenticateTicket(ctx, message.Token, connect)
	default:
		return nil, fmt.Errorf("%w: unsupported token type", ErrUnauthorized)
	}
	if err != nil || identity == nil {
		if errors.Is(err, ErrAmbiguousTransport) {
			return nil, err
		}
		return nil, ErrUnauthorized
	}
	identity.ConnectionID = connect.ConnectionID
	identity.Hostname = connect.Hostname
	identity.Platform = connect.Platform
	identity.Channel = connect.Channel
	identity.ClientVersion = strings.TrimSpace(message.ClientVersion)
	if identity.ClientVersion == "" {
		identity.ClientVersion = connect.ClientVersion
	}
	identity.Capabilities = append(json.RawMessage(nil), message.Capabilities...)
	identity.ConnectedAt = a.now().UTC()
	return identity, nil
}

func (a *Authenticator) authenticateAPIKey(
	ctx context.Context,
	token string,
	connect ConnectParams,
) (*Identity, error) {
	if a.APIKeys == nil {
		return nil, ErrUnauthorized
	}
	header := make(http.Header)
	header.Set(authn.HeaderAPIKey, token)
	if connect.WorkspaceID != "" {
		header.Set(authn.HeaderWorkspaceID, connect.WorkspaceID)
	}
	result, err := a.APIKeys.Verify(
		ctx,
		authn.TransportTRPC,
		authn.NewRequest(http.MethodPost, "/ws", header, nil),
		authn.EdgeInfo{},
	)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, ErrUnauthorized
	}
	if connect.UserID != "" && connect.UserID != result.UserID {
		return nil, ErrUnauthorized
	}
	if connect.WorkspaceID != "" && result.WorkspaceID != connect.WorkspaceID {
		return nil, ErrUnauthorized
	}
	if result.WorkspaceID != "" {
		return &Identity{
			UserID:      result.UserID,
			WorkspaceID: result.WorkspaceID,
			DeviceID:    connect.DeviceID,
		}, nil
	}
	return &Identity{
		UserID:   result.UserID,
		DeviceID: connect.DeviceID,
	}, nil
}

func (a *Authenticator) authenticateJWT(
	ctx context.Context,
	token string,
	connect ConnectParams,
) (*Identity, error) {
	if a.ManagedDevice != nil {
		principal, err := a.ManagedDevice.Verify(ctx, token)
		if err == nil && principal != nil {
			if principal.DeviceID != connect.DeviceID {
				return nil, ErrUnauthorized
			}
			if principal.WorkspaceID != "" {
				if connect.WorkspaceID != "" && connect.WorkspaceID != principal.WorkspaceID {
					return nil, ErrUnauthorized
				}
				return &Identity{
					WorkspaceID: principal.WorkspaceID,
					DeviceID:    principal.DeviceID,
				}, nil
			}
			if connect.WorkspaceID != "" {
				return nil, ErrUnauthorized
			}
			if connect.UserID != "" && connect.UserID != principal.Sub {
				return nil, ErrUnauthorized
			}
			return &Identity{
				UserID:   principal.Sub,
				DeviceID: principal.DeviceID,
			}, nil
		}
	}

	if a.JWKS != nil {
		if a.ManagedDevice != nil {
			// Managed-device tokens have stricter binding rules than the
			// generic purpose verifier. Do not re-accept one that the
			// dedicated verifier rejected.
			if verified, verifyErr := a.JWKS.VerifyRS256(token, authn.JWTVerifyOptions{
				Now:        a.now(),
				RequireExp: true,
			}); verifyErr == nil {
				if purpose, _ := verified.Claims["purpose"].(string); purpose == authn.ManagedDeviceJWTPurpose {
					return nil, ErrUnauthorized
				}
			}
		}
		identity, purposeErr := a.verifyDevicePurposeJWT(token, connect)
		if purposeErr == nil {
			return identity, nil
		}
	}

	if a.OIDC != nil {
		header := make(http.Header)
		header.Set(authn.HeaderOIDCAuth, token)
		if connect.WorkspaceID != "" {
			header.Set(authn.HeaderWorkspaceID, connect.WorkspaceID)
		}
		result, err := a.OIDC.Verify(
			ctx,
			authn.NewRequest(http.MethodPost, "/ws", header, nil),
			authn.EdgeInfo{},
		)
		if err == nil && result != nil {
			if connect.UserID != "" && connect.UserID != result.UserID {
				return nil, ErrUnauthorized
			}
			return &Identity{
				UserID:      result.UserID,
				WorkspaceID: result.WorkspaceID,
				DeviceID:    connect.DeviceID,
			}, nil
		}
	}
	return nil, ErrUnauthorized
}

func (a *Authenticator) verifyDevicePurposeJWT(
	token string,
	connect ConnectParams,
) (*Identity, error) {
	verified, err := a.JWKS.VerifyRS256(token, authn.JWTVerifyOptions{
		Now:            a.now(),
		RequireExp:     true,
		RequiredClaims: []string{"exp", "sub", "purpose"},
	})
	if err != nil {
		return nil, err
	}
	claims := verified.Claims
	purpose, _ := claims["purpose"].(string)
	switch purpose {
	case authn.ManagedDeviceJWTPurpose,
		authn.WorkspaceDeviceConnectPurpose,
		authn.TunnelAccessJWTPurpose,
		authn.DeviceExecJWTPurpose:
	default:
		return nil, ErrUnauthorized
	}
	deviceID, _ := claims["device_id"].(string)
	if deviceID == "" || deviceID != connect.DeviceID {
		return nil, ErrUnauthorized
	}
	workspaceID, _ := claims["workspace_id"].(string)
	userID, _ := claims["user_id"].(string)
	sub, _ := claims["sub"].(string)
	if workspaceID != "" {
		if connect.WorkspaceID != "" && connect.WorkspaceID != workspaceID {
			return nil, ErrUnauthorized
		}
		if purpose == authn.ManagedDeviceJWTPurpose {
			if sub != workspaceID {
				return nil, ErrUnauthorized
			}
		} else if userID == "" && sub != workspaceID {
			return nil, ErrUnauthorized
		}
		return &Identity{
			UserID:      userID,
			WorkspaceID: workspaceID,
			DeviceID:    deviceID,
		}, nil
	}
	if userID == "" {
		userID = sub
	}
	if userID == "" || (connect.UserID != "" && connect.UserID != userID) {
		return nil, ErrUnauthorized
	}
	return &Identity{
		UserID:   userID,
		DeviceID: deviceID,
	}, nil
}

func (a *Authenticator) authenticateTicket(
	ctx context.Context,
	token string,
	connect ConnectParams,
) (*Identity, error) {
	if a.Tickets == nil {
		return nil, ErrUnauthorized
	}
	grant, ok, err := a.Tickets.Consume(
		ctx,
		token,
		connect.DeviceID,
		connect.UserID,
		connect.WorkspaceID,
	)
	if err != nil || !ok || grant == nil || grant.DeviceID != connect.DeviceID {
		return nil, ErrUnauthorized
	}
	var workspaceID string
	if grant.WorkspaceID != nil {
		workspaceID = *grant.WorkspaceID
		if connect.WorkspaceID != "" && connect.WorkspaceID != workspaceID {
			return nil, ErrUnauthorized
		}
	}
	if connect.UserID != "" && connect.UserID != grant.UserID {
		return nil, ErrUnauthorized
	}
	return &Identity{
		UserID:      grant.UserID,
		WorkspaceID: workspaceID,
		DeviceID:    grant.DeviceID,
	}, nil
}
