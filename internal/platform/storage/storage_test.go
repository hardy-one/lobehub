package storage

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedRequest struct {
	method string
	path   string
	query  url.Values
	header http.Header
	body   []byte
}

type mockS3 struct {
	mu       sync.Mutex
	requests []recordedRequest
	objects  map[string][]byte
	server   *httptest.Server
}

func newMockS3(t *testing.T) *mockS3 {
	t.Helper()
	mock := &mockS3{objects: map[string][]byte{}}

	mock.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mock.mu.Lock()
		mock.requests = append(mock.requests, recordedRequest{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.Query(),
			header: r.Header.Clone(),
			body:   body,
		})
		mock.mu.Unlock()

		path := strings.TrimPrefix(r.URL.Path, "/test-bucket")
		path = strings.TrimPrefix(path, "/")

		switch {
		case r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2":
			mock.handleList(w, r)
		case r.Method == http.MethodPut:
			mock.mu.Lock()
			mock.objects[path] = body
			mock.mu.Unlock()
			w.Header().Set("ETag", `"etag-put"`)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet:
			mock.mu.Lock()
			data, ok := mock.objects[path]
			mock.mu.Unlock()
			if !ok {
				http.Error(w, "<Error><Code>NoSuchKey</Code><Message>missing</Message></Error>", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("ETag", `"etag-get"`)
			_, _ = w.Write(data)
		case r.Method == http.MethodHead:
			mock.mu.Lock()
			data, ok := mock.objects[path]
			mock.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("ETag", `"etag-head"`)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete:
			mock.mu.Lock()
			delete(mock.objects, path)
			mock.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unsupported", http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(mock.server.Close)
	return mock
}

func (m *mockS3) handleList(w http.ResponseWriter, r *http.Request) {
	prefix := r.URL.Query().Get("prefix")
	m.mu.Lock()
	defer m.mu.Unlock()

	type item struct {
		Key  string
		Size int
	}
	var items []item
	for key, data := range m.objects {
		if strings.HasPrefix(key, prefix) {
			items = append(items, item{Key: key, Size: len(data)})
		}
	}

	type content struct {
		Key  string `xml:"Key"`
		Size int    `xml:"Size"`
		ETag string `xml:"ETag"`
	}
	type result struct {
		XMLName  xml.Name  `xml:"ListBucketResult"`
		Name     string    `xml:"Name"`
		Prefix   string    `xml:"Prefix"`
		MaxKeys  int       `xml:"MaxKeys"`
		Contents []content `xml:"Contents"`
	}
	response := result{
		Name:    "test-bucket",
		Prefix:  prefix,
		MaxKeys: 1000,
	}
	for _, object := range items {
		response.Contents = append(response.Contents, content{
			Key:  object.Key,
			Size: object.Size,
			ETag: `"etag-list"`,
		})
	}
	w.Header().Set("Content-Type", "application/xml")
	_, _ = io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(response)
}

func (m *mockS3) lastRequest() recordedRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.requests) == 0 {
		return recordedRequest{}
	}
	return m.requests[len(m.requests)-1]
}

func (m *mockS3) requestCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.requests)
}

func testConfig(endpoint string) Config {
	return Config{
		AccessKeyID:        "test-access-key",
		SecretAccessKey:    "test-secret-key",
		Endpoint:           endpoint,
		Region:             "us-east-1",
		Bucket:             "test-bucket",
		ForcePathStyle:     true,
		SetACL:             true,
		PreviewURLExpireIn: 120 * time.Second,
		UploadURLExpireIn:  60 * time.Second,
		PublicDomain:       "https://cdn.example.com",
	}
}

func clearS3Env(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		EnvAccessKeyID,
		EnvSecretAccessKey,
		EnvEndpoint,
		EnvInternalEndpoint,
		EnvRegion,
		EnvBucket,
		EnvEnablePathStyle,
		EnvSetACL,
		EnvPreviewURLExpire,
		EnvPublicDomain,
		EnvLegacyPublicDomain,
	} {
		t.Setenv(key, "")
	}
}

func TestConfigFromEnvMatchesBaselineSemantics(t *testing.T) {
	clearS3Env(t)
	t.Setenv(EnvAccessKeyID, "access")
	t.Setenv(EnvSecretAccessKey, "secret")
	t.Setenv(EnvEndpoint, "https://s3.example.com")
	t.Setenv(EnvInternalEndpoint, "http://s3-internal:9000")
	t.Setenv(EnvRegion, "eu-west-1")
	t.Setenv(EnvBucket, "bucket")
	t.Setenv(EnvEnablePathStyle, "1")
	t.Setenv(EnvSetACL, "1")
	t.Setenv(EnvPreviewURLExpire, "3600")
	t.Setenv(EnvPublicDomain, "https://cdn.example.com")

	cfg, err := LoadConfigFromEnv()
	if err != nil {
		t.Fatalf("LoadConfigFromEnv: %v", err)
	}
	if cfg.AccessKeyID != "access" || cfg.SecretAccessKey != "secret" {
		t.Fatalf("credentials not read from env: %+v", cfg)
	}
	if cfg.Endpoint != "https://s3.example.com" || cfg.InternalEndpoint != "http://s3-internal:9000" {
		t.Fatalf("endpoints not read from env: %+v", cfg)
	}
	if cfg.Region != "eu-west-1" || cfg.Bucket != "bucket" {
		t.Fatalf("region/bucket not read from env: %+v", cfg)
	}
	if !cfg.ForcePathStyle || !cfg.SetACL {
		t.Fatalf("boolean env semantics wrong: %+v", cfg)
	}
	if cfg.PreviewURLExpireIn != time.Hour {
		t.Fatalf("PreviewURLExpireIn = %v, want 1h", cfg.PreviewURLExpireIn)
	}
	if cfg.PublicDomain != "https://cdn.example.com" {
		t.Fatalf("PublicDomain = %q", cfg.PublicDomain)
	}

	// Only the exact value "1" enables the baseline boolean flags.
	t.Setenv(EnvEnablePathStyle, "true")
	t.Setenv(EnvSetACL, "yes")
	cfg = ConfigFromEnv()
	if cfg.ForcePathStyle || cfg.SetACL {
		t.Fatalf("boolean flags should require exact '1': %+v", cfg)
	}
}

func TestConfigFromEnvDefaultsAndFallbacks(t *testing.T) {
	clearS3Env(t)
	t.Setenv(EnvAccessKeyID, "access")
	t.Setenv(EnvSecretAccessKey, "secret")
	t.Setenv(EnvEndpoint, "http://localhost:9000/")
	t.Setenv(EnvBucket, "bucket")
	t.Setenv(EnvPreviewURLExpire, "not-a-number")
	t.Setenv(EnvLegacyPublicDomain, "https://legacy.example.com/")

	cfg, err := LoadConfigFromEnv()
	if err != nil {
		t.Fatalf("LoadConfigFromEnv: %v", err)
	}
	if cfg.Region != DefaultRegion {
		t.Fatalf("Region = %q, want %q", cfg.Region, DefaultRegion)
	}
	if cfg.PreviewURLExpireIn != DefaultPreviewURLExpiry {
		t.Fatalf("PreviewURLExpireIn = %v, want %v", cfg.PreviewURLExpireIn, DefaultPreviewURLExpiry)
	}
	if cfg.UploadURLExpireIn != DefaultUploadURLExpiry {
		t.Fatalf("UploadURLExpireIn = %v, want %v", cfg.UploadURLExpireIn, DefaultUploadURLExpiry)
	}
	if cfg.Endpoint != "http://localhost:9000" {
		t.Fatalf("Endpoint = %q, want trailing slash trimmed", cfg.Endpoint)
	}
	if cfg.PublicDomain != "https://legacy.example.com" {
		t.Fatalf("PublicDomain = %q, want legacy fallback", cfg.PublicDomain)
	}
}

func TestConfigValidation(t *testing.T) {
	clearS3Env(t)
	if _, err := LoadConfigFromEnv(); err == nil {
		t.Fatal("LoadConfigFromEnv succeeded with empty environment")
	} else {
		for _, name := range []string{EnvAccessKeyID, EnvSecretAccessKey, EnvEndpoint, EnvBucket} {
			if !strings.Contains(err.Error(), name) {
				t.Fatalf("error %q does not mention %s", err, name)
			}
		}
	}

	cfg := testConfig("not-a-url")
	if _, err := New(cfg); err == nil {
		t.Fatal("New accepted an invalid endpoint")
	}

	cfg = testConfig("https://s3.example.com")
	cfg.InternalEndpoint = "ftp://internal.example.com"
	if _, err := New(cfg); err == nil {
		t.Fatal("New accepted an invalid internal endpoint scheme")
	}
}

func TestPutGetHeadListDelete(t *testing.T) {
	mock := newMockS3(t)
	client, err := New(testConfig(mock.server.URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()

	payload := []byte("hello object storage")
	if err := client.Put(ctx, "folder/file.txt", bytes.NewReader(payload), PutOptions{
		ContentType:   "text/plain",
		CacheControl:  "max-age=60",
		ContentLength: int64(len(payload)),
	}); err != nil {
		t.Fatalf("Put: %v", err)
	}

	put := mock.lastRequest()
	if put.method != http.MethodPut {
		t.Fatalf("put method = %q", put.method)
	}
	if put.path != "/test-bucket/folder/file.txt" {
		t.Fatalf("put path = %q", put.path)
	}
	if string(put.body) != string(payload) {
		t.Fatalf("put body = %q, want %q", put.body, payload)
	}
	if got := put.header.Get("Content-Type"); got != "text/plain" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := put.header.Get("Cache-Control"); got != "max-age=60" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := put.header.Get("X-Amz-Acl"); got != "public-read" {
		t.Fatalf("ACL header = %q, want public-read", got)
	}

	// Private uploads omit the public-read ACL even when S3_SET_ACL is on.
	if err := client.Put(ctx, "private.txt", strings.NewReader("secret"), PutOptions{
		ContentLength: 6,
		Private:       true,
	}); err != nil {
		t.Fatalf("Put private: %v", err)
	}
	if got := mock.lastRequest().header.Get("X-Amz-Acl"); got != "" {
		t.Fatalf("private ACL header = %q, want empty", got)
	}

	// Streaming PUT with a non-seekable reader and known Content-Length.
	stream := struct{ io.Reader }{Reader: strings.NewReader("streamed bytes")}
	if err := client.Put(ctx, "stream.bin", stream, PutOptions{ContentLength: 14}); err != nil {
		t.Fatalf("Put streamed: %v", err)
	}
	if got := mock.lastRequest().body; string(got) != "streamed bytes" {
		t.Fatalf("streamed body = %q", got)
	}
	if err := client.Put(ctx, "stream.bin", stream, PutOptions{}); !errors.Is(err, ErrContentLengthRequired) {
		t.Fatalf("streamed PUT without ContentLength = %v, want ErrContentLengthRequired", err)
	}

	// Seekable bodies do not need a caller-provided Content-Length.
	if err := client.Put(ctx, "seekable.txt", bytes.NewReader([]byte("seek")), PutOptions{}); err != nil {
		t.Fatalf("Put seekable without ContentLength: %v", err)
	}
	if got := mock.lastRequest().body; string(got) != "seek" {
		t.Fatalf("seekable body = %q", got)
	}

	body, err := client.Get(ctx, "folder/file.txt", GetOptions{})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	gotBody, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("read Get body: %v", err)
	}
	_ = body.Close()
	if string(gotBody) != string(payload) {
		t.Fatalf("Get body = %q, want %q", gotBody, payload)
	}

	body, err = client.Get(ctx, "folder/file.txt", GetOptions{Range: "bytes=0-4"})
	if err != nil {
		t.Fatalf("Get range: %v", err)
	}
	_, _ = io.Copy(io.Discard, body)
	_ = body.Close()
	if got := mock.lastRequest().header.Get("Range"); got != "bytes=0-4" {
		t.Fatalf("Range header = %q", got)
	}

	info, err := client.Head(ctx, "folder/file.txt")
	if err != nil {
		t.Fatalf("Head: %v", err)
	}
	if info.Key != "folder/file.txt" || info.Size != int64(len(payload)) ||
		info.ContentType != "text/plain" || info.ETag != "etag-head" {
		t.Fatalf("Head = %+v", info)
	}

	objects, err := client.List(ctx, "folder/", 10)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(objects) != 1 || objects[0].Key != "folder/file.txt" ||
		objects[0].Size != int64(len(payload)) || objects[0].ETag != "etag-list" {
		t.Fatalf("List = %+v", objects)
	}
	listReq := mock.lastRequest()
	if listReq.query.Get("prefix") != "folder/" || listReq.query.Get("max-keys") != "10" {
		t.Fatalf("list query = %v", listReq.query)
	}

	if err := client.Delete(ctx, "folder/file.txt"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	deleteReq := mock.lastRequest()
	if deleteReq.method != http.MethodDelete || deleteReq.path != "/test-bucket/folder/file.txt" {
		t.Fatalf("delete request = %s %s", deleteReq.method, deleteReq.path)
	}
}

func TestPresignUploadAndDownload(t *testing.T) {
	mock := newMockS3(t)
	cfg := testConfig(mock.server.URL)
	client, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()

	upload, err := client.PresignPut(ctx, "uploads/file.txt", PresignPutOptions{})
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	parsed, err := url.Parse(upload.URL)
	if err != nil {
		t.Fatalf("parse presigned url: %v", err)
	}
	if parsed.Scheme != "http" || parsed.Host != strings.TrimPrefix(mock.server.URL, "http://") {
		t.Fatalf("presigned upload url = %q, want mock endpoint", upload.URL)
	}
	if !strings.Contains(parsed.Path, "/test-bucket/uploads/file.txt") {
		t.Fatalf("presigned upload path = %q", parsed.Path)
	}
	query := parsed.Query()
	if query.Get("X-Amz-Expires") != "60" {
		t.Fatalf("X-Amz-Expires = %q, want 60", query.Get("X-Amz-Expires"))
	}
	if query.Get("X-Amz-Signature") == "" {
		t.Fatal("presigned upload url has no signature")
	}
	if upload.Method != http.MethodPut {
		t.Fatalf("presigned method = %q", upload.Method)
	}
	// The Go SDK hoists x-amz-acl into the signed query string; accept either
	// that or a signed header, matching the baseline public-read semantics.
	acl := firstQueryValueFold(query, "x-amz-acl")
	if acl == "" {
		acl = upload.Headers.Get("X-Amz-Acl")
	}
	if acl != "public-read" {
		t.Fatalf("presigned upload ACL = %q, want public-read (query=%v headers=%v)", acl, query, upload.Headers)
	}

	privateUpload, err := client.PresignPut(ctx, "private.txt", PresignPutOptions{Private: true})
	if err != nil {
		t.Fatalf("PresignPut private: %v", err)
	}
	privateQuery, err := url.Parse(privateUpload.URL)
	if err != nil {
		t.Fatalf("parse private presigned url: %v", err)
	}
	if firstQueryValueFold(privateQuery.Query(), "x-amz-acl") != "" ||
		privateUpload.Headers.Get("X-Amz-Acl") != "" {
		t.Fatalf("private presigned upload should not carry an ACL: %s", privateUpload.URL)
	}

	preview, err := client.PresignPreview(ctx, "previews/file.png", 0)
	if err != nil {
		t.Fatalf("PresignPreview: %v", err)
	}
	previewURL, err := url.Parse(preview)
	if err != nil {
		t.Fatalf("parse preview url: %v", err)
	}
	if got := previewURL.Query().Get("X-Amz-Expires"); got != "120" {
		t.Fatalf("preview X-Amz-Expires = %q, want 120", got)
	}

	download, err := client.PresignDownload(ctx, "videos/拼贴 动画.mp4", "拼贴 动画.mp4", 300*time.Second)
	if err != nil {
		t.Fatalf("PresignDownload: %v", err)
	}
	downloadURL, err := url.Parse(download)
	if err != nil {
		t.Fatalf("parse download url: %v", err)
	}
	if got := downloadURL.Query().Get("X-Amz-Expires"); got != "300" {
		t.Fatalf("download X-Amz-Expires = %q, want 300", got)
	}
	if got := downloadURL.Query().Get("response-content-disposition"); got !=
		"attachment; filename*=UTF-8''%E6%8B%BC%E8%B4%B4%20%E5%8A%A8%E7%94%BB.mp4" {
		t.Fatalf("response-content-disposition = %q", got)
	}

	// Exercise the presigned upload URL against the mock endpoint.
	req, err := http.NewRequestWithContext(ctx, upload.Method, upload.URL, strings.NewReader("via presign"))
	if err != nil {
		t.Fatalf("new presign request: %v", err)
	}
	for name, values := range upload.Headers {
		for _, value := range values {
			req.Header.Add(name, value)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("presigned PUT: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("presigned PUT status = %d", resp.StatusCode)
	}
	if got := string(mock.lastRequest().body); got != "via presign" {
		t.Fatalf("presigned PUT body = %q", got)
	}
}

func TestInternalEndpointForServerRequestsOnly(t *testing.T) {
	publicMock := newMockS3(t)
	internalMock := newMockS3(t)

	cfg := testConfig(publicMock.server.URL)
	cfg.InternalEndpoint = internalMock.server.URL
	client, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()

	if err := client.Put(ctx, "key.txt", strings.NewReader("data"), PutOptions{ContentLength: 4}); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if internalMock.requestCount() != 1 {
		t.Fatalf("internal endpoint requests = %d, want 1", internalMock.requestCount())
	}
	if publicMock.requestCount() != 0 {
		t.Fatalf("public endpoint requests = %d, want 0", publicMock.requestCount())
	}

	presigned, err := client.PresignPut(ctx, "key.txt", PresignPutOptions{})
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	if !strings.HasPrefix(presigned.URL, publicMock.server.URL) {
		t.Fatalf("presigned URL %q does not use the public endpoint", presigned.URL)
	}
}

func TestPublicURLAndAttachmentDisposition(t *testing.T) {
	cfg := testConfig("https://s3.example.com")
	client, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := client.PublicURL("/path/to/file.png"); got != "https://cdn.example.com/test-bucket/path/to/file.png" {
		t.Fatalf("path-style PublicURL = %q", got)
	}

	cfg.ForcePathStyle = false
	client, err = New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := client.PublicURL("path/to/file.png"); got != "https://cdn.example.com/path/to/file.png" {
		t.Fatalf("virtual-host PublicURL = %q", got)
	}

	cfg.SetACL = false
	client, err = New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := client.PublicURL("path/to/file.png"); got != "" {
		t.Fatalf("PublicURL without S3_SET_ACL = %q, want empty", got)
	}

	if got := AttachmentDisposition("拼贴 动画.mp4"); got !=
		"attachment; filename*=UTF-8''%E6%8B%BC%E8%B4%B4%20%E5%8A%A8%E7%94%BB.mp4" {
		t.Fatalf("AttachmentDisposition = %q", got)
	}
	if got := AttachmentDisposition(""); got != "attachment; filename*=UTF-8''download" {
		t.Fatalf("empty AttachmentDisposition = %q", got)
	}
}

func TestPutRequiresObjectAndBody(t *testing.T) {
	mock := newMockS3(t)
	client, err := New(testConfig(mock.server.URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()

	if err := client.Put(ctx, "", strings.NewReader("x"), PutOptions{}); err == nil {
		t.Fatal("Put accepted an empty key")
	}
	if err := client.Put(ctx, "key", nil, PutOptions{}); err == nil {
		t.Fatal("Put accepted a nil body")
	}
	if err := client.Put(ctx, "key", strings.NewReader("x"), PutOptions{ContentLength: -1}); err == nil {
		t.Fatal("Put accepted a negative content length")
	}
	if _, err := client.Get(ctx, "missing", GetOptions{}); err == nil {
		t.Fatal("Get unexpectedly succeeded for a missing object")
	}
}

func firstQueryValueFold(query url.Values, key string) string {
	for name, values := range query {
		if strings.EqualFold(name, key) && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}
