package ai

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// jobSchema is a portable schema with constraints the gateway checks itself.
const jobSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "properties": {
    "title": {"type": "string", "description": "The job title", "maxLength": 80},
    "skills": {"type": "array", "items": {"type": "string", "minLength": 1}, "maxItems": 20},
    "remote": {"type": ["boolean", "null"]},
    "level": {"anyOf": [{"type": "string", "enum": ["junior", "senior"]}, {"type": "null"}]}
  },
  "required": ["title", "skills", "remote", "level"],
  "additionalProperties": false
}`

func TestCheckSchema(t *testing.T) {
	obj := func(props, required string) string {
		return `{"type":"object","properties":{` + props + `},"required":[` + required + `],"additionalProperties":false}`
	}
	tests := []struct {
		name, schema, want string
	}{
		{"portable", jobSchema, ""},
		{"empty object", obj(``, ``), ""},
		{"nested object", obj(`"a":`+obj(`"b":{"type":"integer","minimum":1}`, `"b"`), `"a"`), ""},
		{"not JSON", `{"type":`, "not JSON"},
		{"root is not an object", `{"type":"array","items":{"type":"string"}}`, "the root must be"},
		{"root is nullable", `{"type":["object","null"],"properties":{},"required":[],"additionalProperties":false}`, "the root must be"},
		{"open object", `{"type":"object","properties":{"a":{"type":"string"}},"required":["a"]}`, "additionalProperties"},
		{"additional properties as a schema", `{"type":"object","properties":{},"required":[],"additionalProperties":{"type":"string"}}`, "additionalProperties"},
		{"optional property", obj(`"a":{"type":"string"},"b":{"type":"string"}`, `"a"`), `property "b" must be required`},
		{"required names a stranger", obj(`"a":{"type":"string"}`, `"a","z"`), "does not exist"},
		{"object without properties", `{"type":"object","additionalProperties":false}`, "needs properties"},
		{"array without items", obj(`"a":{"type":"array"}`, `"a"`), "needs items"},
		{"tuple items", obj(`"a":{"type":"array","items":[{"type":"string"}]}`, `"a"`), "must be a JSON object"},
		{"no type", obj(`"a":{"description":"x"}`, `"a"`), "needs a type"},
		{"unknown type", obj(`"a":{"type":"date"}`, `"a"`), "unknown type"},
		{"oneOf", obj(`"a":{"oneOf":[{"type":"string"}]}`, `"a"`), `"oneOf"`},
		{"ref", `{"type":"object","properties":{"a":{"$ref":"#/$defs/x"}},"required":["a"],"additionalProperties":false,"$defs":{"x":{"type":"string"}}}`, `"$defs"`},
		{"anyOf at the root", `{"type":"object","anyOf":[{"type":"object"}],"properties":{},"required":[],"additionalProperties":false}`, "anyOf is not allowed at the root"},
		{"empty anyOf", obj(`"a":{"anyOf":[]}`, `"a"`), "non-empty"},
		{"properties on a string", obj(`"a":{"type":"string","properties":{}}`, `"a"`), "properties without"},
		{"invalid JSON Schema", obj(`"a":{"type":"string","maxLength":"long"}`, `"a"`), "not a valid JSON Schema"},
		{"$schema below the root", obj(`"a":{"type":"string","$schema":"x"}`, `"a"`), `"$schema"`},
		{"enum with multi-type array", obj(`"a":{"type":["string","null"],"enum":["x",null]}`, `"a"`), "enum cannot be combined with a multi-type array"},
	}
	manyUnions := func(n int) string {
		var props, req []string
		for i := range n {
			k := fmt.Sprintf("f%d", i)
			props = append(props, fmt.Sprintf(`"%s":{"type":["string","null"]}`, k))
			req = append(req, fmt.Sprintf(`"%s"`, k))
		}
		return obj(strings.Join(props, ","), strings.Join(req, ","))
	}
	tests = append(tests,
		struct{ name, schema, want string }{"at union limit", manyUnions(MaxSchemaUnions), ""},
		struct{ name, schema, want string }{"over union limit", manyUnions(MaxSchemaUnions + 1), "union-typed parameters"},
	)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckSchema(json.RawMessage(tt.schema))
			if (tt.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}

// Providers get the schema without the constraints (as a hint in the description) and $schema.
func TestTheProvidersCopyOfTheSchema(t *testing.T) {
	s, err := compileSchema(json.RawMessage(jobSchema))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(s.forProvider, &got); err != nil {
		t.Fatal(err)
	}
	if _, has := got["$schema"]; has {
		t.Error("$schema kept")
	}
	props := got["properties"].(map[string]any)
	title := props["title"].(map[string]any)
	if _, has := title["maxLength"]; has || title["description"] != "The job title Constraints: maxLength: 80." {
		t.Errorf("title: %v", title)
	}
	skills := props["skills"].(map[string]any)
	if skills["description"] != "Constraints: maxItems: 20." || skills["items"].(map[string]any)["description"] != "Constraints: minLength: 1." {
		t.Errorf("skills: %v", skills)
	}
	if got["additionalProperties"] != false || len(got["required"].([]any)) != 4 {
		t.Errorf("structure lost: %s", s.forProvider)
	}
	if err := CheckSchema(s.forProvider); err != nil {
		t.Errorf("the provider's copy is portable too: %v", err)
	}
}

func TestCheckingAnAnswer(t *testing.T) {
	s, err := compileSchema(json.RawMessage(jobSchema))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, answer string
		wantJSON     string
		wantSafe     string
	}{
		{"valid", `{"title": "Developer", "skills": ["Go"], "remote": null, "level": "senior"}`,
			`{"title":"Developer","skills":["Go"],"remote":null,"level":"senior"}`, ""},
		{"in a code fence", "```json\n{\"title\":\"Developer\",\"skills\":[],\"remote\":true,\"level\":null}\n```",
			`{"title":"Developer","skills":[],"remote":true,"level":null}`, ""},
		{"not JSON", `Sure! Here is the JSON: {"title": "SECRET-VALUE"}`, "", "not JSON"},
		{"two values", `{} {}`, "", "not JSON"},
		{"wrong type", `{"title": 7, "skills": ["Go"], "remote": true, "level": null}`, "", "schema: /title type"},
		{"constraint", `{"title": "` + strings.Repeat("x", 81) + `", "skills": [""], "remote": true, "level": null}`, "", "schema: /skills/0 minLength; /title maxLength"},
		{"extra property", `{"title": "a", "skills": [], "remote": true, "level": null, "SECRET-KEY-NAME": 1}`, "", "schema: / additionalProperties"},
		{"missing property", `{"title": "a", "skills": [], "remote": true}`, "", "schema: / required"},
		{"enum", `{"title": "a", "skills": [], "remote": true, "level": "SECRET-LEVEL"}`, "", "schema: /level"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			js, problem := s.check(tt.answer)
			if tt.wantSafe == "" {
				if problem != nil || string(js) != tt.wantJSON {
					t.Fatalf("got %s %+v", js, problem)
				}
				return
			}
			if problem == nil {
				t.Fatalf("accepted %s", js)
			}
			if !strings.HasPrefix(problem.safe, tt.wantSafe) {
				t.Errorf("safe %q, want %q", problem.safe, tt.wantSafe)
			}
			if strings.Contains(problem.safe, "SECRET") || strings.Contains(problem.safe, "xxxx") {
				t.Errorf("the safe text holds a value of the answer: %q", problem.safe)
			}
			if problem.full == "" {
				t.Error("the model gets no explanation")
			}
		})
	}
}

func TestStripCodeFence(t *testing.T) {
	for in, want := range map[string]string{
		"```json\n{\"a\":1}\n```": `{"a":1}`,
		"```\n[1]\n```":           `[1]`,
		"```{\"a\":1}```":         `{"a":1}`,
		"  {\"a\":1}  ":           `{"a":1}`,
		"```":                     "```",
	} {
		if got := stripCodeFence(in); got != want {
			t.Errorf("stripCodeFence(%q) = %q", in, got)
		}
	}
}
