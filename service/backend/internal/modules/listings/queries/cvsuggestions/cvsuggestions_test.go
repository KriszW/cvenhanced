package cvsuggestions_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/httpx"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/queries/cvsuggestions"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

// slice serves the operation alone, as the module's routes do (strict handler, catalogue errors).
type slice struct {
	api.StrictServerInterface // the other operations: never called here
}

type server struct {
	slice
	cvsuggestions.Handler
}

func newServer(t *testing.T, profile []store.Term) (http.Handler, *observer.ObservedLogs) {
	t.Helper()
	core, logs := observer.New(zapcore.DebugLevel)
	read := func(context.Context) ([]store.Term, error) { return profile, nil }
	h := api.NewStrictHandlerWithOptions(server{Handler: cvsuggestions.New(read, zap.New(core))}, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  apierrors.HandleRequestError,
		ResponseErrorHandlerFunc: apierrors.HandleResponseError,
	})
	r := chi.NewRouter()
	api.HandlerWithOptions(h, api.ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: apierrors.HandleRequestError})
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.ServeHTTP(w, req.WithContext(httpx.WithErrorWriter(req.Context(), apierrors.Writer)))
	}), logs
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// upload is a multipart body with one part, as a browser sends a file.
func upload(t *testing.T, field, fileName, contentType string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	h := make(map[string][]string)
	h["Content-Disposition"] = []string{`form-data; name="` + field + `"; filename="` + fileName + `"`}
	h["Content-Type"] = []string{contentType}
	part, err := w.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &b, w.FormDataContentType()
}

func post(t *testing.T, h http.Handler, body *bytes.Buffer, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, cvsuggestions.Path, body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func terms(s []api.SearchCvSuggestion) map[string]api.SearchCvSuggestion {
	out := map[string]api.SearchCvSuggestion{}
	for _, x := range s {
		out[x.Term] = x
	}
	return out
}

func TestSuggestionsFromEachKindOfCV(t *testing.T) {
	profile := []store.Term{{Term: "golang", Kind: store.KindSkill}, {Term: "Senior Backend Engineer", Kind: store.KindRole}}
	tests := []struct {
		file, contentType, docType string
		roles, skills              map[string]int
		inProfile                  []string
	}{
		{"cv.pdf", "application/pdf", "pdf",
			map[string]int{"backend engineer": 4, "software engineer": 1},
			map[string]int{"Go": 4, "PostgreSQL": 3, "Kubernetes": 3, "Docker": 2, "Kafka": 2, "gRPC": 2, "Terraform": 2, "AWS": 2, "Python": 2, "Redis": 2, "React": 2, "TypeScript": 2, "Java": 1, "Spring": 1},
			[]string{"backend engineer", "Go"}},
		{"cv.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "docx",
			map[string]int{"szoftverfejlesztő": 1, "backend fejlesztő": 2, "rendszermérnök": 1},
			map[string]int{"Go": 3, "PostgreSQL": 2, "Docker": 2, "Linux": 3, "Redis": 2, "RabbitMQ": 1, "Ansible": 2, "Bash": 1},
			[]string{"Go"}},
		{"cv.txt", "text/plain", "text",
			map[string]int{"Softwareentwickler": 2, "Backend-Entwickler": 1, "Webentwickler": 1},
			map[string]int{"Java": 3, "Kotlin": 2, "Spring": 2, "PostgreSQL": 2, "Angular": 2, "MySQL": 1, "PHP": 1, "JavaScript": 1, "Docker": 1},
			nil},
		// The declared type means nothing: the content decides.
		{"cv.pdf", "application/octet-stream", "pdf", map[string]int{"backend engineer": 4}, map[string]int{"Go": 4}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.file+" as "+tt.contentType, func(t *testing.T) {
			h, _ := newServer(t, profile)
			body, ct := upload(t, "file", "a-cv-file", tt.contentType, fixture(t, tt.file))
			rec := post(t, h, body, ct)
			if rec.Code != http.StatusOK {
				t.Fatalf("HTTP %d: %s", rec.Code, rec.Body.String())
			}
			var got api.SearchCvSuggestions
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if string(got.DocumentType) != tt.docType {
				t.Errorf("document_type %s, want %s", got.DocumentType, tt.docType)
			}
			roles, skills := terms(got.Roles), terms(got.Skills)
			for term, n := range tt.roles {
				if roles[term].Count != int32(n) {
					t.Errorf("role %q: count %d, want %d (roles %v)", term, roles[term].Count, n, got.Roles)
				}
			}
			for term, n := range tt.skills {
				if skills[term].Count != int32(n) {
					t.Errorf("skill %q: count %d, want %d (skills %v)", term, skills[term].Count, n, got.Skills)
				}
			}
			for _, s := range append(got.Roles, got.Skills...) {
				want := false
				for _, in := range tt.inProfile {
					want = want || in == s.Term
				}
				if tt.inProfile != nil && s.InProfile != want {
					t.Errorf("%q in_profile %v, want %v", s.Term, s.InProfile, want)
				}
			}
			for i := 1; i < len(got.Skills); i++ {
				if got.Skills[i].Count > got.Skills[i-1].Count {
					t.Errorf("skills not most frequent first: %v", got.Skills)
				}
			}
		})
	}
}

func TestErrors(t *testing.T) {
	big := bytes.Repeat([]byte("x"), cvsuggestions.MaxFileBytes+1)
	tests := []struct {
		name  string
		field string
		data  []byte
		want  apierrors.Entry
	}{
		{"a picture", "file", fixture(t, "picture.png"), apierrors.DiscoverCvUnsupportedType},
		{"over 5 MB", "file", big, apierrors.DiscoverCvTooLarge},
		{"a broken PDF", "file", fixture(t, "broken.pdf"), apierrors.DiscoverCvUnreadable},
		{"a zip bomb", "file", fixture(t, "bomb.docx"), apierrors.DiscoverCvUnreadable},
		{"too many zip entries", "file", fixture(t, "many-entries.docx"), apierrors.DiscoverCvUnreadable},
		{"a scan without text", "file", fixture(t, "image-only.pdf"), apierrors.DiscoverCvNoText},
		{"no file part", "other", fixture(t, "cv.txt"), apierrors.ValidationFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, _ := newServer(t, nil)
			body, ct := upload(t, tt.field, "cv", "application/octet-stream", tt.data)
			rec := post(t, h, body, ct)
			var got apierrors.Body
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("HTTP %d %q: %v", rec.Code, rec.Body.String(), err)
			}
			if rec.Code != tt.want.HTTP || got.StatusName != tt.want.Name || got.StatusCode != tt.want.Code {
				t.Errorf("HTTP %d %d %s, want %d %d %s", rec.Code, got.StatusCode, got.StatusName, tt.want.HTTP, tt.want.Code, tt.want.Name)
			}
		})
	}
}

// D-27: the log carries only the size, type, page count, duration and the number of suggestions;
// never the file's name, its content or what was found in it.
func TestTheLogCarriesNothingFromTheCV(t *testing.T) {
	for _, file := range []string{"cv.pdf", "cv.docx", "cv.txt", "broken.pdf"} {
		t.Run(file, func(t *testing.T) {
			h, logs := newServer(t, nil)
			body, ct := upload(t, "file", "tollanek-private-cv.pdf", "application/pdf", fixture(t, file))
			post(t, h, body, ct)
			entries := logs.AllUntimed()
			if len(entries) != 1 {
				t.Fatalf("%d log entries, want 1", len(entries))
			}
			allowed := map[string]bool{"size_bytes": true, "document_type": true, "pages": true, "duration": true,
				"roles": true, "skills": true, "outcome": true, "trace_id": true, "span_id": true}
			for _, f := range entries[0].Context {
				if !allowed[f.Key] {
					t.Errorf("log field %q is not one of the allowed ones", f.Key)
				}
			}
			line, _ := json.Marshal(entries[0].ContextMap())
			text := strings.ToLower(entries[0].Message + string(line))
			for _, secret := range []string{"tollanek", "private-cv", "kardos", "feldbr", "bluefinch", "engineer", "fejleszt", "entwickler", "postgres", "kubernetes", "example.com"} {
				if strings.Contains(text, secret) {
					t.Errorf("the log line holds %q: %s", secret, text)
				}
			}
		})
	}
}
