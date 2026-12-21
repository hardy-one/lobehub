package tools

// MessagePlatforms mirrors the platformEnum in
// packages/builtin-tool-message/src/manifest.ts.
var MessagePlatforms = []string{
	"discord", "telegram", "slack", "feishu", "lark", "qq", "wechat", "dingtalk",
}

func messageManifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	readPerm := []string{PermissionMessageRead}
	writePerm := []string{PermissionMessageWrite}
	platform := map[string]any{
		"type":        "string",
		"enum":        MessagePlatforms,
		"description": "Target messaging platform.",
	}
	channelID := map[string]any{"type": "string", "description": "Channel / conversation / room ID."}
	messageID := map[string]any{"type": "string", "description": "Message ID."}
	attachments := map[string]any{
		"type":        "array",
		"description": "Optional outbound media attachments.",
		"items": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"type":     map[string]any{"type": "string", "enum": []string{"image", "file", "video", "audio"}},
				"data":     map[string]any{"type": "string", "description": "Base64-encoded bytes."},
				"fetchUrl": map[string]any{"type": "string", "description": "Public URL to retrieve the bytes."},
				"mimeType": map[string]any{"type": "string"},
				"name":     map[string]any{"type": "string"},
			},
			"required": []string{"type"},
		},
	}
	embeds := map[string]any{
		"type":        "array",
		"description": "Optional rich embeds (Discord cards); ignored by platforms without embeds.",
		"items":       map[string]any{"type": "object"},
	}
	routeProps := func(includeAttachments bool) map[string]any {
		props := map[string]any{
			"platform":                platform,
			"botId":                   map[string]any{"type": "string", "description": "Per-agent bot id from listBots."},
			"messengerInstallationId": map[string]any{"type": "string", "description": "System Bot installation id."},
		}
		if includeAttachments {
			props["attachments"] = attachments
			props["embeds"] = embeds
		}
		return props
	}

	sendProps := routeProps(true)
	sendProps["channelId"] = channelID
	sendProps["content"] = map[string]any{"type": "string", "description": "Message content."}
	sendProps["replyTo"] = map[string]any{"type": "string", "description": "Optional message ID to reply to."}

	replyProps := routeProps(true)
	replyProps["threadId"] = map[string]any{"type": "string", "description": "Thread ID to reply in."}
	replyProps["content"] = map[string]any{"type": "string", "description": "Reply message content."}

	createThreadProps := map[string]any{
		"platform":  platform,
		"channelId": channelID,
		"name":      map[string]any{"type": "string", "description": "Thread name / title."},
		"content":   map[string]any{"type": "string", "description": "Optional initial message content."},
		"messageId": map[string]any{"type": "string", "description": "Optional message ID to create the thread from."},
	}

	return Manifest{
		Identifier:    MessageIdentifier,
		Name:          "Message",
		Description:   "Send, read, edit and manage messages, reactions, pins and threads across messaging platforms.",
		Avatar:        "💬",
		SystemRole:    "Use the message tool to interact with the supported messaging platforms through the active bot or messenger connection.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:         "sendMessage",
				Description:  "Send a message to a specific channel or conversation on the target platform.",
				Permissions:  writePerm,
				Intervention: never,
				Ordered:      true,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties":           sendProps,
					"required":             []string{"platform", "channelId", "content"},
				},
			},
			{
				Name:         "readMessages",
				Description:  "Read recent messages from a channel or conversation in chronological order.",
				Permissions:  readPerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"platform":  platform,
						"channelId": channelID,
						"after":     map[string]any{"type": "string", "description": "Read messages after this message ID."},
						"before":    map[string]any{"type": "string", "description": "Read messages before this message ID."},
						"cursor":    map[string]any{"type": "string", "description": "Pagination cursor from a previous response."},
						"startTime": map[string]any{"type": "string", "description": "Start time as Unix second timestamp."},
						"endTime":   map[string]any{"type": "string", "description": "End time as Unix second timestamp."},
					},
					"required": []string{"platform", "channelId"},
				},
			},
			{
				Name:         "editMessage",
				Description:  "Edit an existing message. Only the message author can edit their messages.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"platform":  platform,
						"channelId": channelID,
						"messageId": messageID,
						"content":   map[string]any{"type": "string", "description": "New message content."},
					},
					"required": []string{"platform", "channelId", "messageId", "content"},
				},
			},
			{
				Name:         "deleteMessage",
				Description:  "Delete a message from a channel.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"platform":  platform,
						"channelId": channelID,
						"messageId": messageID,
					},
					"required": []string{"platform", "channelId", "messageId"},
				},
			},
			{
				Name:         "searchMessages",
				Description:  "Search for messages in a channel matching a query string.",
				Permissions:  readPerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"platform":  platform,
						"channelId": channelID,
						"query":     map[string]any{"type": "string", "description": "Search query string."},
						"authorId":  map[string]any{"type": "string", "description": "Optional author/user ID filter."},
						"limit": map[string]any{
							"type": "integer", "minimum": 1, "maximum": 100,
							"description": "Maximum number of results (default 25, max 100).",
						},
					},
					"required": []string{"platform", "channelId", "query"},
				},
			},
			{
				Name:         "reactToMessage",
				Description:  "Add an emoji reaction to a message.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"platform":  platform,
						"channelId": channelID,
						"messageId": messageID,
						"emoji":     map[string]any{"type": "string", "description": "Emoji to react with."},
					},
					"required": []string{"platform", "channelId", "messageId", "emoji"},
				},
			},
			{
				Name:         "getReactions",
				Description:  "Get all reactions on a specific message.",
				Permissions:  readPerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"platform":  platform,
						"channelId": channelID,
						"messageId": messageID,
					},
					"required": []string{"platform", "channelId", "messageId"},
				},
			},
			{
				Name:         "pinMessage",
				Description:  "Pin a message in a channel.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"platform":  platform,
						"channelId": channelID,
						"messageId": messageID,
					},
					"required": []string{"platform", "channelId", "messageId"},
				},
			},
			{
				Name:         "unpinMessage",
				Description:  "Unpin a message from a channel.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"platform":  platform,
						"channelId": channelID,
						"messageId": messageID,
					},
					"required": []string{"platform", "channelId", "messageId"},
				},
			},
			{
				Name:         "listPins",
				Description:  "List all pinned messages in a channel.",
				Permissions:  readPerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"platform":  platform,
						"channelId": channelID,
					},
					"required": []string{"platform", "channelId"},
				},
			},
			{
				Name:         "createThread",
				Description:  "Create a new thread in a channel.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties":           createThreadProps,
					"required":             []string{"platform", "channelId", "name"},
				},
			},
			{
				Name:         "listThreads",
				Description:  "List threads in a channel.",
				Permissions:  readPerm,
				Intervention: never,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"platform":  platform,
						"channelId": channelID,
					},
					"required": []string{"platform", "channelId"},
				},
			},
			{
				Name:         "replyToThread",
				Description:  "Send a reply to a thread.",
				Permissions:  writePerm,
				Intervention: never,
				Ordered:      true,
				Parameters: map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties":           replyProps,
					"required":             []string{"platform", "threadId", "content"},
				},
			},
		},
	}
}
