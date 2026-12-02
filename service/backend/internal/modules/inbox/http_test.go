package inbox_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/auth"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/hosting"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/inbox/store/storetest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/access"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apptest"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/permissions"
	"github.com/google/uuid"
)

// ownerHeader picks the owner a test request acts for; "anonymous" makes it carry no identity.
const ownerHeader = "X-Test-Owner"

var (
	owner      = uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e41")
	otherOwner = uuid.MustParse("0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e99")
)

func asOwner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := owner.String()
		switch v := r.Header.Get(ownerHeader); v {
		case "anonymous":
			next.ServeHTTP(w, r)
			return
		case "":
		default:
			id = v
		}
		identity := &auth.TokenIdentity{Id: id, UserName: "owner", Roles: []string{permissions.RoleOwner}}
		next.ServeHTTP(w, r.WithContext(auth.NewContext(r.Context(), auth.AuthState{LoggedIn: true, Identity: identity})))
	})
}

type env struct {
	t     *testing.T
	store *storetest.Memory
	h     http.Handler
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, store: storetest.New(func() time.Time { return time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC) })}
	hooks := access.Hooks{BeforeAuthentication: func(next http.Handler) http.Handler { return next }, AfterAuthentication: asOwner}
	e.h = apptest.Handler(t, apptest.Options{Hooks: &hooks, Routes: []hosting.RouteRegistrar{inbox.New(inbox.Params{Store: e.store}).Routes}})
	return e
}

func (e *env) do(method, path string, headers ...string) (int, string) {
	e.t.Helper()
	h := map[string]string{}
	for i := 0; i+1 < len(headers); i += 2 {
		h[headers[i]] = headers[i+1]
	}
	rec := apptest.Do(e.t, e.h, apptest.Request{Method: method, Path: path, Headers: h})
	return rec.Code, rec.Body.String()
}

func (e *env) page(path string, headers ...string) api.InboxPage {
	e.t.Helper()
	code, raw := e.do("GET", path, headers...)
	if code != 200 {
		e.t.Fatalf("%s: %d %s", path, code, raw)
	}
	var p api.InboxPage
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *env) unread(headers ...string) int64 {
	e.t.Helper()
	code, raw := e.do("GET", "/api/v1/inbox/unread-count", headers...)
	if code != 200 {
		e.t.Fatalf("unread count: %d %s", code, raw)
	}
	var c api.InboxUnreadCount
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		e.t.Fatal(err)
	}
	return c.Count
}

func expectError(t *testing.T, code int, raw string, want apierrors.Entry) {
	t.Helper()
	var b apierrors.Body
	if err := json.Unmarshal([]byte(raw), &b); err != nil || code != want.HTTP || b.StatusName != want.Name || b.TraceID == "" {
		t.Fatalf("got %d %s, want %d %s", code, raw, want.HTTP, want.Name)
	}
}

func deadline(listing uuid.UUID, title string, days int) map[string]any {
	return map[string]any{"listing_id": listing.String(), "title": title, "company": "Example Kft.", "deadline": "2026-12-01", "days": days}
}

// The inbox lists the owner's notifications newest first, a page at a time, with their type and
// parameters (never text); another owner's stay out.
func TestTheInboxListsTheOwnersNotifications(t *testing.T) {
	e := newEnv(t)
	listing := uuid.Must(uuid.NewV7())
	var ids []uuid.UUID
	for i := range 5 {
		ids = append(ids, e.store.Add(owner, "jobs.reminder.deadline", "/jobs?listing="+listing.String(), deadline(listing, "Listing", i)))
	}
	e.store.Add(otherOwner, "jobs.reminder.deadline", "/jobs", deadline(listing, "Someone else's", 1))
	e.store.Add(owner, "some.future_type", "", map[string]any{"unknown": "kept out", "title": "A title"})

	p := e.page("/api/v1/inbox?limit=2")
	if len(p.Items) != 2 || p.NextCursor == nil || p.Items[0].Type != "some.future_type" || p.Items[0].Link != nil ||
		p.Items[0].Params.Title == nil || *p.Items[0].Params.Title != "A title" || p.Items[1].Id != ids[4] {
		t.Fatalf("first page %+v", p)
	}
	item := p.Items[1]
	if item.Link == nil || *item.Link != "/jobs?listing="+listing.String() || item.ReadAt != nil || item.Params.ListingId == nil ||
		*item.Params.ListingId != listing || *item.Params.Days != 4 || item.Params.Deadline.String() != "2026-12-01" || *item.Params.Company != "Example Kft." {
		t.Errorf("item %+v", item)
	}
	var got []uuid.UUID
	path := "/api/v1/inbox?limit=2"
	for pages := 0; ; pages++ {
		p := e.page(path)
		for _, item := range p.Items {
			got = append(got, item.Id)
		}
		if p.NextCursor == nil || pages > 5 {
			break
		}
		path = "/api/v1/inbox?limit=2&before=" + *p.NextCursor
	}
	if len(got) != 6 || got[1] != ids[4] || got[5] != ids[0] {
		t.Errorf("paged %v", got)
	}
	raw, _ := json.Marshal(e.page("/api/v1/inbox"))
	if strings.Contains(string(raw), "Someone else") || strings.Contains(string(raw), "kept out") {
		t.Errorf("another owner's notification or an unknown parameter: %s", raw)
	}
	if code, raw := e.do("GET", "/api/v1/inbox?before=not-a-cursor"); code != 400 || !strings.Contains(raw, `"field":"before"`) {
		t.Errorf("bad cursor: %d %s", code, raw)
	}
}

func TestReadingNotifications(t *testing.T) {
	e := newEnv(t)
	listing := uuid.Must(uuid.NewV7())
	first := e.store.Add(owner, "jobs.reminder.deadline", "/jobs", deadline(listing, "First", 3))
	second := e.store.Add(owner, "jobs.reminder.deadline", "/jobs", deadline(listing, "Second", 1))
	third := e.store.Add(owner, "jobs.reminder.follow_up", "/jobs", map[string]any{"days": 7})
	others := e.store.Add(otherOwner, "jobs.reminder.deadline", "/jobs", deadline(listing, "Other", 1))
	if n := e.unread(); n != 3 {
		t.Fatalf("unread %d", n)
	}

	if code, raw := e.do("POST", "/api/v1/inbox/"+second.String()+"/read"); code != 204 {
		t.Fatalf("read: %d %s", code, raw)
	}
	if code, raw := e.do("POST", "/api/v1/inbox/"+second.String()+"/read"); code != 204 {
		t.Fatalf("read again: %d %s", code, raw)
	}
	if n := e.unread(); n != 2 {
		t.Errorf("unread after one read: %d", n)
	}
	p := e.page("/api/v1/inbox?unread=true")
	if len(p.Items) != 2 || p.Items[0].Id != third || p.Items[1].Id != first {
		t.Errorf("unread only: %+v", p.Items)
	}
	all := e.page("/api/v1/inbox")
	if all.Items[1].Id != second || all.Items[1].ReadAt == nil || !all.Items[1].ReadAt.Equal(time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("read at %+v", all.Items[1])
	}

	// Another owner's notification, or an unknown id, is not found (and stays unread).
	for _, id := range []uuid.UUID{others, uuid.Must(uuid.NewV7())} {
		code, raw := e.do("POST", "/api/v1/inbox/"+id.String()+"/read")
		expectError(t, code, raw, apierrors.NotificationNotFound)
	}
	if n := e.unread(ownerHeader, otherOwner.String()); n != 1 {
		t.Errorf("the other owner's unread %d", n)
	}

	if code, raw := e.do("POST", "/api/v1/inbox/read-all"); code != 204 {
		t.Fatalf("read all: %d %s", code, raw)
	}
	if code, raw := e.do("POST", "/api/v1/inbox/read-all"); code != 204 {
		t.Fatalf("read all again: %d %s", code, raw)
	}
	if n := e.unread(); n != 0 {
		t.Errorf("unread after reading all: %d", n)
	}
	if p := e.page("/api/v1/inbox?unread=true"); len(p.Items) != 0 || p.NextCursor != nil {
		t.Errorf("unread page %+v", p)
	}
	if n := e.unread(ownerHeader, otherOwner.String()); n != 1 {
		t.Errorf("reading all read another owner's: %d", n)
	}

	// One audit record per change, with the owner as the actor; repeats change nothing.
	var actions []string
	for _, a := range e.store.Audits() {
		actions = append(actions, a.Action+":"+a.TargetID)
		if a.ActorID != owner.String() {
			t.Errorf("%s audited with actor %q", a.Action, a.ActorID)
		}
	}
	want := "inbox.notification.read:" + second.String() + " inbox.notification.read_all:" + owner.String()
	if got := strings.Join(actions, " "); got != want {
		t.Errorf("audit %s, want %s", got, want)
	}
	if after, _ := json.Marshal(e.store.Audits()[1].After); string(after) != `{"marked_read":2}` {
		t.Errorf("read-all audit %s", after)
	}
}

func TestEveryInboxRouteNeedsAnIdentity(t *testing.T) {
	e := newEnv(t)
	id := e.store.Add(owner, "jobs.reminder.deadline", "/jobs", nil)
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/v1/inbox"},
		{"GET", "/api/v1/inbox/unread-count"},
		{"POST", "/api/v1/inbox/" + id.String() + "/read"},
		{"POST", "/api/v1/inbox/read-all"},
	} {
		code, raw := e.do(r.method, r.path, ownerHeader, "anonymous")
		expectError(t, code, raw, apierrors.LoginRequired)
	}
	if n := e.unread(); n != 1 || len(e.store.Audits()) != 0 {
		t.Error("an anonymous request changed something")
	}
}

func TestInboxFailures(t *testing.T) {
	e := newEnv(t)
	if code, raw := e.do("POST", "/api/v1/inbox/not-a-uuid/read"); code != 400 || !strings.Contains(raw, "VALIDATION_FAILED") {
		t.Errorf("bad id: %d %s", code, raw)
	}
	e.store.FailWith(errDown)
	for _, r := range []struct{ method, path string }{{"GET", "/api/v1/inbox"}, {"GET", "/api/v1/inbox/unread-count"}, {"POST", "/api/v1/inbox/read-all"}} {
		code, raw := e.do(r.method, r.path)
		expectError(t, code, raw, apierrors.Internal)
		if strings.Contains(raw, errDown.Error()) {
			t.Errorf("the cause leaked: %s", raw)
		}
	}
}

type downError struct{}

func (downError) Error() string { return "database is down at 10.0.0.7" }

var errDown = downError{}
