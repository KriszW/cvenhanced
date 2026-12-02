package linkedin_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/linkedin"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch/browserfetchtest"
)

// The fixtures were rendered through the browser fetcher on 2026-11-28 (service/browser/README.md):
// a guest search for golang in Hungary (10 cards), the first three of its cards, and the guest
// job page of its first card; blocked-429.html is the head of the 429 page LinkedIn answered later.
var now = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

func searchURL(keywords, location string, start int) string {
	v := url.Values{"keywords": {keywords}, "location": {location}, "f_TPR": {"r259200"}, "start": {[]string{"0", "10"}[start/10]}}
	return linkedin.SearchURL + "?" + v.Encode()
}

func jobURL(id string) string { return linkedin.JobURL + id }

// fake answers the three searches of the role "golang": Hungary (a full page, then three cards
// already on it), Austria (three cards), the European Union (no result), and every job page.
func fake(t *testing.T) *browserfetchtest.Fake {
	t.Helper()
	f := browserfetchtest.New().
		File(t, searchURL("golang", "Hungary", 0), "testdata/search-hungary.html").
		File(t, searchURL("golang", "Hungary", 10), "testdata/search-short.html").
		File(t, searchURL("golang", "Austria", 0), "testdata/search-short.html").
		File(t, searchURL("golang remote", "European Union", 0), "testdata/empty.html")
	for _, id := range []string{"4495292350", "4494208069", "4495293327", "4495838342", "4473127295", "4495325425",
		"4431968290", "4495802293", "4493832278", "4466259158"} {
		f.File(t, jobURL(id), "testdata/job-4495292350.html")
	}
	return f
}

// browserOnly is the adapter reading only through the sidecar (FetchBrowser).
func browserOnly(maxRequests int) sources.Adapter {
	return linkedin.NewWith(linkedin.Options{Fetch: linkedin.FetchBrowser, MaxRequests: maxRequests, Now: func() time.Time { return now }})
}

func request(a sources.Adapter, f browserfetch.Fetcher, seen func(string) bool) sources.Request {
	return requestVia(a, f, &site{}, seen)
}

// requestVia is a run's request whose plain HTTP goes to s and whose renders go to f.
func requestVia(a sources.Adapter, f browserfetch.Fetcher, s *site, seen func(string) bool) sources.Request {
	client := sources.NewClient(sources.ClientOptions{
		Browser:    f,
		Transport:  s,
		MaxRetries: -1,
		Sleep:      func(context.Context, time.Duration) error { return nil },
	})
	if seen == nil {
		seen = func(string) bool { return false }
	}
	return sources.Request{
		Profile:     sources.Profile{Roles: []string{"golang"}},
		HomeCountry: "HU",
		Cutoff:      now.Add(-72 * time.Hour),
		HTTP:        client.For(a.Info()),
		Seen:        seen,
	}
}

func urls(f *browserfetchtest.Fake) []string {
	var out []string
	for _, r := range f.Requests() {
		out = append(out, r.URL)
	}
	return out
}

func TestFetchSearchesThenReadsTheNewJobs(t *testing.T) {
	f := fake(t)
	a := browserOnly(linkedin.MaxRequests)
	unseen := map[string]bool{"4495292350": true, "4495325425": true}
	res, err := a.Fetch(context.Background(), request(a, f, func(id string) bool { return !unseen[id] }))
	if err != nil {
		t.Fatal(err)
	}
	// Page 0 of every search, then page 1 of the search that filled its page; then the job pages
	// of the two new postings, newest first ("14 hours ago" before "1 day ago").
	want := []string{
		searchURL("golang", "Hungary", 0), searchURL("golang", "Austria", 0), searchURL("golang remote", "European Union", 0),
		searchURL("golang", "Hungary", 10), jobURL("4495325425"), jobURL("4495292350"),
	}
	if got := urls(f); !slices.Equal(got, want) {
		t.Errorf("requests\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, r := range f.Requests() {
		if r.Timeout <= 0 || !slices.Contains(r.BlockResources, browserfetch.ResourceImage) {
			t.Errorf("render request %+v", r)
		}
	}
	// The eight postings seen before come as their card shows them, then the two new ones.
	if len(res.Postings) != 10 || len(res.Failures) != 0 {
		t.Fatalf("%d postings, %d failures; want 10 and 0", len(res.Postings), len(res.Failures))
	}
	for _, s := range res.Postings[:8] {
		if unseen[s.ExternalID] || s.Title == "" || s.Description != "" || s.URL != "https://www.linkedin.com/jobs/view/"+s.ExternalID+"/" {
			t.Errorf("seen posting %+v, want its card", s)
		}
	}
	if p := res.Postings[8]; p.ExternalID != "4495325425" || p.PostedAt == nil || !p.PostedAt.Equal(now.Add(-14*time.Hour)) {
		t.Errorf("newest posting %s at %v", p.ExternalID, p.PostedAt)
	}
	p := res.Postings[9]
	if p.ExternalID != "4495292350" || p.URL != "https://www.linkedin.com/jobs/view/4495292350/" ||
		p.Title != "Senior Software Engineer – Cloud Platform" || p.Company != "Deutsche Telekom" ||
		p.LocationText != "Budapest, Budapest, Hungary" || p.RemoteText != p.LocationText ||
		p.PostedAt == nil || p.PostedAt.Format(time.RFC3339) != "2026-11-26T00:00:00Z" ||
		p.EmploymentType != extract.PartTime || p.Seniority != extract.SeniorityUnknown || p.WorkMode != "" || !p.DescriptionHTML {
		t.Errorf("posting %+v", p)
	}
	desc := extract.Text(p.Description, true)
	if !strings.HasPrefix(desc, "WE DELIVER TECHNOLOGY SOLUTIONS") || !strings.Contains(desc, "Kubernetes operators") {
		t.Errorf("description %.200q", desc)
	}
	if tech := extract.TechStack(p.Tags, p.Title, desc); !slices.Contains(tech, "Go") || !slices.Contains(tech, "Kubernetes") {
		t.Errorf("tech %v", tech)
	}
	if loc := extract.Locate(p.LocationText, p.Cities, p.Countries); len(loc.Cities) == 0 || loc.Cities[0].Name != "Budapest" {
		t.Errorf("location %+v", loc)
	}
}

func TestTheRequestCapHoldsAndLeavesRoomForJobPages(t *testing.T) {
	f := fake(t)
	a := browserOnly(6)
	res, err := a.Fetch(context.Background(), request(a, f, nil))
	if err != nil {
		t.Fatal(err)
	}
	// Half the cap for searches, the rest for the newest jobs.
	want := []string{
		searchURL("golang", "Hungary", 0), searchURL("golang", "Austria", 0), searchURL("golang remote", "European Union", 0),
		jobURL("4495325425"), jobURL("4495838342"), jobURL("4494208069"),
	}
	if got := urls(f); !slices.Equal(got, want) {
		t.Errorf("requests\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(res.Postings) != 3 {
		t.Errorf("%d postings, want 3", len(res.Postings))
	}
}

func TestSeenSearchPagesEndTheSearch(t *testing.T) {
	f := fake(t)
	a := browserOnly(linkedin.MaxRequests)
	res, err := a.Fetch(context.Background(), request(a, f, func(string) bool { return true }))
	if err != nil {
		t.Fatal(err)
	}
	if got := urls(f); len(got) != 3 || len(res.Postings) == 0 {
		t.Errorf("%d requests, %d postings; want the 3 first pages and their cards: %v", len(got), len(res.Postings), got)
	}
	for _, p := range res.Postings {
		if p.DescriptionHTML {
			t.Errorf("a seen posting came with a job page: %s", p.ExternalID)
		}
	}
}

func TestABlockEndsTheRun(t *testing.T) {
	t.Run("search answers 429", func(t *testing.T) {
		f := fake(t)
		page := browserfetch.Page{Status: 429}
		f.Page(searchURL("golang", "Hungary", 0), page)
		a := browserOnly(linkedin.MaxRequests)
		res, err := a.Fetch(context.Background(), request(a, f, nil))
		if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked || e.Code != "http_429" {
			t.Errorf("error %v", err)
		}
		if n := len(f.Requests()); n != 1 || len(res.Postings) != 0 {
			t.Errorf("%d requests, %d postings after a block", n, len(res.Postings))
		}
	})
	t.Run("job page behind the sign-in wall", func(t *testing.T) {
		f := fake(t)
		f.Page(jobURL("4495292350"), browserfetch.Page{FinalURL: "https://www.linkedin.com/authwall?trk=public_jobs", HTML: "<html></html>"})
		a := browserOnly(linkedin.MaxRequests)
		unseen := map[string]bool{"4495292350": true, "4495325425": true, "4466259158": true}
		res, err := a.Fetch(context.Background(), request(a, f, func(id string) bool { return !unseen[id] }))
		if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked {
			t.Errorf("error %v", err)
		}
		// The job read before the wall is kept (with the cards seen before); nothing is requested
		// after it.
		var read []string
		for _, p := range res.Postings {
			if p.DescriptionHTML {
				read = append(read, p.ExternalID)
			}
		}
		if len(read) != 1 || read[0] != "4495325425" || len(res.Postings) < 2 {
			t.Errorf("job pages read %v of %d postings", read, len(res.Postings))
		}
		if got := urls(f); got[len(got)-1] != jobURL("4495292350") {
			t.Errorf("requests after the wall: %v", got)
		}
	})
}

func TestBlockedPageFixtureIsABlock(t *testing.T) {
	f := browserfetchtest.New()
	f.File(t, searchURL("golang", "Hungary", 0), "testdata/blocked-429.html")
	page, _ := f.Render(context.Background(), browserfetch.Request{URL: searchURL("golang", "Hungary", 0)})
	page.Status = 429
	if browserfetch.BlockReason(page) == "" {
		t.Error("the recorded 429 page is not a block")
	}
}

func TestChangedMarkupIsAParseError(t *testing.T) {
	t.Run("search page", func(t *testing.T) {
		f := fake(t)
		f.File(t, searchURL("golang", "Hungary", 0), "testdata/changed-search.html")
		a := browserOnly(linkedin.MaxRequests)
		res, err := a.Fetch(context.Background(), request(a, f, nil))
		if e := sources.Classify(err); e == nil || e.Kind != sources.KindFailed || e.Code != "parse" {
			t.Errorf("error %v", err)
		}
		if n := len(f.Requests()); n != 1 || len(res.Postings) != 0 {
			t.Errorf("%d requests, %d postings", n, len(res.Postings))
		}
	})
	t.Run("job page", func(t *testing.T) {
		f := fake(t)
		f.File(t, jobURL("4495292350"), "testdata/changed-job.html")
		a := browserOnly(linkedin.MaxRequests)
		res, err := a.Fetch(context.Background(), request(a, f, func(id string) bool { return id != "4495292350" }))
		if e := sources.Classify(err); e == nil || e.Kind != sources.KindFailed || e.Code != "parse" {
			t.Errorf("error %v", err)
		}
		if len(res.Failures) != 1 || res.Failures[0].ExternalID != "4495292350" {
			t.Errorf("failures %+v", res.Failures)
		}
		for _, p := range res.Postings {
			if p.DescriptionHTML || p.ExternalID == "4495292350" {
				t.Errorf("posting %s: only the cards seen before may come back", p.ExternalID)
			}
		}
	})
}

func TestNoSidecarIsTemporary(t *testing.T) {
	f := browserfetchtest.New().Error(searchURL("golang", "Hungary", 0),
		&browserfetch.Error{Kind: browserfetch.ErrUnavailable, Host: "www.linkedin.com", Reason: "not reachable"})
	a := browserOnly(linkedin.MaxRequests)
	_, err := a.Fetch(context.Background(), request(a, f, nil))
	if e := sources.Classify(err); e == nil || e.Kind != sources.KindTemporary || !errors.Is(err, browserfetch.ErrUnavailable) {
		t.Errorf("error %v", err)
	}
}

func TestInfoFollowsD08(t *testing.T) {
	info := linkedin.New().Info()
	if info.Key != "linkedin" || info.Robots != sources.NamedByUser || info.MinInterval < time.Hour ||
		info.HostDelay < 3*time.Second || info.Attribution == "" {
		t.Errorf("info %+v: at most hourly, seconds apart, guest pages only", info)
	}
}

// site is LinkedIn over plain HTTP: it answers from files by exact URL (404 otherwise) and records
// the URLs and user agents asked.
type site struct {
	mu      sync.Mutex
	answers map[string]answer
	got     []string
	agents  []string
}

type answer struct {
	status int
	file   string
	body   string
}

func (s *site) answer(rawURL string, a answer) *site {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.answers == nil {
		s.answers = map[string]answer{}
	}
	s.answers[rawURL] = a
	return s
}

func (s *site) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.got = append(s.got, r.URL.String())
	s.agents = append(s.agents, r.Header.Get("User-Agent"))
	a, ok := s.answers[r.URL.String()]
	s.mu.Unlock()
	if !ok {
		a = answer{status: http.StatusNotFound}
	}
	if a.status == 0 {
		a.status = http.StatusOK
	}
	if a.file != "" {
		b, err := os.ReadFile(a.file)
		if err != nil {
			return nil, err
		}
		a.body = string(b)
	}
	return &http.Response{StatusCode: a.status, Header: http.Header{"Content-Type": {"text/html"}},
		Body: io.NopCloser(strings.NewReader(a.body)), Request: r}, nil
}

func (s *site) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.got...)
}

// plainSite answers what fake answers, over plain HTTP.
func plainSite() *site {
	s := &site{}
	s.answer(searchURL("golang", "Hungary", 0), answer{file: "testdata/search-hungary.html"})
	s.answer(searchURL("golang", "Hungary", 10), answer{file: "testdata/search-short.html"})
	s.answer(searchURL("golang", "Austria", 0), answer{file: "testdata/search-short.html"})
	s.answer(searchURL("golang remote", "European Union", 0), answer{file: "testdata/empty.html"})
	for _, id := range []string{"4495292350", "4494208069", "4495293327", "4495838342", "4473127295", "4495325425",
		"4431968290", "4495802293", "4493832278", "4466259158"} {
		s.answer(jobURL(id), answer{file: "testdata/job-4495292350.html"})
	}
	return s
}

func adapter(mode linkedin.FetchMode, maxRequests int) sources.Adapter {
	return linkedin.NewWith(linkedin.Options{Fetch: mode, MaxRequests: maxRequests, Now: func() time.Time { return now }})
}

// The run of TestFetchSearchesThenReadsTheNewJobs: every search, then the two new jobs.
var unseenTwo = map[string]bool{"4495292350": true, "4495325425": true}

var wantRun = []string{
	searchURL("golang", "Hungary", 0), searchURL("golang", "Austria", 0), searchURL("golang remote", "European Union", 0),
	searchURL("golang", "Hungary", 10), jobURL("4495325425"), jobURL("4495292350"),
}

func TestPlainHTTPFirst(t *testing.T) {
	for _, mode := range []linkedin.FetchMode{linkedin.FetchAuto, linkedin.FetchHTTP} {
		t.Run(string(mode), func(t *testing.T) {
			s, f := plainSite(), browserfetchtest.New()
			a := adapter(mode, linkedin.MaxRequests)
			res, err := a.Fetch(context.Background(), requestVia(a, f, s, func(id string) bool { return !unseenTwo[id] }))
			if err != nil {
				t.Fatal(err)
			}
			if got := s.requests(); !slices.Equal(got, wantRun) {
				t.Errorf("plain requests\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(wantRun, "\n"))
			}
			if n := len(f.Requests()); n != 0 {
				t.Errorf("%d renders, want none", n)
			}
			for _, ua := range s.agents {
				if ua != sources.DefaultUserAgent {
					t.Errorf("user agent %q, want the honest default", ua)
				}
			}
			if len(res.Postings) != 10 || len(res.Failures) != 0 {
				t.Fatalf("%d postings, %d failures; want 10 and 0", len(res.Postings), len(res.Failures))
			}
			if p := res.Postings[9]; p.ExternalID != "4495292350" || p.Company != "Deutsche Telekom" || !p.DescriptionHTML ||
				!strings.Contains(extract.Text(p.Description, true), "Kubernetes operators") {
				t.Errorf("posting %+v", p)
			}
		})
	}
}

// plainBlocks are the answers a refused guest gets over plain HTTP.
var plainBlocks = []struct {
	name string
	a    answer
	code string
}{
	{"429", answer{status: http.StatusTooManyRequests}, "http_429"},
	{"999", answer{status: 999}, "http_999"},
	{"sign-in wall", answer{body: "<html><head><title>LinkedIn: Log In or Sign Up</title></head></html>"}, "login_wall"},
}

func TestHTTPModeNeverUsesTheBrowser(t *testing.T) {
	for _, b := range plainBlocks {
		t.Run(b.name, func(t *testing.T) {
			s, f := plainSite(), fake(t)
			s.answer(searchURL("golang", "Hungary", 0), b.a)
			a := adapter(linkedin.FetchHTTP, linkedin.MaxRequests)
			res, err := a.Fetch(context.Background(), requestVia(a, f, s, nil))
			if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked || e.Code != b.code {
				t.Errorf("error %v, want blocked %s", err, b.code)
			}
			if len(s.requests()) != 1 || len(f.Requests()) != 0 || len(res.Postings) != 0 {
				t.Errorf("%d plain requests, %d renders, %d postings; want 1, 0 and 0", len(s.requests()), len(f.Requests()), len(res.Postings))
			}
		})
	}
}

func TestBrowserModeNeverUsesPlainHTTP(t *testing.T) {
	s, f := plainSite(), fake(t)
	a := adapter(linkedin.FetchBrowser, linkedin.MaxRequests)
	if _, err := a.Fetch(context.Background(), requestVia(a, f, s, func(id string) bool { return !unseenTwo[id] })); err != nil {
		t.Fatal(err)
	}
	if got := urls(f); len(s.requests()) != 0 || !slices.Equal(got, wantRun) {
		t.Errorf("%d plain requests and renders %v; want none and the run", len(s.requests()), got)
	}
}

func TestAutoFallsBackToTheBrowserForTheRestOfTheRun(t *testing.T) {
	for _, b := range plainBlocks {
		t.Run(b.name, func(t *testing.T) {
			// Plain HTTP serves the first search and refuses the second; the sidecar reads it again
			// and everything after it.
			s, f := plainSite(), fake(t)
			s.answer(searchURL("golang", "Austria", 0), b.a)
			a := adapter(linkedin.FetchAuto, linkedin.MaxRequests)
			res, err := a.Fetch(context.Background(), requestVia(a, f, s, func(id string) bool { return !unseenTwo[id] }))
			if err != nil {
				t.Fatal(err)
			}
			if got, want := s.requests(), wantRun[:2]; !slices.Equal(got, want) {
				t.Errorf("plain requests %v, want %v", got, want)
			}
			if got, want := urls(f), wantRun[1:]; !slices.Equal(got, want) {
				t.Errorf("renders\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
			if len(res.Postings) != 10 || !res.Postings[9].DescriptionHTML {
				t.Errorf("%d postings, want 10 with the job pages", len(res.Postings))
			}
		})
	}
}

func TestAutoBlockedBothWaysIsBlocked(t *testing.T) {
	s, f := plainSite(), fake(t)
	s.answer(searchURL("golang", "Hungary", 0), answer{status: http.StatusTooManyRequests})
	f.Page(searchURL("golang", "Hungary", 0), browserfetch.Page{FinalURL: "https://www.linkedin.com/authwall?trk=guest", HTML: "<html></html>"})
	a := adapter(linkedin.FetchAuto, linkedin.MaxRequests)
	res, err := a.Fetch(context.Background(), requestVia(a, f, s, nil))
	if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked || e.Code != "login_wall" {
		t.Errorf("error %v, want the sidecar's block", err)
	}
	if len(s.requests()) != 1 || len(f.Requests()) != 1 || len(res.Postings) != 0 {
		t.Errorf("%d plain requests, %d renders, %d postings; want 1, 1 and 0", len(s.requests()), len(f.Requests()), len(res.Postings))
	}
}

func TestAutoKeepsThePlainBlockWithoutAFallback(t *testing.T) {
	t.Run("no sidecar", func(t *testing.T) {
		s := plainSite().answer(searchURL("golang", "Hungary", 0), answer{status: http.StatusTooManyRequests})
		f := browserfetchtest.New().Error(searchURL("golang", "Hungary", 0),
			&browserfetch.Error{Kind: browserfetch.ErrUnavailable, Host: "www.linkedin.com", Reason: "not reachable"})
		a := adapter(linkedin.FetchAuto, linkedin.MaxRequests)
		_, err := a.Fetch(context.Background(), requestVia(a, f, s, nil))
		if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked || e.Code != "http_429" {
			t.Errorf("error %v, want the plain 429", err)
		}
	})
	t.Run("no request left", func(t *testing.T) {
		s := plainSite().answer(jobURL("4495325425"), answer{status: 999})
		f := fake(t)
		// Two requests: one search, one job page; the job page's block has no budget to retry.
		a := adapter(linkedin.FetchAuto, 2)
		_, err := a.Fetch(context.Background(), requestVia(a, f, s, nil))
		if e := sources.Classify(err); e == nil || e.Kind != sources.KindBlocked || e.Code != "http_999" {
			t.Errorf("error %v, want the plain 999", err)
		}
		if len(s.requests()) != 2 || len(f.Requests()) != 0 {
			t.Errorf("%d plain requests, %d renders; want 2 and 0", len(s.requests()), len(f.Requests()))
		}
	})
}

func TestParseFetchMode(t *testing.T) {
	for in, want := range map[string]linkedin.FetchMode{"": linkedin.FetchAuto, "auto": linkedin.FetchAuto,
		" HTTP ": linkedin.FetchHTTP, "Browser": linkedin.FetchBrowser} {
		if got, err := linkedin.ParseFetchMode(in); err != nil || got != want {
			t.Errorf("ParseFetchMode(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := linkedin.ParseFetchMode("playwright"); err == nil {
		t.Error("an unknown mode is accepted")
	}
}
