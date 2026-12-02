package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ListingFields are a listing's extracted metadata, as the intake writes them.
type ListingFields struct {
	Title             string
	Company           string
	TitleKey          string
	CompanyKey        string
	CityKey           string
	WorkMode          extract.WorkMode
	LocationText      string
	Cities            []extract.Place
	Countries         []string
	RemoteScope       geo.Scope
	Seniority         extract.Seniority
	EmploymentType    extract.EmploymentType
	Salary            *extract.Salary
	SalaryText        string
	Tech              []string
	RequiredLanguages []string
	Description       string
	PostedAt          time.Time
	PostedAtEstimated bool
}

type columns struct {
	cities, scope                      []byte
	salaryMin, salaryMax               *int64
	salaryCurrency, salaryPeriod       *string
	countries, tech, requiredLanguages []string
	workMode, seniority, employment    string
}

func (f ListingFields) columns() (columns, error) {
	var c columns
	var err error
	cities := f.Cities
	if cities == nil {
		cities = []extract.Place{}
	}
	if c.cities, err = json.Marshal(cities); err != nil {
		return c, err
	}
	if c.scope, err = json.Marshal(f.RemoteScope.Normalized()); err != nil {
		return c, err
	}
	if f.Salary != nil {
		c.salaryMin, c.salaryMax = f.Salary.Min, f.Salary.Max
		c.salaryCurrency, c.salaryPeriod = &f.Salary.Currency, &f.Salary.Period
	}
	c.countries, c.tech, c.requiredLanguages = nonNil(f.Countries), nonNil(f.Tech), nonNil(f.RequiredLanguages)
	c.workMode, c.seniority, c.employment = string(f.WorkMode), string(f.Seniority), string(f.EmploymentType)
	if c.workMode == "" {
		c.workMode = string(extract.WorkModeUnknown)
	}
	if c.seniority == "" {
		c.seniority = string(extract.SeniorityUnknown)
	}
	if c.employment == "" {
		c.employment = string(extract.EmploymentUnknown)
	}
	return c, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// InsertListing stores a new listing discovered now.
func InsertListing(ctx context.Context, tx pgx.Tx, id uuid.UUID, origin string, f ListingFields, now time.Time, seed bool) error {
	c, err := f.columns()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO listings.listing (id, title, company, title_key, company_key, city_key, origin_source,
		work_mode, location_text, cities, countries, remote_scope, seniority, employment_type, salary_min, salary_max,
		salary_currency, salary_period, salary_text, tech, required_languages, description, posted_at, posted_at_estimated,
		discovered_at, last_seen_at, seed)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $25, $26)`,
		id, f.Title, f.Company, f.TitleKey, f.CompanyKey, f.CityKey, origin, c.workMode, f.LocationText, c.cities, c.countries,
		c.scope, c.seniority, c.employment, c.salaryMin, c.salaryMax, c.salaryCurrency, c.salaryPeriod, f.SalaryText, c.tech,
		c.requiredLanguages, f.Description, utc(f.PostedAt), f.PostedAtEstimated, utc(now), seed)
	if err != nil {
		return fmt.Errorf("insert listing: %w", err)
	}
	return nil
}

// UpdateListing stores a listing's metadata (intake.Improve decides it) and marks it seen now.
// The dedupe keys, the discovery time and the seed flag stay. A trimmed listing (TrimDescriptions)
// that gets a description again is no longer trimmed.
func UpdateListing(ctx context.Context, tx pgx.Tx, id uuid.UUID, f ListingFields, now time.Time) error {
	c, err := f.columns()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE listings.listing SET title = $2, company = $3, work_mode = $4, location_text = $5,
		cities = $6, countries = $7, remote_scope = $8, seniority = $9, employment_type = $10, salary_min = $11,
		salary_max = $12, salary_currency = $13, salary_period = $14, salary_text = $15, tech = $16, required_languages = $17,
		description = $18, description_trimmed = description_trimmed AND $18 = '',
		posted_at = $19, posted_at_estimated = $20, last_seen_at = GREATEST(last_seen_at, $21)
		WHERE id = $1`,
		id, f.Title, f.Company, c.workMode, f.LocationText, c.cities, c.countries, c.scope, c.seniority, c.employment,
		c.salaryMin, c.salaryMax, c.salaryCurrency, c.salaryPeriod, f.SalaryText, c.tech, c.requiredLanguages, f.Description,
		utc(f.PostedAt), f.PostedAtEstimated, utc(now))
	if err != nil {
		return fmt.Errorf("update listing: %w", err)
	}
	return nil
}

// LockListing reads a listing's fields and origin source and locks its row for the transaction,
// so two runs that improve one listing at once do not lose each other's values.
func LockListing(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ListingFields, string, error) {
	var origin string
	if err := tx.QueryRow(ctx, `SELECT origin_source FROM listings.listing WHERE id = $1 FOR UPDATE`, id).Scan(&origin); err != nil {
		return ListingFields{}, "", fmt.Errorf("lock listing: %w", notFound(err))
	}
	l, err := GetListing(ctx, tx, id, "")
	if err != nil {
		return ListingFields{}, "", err
	}
	return l.ListingFields, origin, nil
}

// LockDedupeKey serialises the intake of one company and title across transactions until the
// transaction ends, so two runs that find the same job at once make one listing.
func LockDedupeKey(ctx context.Context, tx pgx.Tx, companyKey, titleKey string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('listings.dedupe:' || $1 || '|' || $2, 0))`,
		companyKey, titleKey)
	return err
}

// FindDuplicate finds a listing of the same normalised company and title discovered since then
// (D-20); for a job that is not remote the city must match too.
func FindDuplicate(ctx context.Context, tx pgx.Tx, companyKey, titleKey, cityKey string, remote bool, since time.Time) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM listings.listing WHERE company_key = $1 AND title_key = $2
		AND discovered_at >= $3 AND ($4 OR city_key = $5)
		ORDER BY discovered_at, id LIMIT 1`, companyKey, titleKey, utc(since), remote, cityKey).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, false, nil
		}
		return uuid.Nil, false, err
	}
	return id, true, nil
}

// ExistingPosting is a posting already stored for a source and external id.
type ExistingPosting struct {
	ID        uuid.UUID
	ListingID uuid.UUID
}

// FindPosting finds the source's posting with the external id.
func FindPosting(ctx context.Context, tx pgx.Tx, source, externalID string) (*ExistingPosting, error) {
	var p ExistingPosting
	err := tx.QueryRow(ctx, `SELECT id, listing_id FROM listings.posting WHERE source_key = $1 AND external_id = $2`,
		source, externalID).Scan(&p.ID, &p.ListingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &p, nil
}

// NewPosting is a posting to insert.
type NewPosting struct {
	ID         uuid.UUID
	ListingID  uuid.UUID
	Source     string
	ExternalID string
	URL        string
	Title      string
	PostedAt   *time.Time
}

// InsertPosting stores a posting first seen now.
func InsertPosting(ctx context.Context, tx pgx.Tx, p NewPosting, now time.Time) error {
	var posted *time.Time
	if p.PostedAt != nil {
		t := utc(*p.PostedAt)
		posted = &t
	}
	_, err := tx.Exec(ctx, `INSERT INTO listings.posting (id, listing_id, source_key, external_id, url, title, posted_at,
		first_seen_at, last_seen_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)`,
		p.ID, p.ListingID, p.Source, p.ExternalID, p.URL, p.Title, posted, utc(now))
	if err != nil {
		return fmt.Errorf("insert posting: %w", err)
	}
	return nil
}

// UpdatePosting refreshes a posting seen again now; an empty title or a missing date keeps the
// stored one.
func UpdatePosting(ctx context.Context, tx pgx.Tx, id uuid.UUID, url, title string, postedAt *time.Time, now time.Time) error {
	var posted *time.Time
	if postedAt != nil {
		t := utc(*postedAt)
		posted = &t
	}
	_, err := tx.Exec(ctx, `UPDATE listings.posting SET url = $2, title = COALESCE(NULLIF($3, ''), title),
		posted_at = COALESCE($4, posted_at), last_seen_at = GREATEST(last_seen_at, $5) WHERE id = $1`, id, url, title, posted, utc(now))
	return err
}

// AssignFeedSeq gives the listings discovered in this transaction the next value of the feed
// clock. Call it as the transaction's last statement: the clock's row lock is held until commit,
// so the values become visible in commit order (the feed contract never skips a listing).
func AssignFeedSeq(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	var seq int64
	if err := tx.QueryRow(ctx, `UPDATE listings.feed_clock SET value = value + 1 WHERE id = 1 RETURNING value`).Scan(&seq); err != nil {
		return fmt.Errorf("feed clock: %w", err)
	}
	_, err := tx.Exec(ctx, `UPDATE listings.listing SET feed_seq = $1 WHERE id = ANY($2)`, seq, ids)
	return err
}

// PostingRef is a listing's occurrence on a source.
type PostingRef struct {
	Source string `json:"source"`
	URL    string `json:"url"`
}

// Listing is a stored listing as the queries read it.
type Listing struct {
	ID uuid.UUID
	ListingFields
	DiscoveredAt time.Time
	Seed         bool
	FeedSeq      *int64
	Postings     []PostingRef
	// Mark is the reading user's own mark on the listing (zero for nobody).
	Mark Mark
}

// Mark is a user's own state of a listing (listing_state): the state with its note and time, and
// whether the user has seen the listing.
type Mark struct {
	State string // none, saved, applied, dismissed
	Note  string
	SetAt *time.Time
	Seen  bool
}

// The listing states (listing_state.state).
const (
	StateNone      = "none"
	StateSaved     = "saved"
	StateApplied   = "applied"
	StateDismissed = "dismissed"
)

const listingColumns = `l.id, l.title, l.company, l.title_key, l.company_key, l.city_key, l.work_mode, l.location_text,
	l.cities, l.countries, l.remote_scope, l.seniority, l.employment_type, l.salary_min, l.salary_max, l.salary_currency,
	l.salary_period, l.salary_text, l.tech, l.required_languages, %s, l.posted_at, l.posted_at_estimated, l.discovered_at, l.seed, l.feed_seq,
	COALESCE((SELECT jsonb_agg(jsonb_build_object('source', p.source_key, 'url', p.url) ORDER BY p.first_seen_at, p.id)
		FROM listings.posting p WHERE p.listing_id = l.id), '[]'::jsonb),
	COALESCE(s.state, 'none'), COALESCE(s.note, ''), s.state_set_at, s.seen_at IS NOT NULL`

// selectListing is the column list; withDescription chooses whether the (long) description is read.
func selectListing(withDescription bool) string {
	desc := "''"
	if withDescription {
		desc = "l.description"
	}
	return fmt.Sprintf(listingColumns, desc)
}

// fromListing is the FROM clause of the column list: the listing with the user's mark, the user's id
// in parameter n ("" reads no mark).
func fromListing(n int) string {
	return fmt.Sprintf(`listings.listing l LEFT JOIN listings.listing_state s ON s.listing_id = l.id AND s.user_id = $%d`, n)
}

func scanListing(row pgx.Row) (Listing, error) {
	var l Listing
	var cities, scope, postings []byte
	var workMode, seniority, employment string
	var salaryMin, salaryMax *int64
	var currency, period *string
	f := &l.ListingFields
	if err := row.Scan(&l.ID, &f.Title, &f.Company, &f.TitleKey, &f.CompanyKey, &f.CityKey, &workMode, &f.LocationText,
		&cities, &f.Countries, &scope, &seniority, &employment, &salaryMin, &salaryMax, &currency, &period, &f.SalaryText,
		&f.Tech, &f.RequiredLanguages, &f.Description, &f.PostedAt, &f.PostedAtEstimated, &l.DiscoveredAt, &l.Seed, &l.FeedSeq, &postings,
		&l.Mark.State, &l.Mark.Note, &l.Mark.SetAt, &l.Mark.Seen); err != nil {
		return l, notFound(err)
	}
	f.WorkMode = extract.ParseWorkMode(workMode)
	f.Seniority = extract.ParseSeniority(seniority)
	f.EmploymentType = extract.ParseEmploymentType(employment)
	if currency != nil && period != nil {
		f.Salary = &extract.Salary{Min: salaryMin, Max: salaryMax, Currency: *currency, Period: *period}
	}
	if err := json.Unmarshal(cities, &f.Cities); err != nil {
		return l, fmt.Errorf("listing %s cities: %w", l.ID, err)
	}
	if err := json.Unmarshal(scope, &f.RemoteScope); err != nil {
		return l, fmt.Errorf("listing %s remote scope: %w", l.ID, err)
	}
	if err := json.Unmarshal(postings, &l.Postings); err != nil {
		return l, fmt.Errorf("listing %s postings: %w", l.ID, err)
	}
	return l, nil
}

func collectListings(rows pgx.Rows, err error) ([]Listing, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Listing
	for rows.Next() {
		l, err := scanListing(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ListFilter narrows the listing list. Empty fields do not filter.
type ListFilter struct {
	Q                string
	Source           string
	WorkMode         string
	Seniority        string
	Country          string
	Tech             []string // any of
	AllowedLanguages []string // every required language of the listing must be in this set (empty required passes)
	Since            time.Time
	// User is whose marks the listings carry and the state filters read.
	User string
	// States: only listings the user marked with any of these; empty: every state but dismissed.
	States []string
	// Unseen: true only listings the user has not seen, false only those seen; nil both.
	Unseen *bool
}

// ListingKey is a listing's place in the list (newest posting first).
type ListingKey struct {
	PostedAt time.Time
	ID       uuid.UUID
}

// ListListings returns up to limit listings posted since the filter's time, newest first (posting
// time, then id), after the key. Descriptions are not read.
func ListListings(ctx context.Context, db DB, f ListFilter, after *ListingKey, limit int) ([]Listing, error) {
	where := []string{"l.posted_at >= $1"}
	args := []any{utc(f.Since), f.User}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(args))))
	}
	if f.Q != "" {
		add("l.search @@ websearch_to_tsquery('simple', ?)", f.Q)
	}
	if f.Source != "" {
		add("EXISTS (SELECT FROM listings.posting ps WHERE ps.listing_id = l.id AND ps.source_key = ?)", f.Source)
	}
	if f.WorkMode != "" {
		add("l.work_mode = ?", f.WorkMode)
	}
	if f.Seniority != "" {
		add("l.seniority = ?", f.Seniority)
	}
	if f.Country != "" {
		add("l.countries @> ARRAY[?::text]", f.Country)
	}
	if len(f.Tech) > 0 {
		add("l.tech && ?::text[]", f.Tech)
	}
	if len(f.AllowedLanguages) > 0 {
		add("l.required_languages <@ ?::text[]", f.AllowedLanguages)
	}
	if len(f.States) > 0 {
		add("COALESCE(s.state, 'none') = ANY(?::text[])", f.States)
	} else {
		where = append(where, "COALESCE(s.state, 'none') <> 'dismissed'")
	}
	if f.Unseen != nil {
		if *f.Unseen {
			where = append(where, "s.seen_at IS NULL")
		} else {
			where = append(where, "s.seen_at IS NOT NULL")
		}
	}
	if after != nil {
		args = append(args, utc(after.PostedAt), after.ID)
		where = append(where, fmt.Sprintf("(l.posted_at, l.id) < ($%d, $%d)", len(args)-1, len(args)))
	}
	args = append(args, limit)
	sql := `SELECT ` + selectListing(false) + ` FROM ` + fromListing(2) + ` WHERE ` + strings.Join(where, " AND ") +
		fmt.Sprintf(` ORDER BY l.posted_at DESC, l.id DESC LIMIT $%d`, len(args))
	return collectListings(db.Query(ctx, sql, args...))
}

// GetListing reads one listing with its description and the user's mark ("" for none).
func GetListing(ctx context.Context, db DB, id uuid.UUID, user string) (Listing, error) {
	return scanListing(db.QueryRow(ctx, `SELECT `+selectListing(true)+` FROM `+fromListing(2)+` WHERE l.id = $1`, id, user))
}

// Facet is a technology and the number of listings that name it.
type Facet struct {
	Name  string
	Count int
}

// TechFacets counts the technologies of the listings posted since then, most frequent first.
func TechFacets(ctx context.Context, db DB, since time.Time) ([]Facet, error) {
	rows, err := db.Query(ctx, `SELECT t, count(*) FROM listings.listing l, unnest(l.tech) AS t
		WHERE l.posted_at >= $1 GROUP BY t ORDER BY count(*) DESC, t`, utc(since))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Facet, error) {
		var f Facet
		err := row.Scan(&f.Name, &f.Count)
		return f, err
	})
}

// FeedKey is a listing's place in the alerts feed.
type FeedKey struct {
	Seq int64
	ID  uuid.UUID
}

// FeedAfter returns up to limit listings with a feed position after the key, oldest first.
func FeedAfter(ctx context.Context, db DB, after FeedKey, limit int) ([]Listing, error) {
	return collectListings(db.Query(ctx, `SELECT `+selectListing(false)+` FROM `+fromListing(4)+`
		WHERE l.feed_seq IS NOT NULL AND (l.feed_seq, l.id) > ($1, $2)
		ORDER BY l.feed_seq, l.id LIMIT $3`, after.Seq, after.ID, limit, ""))
}
