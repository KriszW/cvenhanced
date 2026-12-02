// Package sources is the adapter contract of the listings module: what a job board's adapter
// declares about itself (Info), what it gets for one run (Request: the search profile, the
// 72-hour cut-off and the polite HTTP client) and what it returns (Result: raw postings in one
// normalised shape). The intake pipeline does everything else: freshness, extraction, dedupe and
// storage.
//
// Adding a source is one folder, sources/<key>/, with the adapter, its testdata/ fixtures and a
// live test behind the `live` build tag, plus one line in sources/registry (see the module's
// README).
package sources

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
)

// RobotsPolicy says whether the polite client checks a source's robots.txt (D-24).
type RobotsPolicy int

const (
	// ObeyRobots requires every request to be allowed by the host's robots.txt for our user agent (or
	// for *). The default for HTML sources.
	ObeyRobots RobotsPolicy = iota
	// DocumentedAPI marks sources that publish an API or feed for this use; it is read under its terms
	// instead of its robots.txt (D-24).
	DocumentedAPI
	// NamedByUser applies when the user named the source explicitly although its terms forbid automated
	// access (LinkedIn, A-02, D-08); its own rate rules apply.
	NamedByUser
)

// Info is what an adapter declares about its source.
type Info struct {
	// Key is the stable id (lower case): remoteok, remotive, arbeitnow, nofluffjobs, ...
	Key string
	// Name is the source's own name, shown in the UI and credited (D-07).
	Name string
	// HomeURL is the link back to the source.
	HomeURL string
	// DefaultInterval is how often the source runs unless the user changes it (D-13: 30 min).
	DefaultInterval time.Duration
	// MinInterval is the shortest interval the source's terms allow (D-24); the user cannot go
	// below it, and the scheduler never does.
	MinInterval time.Duration
	// Attribution is what the source's terms ask for, shown with its listings.
	Attribution string
	// Robots is the robots.txt policy.
	Robots RobotsPolicy
	// UserAgent overrides the client's honest default user agent where a site needs another one
	// (D-08); empty keeps the default.
	UserAgent string
	// HostDelay overrides the client's minimum delay between two requests to one host.
	HostDelay time.Duration
}

// Adapter reads one source.
type Adapter interface {
	Info() Info
	// Fetch reads the source's current postings. It may return postings and an error together
	// (a later page failed): the run then keeps what it got. Errors are classified with
	// Temporary, Blocked and Failed (anything else counts as temporary).
	Fetch(ctx context.Context, req Request) (Result, error)
}

// Searcher is implemented by adapters that search with the search profile's terms and cap how
// many one run searches (their request budget): the Sources page says when a run leaves terms out.
type Searcher interface {
	SearchPlan(p Profile) SearchPlan
}

// Kinds of terms a source searches with (SearchPlan.Kind).
const (
	SearchRoles  = "role"
	SearchSkills = "skill"
	SearchTerms  = "term" // roles and skills together
)

// SearchPlan is how one run uses the profile: at most Cap terms of Kind, the first Searched of
// the Total it could search.
type SearchPlan struct {
	Kind     string
	Cap      int
	Searched int
	Total    int
}

// Plan is the plan of searching the first of total terms of kind, at most limit.
func Plan(kind string, limit, total int) SearchPlan {
	return SearchPlan{Kind: kind, Cap: limit, Searched: min(total, limit), Total: total}
}

// RolesOrSkills is what a source that searches by text uses: the profile's roles, or its skills
// when it has no role, with the kind.
func RolesOrSkills(p Profile) ([]string, string) {
	if len(p.Roles) == 0 {
		return p.Skills, SearchSkills
	}
	return p.Roles, SearchRoles
}

// Profile is the search profile (D-26): roles for sources that search by text, skills (canonical
// technology names) for sources organised by technology.
type Profile struct {
	Roles  []string
	Skills []string
}

// Request is one run's input.
type Request struct {
	Profile Profile
	// HomeCountry is where the user lives (alpha-2, D-10), for sources that filter by country.
	HomeCountry string
	// Cutoff: postings published before it are too old (72 hours before the run, D-19). Adapters
	// may stop paging once they pass it; the pipeline drops older postings anyway.
	Cutoff time.Time
	// HTTP is the polite client, scoped to this adapter (its robots policy, user agent, delay):
	// Get for plain HTTP, Browse for pages that need a real browser (the browserfetch sidecar,
	// D-25), both under the same robots.txt and per-host rules.
	HTTP *Client
	// Seen reports whether the source's posting with this external id is already stored, so an
	// adapter fetches detail pages only for postings not seen before. Use SeenBefore.
	Seen func(externalID string) bool
}

// SeenBefore reports whether the source's posting with this external id is already stored. An
// adapter returns such a posting with what its list gives (so the listing is marked seen; the
// pipeline never lets list fields replace richer stored ones) and reads detail pages only for
// postings not seen before.
func (r Request) SeenBefore(externalID string) bool { return r.Seen != nil && r.Seen(externalID) }

// RawPosting is one posting as the source gives it, in one normalised shape. Empty fields were
// not given.
type RawPosting struct {
	ExternalID string // unique per source
	URL        string
	Title      string
	Company    string
	PostedAt   *time.Time
	// Location as written, and what the source states in structured fields.
	LocationText string
	Cities       []string
	Countries    []string // names or alpha-2 codes
	// WorkMode when the source states it.
	WorkMode extract.WorkMode
	// RemoteText is the source's remote restriction ("Europe", "USA only", "UTC-2 to UTC+3").
	RemoteText      string
	Tags            []string
	Description     string
	DescriptionHTML bool
	SalaryText      string
	Salary          *extract.Salary
	Seniority       extract.Seniority
	EmploymentType  extract.EmploymentType
	// JSONLD is the page's schema.org JobPosting JSON-LD block, when the page has one.
	JSONLD []byte
}

// ParseFailure is a posting the adapter could not read; the run continues with the rest.
type ParseFailure struct {
	ExternalID string
	Reason     string
}

// Result is what one Fetch read.
type Result struct {
	Postings []RawPosting
	Failures []ParseFailure
}

// Kind classifies a fetch error.
type Kind string

// Error kinds.
const (
	// KindTemporary: try again at the next run (timeouts, 5xx, network).
	KindTemporary Kind = "temporary"
	// KindBlocked: the source refused us (403, 429, a captcha). The run is recorded as blocked
	// and the source backs off (D-08).
	KindBlocked Kind = "blocked"
	// KindFailed: the request cannot succeed as it is (404, robots.txt disallows, a body too
	// large, an answer the adapter cannot read at all).
	KindFailed Kind = "failed"
)

// Error is a classified fetch error. Code is a short stable code stored with the run
// ("http_429", "timeout", "robots_disallowed"), never a message with data in it.
type Error struct {
	Kind       Kind
	Code       string
	RetryAfter time.Duration
	Err        error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("%s: %s", e.Kind, e.Code)
	}
	return fmt.Sprintf("%s: %s: %v", e.Kind, e.Code, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

// Temporary classifies err as worth retrying at the next run.
func Temporary(code string, err error) *Error {
	return &Error{Kind: KindTemporary, Code: code, Err: err}
}

// Blocked classifies err as the source refusing us; retryAfter is what the source asked for (0:
// not said).
func Blocked(code string, retryAfter time.Duration, err error) *Error {
	return &Error{Kind: KindBlocked, Code: code, RetryAfter: retryAfter, Err: err}
}

// Failed classifies err as not worth retrying as it is.
func Failed(code string, err error) *Error {
	return &Error{Kind: KindFailed, Code: code, Err: err}
}

// Classify returns err as an *Error: classified errors as they are, deadlines as timeouts,
// network errors as temporary, anything else as a temporary "internal" error.
func Classify(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return Temporary("timeout", err)
	}
	if errors.Is(err, context.Canceled) {
		return Temporary("cancelled", err)
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return Temporary("timeout", err)
		}
		return Temporary("network", err)
	}
	return Temporary("internal", err)
}

// ErrNoBrowser is returned by Client.Browse when no browser fetcher is wired (D-25).
var ErrNoBrowser = errors.New("no browser fetcher configured")
