// Package comfyui ports the pure configuration, registry, workflow graph and
// utility layer of the baseline ComfyUI provider
// (apps/server/src/services/comfyui/{config,utils,workflows,core}).
//
// It deliberately contains no HTTP client, authentication, connection or
// service-dispatch code. Those pieces belong to the follow-up ComfyUI
// client/service slice; the graph builders only depend on the ModelResolver
// port so they can be tested offline.
package comfyui
