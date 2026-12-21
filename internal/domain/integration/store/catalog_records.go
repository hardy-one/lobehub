package store

import "time"

// PluginStoreOptions configures a per-request PluginStore.
type PluginStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// PluginRecord mirrors one visible public.user_installed_plugins row.
type PluginRecord struct {
	UserID       string
	Identifier   string
	Type         string
	Manifest     map[string]any
	Settings     map[string]any
	CustomParams map[string]any
	Source       *string
	WorkspaceID  *string
	AccessedAt   time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// PluginQuery filters the scoped installed-plugin list.
type PluginQuery struct {
	Type   string
	Source string
	Query  string
	Limit  int
	Offset int
}

// InstallPluginInput is the writable payload for upserting one installed
// plugin row. Nil JSON objects are stored as SQL NULL.
type InstallPluginInput struct {
	Identifier   string
	Type         string
	Manifest     map[string]any
	Settings     map[string]any
	CustomParams map[string]any
	Source       *string
}

// PluginUpdate is the partial patch accepted by PluginStore.Update. Manifest,
// settings and custom_params are nullable JSON columns; a cleared Optional
// writes SQL NULL.
type PluginUpdate struct {
	Manifest     Optional[map[string]any]
	Settings     Optional[map[string]any]
	CustomParams Optional[map[string]any]
}

// SkillStoreOptions configures a per-request SkillStore.
type SkillStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// SkillRecord mirrors one visible public.agent_skills row.
type SkillRecord struct {
	ID              string
	Name            string
	Description     string
	Identifier      string
	Source          string
	Manifest        map[string]any
	Content         *string
	EditorData      map[string]any
	Resources       map[string]any
	ZipFileHash     *string
	Upstream        map[string]any
	LatestVersion   *int
	DraftDocumentID *string
	ForkedFrom      map[string]any
	OwnerAgentID    *string
	Visibility      string
	UserID          string
	WorkspaceID     *string
	AccessedAt      time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// SkillVersionRecord mirrors one immutable public.agent_skill_versions row.
type SkillVersionRecord struct {
	ID          string
	SkillID     string
	UserID      string
	WorkspaceID *string
	Version     int
	Content     string
	Manifest    map[string]any
	Resources   map[string]any
	ZipFileHash *string
	Note        *string
	Origin      map[string]any
	CreatedAt   time.Time
}

// SkillBindingRecord mirrors one public.agent_skill_bindings row.
type SkillBindingRecord struct {
	ID            string
	AgentID       string
	SkillID       string
	UserID        string
	WorkspaceID   *string
	VersionPolicy string
	PinnedVersion *int
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// SkillVersionInput is the package snapshot written by a publish or by an
// agent-owned skill's initial version.
type SkillVersionInput struct {
	Content     string
	Manifest    map[string]any
	Resources   map[string]any
	ZipFileHash *string
	Note        *string
	Origin      map[string]any
}

// CreateSkillInput is the writable payload for creating a skill row. When
// InitialVersion is set the store inserts version 1 in the same transaction
// and stamps latest_version=1.
type CreateSkillInput struct {
	ID             string
	Name           string
	Description    string
	Identifier     string
	Source         string
	Manifest       map[string]any
	Content        *string
	EditorData     map[string]any
	Resources      map[string]any
	ZipFileHash    *string
	Upstream       map[string]any
	ForkedFrom     map[string]any
	OwnerAgentID   *string
	Visibility     string
	InitialVersion *SkillVersionInput
}

// SkillUpdate is the partial patch accepted by SkillStore.Update.
type SkillUpdate struct {
	Name        Optional[string]
	Description Optional[string]
	Identifier  Optional[string]
	Source      Optional[string]
	Manifest    Optional[map[string]any]
	Content     Optional[*string]
	EditorData  Optional[map[string]any]
	Resources   Optional[map[string]any]
	ZipFileHash Optional[*string]
	Upstream    Optional[map[string]any]
	Visibility  Optional[string]
}

// SkillQuery filters the scoped skill list. With AgentID set the query either
// lists only that agent's owned skills (OwnedOnly) or library skills plus that
// agent's own skills; without AgentID it lists library skills alone.
type SkillQuery struct {
	Source    string
	AgentID   string
	OwnedOnly bool
	Query     string
	Limit     int
	Offset    int
}

// PublishSkillVersionInput is the package written by a version publish.
// BaseVersion nil means the current latest_version (0 for pre-version rows).
// Description nil preserves the skill's current description.
type PublishSkillVersionInput struct {
	BaseVersion *int
	Content     string
	Description *string
	Manifest    map[string]any
	Resources   map[string]any
	ZipFileHash *string
	Note        *string
	Origin      map[string]any
}

// SkillBindingInput is the payload for binding a library skill to an agent.
type SkillBindingInput struct {
	AgentID       string
	SkillID       string
	VersionPolicy string
	PinnedVersion *int
}
