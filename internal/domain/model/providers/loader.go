package providers

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

//go:embed *.toml
var embeddedManifests embed.FS

// Registry is an immutable, ID-indexed collection of validated manifests.
type Registry struct {
	byID map[string]Provider
	ids  []string
}

// Load parses and validates every manifest embedded in the binary.
func Load() (*Registry, error) {
	return LoadFS(embeddedManifests)
}

// LoadFS parses and validates every top-level *.toml manifest in fsys.
func LoadFS(fsys fs.FS) (*Registry, error) {
	if fsys == nil {
		return nil, errors.New("providers: nil filesystem")
	}

	paths, err := fs.Glob(fsys, "*.toml")
	if err != nil {
		return nil, &Error{File: ".", Err: err}
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return nil, &Error{File: ".", Err: errors.New("no *.toml provider manifests found")}
	}

	parsed := make([]Provider, 0, len(paths))
	for _, name := range paths {
		data, readErr := fs.ReadFile(fsys, name)
		if readErr != nil {
			return nil, &Error{File: path.Base(name), Err: readErr}
		}
		provider, parseErr := parseManifest(name, data)
		if parseErr != nil {
			return nil, parseErr
		}
		parsed = append(parsed, provider)
	}

	firstFile := make(map[string]string, len(parsed))
	for i := range parsed {
		file := path.Base(paths[i])
		if first, exists := firstFile[parsed[i].ID]; exists {
			return nil, newFieldError(
				file,
				"id",
				"duplicate provider id %q (already defined in %s)",
				parsed[i].ID,
				first,
			)
		}
		firstFile[parsed[i].ID] = file
	}

	for i := range parsed {
		if err := validateFileName(paths[i], parsed[i]); err != nil {
			return nil, err
		}
	}

	return newRegistry(parsed), nil
}

// Parse decodes, validates, and filename-checks one manifest. It is exported so
// callers and tests can validate manifests outside the embedded filesystem.
func Parse(filename string, data []byte) (Provider, error) {
	provider, err := parseManifest(filename, data)
	if err != nil {
		return Provider{}, err
	}
	if err := validateFileName(filename, provider); err != nil {
		return Provider{}, err
	}
	return provider.clone(), nil
}

func parseManifest(filename string, data []byte) (Provider, error) {
	file := path.Base(filename)
	var provider Provider
	metadata, err := toml.Decode(string(data), &provider)
	if err != nil {
		return Provider{}, wrapDecodeError(file, err)
	}
	if undecoded := metadata.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, key := range undecoded {
			keys[i] = key.String()
		}
		sort.Strings(keys)
		return Provider{}, &Error{
			File: file,
			Key:  keys[0],
			Err:  fmt.Errorf("unknown field(s): %s", strings.Join(keys, ", ")),
		}
	}
	if err := validateProvider(file, &provider); err != nil {
		return Provider{}, err
	}
	return provider, nil
}

func newRegistry(list []Provider) *Registry {
	byID := make(map[string]Provider, len(list))
	ids := make([]string, 0, len(list))
	for _, provider := range list {
		byID[provider.ID] = provider
		ids = append(ids, provider.ID)
	}
	sort.Strings(ids)
	return &Registry{byID: byID, ids: ids}
}

// Get returns the manifest with the given provider ID. The returned value is a
// deep copy and may be mutated by the caller.
func (r *Registry) Get(id string) (Provider, bool) {
	if r == nil {
		return Provider{}, false
	}
	provider, ok := r.byID[id]
	if !ok {
		return Provider{}, false
	}
	return provider.clone(), true
}

// List returns deep copies of every manifest sorted by provider ID.
func (r *Registry) List() []Provider {
	if r == nil {
		return nil
	}
	out := make([]Provider, 0, len(r.ids))
	for _, id := range r.ids {
		out = append(out, r.byID[id].clone())
	}
	return out
}

// IDs returns every provider ID sorted lexicographically.
func (r *Registry) IDs() []string {
	if r == nil {
		return nil
	}
	return append([]string(nil), r.ids...)
}

// Len returns the number of loaded manifests.
func (r *Registry) Len() int {
	if r == nil {
		return 0
	}
	return len(r.ids)
}
