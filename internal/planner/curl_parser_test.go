package planner

import (
	"testing"
)

func TestParseCurlBody_SingleQuote(t *testing.T) {
	cmd := `curl -X POST https://api.haiphen.io/v1/secure/scan -d '{"target":"./package.json","depth":3}'`
	body := ParseCurlBody(cmd)
	if body != `{"target":"./package.json","depth":3}` {
		t.Errorf("got %q", body)
	}
}

func TestParseCurlBody_DoubleQuote(t *testing.T) {
	cmd := `curl -X POST https://api.haiphen.io/v1/risk/simulate -d "{\"target\":\"./package.json\"}"`
	body := ParseCurlBody(cmd)
	if body != `{"target":"./package.json"}` {
		t.Errorf("got %q", body)
	}
}

func TestParseCurlBody_DataRaw(t *testing.T) {
	cmd := `curl --data-raw '{"scenario":"crash","severity":0.8}' https://api.haiphen.io/v1/test`
	body := ParseCurlBody(cmd)
	if body != `{"scenario":"crash","severity":0.8}` {
		t.Errorf("got %q", body)
	}
}

func TestParseCurlBody_NoBody(t *testing.T) {
	cmd := `curl -X GET https://api.haiphen.io/v1/status`
	body := ParseCurlBody(cmd)
	if body != "" {
		t.Errorf("expected empty, got %q", body)
	}
}

func TestParseCurlBody_MultiLine(t *testing.T) {
	cmd := "curl -X POST https://api.haiphen.io/v1/scan \\\n  -d '{\"target\":\"file\"}'"
	body := ParseCurlBody(cmd)
	// After backslash normalization and double-quote body extraction
	if body == "" {
		t.Error("expected body from multiline curl, got empty")
	}
}

func TestInferTypes_AllTypes(t *testing.T) {
	body := `{"name":"test","count":5,"ratio":3.14,"active":true,"tags":["a"],"meta":{"k":"v"}}`
	params := InferJSONFieldTypes(body)
	if params == nil {
		t.Fatal("expected params, got nil")
	}

	// Build map for lookup
	pm := make(map[string]string)
	for _, p := range params {
		pm[p.Name] = p.Type
	}

	checks := map[string]string{
		"name":   "string",
		"count":  "integer",
		"ratio":  "number",
		"active": "boolean",
		"tags":   "array",
		"meta":   "object",
	}
	for name, expectedType := range checks {
		if pm[name] != expectedType {
			t.Errorf("%s: expected type %q, got %q", name, expectedType, pm[name])
		}
	}
}

func TestInferTypes_NestedObject(t *testing.T) {
	body := `{"settings":{"depth":3,"verbose":true}}`
	params := InferJSONFieldTypes(body)
	if len(params) != 1 {
		t.Fatalf("expected 1 param, got %d", len(params))
	}
	if params[0].Name != "settings" || params[0].Type != "object" {
		t.Errorf("expected settings/object, got %s/%s", params[0].Name, params[0].Type)
	}
}

func TestInferTypes_Empty(t *testing.T) {
	params := InferJSONFieldTypes(`{}`)
	if params != nil {
		t.Errorf("expected nil for empty object, got %v", params)
	}
}

func TestInferTypes_Malformed(t *testing.T) {
	params := InferJSONFieldTypes(`{not json`)
	if params != nil {
		t.Errorf("expected nil for malformed, got %v", params)
	}
}

func TestParseCurlToAPISpec_Full(t *testing.T) {
	cmd := `curl -X POST https://api.haiphen.io/v1/secure/scan -d '{"target":"./package.json","depth":3}'`
	method, path, inputs, outputs := ParseCurlToAPISpec(cmd)

	if method != "POST" {
		t.Errorf("method: expected POST, got %q", method)
	}
	if path != "/v1/secure/scan" {
		t.Errorf("path: expected /v1/secure/scan, got %q", path)
	}
	if len(inputs) != 2 {
		t.Fatalf("expected 2 inputs, got %d", len(inputs))
	}

	// Inputs should be sorted by name: depth, target
	if inputs[0].Name != "depth" || inputs[0].Type != "integer" {
		t.Errorf("input[0]: expected depth/integer, got %s/%s", inputs[0].Name, inputs[0].Type)
	}
	if inputs[1].Name != "target" || inputs[1].Type != "string" {
		t.Errorf("input[1]: expected target/string, got %s/%s", inputs[1].Name, inputs[1].Type)
	}

	if len(outputs) != 1 || outputs[0].Name != "response" {
		t.Errorf("expected 1 output named response, got %v", outputs)
	}
}
