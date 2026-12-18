package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"sort"
	"strconv"
	"strings"
)

type chatImageRequest struct {
	Model    string             `json:"model"`
	Messages []chatImageMessage `json:"messages"`
	Stream   bool               `json:"stream"`
}

type chatImageMessage struct {
	Role    string `json:"role"`
	Content []any  `json:"content"`
}

type chatTextPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type chatImageURL struct {
	URL string `json:"url"`
}

type chatImagePart struct {
	Type     string       `json:"type"`
	ImageURL chatImageURL `json:"image_url"`
}

// buildChatImageRequestBody mirrors generateByChatModel's request shape
// (packages/model-runtime/src/core/openaiCompatible/createImage.ts:197-239):
// a single user message with a text part followed by one image_url part per
// reference in order, stream=false, and the :image suffix stripped from the
// upstream model ID.
func buildChatImageRequestBody(
	requestModel string,
	prompt string,
	referenceDataURIs []string,
) ([]byte, error) {
	content := make([]any, 0, len(referenceDataURIs)+1)
	content = append(content, chatTextPart{Type: "text", Text: prompt})
	for _, uri := range referenceDataURIs {
		content = append(content, chatImagePart{
			Type:     "image_url",
			ImageURL: chatImageURL{URL: uri},
		})
	}
	body := chatImageRequest{
		Model:    strings.Replace(requestModel, ":image", "", 1),
		Messages: []chatImageMessage{{Role: "user", Content: content}},
		Stream:   false,
	}
	return json.Marshal(body)
}

func referenceDataURI(image *referenceImage) string {
	payload := image.base64Data
	if payload == "" {
		payload = base64.StdEncoding.EncodeToString(image.data)
	}
	return "data:" + image.mimeType + ";base64," + payload
}

// buildMultipartImageBody encodes Images API edit fields and reference image
// files. Single reference uses field name "image"; multiple references use
// repeated "image[]" fields, matching the OpenAI Node SDK form encoding
// (node_modules/openai/internal/uploads.js iterateFormValue).
func buildMultipartImageBody(
	fields map[string]any,
	files []*referenceImage,
) ([]byte, string, error) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)

	keys := make([]string, 0, len(fields))
	for key := range fields {
		if key == "image" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := writeMultipartField(writer, key, fields[key]); err != nil {
			return nil, "", err
		}
	}

	fieldName := "image"
	if len(files) != 1 {
		fieldName = "image[]"
	}
	for _, file := range files {
		subtype := strings.TrimPrefix(file.mimeType, "image/")
		if subtype == "" {
			subtype = "png"
		}
		filename := "image." + subtype
		header := make(textproto.MIMEHeader)
		header.Set(
			"Content-Disposition",
			fmt.Sprintf(`form-data; name=%q; filename=%q`, fieldName, filename),
		)
		header.Set("Content-Type", file.mimeType)
		part, err := writer.CreatePart(header)
		if err != nil {
			return nil, "", err
		}
		if _, err := part.Write(file.data); err != nil {
			return nil, "", err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	return buffer.Bytes(), writer.FormDataContentType(), nil
}

func writeMultipartField(writer *multipart.Writer, key string, value any) error {
	switch typed := value.(type) {
	case nil:
		return nil
	case string:
		return writer.WriteField(key, typed)
	case bool:
		return writer.WriteField(key, strconv.FormatBool(typed))
	case int:
		return writer.WriteField(key, strconv.Itoa(typed))
	case int8:
		return writer.WriteField(key, strconv.FormatInt(int64(typed), 10))
	case int16:
		return writer.WriteField(key, strconv.FormatInt(int64(typed), 10))
	case int32:
		return writer.WriteField(key, strconv.FormatInt(int64(typed), 10))
	case int64:
		return writer.WriteField(key, strconv.FormatInt(typed, 10))
	case uint:
		return writer.WriteField(key, strconv.FormatUint(uint64(typed), 10))
	case uint64:
		return writer.WriteField(key, strconv.FormatUint(typed, 10))
	case float32:
		return writer.WriteField(key, strconv.FormatFloat(float64(typed), 'f', -1, 32))
	case float64:
		return writer.WriteField(key, strconv.FormatFloat(typed, 'f', -1, 64))
	case json.Number:
		return writer.WriteField(key, typed.String())
	case []string:
		for _, item := range typed {
			if err := writer.WriteField(key+"[]", item); err != nil {
				return err
			}
		}
		return nil
	case []any:
		for _, item := range typed {
			if err := writeMultipartField(writer, key+"[]", item); err != nil {
				return err
			}
		}
		return nil
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for name := range typed {
			keys = append(keys, name)
		}
		sort.Strings(keys)
		for _, name := range keys {
			if err := writeMultipartField(writer, key+"["+name+"]", typed[name]); err != nil {
				return err
			}
		}
		return nil
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return err
		}
		return writer.WriteField(key, string(encoded))
	}
}
