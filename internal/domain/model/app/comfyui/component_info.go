package comfyui

import "strings"

// GetComponentDisplayName mirrors getComponentDisplayName
// (utils/componentInfo.ts:19-32).
func GetComponentDisplayName(componentType string) string {
	switch componentType {
	case ComponentTypeT5:
		return "T5 text encoder"
	case ComponentTypeCLIP:
		return "CLIP text encoder"
	case ComponentTypeVAE:
		return "VAE model"
	default:
		return strings.ToUpper(componentType) + " component"
	}
}

// GetComponentFolderPath mirrors getComponentFolderPath
// (utils/componentInfo.ts:39-51).
func GetComponentFolderPath(componentType string) string {
	if componentType == ComponentTypeCLIP || componentType == ComponentTypeT5 {
		return "models/clip"
	}
	if componentType == ComponentTypeVAE {
		return "models/vae"
	}
	return "models/" + componentType
}

// GetComponentInfo mirrors getComponentInfo (utils/componentInfo.ts:58-78).
// It returns nil when the filename is not a known system component or its
// type has no loader node mapping.
func GetComponentInfo(fileName string) *ComponentInfo {
	config, ok := SystemComponents[fileName]
	if !ok {
		return nil
	}

	nodeMapping, ok := ComponentNodeMappings[config.Type]
	if !ok {
		return nil
	}

	return &ComponentInfo{
		DisplayName: GetComponentDisplayName(config.Type),
		FolderPath:  GetComponentFolderPath(config.Type),
		NodeType:    nodeMapping.Node,
		Type:        config.Type,
	}
}

// IsSystemComponent mirrors isSystemComponent (utils/componentInfo.ts:83-85).
func IsSystemComponent(fileName string) bool {
	_, ok := SystemComponents[fileName]
	return ok
}
