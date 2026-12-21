package tools

import "fmt"

func attachmentsManifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	return Manifest{
		Identifier:    AttachmentsIdentifier,
		Name:          "Attachments",
		Description:   "Page through attached files that were too long to include in full",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name: "readAttachment",
				Description: "Read the next window of an attached file that was shown only as a preview. " +
					"Use the fileId from the <file> tag and the offset named in its notice. Returns whole " +
					"lines, bounded to about 10k characters per call; when truncated=\"true\", call again " +
					"with the suggested offset.",
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"fileId": map[string]any{
							"type":        "string",
							"description": "The id attribute of the <file> tag to read.",
						},
						"limit": map[string]any{
							"type":        "integer",
							"minimum":     1,
							"maximum":     MaxReadWindowLines,
							"description": fmt.Sprintf("Maximum number of lines to return (1-%d). Defaults to %d.", MaxReadWindowLines, DefaultReadWindowLines),
						},
						"offset": map[string]any{
							"type":        "integer",
							"minimum":     1,
							"description": "1-based line number to start reading from. Defaults to 1.",
						},
					},
					"required": []string{"fileId"},
				},
				Permissions:  []string{PermissionAttachmentsRead},
				Intervention: never,
			},
		},
	}
}
