package planner

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// curlBodyRe matches -d, --data, or --data-raw followed by a quoted JSON body.
// Captures the quote character and body content.
var curlBodyRe = regexp.MustCompile(
	`(?:^|\s)(?:-d|--data|--data-raw)\s+` +
		`(?:` +
		`'([^']*)'` + // single-quoted body
		`|` +
		`"((?:[^"\\]|\\.)*)"` + // double-quoted body (with escapes)
		`)`)

// ParseCurlBody extracts the JSON body from a curl -d '{"target":...}' command.
// Handles -d, --data, --data-raw with single or double quotes.
// Returns "" if no body found or body is not JSON-like.
func ParseCurlBody(curlCmd string) string {
	// Normalize backslash-continued lines
	normalized := strings.ReplaceAll(curlCmd, "\\\n", " ")
	normalized = strings.ReplaceAll(normalized, "\\\r\n", " ")

	m := curlBodyRe.FindStringSubmatch(normalized)
	if m == nil {
		return ""
	}

	body := m[1] // single-quoted
	if body == "" {
		body = m[2] // double-quoted (may have escapes)
		// Unescape \" → "
		body = strings.ReplaceAll(body, `\"`, `"`)
	}

	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}

	// Validate it looks like JSON
	if !strings.HasPrefix(body, "{") && !strings.HasPrefix(body, "[") {
		return ""
	}

	return body
}

// InferJSONFieldTypes takes a JSON object string and returns typed ToolParams.
// Type inference: string→"string", integer-valued float64→"integer",
// float64→"number", bool→"boolean", []any→"array", map→"object".
// Returns nil for malformed JSON or non-object input.
func InferJSONFieldTypes(jsonBody string) []ToolParam {
	var obj map[string]any
	if err := json.Unmarshal([]byte(jsonBody), &obj); err != nil {
		return nil
	}
	if len(obj) == 0 {
		return nil
	}

	var params []ToolParam
	for name, val := range obj {
		tp := ToolParam{
			Name:     name,
			Type:     inferGoType(val),
			Required: true,
		}
		params = append(params, tp)
	}

	// Sort by name for deterministic output
	sort.Slice(params, func(i, j int) bool {
		return params[i].Name < params[j].Name
	})

	return params
}

// inferGoType returns the JSON schema type string for a Go any value.
func inferGoType(v any) string {
	switch val := v.(type) {
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64:
		// json.Unmarshal decodes numbers as float64
		if val == float64(int64(val)) {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return "string"
	}
}

// ParseCurlToAPISpec extracts method, path, and typed body params from a curl command.
// Returns method (GET/POST/etc), path (/v1/...), and typed input/output params.
func ParseCurlToAPISpec(curlCmd string) (method, path string, inputs, outputs []ToolParam) {
	// Extract method + path using existing regex
	verb, ident := parseAPISnippet(curlCmd)
	if ident != "" {
		// ident is "METHOD /path"
		parts := strings.SplitN(ident, " ", 2)
		if len(parts) == 2 {
			method = parts[0]
			path = parts[1]
		}
	}

	// Default method from verb
	if method == "" && verb != "" {
		method = strings.ToUpper(verb)
	}

	// Extract body params
	if body := ParseCurlBody(curlCmd); body != "" {
		inputs = InferJSONFieldTypes(body)
		if inputs == nil {
			// Fallback for non-parseable body
			inputs = []ToolParam{{Name: "request_body", Type: "object", Required: true}}
		}
	}

	outputs = []ToolParam{{Name: "response", Type: "object"}}
	return
}
