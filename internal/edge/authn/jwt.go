package authn

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// JWKKey is one RS256 RSA public verification key.
type JWKKey struct {
	KID    string
	Public *rsa.PublicKey
}

// JWKS is a parsed RSA verification key set (JWKS_KEY env shape).
type JWKS struct {
	keys []JWKKey
}

type rawJWKS struct {
	Keys []rawJWK `json:"keys"`
}

type rawJWK struct {
	Kty string `json:"kty"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// ParseJWKS parses a JSON Web Key Set containing at least one RSA RS256 key.
// Only public fields n/e are required; private key members are ignored.
func ParseJWKS(raw []byte) (*JWKS, error) {
	var doc rawJWKS
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("authn: parse JWKS: %w", err)
	}
	if len(doc.Keys) == 0 {
		return nil, errors.New("authn: JWKS has no keys")
	}
	keys := make([]JWKKey, 0, len(doc.Keys))
	for i, item := range doc.Keys {
		// Mirror the Node baseline predicate: alg === RS256 && kty === RSA.
		if item.Alg != "RS256" || item.Kty != "RSA" || item.N == "" || item.E == "" {
			continue
		}
		nBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(item.N, "="))
		if err != nil {
			return nil, fmt.Errorf("authn: JWKS key %d invalid modulus: %w", i, err)
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(item.E, "="))
		if err != nil {
			return nil, fmt.Errorf("authn: JWKS key %d invalid exponent: %w", i, err)
		}
		eBig := new(big.Int).SetBytes(eBytes)
		if !eBig.IsInt64() || eBig.Int64() < 3 || eBig.Int64() > int64(^uint(0)>>1) {
			return nil, fmt.Errorf("authn: JWKS key %d invalid exponent value", i)
		}
		keys = append(keys, JWKKey{
			KID: item.Kid,
			Public: &rsa.PublicKey{
				N: new(big.Int).SetBytes(nBytes),
				E: int(eBig.Int64()),
			},
		})
	}
	if len(keys) == 0 {
		return nil, errors.New("authn: JWKS has no RS256 RSA key")
	}
	return &JWKS{keys: keys}, nil
}

// NewJWKS builds a key set directly from parsed keys (useful for tests and
// key provisioning code).
func NewJWKS(keys ...JWKKey) *JWKS {
	copied := make([]JWKKey, len(keys))
	copy(copied, keys)
	return &JWKS{keys: copied}
}

// JWTHeader is the decoded protected header.
type JWTHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

// VerifiedJWT is a signature-verified token with decoded claims.
type VerifiedJWT struct {
	Header JWTHeader
	Claims map[string]any
}

// JWTVerifyOptions configures signature + standard claim validation.
type JWTVerifyOptions struct {
	Now            time.Time
	Leeway         time.Duration
	RequireExp     bool
	RequiredClaims []string
	Issuer         string
	Audience       string
}

// VerifyRS256 verifies a compact JWS using RS256 only. `kid` selects an exact
// key when present; tokens without `kid` are tried against every retained key,
// matching the rotation behavior of the Node baseline.
func (j *JWKS) VerifyRS256(token string, opts JWTVerifyOptions) (*VerifiedJWT, error) {
	if j == nil || len(j.keys) == 0 {
		return nil, fmt.Errorf("%w: JWKS verification key missing", ErrMisconfigured)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return nil, fmt.Errorf("%w: malformed compact JWT", ErrInvalidCredential)
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("%w: malformed JWT header", ErrInvalidCredential)
	}
	var header JWTHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, fmt.Errorf("%w: malformed JWT header JSON", ErrInvalidCredential)
	}
	if header.Alg != "RS256" {
		return nil, fmt.Errorf("%w: unsupported JWT algorithm %q", ErrInvalidCredential, header.Alg)
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("%w: malformed JWT signature", ErrInvalidCredential)
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("%w: malformed JWT payload", ErrInvalidCredential)
	}
	signingInput := parts[0] + "." + parts[1]
	digest := sha256.Sum256([]byte(signingInput))

	candidates := j.keys
	if header.Kid != "" {
		candidates = nil
		for _, key := range j.keys {
			if key.KID == header.Kid {
				candidates = append(candidates, key)
			}
		}
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("%w: no JWKS key for kid %q", ErrInvalidCredential, header.Kid)
	}
	verified := false
	for _, key := range candidates {
		if key.Public == nil {
			continue
		}
		if verifyErr := rsa.VerifyPKCS1v15(key.Public, crypto.SHA256, digest[:], signature); verifyErr == nil {
			verified = true
			break
		}
	}
	if !verified {
		return nil, fmt.Errorf("%w: JWT signature verification failed", ErrInvalidCredential)
	}

	claims, err := decodeClaims(payloadBytes)
	if err != nil {
		return nil, fmt.Errorf("%w: malformed JWT claims: %v", ErrInvalidCredential, err)
	}
	if err := validateStandardClaims(claims, opts); err != nil {
		return nil, err
	}
	return &VerifiedJWT{Header: header, Claims: claims}, nil
}

func decodeClaims(payload []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	var claims map[string]any
	if err := decoder.Decode(&claims); err != nil {
		return nil, err
	}
	if claims == nil {
		return nil, errors.New("claims must be a JSON object")
	}
	return claims, nil
}

func validateStandardClaims(claims map[string]any, opts JWTVerifyOptions) error {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	for _, required := range opts.RequiredClaims {
		if _, ok := claims[required]; !ok {
			return fmt.Errorf("%w: JWT missing required claim %q", ErrInvalidCredential, required)
		}
	}
	if opts.Issuer != "" {
		issuer, ok := claimString(claims, "iss")
		if !ok || issuer != opts.Issuer {
			return fmt.Errorf("%w: JWT issuer mismatch", ErrInvalidCredential)
		}
	}
	if opts.Audience != "" && !claimAudienceContains(claims["aud"], opts.Audience) {
		return fmt.Errorf("%w: JWT audience mismatch", ErrInvalidCredential)
	}
	nowSec := float64(now.UnixNano()) / float64(time.Second)
	leewaySec := opts.Leeway.Seconds()
	if rawExp, ok := claims["exp"]; ok {
		exp, ok := claimNumeric(rawExp)
		if !ok {
			return fmt.Errorf("%w: JWT exp is not numeric", ErrInvalidCredential)
		}
		if nowSec > exp+leewaySec {
			return fmt.Errorf("%w: JWT has expired", ErrExpired)
		}
	} else if opts.RequireExp {
		return fmt.Errorf("%w: JWT missing exp claim", ErrInvalidCredential)
	}
	if rawNbf, ok := claims["nbf"]; ok {
		nbf, ok := claimNumeric(rawNbf)
		if !ok {
			return fmt.Errorf("%w: JWT nbf is not numeric", ErrInvalidCredential)
		}
		if nowSec+leewaySec < nbf {
			return fmt.Errorf("%w: JWT is not valid yet", ErrInvalidCredential)
		}
	}
	return nil
}

func claimString(claims map[string]any, key string) (string, bool) {
	value, ok := claims[key]
	if !ok {
		return "", false
	}
	str, ok := value.(string)
	return str, ok
}

func claimNumeric(value any) (float64, bool) {
	switch typed := value.(type) {
	case json.Number:
		number, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		return number, true
	case float64:
		return typed, true
	default:
		return 0, false
	}
}

func claimInt64(claims map[string]any, key string) (int64, bool) {
	value, ok := claims[key]
	if !ok {
		return 0, false
	}
	switch typed := value.(type) {
	case json.Number:
		if number, err := typed.Int64(); err == nil {
			return number, true
		}
		floating, err := typed.Float64()
		if err != nil || floating != float64(int64(floating)) {
			return 0, false
		}
		return int64(floating), true
	case float64:
		if typed != float64(int64(typed)) {
			return 0, false
		}
		return int64(typed), true
	default:
		return 0, false
	}
}

func claimAudienceContains(raw any, expected string) bool {
	switch typed := raw.(type) {
	case string:
		return typed == expected
	case []any:
		for _, item := range typed {
			if str, ok := item.(string); ok && str == expected {
				return true
			}
		}
	}
	return false
}

func claimStringSlice(raw any) ([]string, bool) {
	values, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		str, ok := value.(string)
		if !ok {
			return nil, false
		}
		out = append(out, str)
	}
	return out, true
}

func claimStringMap(raw any) (map[string]any, bool) {
	value, ok := raw.(map[string]any)
	return value, ok
}
