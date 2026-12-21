package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const maxFormProperties = 100

var (
	secretFieldNamePattern  = regexp.MustCompile(`(?i)^(?:password|passwd|api[-_ ]?key|access[-_ ]?token|refresh[-_ ]?token|client[-_ ]?secret|secret|private[-_ ]?key)$`)
	secretFieldTitlePattern = regexp.MustCompile(`(?i)^(?:password|api key|access token|client secret|private key)$`)
	emailPattern            = regexp.MustCompile(`^[A-Za-z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)+$`)
)

// FormOption is one oneOf/anyOf selectable value.
type FormOption struct {
	Const string `json:"const"`
	Title string `json:"title,omitempty"`
}

// FormItems describes a multi-select array field.
type FormItems struct {
	Type  string       `json:"type,omitempty"`
	Enum  []string     `json:"enum,omitempty"`
	AnyOf []FormOption `json:"anyOf,omitempty"`
}

// FormField is one flat, non-secret elicitation form field.
type FormField struct {
	Type        string          `json:"type"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description,omitempty"`
	Format      string          `json:"format,omitempty"`
	Enum        []string        `json:"enum,omitempty"`
	EnumNames   []string        `json:"enumNames,omitempty"`
	OneOf       []FormOption    `json:"oneOf,omitempty"`
	Items       *FormItems      `json:"items,omitempty"`
	MinLength   *int            `json:"minLength,omitempty"`
	MaxLength   *int            `json:"maxLength,omitempty"`
	Minimum     *float64        `json:"minimum,omitempty"`
	Maximum     *float64        `json:"maximum,omitempty"`
	MinItems    *int            `json:"minItems,omitempty"`
	MaxItems    *int            `json:"maxItems,omitempty"`
	Default     json.RawMessage `json:"default,omitempty"`
}

// FormSchema is the requestedSchema object of a form elicitation.
type FormSchema struct {
	Type       string               `json:"type"`
	Properties map[string]FormField `json:"properties"`
	Required   []string             `json:"required,omitempty"`
}

// ValidateElicitationURL accepts HTTPS targets and HTTP localhost targets,
// mirroring the baseline TLS trust boundary. Userinfo is always rejected.
func ValidateElicitationURL(raw string) error {
	if raw == "" || len(raw) > 2048 {
		return errors.New("invalid MCP elicitation URL")
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return errors.New("invalid MCP elicitation URL")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.Opaque != "" {
		return errors.New("invalid MCP elicitation URL")
	}
	if parsed.User != nil {
		return errors.New("MCP elicitation URL must not contain credentials")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https":
		return nil
	case "http":
		host := strings.ToLower(parsed.Hostname())
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return nil
		}
		return errors.New("MCP elicitation requires HTTPS (HTTP is allowed on localhost only)")
	default:
		return errors.New("MCP elicitation requires an HTTPS URL")
	}
}

// ParseFormSchema parses and validates a requestedSchema object.
func ParseFormSchema(raw json.RawMessage) (*FormSchema, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return nil, errors.New("invalid MCP elicitation form schema")
	}
	typeRaw, ok := obj["type"]
	if !ok || IsNullRaw(typeRaw) {
		return nil, errors.New("MCP elicitation form schema type is required")
	}
	var schemaType string
	if err := json.Unmarshal(typeRaw, &schemaType); err != nil || schemaType != "object" {
		return nil, errors.New("MCP elicitation form schema must be an object")
	}
	propsRaw, ok := obj["properties"]
	if !ok || IsNullRaw(propsRaw) {
		return nil, errors.New("MCP elicitation form schema properties are required")
	}
	propsObj, err := decodeObject(propsRaw)
	if err != nil {
		return nil, errors.New("invalid MCP elicitation form properties")
	}
	if len(propsObj) > maxFormProperties {
		return nil, errors.New("MCP elicitation form schema has too many properties")
	}
	properties := make(map[string]FormField, len(propsObj))
	for name, fieldRaw := range propsObj {
		field, fieldErr := parseFormFieldRaw(name, fieldRaw)
		if fieldErr != nil {
			return nil, fieldErr
		}
		properties[name] = field
	}
	schema := &FormSchema{
		Type:       "object",
		Properties: properties,
	}
	if requiredRaw, ok := obj["required"]; ok && !IsNullRaw(requiredRaw) {
		var required []string
		if err := json.Unmarshal(requiredRaw, &required); err != nil {
			return nil, errors.New("invalid MCP elicitation form required list")
		}
		for _, name := range required {
			if name == "" {
				return nil, errors.New("invalid MCP elicitation form required list")
			}
			if _, exists := properties[name]; !exists {
				return nil, errors.New("MCP elicitation form required field is not defined")
			}
		}
		schema.Required = required
	}
	return schema, nil
}

// ValidateFormSchema validates a normalized form schema.
func ValidateFormSchema(schema *FormSchema) error {
	if schema == nil {
		return errors.New("MCP elicitation form schema is required")
	}
	if schema.Type != "object" {
		return errors.New("MCP elicitation form schema must be an object")
	}
	if len(schema.Properties) > maxFormProperties {
		return errors.New("MCP elicitation form schema has too many properties")
	}
	for name := range schema.Properties {
		if err := validateFormFieldName(name); err != nil {
			return err
		}
	}
	requiredSeen := make(map[string]struct{}, len(schema.Required))
	for _, name := range schema.Required {
		if name == "" {
			return errors.New("invalid MCP elicitation form required list")
		}
		if _, exists := schema.Properties[name]; !exists {
			return errors.New("MCP elicitation form required field is not defined")
		}
		if _, dup := requiredSeen[name]; dup {
			return errors.New("invalid MCP elicitation form required list")
		}
		requiredSeen[name] = struct{}{}
	}
	for name, field := range schema.Properties {
		if err := validateFormField(name, field); err != nil {
			return err
		}
	}
	return nil
}

func parseFormFieldRaw(name string, raw json.RawMessage) (FormField, error) {
	if err := validateFormFieldName(name); err != nil {
		return FormField{}, err
	}
	obj, err := decodeObject(raw)
	if err != nil {
		return FormField{}, fmt.Errorf("invalid MCP elicitation field %q", name)
	}
	typeVal, ok, err := rawOptionalString(obj, "type")
	if err != nil || !ok || typeVal == "" {
		return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: type is required", name)
	}
	title, _, err := rawOptionalString(obj, "title")
	if err != nil {
		return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid title", name)
	}
	if title != "" && secretFieldTitlePattern.MatchString(title) {
		return FormField{}, errors.New("secrets must be collected through URL elicitation, not MCP forms")
	}
	description, _, err := rawOptionalString(obj, "description")
	if err != nil {
		return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid description", name)
	}

	field := FormField{Type: typeVal, Title: title, Description: description}
	defaultRaw, hasDefault := obj["default"]
	if hasDefault {
		if IsNullRaw(defaultRaw) {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid default", name)
		}
		field.Default = cloneRaw(defaultRaw)
	}

	switch typeVal {
	case "boolean":
		if hasForbiddenKeys(obj, "enum", "enumNames", "oneOf", "items", "format",
			"minLength", "maxLength", "minimum", "maximum", "minItems", "maxItems") {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q", name)
		}
	case "number", "integer":
		if hasForbiddenKeys(obj, "enum", "enumNames", "oneOf", "items", "format",
			"minLength", "maxLength", "minItems", "maxItems") {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q", name)
		}
		if minimum, ok, minErr := rawOptionalFloat(obj, "minimum"); minErr != nil {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid minimum", name)
		} else if ok {
			field.Minimum = &minimum
		}
		if maximum, ok, maxErr := rawOptionalFloat(obj, "maximum"); maxErr != nil {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid maximum", name)
		} else if ok {
			field.Maximum = &maximum
		}
	case "string":
		if hasForbiddenKeys(obj, "items", "minItems", "maxItems", "minimum", "maximum") {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q", name)
		}
		if format, ok, formatErr := rawOptionalString(obj, "format"); formatErr != nil {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid format", name)
		} else if ok {
			if !isSupportedStringFormat(format) {
				return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: unsupported format", name)
			}
			field.Format = format
		}
		if field.MinLength, err = rawOptionalNonNegativeInt(obj, "minLength"); err != nil {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid minLength", name)
		}
		if field.MaxLength, err = rawOptionalNonNegativeInt(obj, "maxLength"); err != nil {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid maxLength", name)
		}
		if field.Enum, ok, err = rawOptionalStringSlice(obj, "enum"); err != nil {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid enum", name)
		} else if ok {
			if len(field.Enum) == 0 {
				return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: enum must not be empty", name)
			}
			if field.EnumNames, _, err = rawOptionalStringSlice(obj, "enumNames"); err != nil {
				return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid enumNames", name)
			}
		}
		if oneOfRaw, ok := obj["oneOf"]; ok {
			if IsNullRaw(oneOfRaw) {
				return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid oneOf", name)
			}
			if len(field.Enum) > 0 {
				return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: enum and oneOf are exclusive", name)
			}
			options, optionErr := parseFormOptions(oneOfRaw, "const")
			if optionErr != nil || len(options) == 0 {
				return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid oneOf", name)
			}
			field.OneOf = options
		}
	case "array":
		if hasForbiddenKeys(obj, "format", "minLength", "maxLength", "minimum", "maximum",
			"enum", "enumNames", "oneOf") {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q", name)
		}
		itemsRaw, ok := obj["items"]
		if !ok || IsNullRaw(itemsRaw) {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: items are required", name)
		}
		items, itemErr := parseFormItems(itemsRaw)
		if itemErr != nil {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: %v", name, itemErr)
		}
		field.Items = items
		if field.MinItems, err = rawOptionalNonNegativeInt(obj, "minItems"); err != nil {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid minItems", name)
		}
		if field.MaxItems, err = rawOptionalNonNegativeInt(obj, "maxItems"); err != nil {
			return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: invalid maxItems", name)
		}
	default:
		return FormField{}, fmt.Errorf("invalid MCP elicitation field %q: unsupported type", name)
	}

	if err := validateFormField(name, field); err != nil {
		return FormField{}, err
	}
	return field, nil
}

func parseFormItems(raw json.RawMessage) (*FormItems, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return nil, errors.New("items must be an object")
	}
	if itemType, ok, typeErr := rawOptionalString(obj, "type"); typeErr != nil {
		return nil, errors.New("invalid items type")
	} else if ok && itemType != "string" {
		return nil, errors.New("items must declare type string")
	}
	enumRaw, hasEnum := obj["enum"]
	anyOfRaw, hasAnyOf := obj["anyOf"]
	if hasEnum == hasAnyOf {
		return nil, errors.New("items must carry exactly one of enum or anyOf")
	}
	items := &FormItems{Type: "string"}
	if hasEnum {
		if IsNullRaw(enumRaw) {
			return nil, errors.New("invalid items enum")
		}
		var values []string
		if err := json.Unmarshal(enumRaw, &values); err != nil || len(values) == 0 {
			return nil, errors.New("items enum must be a non-empty string array")
		}
		items.Enum = values
		return items, nil
	}
	if IsNullRaw(anyOfRaw) {
		return nil, errors.New("invalid items anyOf")
	}
	options, err := parseFormOptions(anyOfRaw, "const")
	if err != nil || len(options) == 0 {
		return nil, errors.New("items anyOf must be a non-empty option array")
	}
	items.AnyOf = options
	return items, nil
}

func parseFormOptions(raw json.RawMessage, valueKey string) ([]FormOption, error) {
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, errors.New("options must be an array")
	}
	options := make([]FormOption, 0, len(entries))
	for _, entry := range entries {
		obj, err := decodeObject(entry)
		if err != nil {
			return nil, errors.New("invalid option")
		}
		value, ok, err := rawOptionalString(obj, valueKey)
		if err != nil || !ok {
			return nil, errors.New("invalid option value")
		}
		title, _, err := rawOptionalString(obj, "title")
		if err != nil {
			return nil, errors.New("invalid option title")
		}
		options = append(options, FormOption{Const: value, Title: title})
	}
	return options, nil
}

func validateFormField(name string, field FormField) error {
	switch field.Type {
	case "boolean":
		if field.Format != "" || len(field.Enum) > 0 || len(field.OneOf) > 0 || field.Items != nil ||
			field.MinLength != nil || field.MaxLength != nil || field.Minimum != nil || field.Maximum != nil ||
			field.MinItems != nil || field.MaxItems != nil {
			return fmt.Errorf("invalid MCP elicitation field %q", name)
		}
		if len(field.Default) > 0 {
			var value bool
			if err := json.Unmarshal(field.Default, &value); err != nil {
				return fmt.Errorf("invalid MCP elicitation field %q: invalid boolean default", name)
			}
		}
	case "number", "integer":
		if field.Format != "" || len(field.Enum) > 0 || len(field.OneOf) > 0 || field.Items != nil ||
			field.MinLength != nil || field.MaxLength != nil || field.MinItems != nil || field.MaxItems != nil {
			return fmt.Errorf("invalid MCP elicitation field %q", name)
		}
		if field.Minimum != nil && field.Maximum != nil && *field.Minimum > *field.Maximum {
			return fmt.Errorf("invalid MCP elicitation field %q: minimum exceeds maximum", name)
		}
		if len(field.Default) > 0 {
			value, err := numberValueFromRaw(field.Default)
			if err != nil {
				return fmt.Errorf("invalid MCP elicitation field %q: invalid numeric default", name)
			}
			if field.Type == "integer" && math.Trunc(value) != value {
				return fmt.Errorf("invalid MCP elicitation field %q: integer default must be integral", name)
			}
			if field.Minimum != nil && value < *field.Minimum {
				return fmt.Errorf("invalid MCP elicitation field %q: default below minimum", name)
			}
			if field.Maximum != nil && value > *field.Maximum {
				return fmt.Errorf("invalid MCP elicitation field %q: default above maximum", name)
			}
		}
	case "string":
		if field.Items != nil || field.MinItems != nil || field.MaxItems != nil ||
			field.Minimum != nil || field.Maximum != nil {
			return fmt.Errorf("invalid MCP elicitation field %q", name)
		}
		if field.Format != "" && !isSupportedStringFormat(field.Format) {
			return fmt.Errorf("invalid MCP elicitation field %q: unsupported format", name)
		}
		if len(field.Enum) > 0 && len(field.OneOf) > 0 {
			return fmt.Errorf("invalid MCP elicitation field %q: enum and oneOf are exclusive", name)
		}
		if field.MinLength != nil && *field.MinLength < 0 {
			return fmt.Errorf("invalid MCP elicitation field %q", name)
		}
		if field.MaxLength != nil && *field.MaxLength < 0 {
			return fmt.Errorf("invalid MCP elicitation field %q", name)
		}
		if field.MinLength != nil && field.MaxLength != nil && *field.MinLength > *field.MaxLength {
			return fmt.Errorf("invalid MCP elicitation field %q: minLength exceeds maxLength", name)
		}
		if len(field.Default) > 0 {
			var value string
			if err := json.Unmarshal(field.Default, &value); err != nil {
				return fmt.Errorf("invalid MCP elicitation field %q: invalid string default", name)
			}
			if err := validateStringValue(name, field, value); err != nil {
				return err
			}
		}
	case "array":
		if field.Format != "" || len(field.Enum) > 0 || len(field.OneOf) > 0 ||
			field.MinLength != nil || field.MaxLength != nil || field.Minimum != nil || field.Maximum != nil {
			return fmt.Errorf("invalid MCP elicitation field %q", name)
		}
		if field.Items == nil {
			return fmt.Errorf("invalid MCP elicitation field %q: items are required", name)
		}
		if field.Items.Type != "" && field.Items.Type != "string" {
			return fmt.Errorf("invalid MCP elicitation field %q: items must be strings", name)
		}
		if (len(field.Items.Enum) == 0) == (len(field.Items.AnyOf) == 0) {
			return fmt.Errorf("invalid MCP elicitation field %q: items need enum or anyOf", name)
		}
		if field.MinItems != nil && *field.MinItems < 0 {
			return fmt.Errorf("invalid MCP elicitation field %q", name)
		}
		if field.MaxItems != nil && *field.MaxItems < 0 {
			return fmt.Errorf("invalid MCP elicitation field %q", name)
		}
		if field.MinItems != nil && field.MaxItems != nil && *field.MinItems > *field.MaxItems {
			return fmt.Errorf("invalid MCP elicitation field %q: minItems exceeds maxItems", name)
		}
		if len(field.Default) > 0 {
			var values []string
			if err := json.Unmarshal(field.Default, &values); err != nil {
				return fmt.Errorf("invalid MCP elicitation field %q: invalid array default", name)
			}
			if err := validateArrayValue(name, field, values); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("invalid MCP elicitation field %q: unsupported type", name)
	}
	return nil
}

func validateFormFieldName(name string) error {
	if name == "" {
		return errors.New("MCP elicitation field name is required")
	}
	if secretFieldNamePattern.MatchString(name) {
		return errors.New("secrets must be collected through URL elicitation, not MCP forms")
	}
	return nil
}

// ValidateFormContent validates a user-submitted form response against schema.
func ValidateFormContent(schema *FormSchema, content map[string]any) error {
	if err := ValidateFormSchema(schema); err != nil {
		return err
	}
	if content == nil {
		return errors.New("MCP elicitation form response content is required")
	}
	for key := range content {
		if _, exists := schema.Properties[key]; !exists {
			return fmt.Errorf("MCP elicitation response contains unexpected field %q", key)
		}
	}
	for _, name := range schema.Required {
		if _, exists := content[name]; !exists {
			return fmt.Errorf("MCP elicitation response is missing required field %q", name)
		}
	}
	for name, value := range content {
		if err := validateFormValue(name, schema.Properties[name], value); err != nil {
			return err
		}
	}
	return nil
}

func validateFormValue(name string, field FormField, value any) error {
	switch field.Type {
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("MCP elicitation field %q must be a boolean", name)
		}
	case "number", "integer":
		number, ok := numericValue(value)
		if !ok {
			return fmt.Errorf("MCP elicitation field %q must be a number", name)
		}
		if field.Type == "integer" && math.Trunc(number) != number {
			return fmt.Errorf("MCP elicitation field %q must be an integer", name)
		}
		if field.Minimum != nil && number < *field.Minimum {
			return fmt.Errorf("MCP elicitation field %q is below the minimum", name)
		}
		if field.Maximum != nil && number > *field.Maximum {
			return fmt.Errorf("MCP elicitation field %q exceeds the maximum", name)
		}
	case "string":
		text, ok := value.(string)
		if !ok {
			return fmt.Errorf("MCP elicitation field %q must be a string", name)
		}
		return validateStringValue(name, field, text)
	case "array":
		values, ok := stringSliceValue(value)
		if !ok {
			return fmt.Errorf("MCP elicitation field %q must be a string array", name)
		}
		return validateArrayValue(name, field, values)
	default:
		return fmt.Errorf("MCP elicitation field %q has an unsupported type", name)
	}
	return nil
}

func validateStringValue(name string, field FormField, value string) error {
	length := utf8.RuneCountInString(value)
	if field.MinLength != nil && length < *field.MinLength {
		return fmt.Errorf("MCP elicitation field %q is shorter than minLength", name)
	}
	if field.MaxLength != nil && length > *field.MaxLength {
		return fmt.Errorf("MCP elicitation field %q is longer than maxLength", name)
	}
	if field.Format != "" && !matchesStringFormat(field.Format, value) {
		return fmt.Errorf("MCP elicitation field %q does not match format %s", name, field.Format)
	}
	if len(field.Enum) > 0 && !containsString(field.Enum, value) {
		return fmt.Errorf("MCP elicitation field %q is not an allowed value", name)
	}
	if len(field.OneOf) > 0 {
		allowed := false
		for _, option := range field.OneOf {
			if option.Const == value {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("MCP elicitation field %q is not an allowed value", name)
		}
	}
	return nil
}

func validateArrayValue(name string, field FormField, values []string) error {
	if field.MinItems != nil && len(values) < *field.MinItems {
		return fmt.Errorf("MCP elicitation field %q has too few items", name)
	}
	if field.MaxItems != nil && len(values) > *field.MaxItems {
		return fmt.Errorf("MCP elicitation field %q has too many items", name)
	}
	allowed := field.Items.Enum
	if len(field.Items.AnyOf) > 0 {
		allowed = make([]string, 0, len(field.Items.AnyOf))
		for _, option := range field.Items.AnyOf {
			allowed = append(allowed, option.Const)
		}
	}
	for _, value := range values {
		if !containsString(allowed, value) {
			return fmt.Errorf("MCP elicitation field %q contains an invalid item", name)
		}
	}
	return nil
}

func matchesStringFormat(format, value string) bool {
	switch format {
	case "email":
		return emailPattern.MatchString(value)
	case "uri":
		if value == "" || strings.ContainsAny(value, " \t\r\n") {
			return false
		}
		parsed, err := url.Parse(value)
		return err == nil && parsed.Scheme != ""
	case "date":
		if len(value) != len("2006-01-02") {
			return false
		}
		_, err := time.Parse("2006-01-02", value)
		return err == nil
	case "date-time":
		if _, err := time.Parse(time.RFC3339Nano, value); err == nil {
			return true
		}
		_, err := time.Parse(time.RFC3339, value)
		return err == nil
	default:
		return false
	}
}

func isSupportedStringFormat(format string) bool {
	switch format {
	case "email", "uri", "date", "date-time":
		return true
	default:
		return false
	}
}

func numericValue(value any) (float64, bool) {
	var number float64
	switch typed := value.(type) {
	case float64:
		number = typed
	case float32:
		number = float64(typed)
	case int:
		number = float64(typed)
	case int8:
		number = float64(typed)
	case int16:
		number = float64(typed)
	case int32:
		number = float64(typed)
	case int64:
		number = float64(typed)
	case uint:
		number = float64(typed)
	case uint8:
		number = float64(typed)
	case uint16:
		number = float64(typed)
	case uint32:
		number = float64(typed)
	case uint64:
		number = float64(typed)
	case json.Number:
		parsed, err := strconv.ParseFloat(string(typed), 64)
		if err != nil {
			return 0, false
		}
		number = parsed
	default:
		return 0, false
	}
	if math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, false
	}
	return number, true
}

func stringSliceValue(value any) ([]string, bool) {
	switch typed := value.(type) {
	case []string:
		return typed, true
	case []any:
		out := make([]string, 0, len(typed))
		for _, entry := range typed {
			text, ok := entry.(string)
			if !ok {
				return nil, false
			}
			out = append(out, text)
		}
		return out, true
	default:
		return nil, false
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func hasForbiddenKeys(obj map[string]json.RawMessage, keys ...string) bool {
	for _, key := range keys {
		if _, ok := obj[key]; ok {
			return true
		}
	}
	return false
}

func rawOptionalString(obj map[string]json.RawMessage, key string) (string, bool, error) {
	raw, ok := obj[key]
	if !ok {
		return "", false, nil
	}
	if IsNullRaw(raw) {
		return "", false, errors.New("null value")
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", false, err
	}
	return value, true, nil
}

func rawOptionalStringSlice(obj map[string]json.RawMessage, key string) ([]string, bool, error) {
	raw, ok := obj[key]
	if !ok {
		return nil, false, nil
	}
	if IsNullRaw(raw) {
		return nil, false, errors.New("null value")
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, false, err
	}
	return values, true, nil
}

func rawOptionalNonNegativeInt(obj map[string]json.RawMessage, key string) (*int, error) {
	raw, ok := obj[key]
	if !ok {
		return nil, nil
	}
	if IsNullRaw(raw) {
		return nil, errors.New("null value")
	}
	value, err := numberValueFromRaw(raw)
	if err != nil || math.Trunc(value) != value || value < 0 || value > float64(math.MaxInt) {
		return nil, errors.New("invalid integer")
	}
	asInt := int(value)
	return &asInt, nil
}

func rawOptionalFloat(obj map[string]json.RawMessage, key string) (float64, bool, error) {
	raw, ok := obj[key]
	if !ok {
		return 0, false, nil
	}
	if IsNullRaw(raw) {
		return 0, false, errors.New("null value")
	}
	value, err := numberValueFromRaw(raw)
	if err != nil {
		return 0, false, err
	}
	return value, true, nil
}

func numberValueFromRaw(raw json.RawMessage) (float64, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed[0] == '"' || trimmed == "true" || trimmed == "false" || trimmed == "null" {
		return 0, errors.New("not a number")
	}
	var number json.Number
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()
	if err := decoder.Decode(&number); err != nil {
		return 0, err
	}
	value, err := strconv.ParseFloat(string(number), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, errors.New("invalid number")
	}
	return value, nil
}
