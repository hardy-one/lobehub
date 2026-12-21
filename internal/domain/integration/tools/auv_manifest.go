package tools

func auvManifest() Manifest {
	return Manifest{
		Identifier:    AUVIdentifier,
		Name:          "Computer Use",
		Description:   "Interact with desktop applications, use mouse and keyboard controls, enter text, and capture the screen on the active device",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name: "runCommand",
				Description: "Use the computer by running a typed AUV CLI invoke command on the active desktop device. " +
					"Pass arguments after the auv executable, for example [\"invoke\", \"display.list\"]. Use " +
					"[\"invoke\", \"--help\"] or [\"invoke\", \"display.capture\", \"--help\"] to inspect available " +
					"commands and options. Results include exitCode and parsed output, preserving structured " +
					"failures on nonzero exits and artifacts[].file_path for captured images. A zero exit code " +
					"does not verify the intended UI effect.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"reasoning": map[string]any{
							"type": "string",
							"description": "Briefly describe the purpose of this action for the user, in their " +
								"language. This is displayed in the tool inspector and is not a CLI argument.",
						},
						"argv": map[string]any{
							"type":     "array",
							"minItems": 2,
							"items":    map[string]any{"type": "string"},
							"description": "Arguments after the auv executable. The first argument must be " +
								"\"invoke\". Do not include shell syntax or the executable name.",
						},
					},
					"required": []string{"argv"},
				},
				Permissions: []string{PermissionComputerUseExecute},
				Intervention: InterventionPolicy{
					Mode:   InterventionRequired,
					Type:   "computer_use_command",
					Reason: "Computer Use runs commands on the active desktop device.",
				},
			},
		},
	}
}
