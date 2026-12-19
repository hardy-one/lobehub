// Package comfyui ports the baseline ComfyUI provider
// (apps/server/src/services/comfyui/{config,utils,workflows,core}) in two
// slices.
//
// Core A contains the pure configuration, model/workflow registries, workflow
// graph builders, PromptBuilder and utility helpers. The graph builders only
// depend on the ModelResolver port so they can be built and tested offline.
//
// Service layer B adds AuthService, Client (SSRF-safe ComfyUI HTTP endpoints
// plus queue/history polling), ConnectionService, ErrorHandler,
// ModelResolverService, ImageService, TTLCacheManager and ImageResizer, and
// wires WorkflowBuilderService to the core A workflow registry. It does not
// wire the ImageGenerator runtime dispatch, HTTP/Connect APIs, UI, database or
// async task infrastructure.
package comfyui
