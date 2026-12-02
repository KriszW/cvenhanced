//go:build integration

package candidate_test

import (
	"context"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
)

// A profile import on PostgreSQL: stored ready with its draft and no file, never touched by the
// file clean-up, merged into the saved CV with a revision kept, audited without its content.
func TestProfileImportOnPostgres(t *testing.T) {
	e := newPG(t)
	if code, body := e.put(0, "Before Import"); code != 200 {
		t.Fatalf("save %d %s", code, body)
	}
	rec := apptest.Do(t, e.h, apptest.Request{Method: "POST", Path: "/api/v1/cv/imports/profile", Body: profileCapture()})
	if rec.Code != 201 {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var imp api.CvImport
	apptest.Decode(t, rec, &imp)

	got, err := e.store.Import(context.Background(), e.owner, imp.Id)
	if err != nil || got.Draft == nil || len(got.Draft.Work) != 3 || got.FileDeletedAt == nil || got.FileSize != 0 ||
		string(got.Format) != "linkedin_profile" || !strings.HasPrefix(got.BlobKey, "profile-imports/") {
		t.Fatalf("stored import %+v %v", got, err)
	}

	// Even a week later the file clean-up has nothing to do with it.
	if _, err := e.db.Pool.Exec(context.Background(), `UPDATE candidate.cv_import SET created_at = created_at - interval '8 days'`); err != nil {
		t.Fatal(err)
	}
	if err := e.w.Background.Files.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(e.auditRows("candidate.cv.import.file_delete")); n != 0 {
		t.Errorf("%d file deletions audited for an import without a file", n)
	}

	rec = apptest.Do(t, e.h, apptest.Request{Method: "POST", Path: "/api/v1/cv/imports/" + imp.Id.String() + "/apply",
		Body: map[string]any{"mode": "merge", "revision": 1}})
	if rec.Code != 200 {
		t.Fatalf("apply %d %s", rec.Code, rec.Body.String())
	}
	cv, err := e.store.MainCV(context.Background(), e.owner)
	if err != nil || cv.Revision != 2 || cv.Document.Basics.Name != "Before Import" {
		t.Fatalf("cv %d %s %v", cv.Revision, cv.Document.Basics.Name, err)
	}
	companies := 0
	for _, w := range cv.Document.Work {
		if w.Company == "Northwind Analytics" {
			companies++
		}
	}
	if companies != 2 {
		t.Errorf("%d positions at the grouped company", companies)
	}
	if n := e.count(`SELECT count(*) FROM candidate.cv_revision WHERE revision = 1`); n != 1 {
		t.Errorf("%d kept revisions", n)
	}
	created := e.auditRows("candidate.cv.import.create")
	if len(created) != 1 || !strings.Contains(created[0], `"linkedin_profile"`) || !strings.Contains(created[0], `"experience": 3`) {
		t.Errorf("audit rows %v", created)
	}
	for _, row := range append(created, e.auditRows("candidate.cv.import.apply")...) {
		for _, personal := range []string{"Alex", "Northwind", "alex-example"} {
			if strings.Contains(row, personal) {
				t.Errorf("an audit row holds personal data (%s): %s", personal, row)
			}
		}
	}
}
