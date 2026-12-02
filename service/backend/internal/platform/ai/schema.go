package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// The portable subset of JSON Schema: what OpenAI (strict structured outputs), Anthropic
// (output_config.format) and Gemini (responseJsonSchema) all take.
var (
	// structuralKeywords are sent to the provider as they are.
	structuralKeywords = []string{"type", "properties", "required", "additionalProperties", "items", "enum", "const", "description", "title", "anyOf"}
	// constraintKeywords are checked here; the providers get them as a hint in the description,
	// because not every provider's structured output takes them.
	constraintKeywords = []string{"minLength", "maxLength", "pattern", "format", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf", "minItems", "maxItems", "uniqueItems"}
	typeNames          = []string{"string", "number", "integer", "boolean", "object", "array", "null"}
)

// MaxSchemaUnions is the most union-typed nodes (type arrays such as ["string", "null"] or anyOf)
// allowed in one schema, matching Anthropic's structured-output grammar cap of 16 per request.
const MaxSchemaUnions = 16

// CheckSchema reports whether schema is a valid JSON Schema in the portable subset every provider
// takes, so a feature's schema works with each of them:
//
//   - the root is {"type": "object", …};
//   - every object lists its properties, sets "additionalProperties": false and names every
//     property in "required" (optional strings prefer "" over ["string", "null"] when a schema has
//     many fields, since providers cap union-typed parameters at MaxSchemaUnions);
//   - every array has "items" (one schema);
//   - every schema has a "type" or an "anyOf" (not at the root);
//   - "enum" is never combined with a multi-type "type" array (use a single type or "anyOf");
//   - at most MaxSchemaUnions union-typed parameters (multi-type "type" arrays or "anyOf");
//   - only these keywords: type, properties, required, additionalProperties, items, enum, const,
//     description, title, anyOf; "$schema" at the root; and the constraints minLength, maxLength,
//     pattern, format, minimum, maximum, exclusiveMinimum, exclusiveMaximum, multipleOf, minItems,
//     maxItems, uniqueItems, which the gateway checks (providers see them as a hint only). No $ref,
//     $defs, oneOf, allOf, not, if/then/else or patternProperties.
//
// The gateway refuses any other schema (a programming error), and so does the fake in tests.
func CheckSchema(schema json.RawMessage) error {
	if _, err := compileSchema(schema); err != nil {
		return fmt.Errorf("ai: %w", err)
	}
	return nil
}

type compiledSchema struct {
	validator *jsonschema.Schema
	// forProvider is the schema without the constraint keywords (moved into descriptions).
	forProvider json.RawMessage
}

const schemaURL = "mem:///ai/schema.json"

func compileSchema(raw json.RawMessage) (*compiledSchema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("the schema is not JSON: %w", err)
	}
	unions := 0
	if err := checkPortable(doc, "", true, &unions); err != nil {
		return nil, fmt.Errorf("the schema is not portable: %w", err)
	}
	if unions > MaxSchemaUnions {
		return nil, fmt.Errorf("the schema is not portable: %d union-typed parameters (at most %d across providers)", unions, MaxSchemaUnions)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource(schemaURL, doc); err != nil {
		return nil, fmt.Errorf("the schema: %w", err)
	}
	validator, err := c.Compile(schemaURL)
	if err != nil {
		return nil, fmt.Errorf("the schema is not a valid JSON Schema: %w", err)
	}
	forProvider, err := json.Marshal(stripConstraints(doc, true))
	if err != nil {
		return nil, fmt.Errorf("the schema: %w", err)
	}
	return &compiledSchema{validator: validator, forProvider: forProvider}, nil
}

func checkPortable(node any, at string, root bool, unions *int) error {
	obj, ok := node.(map[string]any)
	if !ok {
		return fmt.Errorf("%s: a schema must be a JSON object", pointer(at))
	}
	for key := range obj {
		known := slices.Contains(structuralKeywords, key) || slices.Contains(constraintKeywords, key) || (root && key == "$schema")
		if !known {
			return fmt.Errorf("%s: keyword %q is not in the portable subset", pointer(at), key)
		}
	}
	types, err := typeSet(obj["type"], at)
	if err != nil {
		return err
	}
	_, hasAnyOf := obj["anyOf"]
	switch {
	case root && (len(types) != 1 || types[0] != "object"):
		return fmt.Errorf("%s: the root must be {\"type\": \"object\"}", pointer(at))
	case root && hasAnyOf:
		return fmt.Errorf("%s: anyOf is not allowed at the root", pointer(at))
	case len(types) == 0 && !hasAnyOf:
		return fmt.Errorf("%s: every schema needs a type or an anyOf", pointer(at))
	}
	if len(types) > 1 {
		if _, hasEnum := obj["enum"]; hasEnum {
			return fmt.Errorf("%s: enum cannot be combined with a multi-type array", pointer(at))
		}
		*unions++
	}
	if hasAnyOf {
		*unions++
	}

	if slices.Contains(types, "object") {
		if err := checkObject(obj, at, unions); err != nil {
			return err
		}
	} else if _, has := obj["properties"]; has {
		return fmt.Errorf("%s: properties without \"type\": \"object\"", pointer(at))
	}
	if items, has := obj["items"]; has {
		if err := checkPortable(items, at+"/items", false, unions); err != nil {
			return err
		}
	} else if slices.Contains(types, "array") {
		return fmt.Errorf("%s: an array needs items", pointer(at))
	}
	if anyOf, has := obj["anyOf"]; has {
		list, ok := anyOf.([]any)
		if !ok || len(list) == 0 {
			return fmt.Errorf("%s: anyOf must be a non-empty list", pointer(at))
		}
		for i, sub := range list {
			if err := checkPortable(sub, fmt.Sprintf("%s/anyOf/%d", at, i), false, unions); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkObject(obj map[string]any, at string, unions *int) error {
	props, ok := obj["properties"].(map[string]any)
	if !ok {
		return fmt.Errorf("%s: an object needs properties", pointer(at))
	}
	if extra, ok := obj["additionalProperties"].(bool); !ok || extra {
		return fmt.Errorf("%s: an object needs \"additionalProperties\": false", pointer(at))
	}
	required := map[string]bool{}
	list, _ := obj["required"].([]any)
	for _, r := range list {
		name, ok := r.(string)
		if !ok {
			return fmt.Errorf("%s: required must list property names", pointer(at))
		}
		required[name] = true
	}
	names := make([]string, 0, len(props))
	for name := range props {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if !required[name] {
			return fmt.Errorf("%s: property %q must be required (make it nullable instead)", pointer(at), name)
		}
		if err := checkPortable(props[name], at+"/properties/"+escapePointer(name), false, unions); err != nil {
			return err
		}
	}
	if len(required) != len(props) {
		return fmt.Errorf("%s: required names a property that does not exist", pointer(at))
	}
	return nil
}

func typeSet(v any, at string) ([]string, error) {
	var out []string
	switch t := v.(type) {
	case nil:
	case string:
		out = []string{t}
	case []any:
		for _, x := range t {
			s, ok := x.(string)
			if !ok {
				return nil, fmt.Errorf("%s: type must be a name or a list of names", pointer(at))
			}
			out = append(out, s)
		}
	default:
		return nil, fmt.Errorf("%s: type must be a name or a list of names", pointer(at))
	}
	for _, t := range out {
		if !slices.Contains(typeNames, t) {
			return nil, fmt.Errorf("%s: unknown type %q", pointer(at), t)
		}
	}
	return out, nil
}

// stripConstraints returns a copy of a portable schema without the constraint keywords and
// without $schema; each schema's constraints are appended to its description as a hint.
func stripConstraints(node any, root bool) any {
	obj, ok := node.(map[string]any)
	if !ok {
		return node
	}
	out := make(map[string]any, len(obj))
	var hints []string
	for key, v := range obj {
		switch {
		case root && key == "$schema":
		case slices.Contains(constraintKeywords, key):
			hints = append(hints, key+": "+hintValue(v))
		case key == "properties":
			props, _ := v.(map[string]any)
			copied := make(map[string]any, len(props))
			for name, sub := range props {
				copied[name] = stripConstraints(sub, false)
			}
			out[key] = copied
		case key == "items":
			out[key] = stripConstraints(v, false)
		case key == "anyOf":
			list, _ := v.([]any)
			copied := make([]any, 0, len(list))
			for _, sub := range list {
				copied = append(copied, stripConstraints(sub, false))
			}
			out[key] = copied
		default:
			out[key] = v
		}
	}
	if len(hints) > 0 {
		slices.Sort(hints)
		hint := "Constraints: " + strings.Join(hints, ", ") + "."
		if desc, _ := out["description"].(string); desc != "" {
			hint = desc + " " + hint
		}
		out["description"] = hint
	}
	return out
}

func hintValue(v any) string {
	if s, ok := v.(string); ok {
		data, _ := json.Marshal(s)
		return string(data)
	}
	return fmt.Sprint(v)
}

// check validates an answer. It returns the compact JSON, or a problem: the full one for the
// model's second try, and a safe one (locations and keywords, no values) for errors and logs.
func (s *compiledSchema) check(text string) (json.RawMessage, *answerProblem) {
	text = stripCodeFence(text)
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(text))
	if err != nil {
		return nil, &answerProblem{full: "The answer is not a single JSON value.", safe: "not JSON"}
	}
	if err := s.validator.Validate(doc); err != nil {
		var verr *jsonschema.ValidationError
		if errors.As(err, &verr) {
			return nil, &answerProblem{full: verr.Error(), safe: "schema: " + safeValidation(verr)}
		}
		return nil, &answerProblem{full: "The answer does not match the schema.", safe: "schema"}
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(text)); err != nil {
		return nil, &answerProblem{full: "The answer is not a single JSON value.", safe: "not JSON"}
	}
	return buf.Bytes(), nil
}

type answerProblem struct {
	full string
	safe string
}

// safeValidation lists where and which keyword failed ("/skills/2 type"), at most five, never a
// value from the answer.
func safeValidation(verr *jsonschema.ValidationError) string {
	var leaves []string
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			keyword := ""
			if e.ErrorKind != nil {
				if path := e.ErrorKind.KeywordPath(); len(path) > 0 {
					keyword = path[len(path)-1]
				}
			}
			leaves = append(leaves, strings.TrimSpace(pointer(joinPointer(e.InstanceLocation))+" "+safeCode(keyword)))
			return
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(verr)
	slices.Sort(leaves)
	leaves = slices.Compact(leaves)
	if len(leaves) > 5 {
		leaves = append(leaves[:5], fmt.Sprintf("and %d more", len(leaves)-5))
	}
	return strings.Join(leaves, "; ")
}

// stripCodeFence removes one surrounding ``` fence, which some models add even in JSON mode.
func stripCodeFence(text string) string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "```") || !strings.HasSuffix(text, "```") || len(text) < 6 {
		return text
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(text, "```"), "```")
	if i := strings.IndexByte(inner, '\n'); i >= 0 && !strings.ContainsAny(inner[:i], "{[\"") {
		inner = inner[i+1:]
	}
	return strings.TrimSpace(inner)
}

func joinPointer(parts []string) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString("/")
		b.WriteString(escapePointer(p))
	}
	return b.String()
}

func escapePointer(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}

func pointer(p string) string {
	if p == "" {
		return "/"
	}
	return p
}
