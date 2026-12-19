package comfyui

import (
	"sort"
	"strings"
)

// ModelLookupOptions mirrors the optional filters accepted by getModelConfig
// (utils/staticModelLookup.ts:28-43). Empty strings and a zero Priority mean
// "no filter".
type ModelLookupOptions struct {
	CaseInsensitive  bool
	ModelFamily      string
	Priority         int
	RecommendedDtype RecommendedDtype
	Variant          string
}

// GetModelsByVariant mirrors getModelsByVariant (staticModelLookup.ts:23-33):
// matching registry entries sorted by priority ascending, preserving
// baseline insertion order for ties.
func GetModelsByVariant(variant string) []string {
	type match struct {
		name     string
		priority int
	}

	matching := make([]match, 0)
	for _, name := range modelRegistryOrder {
		config := ModelRegistry[name]
		if config.Variant == variant {
			matching = append(matching, match{name: name, priority: config.Priority})
		}
	}

	sort.SliceStable(matching, func(i, j int) bool {
		return matching[i].priority < matching[j].priority
	})

	names := make([]string, len(matching))
	for i, item := range matching {
		names[i] = item.name
	}
	return names
}

// GetModelConfig mirrors getModelConfig (staticModelLookup.ts:38-71).
func GetModelConfig(modelName string, options *ModelLookupOptions) *ModelConfig {
	config, ok := ModelRegistry[modelName]

	if !ok && options != nil && options.CaseInsensitive {
		lowerModelName := strings.ToLower(modelName)
		for _, registryName := range modelRegistryOrder {
			if strings.ToLower(registryName) == lowerModelName {
				config = ModelRegistry[registryName]
				ok = true
				break
			}
		}
	}

	if !ok {
		return nil
	}

	if options == nil {
		return &config
	}

	matches := (options.Variant == "" || config.Variant == options.Variant) &&
		(options.Priority == 0 || config.Priority == options.Priority) &&
		(options.ModelFamily == "" || config.ModelFamily == options.ModelFamily) &&
		(options.RecommendedDtype == "" || config.RecommendedDtype == options.RecommendedDtype)

	if !matches {
		return nil
	}
	return &config
}

// GetAllModelNames mirrors getAllModelNames (staticModelLookup.ts:77-79),
// preserving the combined FLUX + SD insertion order.
func GetAllModelNames() []string {
	names := make([]string, len(modelRegistryOrder))
	copy(names, modelRegistryOrder)
	return names
}

// ResolveModel mirrors resolveModel (staticModelLookup.ts:85-128).
func ResolveModel(modelName string) *ModelConfig {
	cleanName := strings.TrimPrefix(modelName, "comfyui/")

	if config := GetModelConfig(cleanName, nil); config != nil {
		return config
	}

	if config := GetModelConfig(cleanName, &ModelLookupOptions{CaseInsensitive: true}); config != nil {
		return config
	}

	if mappedVariant, ok := ModelIDVariantMap[cleanName]; ok {
		for _, registryName := range modelRegistryOrder {
			config := ModelRegistry[registryName]
			if config.Variant == mappedVariant {
				return &config
			}
		}
	}

	for _, registryName := range modelRegistryOrder {
		config := ModelRegistry[registryName]
		if cleanName == config.Variant ||
			strings.HasSuffix(cleanName, "-"+config.Variant) ||
			strings.HasSuffix(cleanName, config.Variant) {
			resolved := config
			return &resolved
		}
	}

	return nil
}
