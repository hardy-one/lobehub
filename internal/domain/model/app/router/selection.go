package router

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// routeSelection is the output of the routing phase: one matched router and
// the ordered channels eligible for the request.
type routeSelection struct {
	router         Router
	options        []Option
	pinned         bool
	firstChannelID string
	weighted       bool
}

// ResolveRouters runs static or dynamic router resolution for a request and
// drops disabled routers. An empty result is typed no_available_provider.
func (r *Runtime) ResolveRouters(ctx context.Context, req ChatRequest) ([]Router, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return nil, newConfigError("router runtime is nil", nil)
	}
	modelID, err := requestModelID(req)
	if err != nil {
		return nil, err
	}
	return r.resolveRouters(
		ctx,
		req,
		modelID,
		effectiveUserID(r, req),
		effectiveWorkspaceID(r, req),
	)
}

// ResolveMatchedRouter returns the router selected by the baseline priority
// (baseURLPattern, then models, then last router).
func (r *Runtime) ResolveMatchedRouter(ctx context.Context, req ChatRequest) (Router, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return Router{}, newConfigError("router runtime is nil", nil)
	}
	modelID, modelErr := requestModelID(req)
	if modelErr != nil {
		return Router{}, modelErr
	}
	routers, err := r.resolveRouters(
		ctx,
		req,
		modelID,
		effectiveUserID(r, req),
		effectiveWorkspaceID(r, req),
	)
	if err != nil {
		return Router{}, err
	}
	return r.resolveMatchedRouter(ctx, routers, req, modelID)
}

// SelectRoute runs the complete routing phase (resolve, pin, match, filter,
// sort) without starting any attempt.
func (r *Runtime) SelectRoute(ctx context.Context, req ChatRequest) (*RouteSelection, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return nil, newConfigError("router runtime is nil", nil)
	}
	modelID, modelErr := requestModelID(req)
	if modelErr != nil {
		return nil, modelErr
	}
	selection, err := r.selectRoute(
		ctx,
		req,
		modelID,
		effectiveUserID(r, req),
		effectiveWorkspaceID(r, req),
	)
	if err != nil {
		return nil, err
	}
	return &RouteSelection{
		Router:         selection.router,
		Options:        cloneOptions(selection.options),
		Pinned:         selection.pinned,
		FirstChannelID: selection.firstChannelID,
		Weighted:       selection.weighted,
	}, nil
}

// resolveRouters runs the static list or the dynamic resolver and drops
// disabled routers. An empty result is the baseline NoAvailableProvider error.
func (r *Runtime) resolveRouters(
	ctx context.Context,
	req ChatRequest,
	modelID string,
	userID string,
	workspaceID string,
) ([]Router, error) {
	var (
		resolved []Router
		err      error
	)
	if r.resolveRoutersFn != nil {
		request := ResolveRoutersRequest{
			Model:          modelID,
			Metadata:       model.CloneMetadata(req.Metadata),
			PricingContext: req.PricingContext,
			BaseURL:        strings.TrimSpace(r.baseURL),
			UserID:         userID,
			WorkspaceID:    workspaceID,
			ToolsCount:     len(req.Request.Tools),
		}
		resolved, err = callResolveRouters(ctx, r.resolveRoutersFn, request)
		if err != nil {
			return nil, &Error{
				Kind:    ErrorKindRouteResolution,
				Message: "failed to resolve routers",
				Model:   modelID,
				Err:     err,
			}
		}
	} else {
		resolved = append([]Router(nil), r.routers...)
	}

	enabled := make([]Router, 0, len(resolved))
	for _, rt := range resolved {
		if isEnabled(rt.Enabled) {
			enabled = append(enabled, rt)
		}
	}
	if len(enabled) == 0 {
		return nil, &Error{
			Kind:    ErrorKindNoAvailableProvider,
			Message: "empty providers",
			Model:   modelID,
		}
	}
	return enabled, nil
}

func callResolveRouters(
	ctx context.Context,
	resolver func(context.Context, ResolveRoutersRequest) ([]Router, error),
	req ResolveRoutersRequest,
) (routers []Router, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("router resolver panicked: %v", recovered)
		}
	}()
	return resolver(ctx, req)
}

// resolveMatchedRouter ports the baseline priority exactly:
//  1. first enabled router whose BaseURLPattern matches the runtime BaseURL
//  2. first enabled router whose static/dynamic model list contains the model
//  3. the last enabled router (baseline catch-all fallback)
func (r *Runtime) resolveMatchedRouter(
	ctx context.Context,
	routers []Router,
	req ChatRequest,
	modelID string,
) (Router, error) {
	baseURL := strings.TrimSpace(r.baseURL)
	if baseURL != "" {
		for _, rt := range routers {
			if rt.BaseURLPattern != nil && rt.BaseURLPattern.MatchString(baseURL) {
				return rt, nil
			}
		}
	}

	for _, rt := range routers {
		models, err := r.resolveModels(ctx, rt, req, modelID)
		if err != nil {
			return Router{}, err
		}
		for _, candidate := range models {
			if candidate == modelID {
				return rt, nil
			}
		}
	}

	return routers[len(routers)-1], nil
}

func (r *Runtime) resolveModels(
	ctx context.Context,
	rt Router,
	req ChatRequest,
	modelID string,
) ([]string, error) {
	if rt.ModelsFunc == nil {
		return rt.Models, nil
	}
	contextValue := ModelResolveContext{
		Model:          modelID,
		Metadata:       model.CloneMetadata(req.Metadata),
		PricingContext: req.PricingContext,
		BaseURL:        strings.TrimSpace(r.baseURL),
		ToolsCount:     len(req.Request.Tools),
	}
	models, err := rt.ModelsFunc(ctx, contextValue)
	if err != nil {
		return nil, &Error{
			Kind:     ErrorKindModelResolution,
			Message:  "failed to resolve router models",
			Model:    modelID,
			RouterID: rt.ID,
			Err:      err,
		}
	}
	return models, nil
}

func normalizeRouterOptions(rt Router) ([]Option, error) {
	if len(rt.Options) == 0 {
		return nil, &Error{
			Kind:     ErrorKindInvalidConfiguration,
			Message:  "empty provider options",
			RouterID: rt.ID,
		}
	}
	options := make([]Option, 0, len(rt.Options))
	for _, option := range rt.Options {
		if isEnabled(option.Enabled) {
			options = append(options, option)
		}
	}
	if len(options) == 0 {
		return nil, &Error{
			Kind:     ErrorKindNoEligibleOption,
			Message:  "all provider options are disabled",
			RouterID: rt.ID,
		}
	}
	return options, nil
}

func (r *Runtime) selectRoute(
	ctx context.Context,
	req ChatRequest,
	modelID string,
	userID string,
	workspaceID string,
) (*routeSelection, error) {
	routers, err := r.resolveRouters(ctx, req, modelID, userID, workspaceID)
	if err != nil {
		return nil, err
	}

	if pinned, ok, err := resolvePinnedRoute(routers, req.PinnedRoute); err != nil {
		return nil, err
	} else if ok {
		return &routeSelection{
			router:         pinned.router,
			options:        []Option{pinned.option},
			pinned:         true,
			firstChannelID: pinned.option.ID,
			weighted:       pinned.option.Weight != nil,
		}, nil
	}

	matched, err := r.resolveMatchedRouter(ctx, routers, req, modelID)
	if err != nil {
		return nil, err
	}
	options, err := normalizeRouterOptions(matched)
	if err != nil {
		return nil, err
	}
	eligible, err := r.filterEligibleOptions(matched, options, req, modelID)
	if err != nil {
		return nil, err
	}
	ordered, err := r.sortOptions(ctx, matched, eligible, req, modelID, userID)
	if err != nil {
		return nil, err
	}
	return &routeSelection{
		router:         matched,
		options:        ordered,
		firstChannelID: firstChannelID(ordered),
		weighted:       anyWeighted(ordered),
	}, nil
}

type pinnedResolution struct {
	router Router
	option Option
}

func resolvePinnedRoute(routers []Router, pin *PinnedRoute) (*pinnedResolution, bool, error) {
	if pin == nil || (pin.RouterID == "" && pin.ChannelID == "") {
		return nil, false, nil
	}

	var matched *Router
	if pin.RouterID != "" {
		for i := range routers {
			if routers[i].ID == pin.RouterID {
				matched = &routers[i]
				break
			}
		}
	} else {
		for i := range routers {
			for _, option := range routers[i].Options {
				if option.ID == pin.ChannelID {
					matched = &routers[i]
					break
				}
			}
			if matched != nil {
				break
			}
		}
	}
	if matched == nil {
		return nil, false, &Error{
			Kind:      ErrorKindRouteUnavailable,
			Message:   "the pinned route is no longer available",
			RouterID:  pin.RouterID,
			ChannelID: pin.ChannelID,
		}
	}

	options, err := normalizeRouterOptions(*matched)
	if err != nil {
		return nil, false, err
	}
	var selected Option
	if pin.ChannelID != "" {
		found := false
		for _, option := range options {
			if option.ID == pin.ChannelID {
				selected = option
				found = true
				break
			}
		}
		if !found {
			return nil, false, &Error{
				Kind:      ErrorKindRouteUnavailable,
				Message:   "the pinned channel is no longer available",
				RouterID:  matched.ID,
				ChannelID: pin.ChannelID,
			}
		}
	} else {
		selected = options[0]
	}
	return &pinnedResolution{router: *matched, option: selected}, true, nil
}

func (r *Runtime) filterEligibleOptions(
	rt Router,
	options []Option,
	req ChatRequest,
	modelID string,
) ([]Option, error) {
	options, err := filterByAPIType(rt, options, req, modelID)
	if err != nil {
		return nil, err
	}
	options, err = filterByUnsupportedMethods(rt, options, modelID)
	if err != nil {
		return nil, err
	}
	options, err = filterByProtocol(rt, options, req, modelID)
	if err != nil {
		return nil, err
	}
	options, err = filterByDeclaredAPITypes(rt, options, modelID)
	if err != nil {
		return nil, err
	}
	return r.filterByCapabilities(rt, options, req, modelID)
}

func filterByAPIType(rt Router, options []Option, req ChatRequest, modelID string) ([]Option, error) {
	allowed := req.AllowedAPITypes
	if req.RawAudioInput {
		allowed = RawAudioAPITypes
	}
	if len(allowed) == 0 {
		return options, nil
	}
	filtered := make([]Option, 0, len(options))
	for _, option := range options {
		apiType := effectiveAPIType(rt, option)
		if containsAPIType(allowed, apiType) {
			filtered = append(filtered, option)
		}
	}
	if len(filtered) == 0 {
		if req.RawAudioInput {
			return nil, &Error{
				Kind: ErrorKindNoEligibleOption,
				Message: fmt.Sprintf(
					"No provider route supports raw audio input for model %s",
					modelID,
				),
				Model:    modelID,
				RouterID: rt.ID,
			}
		}
		return nil, &Error{
			Kind: ErrorKindNoEligibleOption,
			Message: fmt.Sprintf(
				"no provider route supports the requested API types for model %s",
				modelID,
			),
			Model:    modelID,
			RouterID: rt.ID,
		}
	}
	return filtered, nil
}

func filterByProtocol(rt Router, options []Option, req ChatRequest, modelID string) ([]Option, error) {
	if len(req.AllowedProtocols) == 0 {
		return options, nil
	}
	filtered := make([]Option, 0, len(options))
	for _, option := range options {
		declared := declaredProtocols(rt, option)
		if len(declared) == 0 || protocolsIntersect(declared, req.AllowedProtocols) {
			filtered = append(filtered, option)
		}
	}
	if len(filtered) == 0 {
		return nil, &Error{
			Kind: ErrorKindNoEligibleOption,
			Message: fmt.Sprintf(
				"no provider route supports the requested protocols for model %s",
				modelID,
			),
			Model:    modelID,
			RouterID: rt.ID,
		}
	}
	return filtered, nil
}

func filterByDeclaredAPITypes(rt Router, options []Option, modelID string) ([]Option, error) {
	if len(rt.SupportedAPITypes) == 0 {
		return options, nil
	}
	filtered := make([]Option, 0, len(options))
	for _, option := range options {
		if containsAPIType(rt.SupportedAPITypes, effectiveAPIType(rt, option)) {
			filtered = append(filtered, option)
		}
	}
	if len(filtered) == 0 {
		return nil, &Error{
			Kind: ErrorKindNoEligibleOption,
			Message: fmt.Sprintf(
				"no provider route supports the requested API type for model %s",
				modelID,
			),
			Model:    modelID,
			RouterID: rt.ID,
		}
	}
	return filtered, nil
}

func filterByUnsupportedMethods(rt Router, options []Option, modelID string) ([]Option, error) {
	filtered := make([]Option, 0, len(options))
	for _, option := range options {
		if !containsMethod(option.UnsupportedMethods, MethodChat) {
			filtered = append(filtered, option)
		}
	}
	if len(filtered) == 0 {
		return nil, &Error{
			Kind: ErrorKindCapabilityNotSupported,
			Message: fmt.Sprintf(
				"No provider route supports %s for model %s",
				MethodChat,
				modelID,
			),
			Model:    modelID,
			RouterID: rt.ID,
		}
	}
	return filtered, nil
}

func (r *Runtime) filterByCapabilities(
	rt Router,
	options []Option,
	req ChatRequest,
	modelID string,
) ([]Option, error) {
	if rt.Capabilities == nil {
		return options, nil
	}
	needsTools := len(req.Request.Tools) > 0
	filtered := make([]Option, 0, len(options))
	for _, option := range options {
		stream := r.resolveStream(req, &rt, &option)
		if needsTools && !rt.Capabilities.Tools {
			continue
		}
		if stream && !rt.Capabilities.Streaming {
			continue
		}
		if req.RawAudioInput && !rt.Capabilities.AudioInput {
			continue
		}
		filtered = append(filtered, option)
	}
	if len(filtered) == 0 {
		return nil, &Error{
			Kind: ErrorKindCapabilityNotSupported,
			Message: fmt.Sprintf(
				"no provider route satisfies the requested capabilities for model %s",
				modelID,
			),
			Model:    modelID,
			RouterID: rt.ID,
		}
	}
	return filtered, nil
}

func (r *Runtime) sortOptions(
	ctx context.Context,
	rt Router,
	options []Option,
	req ChatRequest,
	modelID string,
	userID string,
) ([]Option, error) {
	if r.sortRouterOptions == nil || len(options) <= 1 {
		return options, nil
	}
	request := SortRouterOptionsRequest{
		Metadata:   model.CloneMetadata(req.Metadata),
		Method:     MethodChat,
		Model:      modelID,
		Options:    cloneOptions(options),
		RouterID:   rt.ID,
		UserID:     userID,
		ToolsCount: len(req.Request.Tools),
	}
	sorted, err := callSortRouterOptions(ctx, r.sortRouterOptions, request)
	if err != nil {
		r.logWarn("router: sortRouterOptions callback failed: " + err.Error())
		return options, nil
	}
	if !isOptionPermutation(options, sorted) {
		r.logWarn("router: sortRouterOptions returned a non-permutation result, ignoring")
		return options, nil
	}
	return cloneOptions(sorted), nil
}

func callSortRouterOptions(
	ctx context.Context,
	sorter func(context.Context, SortRouterOptionsRequest) ([]Option, error),
	req SortRouterOptionsRequest,
) (options []Option, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("sortRouterOptions panicked: %v", recovered)
		}
	}()
	return sorter(ctx, req)
}

func isOptionPermutation(input, output []Option) bool {
	if len(input) != len(output) {
		return false
	}
	used := make([]bool, len(input))
	for _, candidate := range output {
		matched := false
		for i, original := range input {
			if !used[i] && reflect.DeepEqual(original, candidate) {
				used[i] = true
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func cloneOptions(options []Option) []Option {
	if options == nil {
		return nil
	}
	out := make([]Option, len(options))
	for i, option := range options {
		out[i] = cloneOption(option)
	}
	return out
}

func cloneOption(option Option) Option {
	out := option
	out.DefaultHeaders = cloneStringMap(option.DefaultHeaders)
	out.ModelParams = cloneModelParams(option.ModelParams)
	out.ProviderParams = model.CloneMetadata(option.ProviderParams)
	if option.Weight != nil {
		weight := *option.Weight
		out.Weight = &weight
	}
	out.UnsupportedMethods = append([]Method(nil), option.UnsupportedMethods...)
	return out
}

func cloneModelParams(params ModelParams) ModelParams {
	out := params
	if params.Temperature != nil {
		temperature := *params.Temperature
		out.Temperature = &temperature
	}
	if params.MaxTokens != nil {
		maxTokens := *params.MaxTokens
		out.MaxTokens = &maxTokens
	}
	if params.Stream != nil {
		stream := *params.Stream
		out.Stream = &stream
	}
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func effectiveProvider(rt Router, option Option) string {
	return firstNonEmpty(option.Provider, rt.Provider, string(option.APIType), string(rt.APIType))
}

func effectiveAPIType(rt Router, option Option) APIType {
	if option.APIType != "" {
		return option.APIType
	}
	if rt.APIType != "" {
		return rt.APIType
	}
	return APIType(effectiveProvider(rt, option))
}

func effectiveProtocol(rt Router, option Option) providers.Protocol {
	if option.Protocol != "" {
		return option.Protocol
	}
	return rt.Protocol
}

func effectiveAPIMode(rt Router, option Option) string {
	if option.APIMode != "" {
		return option.APIMode
	}
	return rt.APIMode
}

func declaredProtocols(rt Router, option Option) []providers.Protocol {
	if option.Protocol != "" {
		return []providers.Protocol{option.Protocol}
	}
	return rt.Protocols
}

func protocolsIntersect(declared, allowed []providers.Protocol) bool {
	for _, left := range declared {
		for _, right := range allowed {
			if left == right {
				return true
			}
		}
	}
	return false
}

func containsAPIType(values []APIType, target APIType) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func containsMethod(values []Method, target Method) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func isEnabled(flag *bool) bool {
	return flag == nil || *flag
}

func firstChannelID(options []Option) string {
	if len(options) == 0 {
		return ""
	}
	return options[0].ID
}

func anyWeighted(options []Option) bool {
	for _, option := range options {
		if option.Weight != nil {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
