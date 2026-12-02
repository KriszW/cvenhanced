package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	pngenc "image/png"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apispec"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/getkin/kin-openapi/openapi3"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// The router serves exactly the contract's operations under /api: nothing unguarded hides
// outside it, and nothing in it is missing.
func TestRoutesAreTheContract(t *testing.T) {
	h, _ := newHandler(t, false, nil)
	routed := apiRoutes(t, h)
	ops, err := apispec.Operations()
	if err != nil {
		t.Fatal(err)
	}
	inSpec := map[string]bool{}
	for _, op := range ops {
		key := op.Method + " " + op.Path
		inSpec[key] = true
		if !routed[key] {
			t.Errorf("%s is in the contract but not routed", key)
		}
	}
	for key := range routed {
		if !inSpec[key] {
			t.Errorf("%s is routed but not in the contract", key)
		}
	}
}

// Every route's guard matches its x-permission: the module's guard runs on every operation (it
// names the module on the access log line), without an identity a guarded operation answers 401
// and a public one does not, and with the owner's identity no operation answers 401 or 403. Each
// operation is called with a valid request built from the contract's examples, so the contract
// validator lets it through to the guard.
func TestEveryRouteIsGuardedAsItsContractSays(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	anonymous, _ := newHandler(t, false, zap.New(core))
	owner, _ := newHandler(t, true, nil)
	ops, err := apispec.Operations()
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range ops {
		t.Run(op.Method+" "+op.Path, func(t *testing.T) {
			req := exampleRequest(t, op)

			before := logs.Len()
			rec := apptest.Do(t, anonymous, req)
			if tool := lastAccessLogTool(logs, before); tool != op.Tag {
				t.Errorf("the guard of module %q did not run (access log tool %q)", op.Tag, tool)
			}
			switch op.Permission {
			case permissions.Public:
				if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden {
					t.Errorf("public operation answered %d %s", rec.Code, rec.Body.String())
				}
			default:
				apptest.ExpectError(t, rec, apierrors.LoginRequired)
			}

			rec = apptest.Do(t, owner, req)
			if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden || rec.Code == http.StatusBadRequest {
				t.Errorf("as the owner: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

// lastAccessLogTool is the tool of the access log line written after the first skip entries.
func lastAccessLogTool(logs *observer.ObservedLogs, skip int) string {
	entries := logs.All()
	for i := len(entries) - 1; i >= skip; i-- {
		if entries[i].Message == "request" {
			tool, _ := entries[i].ContextMap()["tool"].(string)
			return tool
		}
	}
	return ""
}

// exampleRequest builds a valid request for op from the contract: path parameters, required query
// parameters and the JSON body from their examples. An operation without the examples it needs
// fails here.
func exampleRequest(t *testing.T, op apispec.Operation) apptest.Request {
	t.Helper()
	path := op.Path
	query := url.Values{}
	for _, ref := range op.Operation.Parameters {
		p := ref.Value
		if p.In != openapi3.ParameterInPath && (p.In != openapi3.ParameterInQuery || !p.Required) {
			continue
		}
		example := p.Example
		if example == nil && p.Schema != nil {
			example = p.Schema.Value.Example
		}
		if example == nil {
			t.Fatalf("%s parameter %s needs an example (on the parameter or its schema)", p.In, p.Name)
		}
		if p.In == openapi3.ParameterInQuery {
			query.Set(p.Name, fmt.Sprint(example))
			continue
		}
		path = strings.ReplaceAll(path, "{"+p.Name+"}", fmt.Sprint(example))
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	req := apptest.Request{Method: op.Method, Path: path}
	if rb := op.Operation.RequestBody; rb != nil {
		if form := rb.Value.Content.Get("multipart/form-data"); form != nil {
			body, contentType := exampleForm(t, form.Schema.Value)
			req.Body, req.Headers = body, map[string]string{"Content-Type": contentType}
			return req
		}
		media := rb.Value.Content.Get("application/json")
		if media == nil {
			t.Fatal("request bodies are JSON")
		}
		example := media.Example
		if example == nil && media.Schema != nil {
			example = media.Schema.Value.Example
		}
		if example == nil {
			t.Fatal("the JSON request body needs an example")
		}
		body, err := json.Marshal(example)
		if err != nil {
			t.Fatal(err)
		}
		req.Body = body
	}
	return req
}

// exampleForm builds a multipart form for a schema of binary fields: each holds a 1×1 PNG.
func exampleForm(t *testing.T, schema *openapi3.Schema) ([]byte, string) {
	t.Helper()
	var png bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	if err := pngenc.Encode(&png, img); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for name, prop := range schema.Properties {
		if prop.Value.Format != "binary" {
			t.Fatalf("multipart field %s: only binary fields are supported by the example builder", name)
		}
		part, err := w.CreateFormFile(name, name+".png")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write(png.Bytes())
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), w.FormDataContentType()
}
