package core

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// ErrFileIDLookupRequired is returned when a legacy pre-signed URL needs a
// storage-key lookup and no FileIDLookup was supplied.
var ErrFileIDLookupRequired = errors.New("knowledge: file id lookup is required")

var fileProxyURLPattern = regexp.MustCompile(`\/f\/([\w-]+)(?:[\/?#]|$)`)

// FileLookupScope identifies the caller whose files may be resolved, mirroring
// the `{ userId, workspaceId }` scope of the baseline DB query. WorkspaceID is
// nullable; nil means personal scope.
type FileLookupScope struct {
	UserID      string
	WorkspaceID *string
}

// FileURLRow is one row of the baseline `select id, url from files where url
// in (...) and <workspace scope>` query.
type FileURLRow struct {
	ID  string
	URL string
}

// FileIDLookup resolves legacy storage keys (the `files.url` column) to file
// ids within the caller's scope. It is the pure port replacing the direct
// Drizzle query in extractFileIdsFromEditorData.ts.
type FileIDLookup interface {
	FindFileURLsByKeys(
		ctx context.Context,
		scope FileLookupScope,
		keys []string,
	) ([]FileURLRow, error)
}

// CollectAttachmentUrlsFromEditorData mirrors
// collectAttachmentUrlsFromEditorData in
// apps/server/src/services/file/extractFileIdsFromEditorData.ts.
//
// It walks a serialized Lexical editor state and collects the `src` (image /
// block-image) and `fileUrl` (file) of every uploaded node, in pre-order.
// Missing `status` is treated as uploaded; any other status (loading, error,
// ...) suppresses the node's URL while its children are still visited.
func CollectAttachmentUrlsFromEditorData(json any) []string {
	urls := []string{}
	record, ok := json.(map[string]any)
	if !ok || record == nil {
		return urls
	}
	root, ok := record["root"]
	if !ok || root == nil {
		return urls
	}

	var visit func(node any)
	visit = func(node any) {
		nodeRecord, ok := node.(map[string]any)
		if !ok || nodeRecord == nil {
			return
		}

		isUploaded := true
		if status, hasStatus := nodeRecord["status"]; hasStatus {
			statusString, ok := status.(string)
			isUploaded = ok && statusString == "uploaded"
		}
		if isUploaded {
			switch nodeType, _ := nodeRecord["type"].(string); nodeType {
			case "image", "block-image":
				if src, ok := nodeRecord["src"].(string); ok && src != "" {
					urls = append(urls, src)
				}
			case "file":
				if fileURL, ok := nodeRecord["fileUrl"].(string); ok && fileURL != "" {
					urls = append(urls, fileURL)
				}
			}
		}

		if children, ok := nodeRecord["children"].([]any); ok {
			for _, child := range children {
				visit(child)
			}
		}
	}
	visit(root)
	return urls
}

// ExtractProxyFileID returns the file id from a `/f/{fileId}` proxy URL, if
// the URL has the proxy form. Mirrors FILE_PROXY_RE.
func ExtractProxyFileID(rawURL string) (string, bool) {
	match := fileProxyURLPattern.FindStringSubmatch(rawURL)
	if len(match) < 2 || match[1] == "" {
		return "", false
	}
	return match[1], true
}

// ExtractStorageKeyFromURL mirrors extractStorageKeyFromUrl: it pulls the S3
// key out of a pre-signed URL's pathname, returning ok=false when the URL is
// not an absolute URL or has an empty path (e.g. the proxy form).
//
// Example: `https://bucket.r2.cloudflarestorage.com/ppp/494360/abc.jpg?X-Amz-…`
// returns `ppp/494360/abc.jpg`.
func ExtractStorageKeyFromURL(rawURL string) (string, bool) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme == "" {
		return "", false
	}
	path := parsed.EscapedPath()
	if path == "" && parsed.Opaque != "" {
		path = parsed.Opaque
	}
	path = strings.TrimLeft(path, "/")
	if path == "" {
		return "", false
	}
	return path, true
}

// ResolveFileIDsFromURLs mirrors resolveFileIdsFromUrls, with the `files`
// query replaced by FileIDLookup.
//
// Two resolution paths because getFileAccessUrl returns different URL forms:
//
//   - Prod / non-dev: `${APP_URL}/f/{fileId}` proxy URL — fileId recovered by
//     regex without touching the lookup.
//   - Local dev / historical cloud data: pre-signed storage URLs whose path
//     contains the file's S3 key. The key is looked up in `files` within the
//     caller's scope; the first id per key wins (same bytes re-uploaded produce
//     duplicate rows).
//
// Results are deduped in URL order. The lookup is only called when at least
// one non-proxy URL yields a key.
func ResolveFileIDsFromURLs(
	ctx context.Context,
	urls []string,
	scope FileLookupScope,
	lookup FileIDLookup,
) ([]string, error) {
	result := []string{}
	if len(urls) == 0 {
		return result, nil
	}

	proxyIDs := make([]string, len(urls))
	keyValues := make([]string, len(urls))
	hasKey := make([]bool, len(urls))
	for index, rawURL := range urls {
		if id, ok := ExtractProxyFileID(rawURL); ok {
			proxyIDs[index] = id
			continue
		}
		if key, ok := ExtractStorageKeyFromURL(rawURL); ok {
			keyValues[index] = key
			hasKey[index] = true
		}
	}

	var lookupKeys []string
	seenKey := make(map[string]bool)
	for index := range urls {
		if !hasKey[index] {
			continue
		}
		key := keyValues[index]
		if !seenKey[key] {
			seenKey[key] = true
			lookupKeys = append(lookupKeys, key)
		}
	}

	firstIDPerKey := make(map[string]string)
	if len(lookupKeys) > 0 {
		if lookup == nil {
			return nil, ErrFileIDLookupRequired
		}
		rows, err := lookup.FindFileURLsByKeys(ctx, scope, lookupKeys)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if _, exists := firstIDPerKey[row.URL]; !exists {
				firstIDPerKey[row.URL] = row.ID
			}
		}
	}

	seenID := make(map[string]bool)
	for index := range urls {
		var id string
		if proxyIDs[index] != "" {
			id = proxyIDs[index]
		} else if hasKey[index] {
			id = firstIDPerKey[keyValues[index]]
		}
		if id != "" && !seenID[id] {
			seenID[id] = true
			result = append(result, id)
		}
	}
	return result, nil
}

// ExtractFileIDsFromEditorData mirrors extractFileIdsFromEditorData: collect
// attachment URLs and resolve proxy/storage URLs to caller-scoped file ids.
func ExtractFileIDsFromEditorData(
	ctx context.Context,
	json any,
	scope FileLookupScope,
	lookup FileIDLookup,
) ([]string, error) {
	urls := CollectAttachmentUrlsFromEditorData(json)
	if len(urls) == 0 {
		return []string{}, nil
	}
	return ResolveFileIDsFromURLs(ctx, urls, scope, lookup)
}
