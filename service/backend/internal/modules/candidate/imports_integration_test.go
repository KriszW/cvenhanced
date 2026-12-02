//go:build integration

package candidate_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/blobstore"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/importing"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/ai/aitest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

func (e *pgEnv) upload(name string, data []byte) api.CvImport {
	e.t.Helper()
	rec := importUpload(e.t, e.h, name, data)
	if rec.Code != 202 {
		e.t.Fatalf("upload %d %s", rec.Code, rec.Body.String())
	}
	var imp api.CvImport
	apptest.Decode(e.t, rec, &imp)
	return imp
}

func (e *pgEnv) auditRows(action string) []string {
	e.t.Helper()
	rows, err := e.db.Pool.Query(context.Background(), `SELECT target_type || ' ' || target_id || ' ' || coalesce(actor_id::text, 'service') || ' ' ||
		coalesce(after::text, '') FROM audit_log WHERE action = $1 ORDER BY id`, action)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// A JSON Resume import replaces the saved CV; the CV before is a revision, restoring it undoes the
// import; every step is audited in its transaction without the CV's content or the file's name.
func TestImportReplaceKeepsARevisionOnPostgres(t *testing.T) {
	e := newPG(t)
	if code, body := e.put(0, "Before Import"); code != 200 {
		t.Fatalf("save %d %s", code, body)
	}
	imp := e.upload("robin-resume.json", []byte(robinResume))
	if imp.Status != api.CvImportStatusReady {
		t.Fatalf("import %+v", imp)
	}
	rec := apptest.Do(t, e.h, apptest.Request{Method: "POST", Path: "/api/v1/cv/imports/" + imp.Id.String() + "/apply",
		Body: map[string]any{"mode": "replace", "revision": 1}})
	if rec.Code != 200 {
		t.Fatalf("apply %d %s", rec.Code, rec.Body.String())
	}
	cv, err := e.store.MainCV(context.Background(), e.owner)
	if err != nil || cv.Revision != 2 || cv.Document.Basics.Name != "Robin Example" {
		t.Fatalf("cv %d %s %v", cv.Revision, cv.Document.Basics.Name, err)
	}
	var kept string
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT document->'basics'->>'name' FROM candidate.cv_revision WHERE owner_id = $1 AND revision = 1`,
		e.owner).Scan(&kept); err != nil || kept != "Before Import" {
		t.Errorf("kept revision %q %v", kept, err)
	}
	var status, mode string
	var appliedRevision int
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT status, applied_mode, applied_revision FROM candidate.cv_import WHERE id = $1`,
		imp.Id).Scan(&status, &mode, &appliedRevision); err != nil || status != "applied" || mode != "replace" || appliedRevision != 2 {
		t.Errorf("import row %s %s %d %v", status, mode, appliedRevision, err)
	}
	created, applied := e.auditRows("candidate.cv.import.create"), e.auditRows("candidate.cv.import.apply")
	if len(created) != 1 || !strings.HasPrefix(created[0], "candidate.cv_import "+imp.Id.String()+" "+e.owner.String()) ||
		len(applied) != 1 || !strings.Contains(applied[0], `"mode": "replace"`) || !strings.Contains(applied[0], "kept_revision_id") {
		t.Errorf("audit rows %v %v", created, applied)
	}
	for _, row := range append(created, applied...) {
		if strings.Contains(row, "Robin") || strings.Contains(row, "robin-resume") {
			t.Errorf("an audit row holds personal data: %s", row)
		}
	}
	// The import read back from the database is the same.
	got, err := e.store.Import(context.Background(), e.owner, imp.Id)
	if err != nil || got.Draft == nil || got.Draft.Basics.Name != "Robin Example" || len(got.Flags) != len(imp.Flags) || got.TextStats != nil {
		t.Errorf("stored import %+v %v", got, err)
	}
}

// Three workers at once on five pending PDF imports: each is structured exactly once.
func TestImportWorkersShareTheQueueOnPostgres(t *testing.T) {
	fake := aitest.NewFake().On(importing.StructureTask, sampleAnswer(t))
	e := newPGWith(t, fake)
	pdf := samplePDFFile(t)
	var ids []uuid.UUID
	for range 5 {
		ids = append(ids, e.upload("cv.pdf", pdf).Id)
	}
	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = e.w.Background.Imports.Run(context.Background())
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := len(fake.CallsFor(importing.StructureTask)); n != 5 {
		t.Errorf("%d AI calls for 5 imports", n)
	}
	if n := len(e.auditRows("candidate.cv.import.process")); n != 5 {
		t.Errorf("%d process audits", n)
	}
	for _, row := range e.auditRows("candidate.cv.import.process") {
		if !strings.Contains(row, " service ") {
			t.Errorf("the worker's audit row names an actor: %s", row)
		}
	}
	if n := e.count(`SELECT count(*) FROM candidate.cv_import WHERE status = 'ready' AND lease_until IS NULL AND draft IS NOT NULL`); n != 5 {
		t.Errorf("%d ready imports", n)
	}
	for _, id := range ids {
		imp, err := e.store.Import(context.Background(), e.owner, id)
		if err != nil || len(imp.Draft.Work) != 3 || imp.Attempts != 1 {
			t.Errorf("import %s: %v %d", id, err, imp.Attempts)
		}
	}
}

// The clean-up of uploaded files is safe to run twice, also at the same time: each file is
// deleted once, each deletion audited once, the drafts stay.
func TestFileCleanupRunsTwiceSafelyOnPostgres(t *testing.T) {
	e := newPG(t)
	for range 3 {
		e.upload("r.json", []byte(robinResume))
	}
	young := e.upload("young.json", []byte(robinResume))
	if _, err := e.db.Pool.Exec(context.Background(), `UPDATE candidate.cv_import SET created_at = created_at - interval '8 days' WHERE id <> $1`,
		young.Id); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = e.w.Background.Files.Run(context.Background())
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := e.w.Background.Files.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM candidate.cv_import WHERE file_deleted_at IS NOT NULL AND draft IS NOT NULL`); n != 3 {
		t.Errorf("%d files deleted", n)
	}
	if n := len(e.auditRows("candidate.cv.import.file_delete")); n != 3 {
		t.Errorf("%d deletions audited", n)
	}
	files := 0
	_ = e.blobs.Walk(context.Background(), "cv-imports", func(string, blobstore.Info) error { files++; return nil })
	if files != 1 {
		t.Errorf("%d files left, want the young one", files)
	}
}

func TestSuggestionsOnPostgres(t *testing.T) {
	e := newPG(t)
	doc := cvdoc.Sample()
	doc.Basics.Email = ""
	rec := apptest.Do(t, e.h, apptest.Request{Method: "PUT", Path: "/api/v1/cv", Body: api.SaveMainCv{Revision: 0, Document: doc}})
	if rec.Code != 200 {
		t.Fatalf("save %d", rec.Code)
	}
	rec = apptest.Do(t, e.h, apptest.Request{Method: "POST", Path: "/api/v1/cv/suggestions", Body: map[string]any{"locale": "en"}})
	var run api.CvSuggestionRun
	apptest.Decode(t, rec, &run)
	email := find(run, api.MissingEmail)
	if run.AiStatus != api.CvSuggestionRunAiStatusNotConfigured || email.N < 0 {
		t.Fatalf("run %+v", run)
	}
	rec = apptest.Do(t, e.h, apptest.Request{Method: "POST", Path: "/api/v1/cv/suggestions/" + run.Id.String() + "/items/0/accept",
		Body: map[string]any{"text": "jordan@example.com", "revision": 1}})
	if rec.Code != 200 {
		t.Fatalf("accept %d %s", rec.Code, rec.Body.String())
	}
	var state string
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT items->0->>'state' FROM candidate.cv_suggestion_run WHERE id = $1`, run.Id).Scan(&state); err != nil || state != "accepted" {
		t.Errorf("state %q %v", state, err)
	}
	if len(e.auditRows("candidate.cv.suggestions.create")) != 1 || len(e.auditRows("candidate.cv.suggestion.accept")) != 1 {
		t.Error("audit rows")
	}
	latest, err := e.store.LatestSuggestionRun(context.Background(), e.owner)
	if err != nil || latest.ID != run.Id || latest.Items[0].FinalText == nil {
		t.Errorf("latest %+v %v", latest, err)
	}
}

// Imports and analyses are retired, never deleted, by the app.
func TestTheAppRoleCannotDeleteImportsOrAnalyses(t *testing.T) {
	e := newPG(t)
	e.upload("r.json", []byte(robinResume))
	for _, table := range []string{"candidate.cv_import", "candidate.cv_suggestion_run"} {
		_, err := e.db.Pool.Exec(context.Background(), "DELETE FROM "+table)
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s: delete gave %v", table, err)
		}
	}
}
