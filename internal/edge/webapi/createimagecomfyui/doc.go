// Package createimagecomfyui implements the native Go equivalent of the
// baseline POST /webapi/create-image/comfyui route handler
// (apps/server/src/routeHandlers/webapi/create-image/comfyui/route.ts).
//
// The handler accepts a JSON body {model, params, options} and invokes the
// ComfyUI domain service (internal/domain/model/app/comfyui). Authentication
// follows the baseline two-step order:
//
//  1. An Authorization header matching "Bearer <KEY_VAULTS_SECRET>" or the
//     optional fallback secret authenticates the request as the internal
//     service and skips regular authn.
//  2. Otherwise the injected authn.Authenticator runs with
//     authn.TransportRouteHandler semantics (OIDC or browser session; API keys
//     are not accepted on this surface).
//
// Handler is immutable after New and safe for concurrent use.
package createimagecomfyui
