package core

const (
	// DefaultInboxTitle / DefaultInboxAvatar mirror @lobechat/const with the
	// open-source branding defaults.
	DefaultInboxTitle  = "Lobe AI"
	DefaultInboxAvatar = "/avatars/lobe-ai.png"

	// DefaultModel / DefaultProvider / DefaultMiniModel / DefaultMiniProvider
	// mirror @lobechat/business-const.
	DefaultModel        = "deepseek-flash"
	DefaultProvider     = "lobebase"
	DefaultMiniModel    = "gpt-5.6-luna"
	DefaultMiniProvider = "lobebase"
)

// BuiltinAgentPersist is the persisted subset of a builtin agent definition
// (packages/builtin-agents/src/agents/*/index.ts `persist`). A known builtin
// without persisted fields still returns Known=true so GetBuiltinAgent creates
// its bare virtual row.
type BuiltinAgentPersist struct {
	Known      bool
	Slug       string
	Model      string
	Provider   string
	ChatConfig map[string]any
}

func onboardingChatConfig() map[string]any {
	return map[string]any{
		"enableAgentMode": false,
		"searchMode":      "off",
		"toolMode":        "custom",
	}
}

var builtinPersistConfigs = map[string]BuiltinAgentPersist{
	"agent-builder":               {Known: true, Slug: "agent-builder"},
	"group-agent-builder":         {Known: true, Slug: "group-agent-builder"},
	"group-supervisor":            {Known: true, Slug: "group-supervisor"},
	"inbox":                       {Known: true, Slug: "inbox"},
	"nightly-review":              {Known: true, Slug: "nightly-review", Model: DefaultMiniModel, Provider: DefaultMiniProvider},
	"onboarding-understanding":    {Known: true, Slug: "onboarding-understanding", Model: DefaultMiniModel, Provider: DefaultMiniProvider, ChatConfig: onboardingChatConfig()},
	"onboarding-task-recommender": {Known: true, Slug: "onboarding-task-recommender", Model: DefaultMiniModel, Provider: DefaultMiniProvider, ChatConfig: onboardingChatConfig()},
	"page-agent":                  {Known: true, Slug: "page-agent"},
	"self-feedback-intent":        {Known: true, Slug: "self-feedback-intent", Model: DefaultMiniModel, Provider: DefaultMiniProvider},
	"self-reflection":             {Known: true, Slug: "self-reflection", Model: DefaultMiniModel, Provider: DefaultMiniProvider},
	"skill-management":            {Known: true, Slug: "skill-management", Model: DefaultMiniModel, Provider: DefaultMiniProvider},
	"task-agent":                  {Known: true, Slug: "task-agent"},
	"verify-agent":                {Known: true, Slug: "verify-agent", Model: DefaultModel, Provider: DefaultProvider, ChatConfig: onboardingChatConfig()},
	"web-onboarding":              {Known: true, Slug: "web-onboarding"},
}

// LookupBuiltinAgentPersist returns the persisted config for a known builtin
// slug. The returned ChatConfig is a fresh copy so callers cannot mutate the
// package-level template.
func LookupBuiltinAgentPersist(slug string) (BuiltinAgentPersist, bool) {
	config, ok := builtinPersistConfigs[slug]
	if !ok {
		return BuiltinAgentPersist{}, false
	}
	if config.ChatConfig != nil {
		copied := make(map[string]any, len(config.ChatConfig))
		for key, value := range config.ChatConfig {
			copied[key] = value
		}
		config.ChatConfig = copied
	}
	return config, true
}
