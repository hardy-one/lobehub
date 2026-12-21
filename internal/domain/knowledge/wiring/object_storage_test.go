package wiring_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	platformcrypto "github.com/hardy-one/lobehub-native/internal/platform/crypto"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

type fakeS3Request struct {
	Method string
	Path   string
	Query  url.Values
	Body   []byte
}

type fakeS3Part struct {
	ETag string
	Data []byte
}

type fakeS3Multipart struct {
	Key         string
	ContentType string
	Parts       map[int32]fakeS3Part
}

type fakeS3Server struct {
	mu                sync.Mutex
	objects           map[string][]byte
	contentTypes      map[string]string
	multiparts        map[string]*fakeS3Multipart
	requests          []fakeS3Request
	failStatus        int
	paginateListParts bool
	nextUploadID      int
	server            *httptest.Server
}

func newFakeS3Server(t *testing.T) *fakeS3Server {
	t.Helper()
	fake := &fakeS3Server{
		objects:      make(map[string][]byte),
		contentTypes: make(map[string]string),
		multiparts:   make(map[string]*fakeS3Multipart),
	}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.handle))
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeS3Server) setFailure(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failStatus = status
}

func (f *fakeS3Server) requestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeS3Server) object(key string) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.objects[key]
	return append([]byte(nil), data...), ok
}

func (f *fakeS3Server) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	key := strings.TrimPrefix(r.URL.Path, "/test-bucket")
	key = strings.TrimPrefix(key, "/")

	f.mu.Lock()
	f.requests = append(f.requests, fakeS3Request{
		Method: r.Method,
		Path:   r.URL.Path,
		Query:  r.URL.Query(),
		Body:   append([]byte(nil), body...),
	})
	failStatus := f.failStatus
	f.mu.Unlock()

	if failStatus != 0 {
		writeFakeS3XML(w, failStatus, `<Error><Code>InternalError</Code><Message>boom</Message></Error>`)
		return
	}

	query := r.URL.Query()
	switch {
	case r.Method == http.MethodPost && query.Has("uploads"):
		f.createMultipart(w, key)
	case r.Method == http.MethodPut && query.Get("uploadId") != "":
		f.uploadPart(w, key, query, body)
	case r.Method == http.MethodPut:
		f.putObject(w, key, r.Header.Get("Content-Type"), body)
	case r.Method == http.MethodGet && query.Get("uploadId") != "":
		f.listParts(w, key, query)
	case r.Method == http.MethodPost && query.Get("uploadId") != "":
		f.completeMultipart(w, key, query, body)
	case r.Method == http.MethodDelete && query.Get("uploadId") != "":
		f.abortMultipart(w, key, query)
	case r.Method == http.MethodHead:
		f.headObject(w, key)
	case r.Method == http.MethodDelete:
		f.deleteObject(w, key)
	default:
		http.Error(w, "unsupported", http.StatusMethodNotAllowed)
	}
}

func (f *fakeS3Server) createMultipart(w http.ResponseWriter, key string) {
	f.mu.Lock()
	f.nextUploadID++
	id := "upload-" + strconv.Itoa(f.nextUploadID)
	f.multiparts[id] = &fakeS3Multipart{
		Key:   key,
		Parts: make(map[int32]fakeS3Part),
	}
	f.mu.Unlock()
	writeFakeS3XML(w, http.StatusOK, `<InitiateMultipartUploadResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`+
		`<Bucket>test-bucket</Bucket><Key>`+xmlEscape(key)+`</Key><UploadId>`+id+`</UploadId>`+
		`</InitiateMultipartUploadResult>`)
}

func (f *fakeS3Server) uploadPart(w http.ResponseWriter, key string, query url.Values, body []byte) {
	partNumber, err := strconv.ParseInt(query.Get("partNumber"), 10, 32)
	if err != nil {
		http.Error(w, "bad part number", http.StatusBadRequest)
		return
	}
	uploadID := query.Get("uploadId")
	f.mu.Lock()
	upload, ok := f.multiparts[uploadID]
	if !ok || upload.Key != key {
		f.mu.Unlock()
		writeFakeS3XML(w, http.StatusNotFound, `<Error><Code>NoSuchUpload</Code><Message>missing</Message></Error>`)
		return
	}
	etag := "etag-" + strconv.FormatInt(partNumber, 10)
	upload.Parts[int32(partNumber)] = fakeS3Part{
		ETag: etag,
		Data: append([]byte(nil), body...),
	}
	f.mu.Unlock()
	w.Header().Set("ETag", `"`+etag+`"`)
	w.WriteHeader(http.StatusOK)
}

func (f *fakeS3Server) listParts(w http.ResponseWriter, key string, query url.Values) {
	uploadID := query.Get("uploadId")
	marker, _ := strconv.Atoi(query.Get("part-number-marker"))
	f.mu.Lock()
	upload, ok := f.multiparts[uploadID]
	if !ok || upload.Key != key {
		f.mu.Unlock()
		writeFakeS3XML(w, http.StatusNotFound, `<Error><Code>NoSuchUpload</Code><Message>missing</Message></Error>`)
		return
	}
	numbers := make([]int, 0, len(upload.Parts))
	for number := range upload.Parts {
		numbers = append(numbers, int(number))
	}
	sort.Ints(numbers)
	var selected []int
	for _, number := range numbers {
		if number > marker {
			selected = append(selected, number)
		}
	}
	truncated := false
	nextMarker := ""
	if f.paginateListParts && marker == 0 && len(selected) > 1 {
		selected = selected[:1]
		nextMarker = strconv.Itoa(selected[0])
		truncated = true
	}
	type partXML struct {
		PartNumber   int    `xml:"PartNumber"`
		LastModified string `xml:"LastModified"`
		ETag         string `xml:"ETag"`
		Size         int    `xml:"Size"`
	}
	type resultXML struct {
		XMLName              xml.Name  `xml:"ListPartsResult"`
		Xmlns                string    `xml:"xmlns,attr"`
		Bucket               string    `xml:"Bucket"`
		Key                  string    `xml:"Key"`
		UploadID             string    `xml:"UploadId"`
		PartNumberMarker     int       `xml:"PartNumberMarker"`
		NextPartNumberMarker string    `xml:"NextPartNumberMarker,omitempty"`
		MaxParts             int       `xml:"MaxParts"`
		IsTruncated          bool      `xml:"IsTruncated"`
		Parts                []partXML `xml:"Part"`
	}
	result := resultXML{
		Xmlns:                "http://s3.amazonaws.com/doc/2006-03-01/",
		Bucket:               "test-bucket",
		Key:                  key,
		UploadID:             uploadID,
		PartNumberMarker:     marker,
		NextPartNumberMarker: nextMarker,
		MaxParts:             1000,
		IsTruncated:          truncated,
	}
	for _, number := range selected {
		part := upload.Parts[int32(number)]
		result.Parts = append(result.Parts, partXML{
			PartNumber:   number,
			LastModified: "2026-06-01T10:00:00.000Z",
			ETag:         `"` + part.ETag + `"`,
			Size:         len(part.Data),
		})
	}
	f.mu.Unlock()
	writeFakeS3XMLValue(w, http.StatusOK, result)
}

func (f *fakeS3Server) completeMultipart(
	w http.ResponseWriter,
	key string,
	query url.Values,
	body []byte,
) {
	uploadID := query.Get("uploadId")
	var request struct {
		Parts []struct {
			PartNumber int32  `xml:"PartNumber"`
			ETag       string `xml:"ETag"`
		} `xml:"Part"`
	}
	if err := xml.Unmarshal(body, &request); err != nil {
		http.Error(w, "bad complete body", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	upload, ok := f.multiparts[uploadID]
	if !ok || upload.Key != key {
		f.mu.Unlock()
		writeFakeS3XML(w, http.StatusNotFound, `<Error><Code>NoSuchUpload</Code><Message>missing</Message></Error>`)
		return
	}
	var combined bytes.Buffer
	for _, part := range request.Parts {
		stored, exists := upload.Parts[part.PartNumber]
		if !exists || stored.ETag != strings.Trim(part.ETag, `"`) {
			f.mu.Unlock()
			writeFakeS3XML(w, http.StatusBadRequest, `<Error><Code>InvalidPart</Code><Message>bad part</Message></Error>`)
			return
		}
		combined.Write(stored.Data)
	}
	f.objects[key] = combined.Bytes()
	delete(f.multiparts, uploadID)
	f.mu.Unlock()
	writeFakeS3XML(w, http.StatusOK, `<CompleteMultipartUploadResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`+
		`<Location>http://example.invalid/test-bucket/`+xmlEscape(key)+`</Location>`+
		`<Bucket>test-bucket</Bucket><Key>`+xmlEscape(key)+`</Key><ETag>"final-etag"</ETag>`+
		`</CompleteMultipartUploadResult>`)
}

func (f *fakeS3Server) abortMultipart(w http.ResponseWriter, key string, query url.Values) {
	uploadID := query.Get("uploadId")
	f.mu.Lock()
	upload, ok := f.multiparts[uploadID]
	if ok && upload.Key == key {
		delete(f.multiparts, uploadID)
	}
	f.mu.Unlock()
	if !ok || upload.Key != key {
		writeFakeS3XML(w, http.StatusNotFound, `<Error><Code>NoSuchUpload</Code><Message>missing</Message></Error>`)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeS3Server) putObject(w http.ResponseWriter, key, contentType string, body []byte) {
	f.mu.Lock()
	f.objects[key] = append([]byte(nil), body...)
	f.contentTypes[key] = contentType
	f.mu.Unlock()
	w.Header().Set("ETag", `"etag-put"`)
	w.WriteHeader(http.StatusOK)
}

func (f *fakeS3Server) headObject(w http.ResponseWriter, key string) {
	f.mu.Lock()
	data, ok := f.objects[key]
	contentType := f.contentTypes[key]
	f.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("ETag", `"etag-put"`)
	w.WriteHeader(http.StatusOK)
}

func (f *fakeS3Server) deleteObject(w http.ResponseWriter, key string) {
	f.mu.Lock()
	delete(f.objects, key)
	f.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func writeFakeS3XML(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, xml.Header+body)
}

func writeFakeS3XMLValue(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(value)
}

func xmlEscape(value string) string {
	var buffer bytes.Buffer
	_ = xml.EscapeText(&buffer, []byte(value))
	return buffer.String()
}

func objectStorageTestConfig(endpoint string) storage.Config {
	return storage.Config{
		AccessKeyID:        "ACCESSKEY111",
		SecretAccessKey:    "super-secret-access-value",
		Endpoint:           endpoint,
		Region:             "us-east-1",
		Bucket:             "test-bucket",
		ForcePathStyle:     true,
		PreviewURLExpireIn: 2 * time.Hour,
		UploadURLExpireIn:  30 * time.Minute,
	}
}

func TestS3ObjectStorageHTTPLifecyclePresignAndErrors(t *testing.T) {
	fake := newFakeS3Server(t)
	fake.paginateListParts = true
	signingTime := time.Date(2026, 7, 8, 9, 10, 11, 0, time.UTC)
	cfg := objectStorageTestConfig(fake.server.URL)
	adapter, err := wiring.NewS3ObjectStorage(wiring.S3ObjectStorageOptions{
		Storage:    cfg,
		Clock:      func() time.Time { return signingTime },
		HTTPClient: fake.server.Client(),
	})
	if err != nil {
		t.Fatalf("NewS3ObjectStorage: %v", err)
	}
	ctx := context.Background()

	if err := adapter.PutObject(ctx, "files/obj.txt", strings.NewReader("hello"), storage.PutOptions{
		ContentType: "text/plain",
	}); err != nil {
		t.Fatalf("PutObject: %v", err)
	}
	if got, ok := fake.object("files/obj.txt"); !ok || string(got) != "hello" {
		t.Fatalf("stored object = (%q, %v)", got, ok)
	}
	info, err := adapter.HeadObject(ctx, "files/obj.txt")
	if err != nil {
		t.Fatalf("HeadObject: %v", err)
	}
	if info.Key != "files/obj.txt" || info.Size != 5 ||
		info.ContentType != "text/plain" || info.ETag != "etag-put" {
		t.Fatalf("HeadObject info = %+v", info)
	}
	if err := adapter.DeleteObject(ctx, "files/obj.txt"); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}
	if _, err := adapter.HeadObject(ctx, "files/obj.txt"); !errors.Is(err, storage.ErrObjectNotFound) {
		t.Fatalf("HeadObject deleted error = %v, want ErrObjectNotFound", err)
	}

	uploadID, err := adapter.CreateMultipartUpload(ctx, "files/multi.bin", storage.CreateMultipartOptions{
		ContentType: "application/octet-stream",
	})
	if err != nil || uploadID == "" {
		t.Fatalf("CreateMultipartUpload = (%q, %v)", uploadID, err)
	}
	first, err := adapter.UploadPart(
		ctx, "files/multi.bin", uploadID, 1, strings.NewReader("abc"),
		storage.UploadPartOptions{ContentLength: 3},
	)
	if err != nil || first.PartNumber != 1 || first.ETag != "etag-1" {
		t.Fatalf("UploadPart 1 = (%+v, %v)", first, err)
	}
	second, err := adapter.UploadPart(
		ctx, "files/multi.bin", uploadID, 2, strings.NewReader("def"),
		storage.UploadPartOptions{ContentLength: 3},
	)
	if err != nil || second.PartNumber != 2 || second.ETag != "etag-2" {
		t.Fatalf("UploadPart 2 = (%+v, %v)", second, err)
	}
	listed, err := adapter.ListMultipartParts(ctx, "files/multi.bin", uploadID)
	if err != nil {
		t.Fatalf("ListMultipartParts: %v", err)
	}
	if len(listed) != 2 || listed[0].PartNumber != 1 || listed[0].Size != 3 ||
		listed[1].PartNumber != 2 || listed[1].Size != 3 {
		t.Fatalf("ListMultipartParts = %+v", listed)
	}
	if err := adapter.CompleteMultipartUpload(ctx, "files/multi.bin", uploadID, listed); err != nil {
		t.Fatalf("CompleteMultipartUpload: %v", err)
	}
	if got, ok := fake.object("files/multi.bin"); !ok || string(got) != "abcdef" {
		t.Fatalf("completed object = (%q, %v)", got, ok)
	}
	completed, err := adapter.HeadObject(ctx, "files/multi.bin")
	if err != nil || completed.Size != 6 {
		t.Fatalf("HeadObject completed = (%+v, %v)", completed, err)
	}
	if err := adapter.AbortMultipartUpload(ctx, "files/multi.bin", uploadID); !errors.Is(
		err, storage.ErrMultipartUploadNotFound,
	) {
		t.Fatalf("Abort completed upload error = %v, want ErrMultipartUploadNotFound", err)
	}

	secondUploadID, err := adapter.CreateMultipartUpload(
		ctx, "files/abort.bin", storage.CreateMultipartOptions{},
	)
	if err != nil {
		t.Fatalf("CreateMultipartUpload abort: %v", err)
	}
	if err := adapter.AbortMultipartUpload(ctx, "files/abort.bin", secondUploadID); err != nil {
		t.Fatalf("AbortMultipartUpload: %v", err)
	}
	if _, err := adapter.ListMultipartParts(
		ctx, "files/abort.bin", secondUploadID,
	); !errors.Is(err, storage.ErrMultipartUploadNotFound) {
		t.Fatalf("ListMultipartParts aborted error = %v, want ErrMultipartUploadNotFound", err)
	}

	// Presigning performs no network I/O and uses the injected clock.
	beforePresign := fake.requestCount()
	put, err := adapter.PresignPutObject(ctx, "files/presigned.txt", storage.PresignPutOptions{
		ContentLength: 12,
	})
	if err != nil {
		t.Fatalf("PresignPutObject: %v", err)
	}
	parsedPut, err := url.Parse(put.URL)
	if err != nil {
		t.Fatalf("parse presigned PUT URL: %v", err)
	}
	if put.Method != http.MethodPut ||
		parsedPut.Query().Get("X-Amz-Date") != "20260708T091011Z" ||
		parsedPut.Query().Get("X-Amz-Signature") == "" ||
		strings.Contains(put.URL, cfg.SecretAccessKey) {
		t.Fatalf("PresignPutObject = %+v, query=%v", put, parsedPut.Query())
	}
	partURL, err := adapter.PresignUploadPart(
		ctx, "files/multi.bin", "upload-1", 2,
		storage.PresignUploadPartOptions{ContentLength: 5},
	)
	if err != nil {
		t.Fatalf("PresignUploadPart: %v", err)
	}
	parsedPart, err := url.Parse(partURL.URL)
	if err != nil {
		t.Fatalf("parse presigned part URL: %v", err)
	}
	if partURL.Method != http.MethodPut ||
		parsedPart.Query().Get("partNumber") != "2" ||
		parsedPart.Query().Get("uploadId") != "upload-1" ||
		parsedPart.Query().Get("X-Amz-Signature") == "" ||
		strings.Contains(partURL.URL, cfg.SecretAccessKey) {
		t.Fatalf("PresignUploadPart = %+v, query=%v", partURL, parsedPart.Query())
	}
	if afterPresign := fake.requestCount(); afterPresign != beforePresign {
		t.Fatalf("presign issued network requests: %d -> %d", beforePresign, afterPresign)
	}

	// Provider failures are classified without echoing credentials or details.
	fake.setFailure(http.StatusInternalServerError)
	_, err = adapter.HeadObject(ctx, "files/error.txt")
	fake.setFailure(0)
	if !errors.Is(err, storage.ErrOperationFailed) {
		t.Fatalf("HeadObject 500 error = %v, want ErrOperationFailed", err)
	}
	for _, forbidden := range []string{cfg.AccessKeyID, cfg.SecretAccessKey, fake.server.URL} {
		if strings.Contains(err.Error(), forbidden) {
			t.Fatalf("storage error leaked %q: %v", forbidden, err)
		}
	}

	// Missing credentials and disabled storage are explicit failures.
	noCreds, err := wiring.NewS3ObjectStorage(wiring.S3ObjectStorageOptions{
		Storage:     cfg,
		Credentials: wiring.StaticObjectStorageCredentials(storage.Credentials{}),
	})
	if err != nil {
		t.Fatalf("NewS3ObjectStorage no creds: %v", err)
	}
	if _, err := noCreds.HeadObject(ctx, "files/any"); !errors.Is(
		err, wiring.ErrObjectStorageCredentialsMissing,
	) {
		t.Fatalf("missing credentials HeadObject error = %v", err)
	}
	disabled, err := wiring.NewS3ObjectStorage(wiring.S3ObjectStorageOptions{
		Storage:  cfg,
		Disabled: true,
	})
	if err != nil {
		t.Fatalf("NewS3ObjectStorage disabled: %v", err)
	}
	if err := disabled.DeleteObject(ctx, "files/any"); !errors.Is(
		err, wiring.ErrObjectStorageDisabled,
	) {
		t.Fatalf("disabled DeleteObject error = %v", err)
	}
}

type cancelRoundTripper struct{}

func (cancelRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	<-req.Context().Done()
	return nil, req.Context().Err()
}

func TestS3ObjectStorageCancellation(t *testing.T) {
	cfg := objectStorageTestConfig("http://127.0.0.1:1")
	adapter, err := wiring.NewS3ObjectStorage(wiring.S3ObjectStorageOptions{
		Storage:    cfg,
		HTTPClient: &http.Client{Transport: cancelRoundTripper{}},
	})
	if err != nil {
		t.Fatalf("NewS3ObjectStorage: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := adapter.HeadObject(ctx, "files/canceled"); !errors.Is(
		err, context.Canceled,
	) {
		t.Fatalf("pre-canceled HeadObject error = %v, want context.Canceled", err)
	}
	timeoutCtx, timeoutCancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer timeoutCancel()
	if _, err := adapter.HeadObject(timeoutCtx, "files/timeout"); !errors.Is(
		err, context.DeadlineExceeded,
	) {
		t.Fatalf("in-flight timeout HeadObject error = %v, want context.DeadlineExceeded", err)
	}
}

func TestS3ObjectStorageEnvAndKeyVaultsCredentials(t *testing.T) {
	clearStorageEnv(t)
	t.Setenv(storage.EnvAccessKeyID, "ENVACCESS")
	t.Setenv(storage.EnvSecretAccessKey, "env-access-value")
	t.Setenv(storage.EnvSessionToken, "env-session-token")
	t.Setenv(storage.EnvEndpoint, "https://s3.example.com")
	t.Setenv(storage.EnvBucket, "bucket")
	t.Setenv(storage.EnvEnablePathStyle, "1")
	signingTime := time.Date(2026, 8, 9, 10, 11, 12, 0, time.UTC)
	envAdapter, err := wiring.NewS3ObjectStorageFromEnv(
		wiring.WithS3ObjectStorageClock(func() time.Time { return signingTime }),
	)
	if err != nil {
		t.Fatalf("NewS3ObjectStorageFromEnv: %v", err)
	}
	envURL, err := envAdapter.PresignPutObject(context.Background(), "files/env.txt", storage.PresignPutOptions{})
	if err != nil {
		t.Fatalf("env PresignPutObject: %v", err)
	}
	parsedEnv, err := url.Parse(envURL.URL)
	if err != nil {
		t.Fatalf("parse env signed URL: %v", err)
	}
	if !strings.Contains(parsedEnv.Query().Get("X-Amz-Credential"), "ENVACCESS/") ||
		parsedEnv.Query().Get("X-Amz-Security-Token") != "env-session-token" ||
		parsedEnv.Query().Get("X-Amz-Date") != "20260809T101112Z" ||
		strings.Contains(envURL.URL, "env-access-value") {
		t.Fatalf("env presigned URL = %s query=%v", envURL.URL, parsedEnv.Query())
	}

	secret := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	gateKeeper, err := platformcrypto.NewKeyVaultsGateKeeper(secret, "")
	if err != nil {
		t.Fatalf("NewKeyVaultsGateKeeper: %v", err)
	}
	plaintext, err := json.Marshal(map[string]any{
		storage.EnvAccessKeyID:     "VAULTACCESS",
		storage.EnvSecretAccessKey: "vault-access-value",
		storage.EnvSessionToken:    "session-token-789",
	})
	if err != nil {
		t.Fatalf("marshal vault payload: %v", err)
	}
	encrypted, err := gateKeeper.Encrypt(string(plaintext))
	if err != nil {
		t.Fatalf("encrypt vault payload: %v", err)
	}
	cfg := objectStorageTestConfig("https://s3.example.com")
	cfg.AccessKeyID = ""
	cfg.SecretAccessKey = ""
	vaultAdapter, err := wiring.NewS3ObjectStorage(wiring.S3ObjectStorageOptions{
		Storage: cfg,
		Clock:   func() time.Time { return signingTime },
		Credentials: wiring.KeyVaultsObjectStorageCredentials{
			GateKeeper:         gateKeeper,
			EncryptedKeyVaults: encrypted,
			UserID:             "alice",
		},
	})
	if err != nil {
		t.Fatalf("NewS3ObjectStorage KeyVaults: %v", err)
	}
	vaultURL, err := vaultAdapter.PresignPutObject(
		context.Background(), "files/vault.txt", storage.PresignPutOptions{},
	)
	if err != nil {
		t.Fatalf("KeyVaults PresignPutObject: %v", err)
	}
	parsedVault, err := url.Parse(vaultURL.URL)
	if err != nil {
		t.Fatalf("parse vault signed URL: %v", err)
	}
	if !strings.Contains(parsedVault.Query().Get("X-Amz-Credential"), "VAULTACCESS/") ||
		parsedVault.Query().Get("X-Amz-Security-Token") != "session-token-789" ||
		strings.Contains(vaultURL.URL, "vault-access-value") {
		t.Fatalf("vault presigned URL = %s query=%v", vaultURL.URL, parsedVault.Query())
	}

	wrongGateKeeper, err := platformcrypto.NewKeyVaultsGateKeeper(
		base64.StdEncoding.EncodeToString([]byte("fedcba9876543210fedcba9876543210")), "",
	)
	if err != nil {
		t.Fatalf("NewKeyVaultsGateKeeper wrong: %v", err)
	}
	broken, err := wiring.NewS3ObjectStorage(wiring.S3ObjectStorageOptions{
		Storage: cfg,
		Credentials: wiring.KeyVaultsObjectStorageCredentials{
			GateKeeper:         wrongGateKeeper,
			EncryptedKeyVaults: encrypted,
			UserID:             "alice",
		},
	})
	if err != nil {
		t.Fatalf("NewS3ObjectStorage broken KeyVaults: %v", err)
	}
	_, err = broken.PresignPutObject(
		context.Background(), "files/vault.txt", storage.PresignPutOptions{},
	)
	if !errors.Is(err, wiring.ErrObjectStorageCredentialsMissing) ||
		strings.Contains(err.Error(), encrypted) ||
		strings.Contains(err.Error(), "vault-access-value") {
		t.Fatalf("broken KeyVaults error = %v", err)
	}
}

func TestInMemoryObjectStorage(t *testing.T) {
	memory := wiring.NewInMemoryObjectStorage()
	ctx := context.Background()
	if err := memory.PutObject(ctx, "files/a.txt", strings.NewReader("abc"), storage.PutOptions{
		ContentType: "text/plain",
	}); err != nil {
		t.Fatalf("PutObject: %v", err)
	}
	info, err := memory.HeadObject(ctx, "files/a.txt")
	if err != nil || info.Size != 3 || info.ContentType != "text/plain" {
		t.Fatalf("HeadObject = (%+v, %v)", info, err)
	}
	uploadID, err := memory.CreateMultipartUpload(
		ctx, "files/multi.txt", storage.CreateMultipartOptions{},
	)
	if err != nil {
		t.Fatalf("CreateMultipartUpload: %v", err)
	}
	partOne, err := memory.UploadPart(
		ctx, "files/multi.txt", uploadID, 1, strings.NewReader("ab"),
		storage.UploadPartOptions{ContentLength: 2},
	)
	if err != nil {
		t.Fatalf("UploadPart 1: %v", err)
	}
	partTwo, err := memory.UploadPart(
		ctx, "files/multi.txt", uploadID, 2, strings.NewReader("cd"),
		storage.UploadPartOptions{ContentLength: 2},
	)
	if err != nil {
		t.Fatalf("UploadPart 2: %v", err)
	}
	listed, err := memory.ListMultipartParts(ctx, "files/multi.txt", uploadID)
	if err != nil || len(listed) != 2 || listed[0].PartNumber != 1 ||
		listed[1].PartNumber != 2 {
		t.Fatalf("ListMultipartParts = (%+v, %v)", listed, err)
	}
	if err := memory.CompleteMultipartUpload(
		ctx, "files/multi.txt", uploadID, []storage.MultipartPart{partTwo, partOne},
	); err != nil {
		t.Fatalf("CompleteMultipartUpload: %v", err)
	}
	completed, err := memory.HeadObject(ctx, "files/multi.txt")
	if err != nil || completed.Size != 4 {
		t.Fatalf("completed HeadObject = (%+v, %v)", completed, err)
	}
	if _, err := memory.ListMultipartParts(
		ctx, "files/multi.txt", uploadID,
	); !errors.Is(err, storage.ErrMultipartUploadNotFound) {
		t.Fatalf("ListMultipartParts after complete error = %v", err)
	}
	put, err := memory.PresignPutObject(ctx, "files/p.txt", storage.PresignPutOptions{})
	if err != nil || put.Method != http.MethodPut ||
		!strings.Contains(put.URL, "X-Amz-Signature=memory") {
		t.Fatalf("PresignPutObject = (%+v, %v)", put, err)
	}
	partURL, err := memory.PresignUploadPart(
		ctx, "files/multi.txt", "upload-x", 3, storage.PresignUploadPartOptions{},
	)
	if err != nil || !strings.Contains(partURL.URL, "partNumber=3") ||
		!strings.Contains(partURL.URL, "uploadId=upload-x") {
		t.Fatalf("PresignUploadPart = (%+v, %v)", partURL, err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := memory.DeleteObject(canceled, "files/a.txt"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled DeleteObject error = %v, want context.Canceled", err)
	}
}
