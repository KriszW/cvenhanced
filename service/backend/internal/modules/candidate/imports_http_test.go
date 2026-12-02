package candidate_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/blobstore"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/importing"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// A fictional JSON Resume.
const robinResume = `{"basics": {"name": "Robin Example", "label": "Data Engineer", "email": "robin@example.com", "image": "https://example.com/r.jpg"},
 "work": [{"name": "Example Data GmbH", "position": "Data Engineer", "startDate": "2020-04", "highlights": ["Moved nightly batches to streaming."]},
          {"name": "Example Payments Ltd.", "position": "Senior Backend Engineer", "startDate": "2021-03"}],
 "skills": [{"name": "Data", "keywords": ["Python"]}],
 "languages": [{"language": "German", "fluency": "Native speaker"}]}`

// importUpload sends a file as the web app does: multipart, field "file".
func importUpload(t *testing.T, h http.Handler, name string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, _ := w.CreateFormFile("file", name)
	_, _ = part.Write(data)
	_ = w.Close()
	return apptest.Do(t, h, apptest.Request{Method: "POST", Path: "/api/v1/cv/imports", Body: buf.Bytes(),
		Headers: map[string]string{"Content-Type": w.FormDataContentType()}})
}

func samplePDFFile(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("importing/testdata/sample-cv.pdf")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// sampleAnswer is what an honest AI answers for the sample CV's PDF, plus one invented job.
func sampleAnswer(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/import_structure.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (e *env) getImport(id uuid.UUID) api.CvImport {
	e.t.Helper()
	rec := e.do("GET", "/api/v1/cv/imports/"+id.String(), nil)
	if rec.Code != 200 {
		e.t.Fatalf("get import: %d %s", rec.Code, rec.Body.String())
	}
	var imp api.CvImport
	apptest.Decode(e.t, rec, &imp)
	return imp
}

func (e *env) apply(id uuid.UUID, mode string, revision int32) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("POST", "/api/v1/cv/imports/"+id.String()+"/apply", map[string]any{"mode": mode, "revision": revision})
}

func auditActions(e *env) []string {
	var out []string
	for _, a := range e.store.Audits() {
		out = append(out, a.Action)
	}
	return out
}

func TestImportAJSONResumeAndReplaceTheCV(t *testing.T) {
	e := newEnv(t)
	rec := importUpload(t, e.h, "robin.json", []byte(robinResume))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("upload %d %s", rec.Code, rec.Body.String())
	}
	var created api.CvImport
	apptest.Decode(t, rec, &created)
	if created.Status != api.CvImportStatusReady || created.Format != api.ImportFormatJsonResume || created.FileName != "robin.json" ||
		created.Draft == nil || created.Draft.Basics.Name != "Robin Example" || !created.FileAvailable || created.TextStats != nil {
		t.Fatalf("created %+v", created)
	}
	if !slices.ContainsFunc(created.Flags, func(f api.CvImportFlag) bool { return f.Code == api.NotImported && f.Path == "/basics/photo_id" }) {
		t.Errorf("flags %+v", created.Flags)
	}
	// The file is kept in the blob store; the answer never carries it.
	if blob, err := e.blobs.Open(context.Background(), domain.ImportBlobKey(e.owner, created.Id)); err != nil {
		t.Errorf("file: %v", err)
	} else {
		_ = blob.Close()
	}
	if strings.Contains(rec.Body.String(), "basics\": {\"name\": \"Robin") {
		t.Error("the upload is echoed")
	}

	// Replace: the sample was never saved, so revision 0.
	rec = e.apply(created.Id, "replace", 0)
	if rec.Code != 200 {
		t.Fatalf("apply %d %s", rec.Code, rec.Body.String())
	}
	var applied api.CvImportApplied
	apptest.Decode(t, rec, &applied)
	if applied.Revision != 1 || applied.Added != 4 || applied.Skipped != 0 {
		t.Errorf("applied %+v", applied)
	}
	cv := e.getCV()
	if cv.Document.Basics.Name != "Robin Example" || len(cv.Document.Work) != 2 || cv.IsSample {
		t.Errorf("cv %+v", cv.Document.Basics)
	}
	imp := e.getImport(created.Id)
	if imp.Status != api.CvImportStatusApplied || imp.AppliedMode == nil || *imp.AppliedMode != api.Replace || imp.AppliedRevision == nil || *imp.AppliedRevision != 1 {
		t.Errorf("import %+v", imp)
	}
	apptest.ExpectError(t, e.apply(created.Id, "merge", 1), apierrors.CvImportClosed)
	apptest.ExpectError(t, e.do("POST", "/api/v1/cv/imports/"+created.Id.String()+"/discard", nil), apierrors.CvImportClosed)

	if got := auditActions(e); !slices.Equal(got, []string{store.ActionImportCreate, store.ActionImportApply}) {
		t.Errorf("audits %v", got)
	}
	raw, _ := json.Marshal(e.store.Audits())
	if strings.Contains(string(raw), "Robin") || strings.Contains(string(raw), "robin.json") {
		t.Errorf("an audit record holds personal data: %s", raw)
	}
	if n := counter(t, e.reader, "candidate_cv_saves", "import_replace"); n != 1 {
		t.Errorf("cv saves %d", n)
	}
}

// A PDF: the text is read at once, the AI structures it in the background, the draft is checked
// against the text; a merge into the saved CV adds only what it lacks and keeps a revision.
func TestImportAPDFThroughTheWorkerAndMerge(t *testing.T) {
	fake := aitest.NewFake().On(importing.StructureTask, sampleAnswer(t))
	e := newEnvWith(t, fake)
	doc := cvdoc.Sample()
	doc.Work = doc.Work[:1]
	saved := e.save(0, doc)

	rec := importUpload(t, e.h, "Jordan Sample CV.pdf", samplePDFFile(t))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("upload %d %s", rec.Code, rec.Body.String())
	}
	var created api.CvImport
	apptest.Decode(t, rec, &created)
	if created.Status != api.CvImportStatusPending || created.Format != api.ImportFormatPdf || created.Draft != nil ||
		created.TextStats == nil || created.TextStats.Words < 100 || created.TextStats.Pages == nil {
		t.Fatalf("created %+v", created)
	}
	if len(fake.Calls()) != 0 {
		t.Error("the AI was asked during the upload")
	}
	apptest.ExpectError(t, e.apply(created.Id, "merge", saved.Revision), apierrors.CvImportNotReady)

	if err := e.wiring.Background.Imports.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	imp := e.getImport(created.Id)
	if imp.Status != api.CvImportStatusReady || imp.Draft == nil || imp.CompletedAt == nil {
		t.Fatalf("processed %+v", imp)
	}
	if len(imp.Draft.Work) != 3 || !slices.ContainsFunc(imp.Flags, func(f api.CvImportFlag) bool {
		return f.Code == api.OrganisationNotFound && f.Action == api.Dropped && f.Value == "Invented Holdings Ltd."
	}) {
		t.Errorf("draft work %d flags %+v", len(imp.Draft.Work), imp.Flags)
	}
	// The saved CV has the first job: the draft's copy of it is a duplicate.
	if !slices.Contains(imp.Duplicates, imp.Draft.Work[0].ID) {
		t.Errorf("duplicates %v", imp.Duplicates)
	}

	apptest.ExpectError(t, e.apply(created.Id, "merge", 0), apierrors.CvRevisionConflict)
	rec = e.apply(created.Id, "merge", saved.Revision)
	if rec.Code != 200 {
		t.Fatalf("merge %d %s", rec.Code, rec.Body.String())
	}
	var applied api.CvImportApplied
	apptest.Decode(t, rec, &applied)
	cv := e.getCV()
	if len(cv.Document.Work) != 3 || cv.Document.Work[0].ID != doc.Work[0].ID || applied.Skipped == 0 || applied.Added < 2 {
		t.Errorf("merged work %d applied %+v", len(cv.Document.Work), applied)
	}
	// The CV before the import is a revision: restoring it undoes the import.
	revs := e.store.Revisions()
	if len(revs) != 1 || revs[0].Revision != int(saved.Revision) || len(revs[0].Document.Work) != 1 {
		t.Errorf("revisions %+v", revs)
	}
	got := auditActions(e)
	if !slices.Equal(got, []string{store.ActionCVSave, store.ActionImportCreate, store.ActionImportProcess, store.ActionImportApply}) {
		t.Errorf("audits %v", got)
	}
	if n := counter(t, e.reader, "candidate_cv_saves", "import_merge"); n != 1 {
		t.Errorf("cv saves %d", n)
	}
	// Running the worker again finds nothing to do.
	if err := e.wiring.Background.Imports.Run(context.Background()); err != nil || len(fake.CallsFor(importing.StructureTask)) != 1 {
		t.Errorf("second run: %v, %d calls", err, len(fake.CallsFor(importing.StructureTask)))
	}
}

func TestImportRefusesWhatItCannotRead(t *testing.T) {
	fake := aitest.NewFake().On(importing.StructureTask, sampleAnswer(t))
	scan := pdfWithoutText()
	big := append([]byte("%PDF-1.7\n"), make([]byte, domain.MaxImportBytes)...)
	for _, tt := range []struct {
		name string
		e    *env
		data []byte
		want apierrors.Entry
	}{
		{"over 10 MB", newEnvWith(t, fake), big, apierrors.CvImportTooLarge},
		{"over the body limit", newEnvWith(t, fake), make([]byte, 12<<20), apierrors.PayloadTooLarge},
		{"an image", newEnvWith(t, fake), photoJPEG(t, 4, 4), apierrors.CvImportUnsupported},
		{"a damaged PDF", newEnvWith(t, fake), []byte("%PDF-1.7\nnot really"), apierrors.CvImportUnreadable},
		{"a scan without text", newEnvWith(t, fake), scan, apierrors.CvImportNoText},
		{"JSON that is no resume", newEnvWith(t, fake), []byte(`{"title": "x"}`), apierrors.CvImportUnreadable},
		{"a PDF without AI", newEnv(t), samplePDFFile(t), apierrors.AINotConfigured},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := importUpload(t, tt.e.h, "cv", tt.data)
			body := apptest.ExpectError(t, rec, tt.want)
			if tt.want == apierrors.CvImportTooLarge && body.Details["max_bytes"] != float64(domain.MaxImportBytes) {
				t.Errorf("details %v", body.Details)
			}
			if len(tt.e.store.Imports()) != 0 || len(tt.e.store.Audits()) != 0 {
				t.Error("a refused upload was stored")
			}
			n := 0
			_ = tt.e.blobs.Walk(context.Background(), "cv-imports", func(string, blobstore.Info) error { n++; return nil })
			if n != 0 {
				t.Errorf("%d files kept", n)
			}
		})
	}
	e := newEnv(t)
	apptest.ExpectError(t, e.do("POST", "/api/v1/cv/imports", nil, "Content-Type", "multipart/form-data; boundary=x"), apierrors.ValidationFailed)
}

func TestAFailedImportSaysWhyAndCannotBeApplied(t *testing.T) {
	fake := aitest.NewFake().Script(importing.StructureTask, aitest.KeyRejected())
	e := newEnvWith(t, fake)
	var created api.CvImport
	apptest.Decode(t, importUpload(t, e.h, "cv.pdf", samplePDFFile(t)), &created)
	if err := e.wiring.Background.Imports.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	imp := e.getImport(created.Id)
	if imp.Status != api.CvImportStatusFailed || imp.Error == nil || *imp.Error != apierrors.AIKeyRejected.Name || imp.Draft != nil {
		t.Fatalf("import %+v", imp)
	}
	apptest.ExpectError(t, e.apply(created.Id, "replace", 0), apierrors.CvImportNotReady)
	audits := e.store.Audits()
	if last := audits[len(audits)-1]; last.Action != store.ActionImportProcess {
		t.Errorf("audit %+v", last)
	}
}

// A discarded import stays discarded, also when the worker finishes it afterwards.
func TestDiscardRetiresAnImport(t *testing.T) {
	fake := aitest.NewFake().On(importing.StructureTask, sampleAnswer(t))
	e := newEnvWith(t, fake)
	var created api.CvImport
	apptest.Decode(t, importUpload(t, e.h, "cv.pdf", samplePDFFile(t)), &created)
	if rec := e.do("POST", "/api/v1/cv/imports/"+created.Id.String()+"/discard", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("discard %d %s", rec.Code, rec.Body.String())
	}
	if err := e.wiring.Background.Imports.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	imp := e.getImport(created.Id)
	if imp.Status != api.CvImportStatusDiscarded || imp.DiscardedAt == nil || imp.Draft != nil {
		t.Errorf("import %+v", imp)
	}
	if len(fake.Calls()) != 0 {
		t.Error("a discarded import was sent to the AI")
	}
	apptest.ExpectError(t, e.do("POST", "/api/v1/cv/imports/"+created.Id.String()+"/discard", nil), apierrors.CvImportClosed)
	apptest.ExpectError(t, e.do("POST", "/api/v1/cv/imports/"+uuid.Must(uuid.NewV7()).String()+"/discard", nil), apierrors.CvImportNotFound)
}

// The worker's claim: an import whose lease ran out is taken by the next worker; the first one's
// late result is then not written (only the claim holder's is).
func TestOnlyTheClaimHolderFinishesAnImport(t *testing.T) {
	release := make(chan struct{})
	slow := aitest.NewFake().On(importing.StructureTask, sampleAnswer(t))
	e := newEnvWith(t, blockingAI{Fake: slow, release: release})
	var created api.CvImport
	apptest.Decode(t, importUpload(t, e.h, "cv.pdf", samplePDFFile(t)), &created)

	first := make(chan error, 1)
	go func() { first <- e.wiring.Background.Imports.Run(context.Background()) }()
	// Wait until the first worker holds the claim, then let its lease run out.
	deadline := time.Now().Add(5 * time.Second)
	for len(e.store.Imports()) == 0 || e.store.Imports()[0].Attempts == 0 {
		if time.Now().After(deadline) {
			t.Fatal("never claimed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.advance(domain.Lease + time.Minute)
	second := make(chan error, 1)
	go func() { second <- e.wiring.Background.Imports.Run(context.Background()) }()
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	processed := 0
	for _, a := range e.store.Audits() {
		if a.Action == store.ActionImportProcess {
			processed++
		}
	}
	if processed != 1 || e.getImport(created.Id).Status != api.CvImportStatusReady {
		t.Errorf("%d results written", processed)
	}
}

// pdfWithoutText is a one-page PDF with a drawing and no text, as a scan without OCR is.
func pdfWithoutText() []byte {
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << >> /Contents 4 0 R >>",
		"<< /Length 19 >>\nstream\n72 72 200 200 re f\nendstream",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	var offsets []int
	for i, o := range objects {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return b.Bytes()
}

// blockingAI holds every answer until release is closed.
type blockingAI struct {
	*aitest.Fake
	release chan struct{}
}

func (b blockingAI) Generate(ctx context.Context, req ai.Request) (ai.Result, error) {
	<-b.release
	return b.Fake.Generate(ctx, req)
}

// The uploaded file is personal data: it is deleted 7 days after the upload, by a job that is safe
// to run twice (also at the same time); the import and its draft stay.
func TestUploadedFilesAreDeletedAfterSevenDays(t *testing.T) {
	e := newEnv(t)
	var ids []uuid.UUID
	for range 3 {
		var created api.CvImport
		apptest.Decode(t, importUpload(t, e.h, "r.json", []byte(robinResume)), &created)
		ids = append(ids, created.Id)
	}
	if err := e.wiring.Background.Files.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !e.getImport(ids[0]).FileAvailable {
		t.Fatal("a fresh file was deleted")
	}
	e.advance(domain.ImportFileRetention + time.Hour)
	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = e.wiring.Background.Files.Run(context.Background())
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := e.wiring.Background.Files.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		imp := e.getImport(id)
		if imp.FileAvailable || imp.Draft == nil {
			t.Errorf("import %+v", imp)
		}
		if blob, err := e.blobs.Open(context.Background(), domain.ImportBlobKey(e.owner, id)); err == nil {
			_ = blob.Close()
			t.Errorf("file of %s still there", id)
		}
	}
	deleted := 0
	for _, a := range e.store.Audits() {
		if a.Action == store.ActionImportFileDelete {
			deleted++
		}
	}
	if deleted != 3 {
		t.Errorf("%d deletions audited", deleted)
	}
	if n := counter(t, e.reader, "candidate_import_files_deleted", ""); n != 3 {
		t.Errorf("deleted counter %d", n)
	}
}

func TestListImportsNewestFirstAndOwnersOnly(t *testing.T) {
	e := newEnv(t)
	var ids []uuid.UUID
	for range 3 {
		var created api.CvImport
		apptest.Decode(t, importUpload(t, e.h, "r.json", []byte(robinResume)), &created)
		ids = append(ids, created.Id)
	}
	rec := e.do("GET", "/api/v1/cv/imports?limit=2", nil)
	var page api.CvImportPage
	apptest.Decode(t, rec, &page)
	if len(page.Items) != 2 || page.Items[0].Id != ids[2] || page.NextCursor == nil || page.Items[0].Flags != 2 {
		t.Fatalf("page %+v", page)
	}
	rec = e.do("GET", "/api/v1/cv/imports?limit=2&before="+*page.NextCursor, nil)
	apptest.Decode(t, rec, &page)
	if len(page.Items) != 1 || page.Items[0].Id != ids[0] || page.NextCursor != nil {
		t.Fatalf("second page %+v", page)
	}

	owner := e.owner
	e.owner = uuid.Must(uuid.NewV7())
	apptest.ExpectError(t, e.do("GET", "/api/v1/cv/imports/"+ids[0].String(), nil), apierrors.CvImportNotFound)
	apptest.ExpectError(t, e.apply(ids[0], "replace", 0), apierrors.CvImportNotFound)
	apptest.Decode(t, e.do("GET", "/api/v1/cv/imports", nil), &page)
	if len(page.Items) != 0 {
		t.Errorf("another owner sees %d imports", len(page.Items))
	}
	e.owner = owner
	for _, path := range []string{"/api/v1/cv/imports", "/api/v1/cv/imports/" + ids[0].String(), "/api/v1/cv/suggestions/latest"} {
		apptest.ExpectError(t, e.do("GET", path, nil, anonymous, "1"), apierrors.LoginRequired)
	}
}
