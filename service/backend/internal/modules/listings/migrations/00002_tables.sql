-- +goose Up
-- The listings module's tables (D-04, D-19, D-20, D-26). New tables only (expand).

-- One row per registered adapter, inserted at startup when missing. The scheduler claims a due
-- source by taking its lease (FOR UPDATE SKIP LOCKED), so two runs never scrape one source at once.
CREATE TABLE listings.source (
    key              text PRIMARY KEY,
    enabled          boolean     NOT NULL DEFAULT true,
    interval_minutes integer     NOT NULL CHECK (interval_minutes > 0),
    next_run_at      timestamptz NOT NULL,
    run_requested_at timestamptz,
    lease_until      timestamptz,
    blocked_runs     integer     NOT NULL DEFAULT 0,
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL
);

-- One row per run of a source. Only an error code is stored, never a message with data in it.
CREATE TABLE listings.scrape_run (
    id               uuid PRIMARY KEY,
    source_key       text        NOT NULL REFERENCES listings.source (key),
    trigger          text        NOT NULL CHECK (trigger IN ('scheduled', 'manual')),
    started_at       timestamptz NOT NULL,
    finished_at      timestamptz,
    outcome          text CHECK (outcome IN ('ok', 'partial', 'failed', 'blocked')),
    fetched          integer     NOT NULL DEFAULT 0,
    kept             integer     NOT NULL DEFAULT 0,
    too_old          integer     NOT NULL DEFAULT 0,
    new_listings     integer     NOT NULL DEFAULT 0,
    updated_postings integer     NOT NULL DEFAULT 0,
    merged_postings  integer     NOT NULL DEFAULT 0,
    parse_failed     integer     NOT NULL DEFAULT 0,
    error_code       text,
    duration_ms      integer
);
CREATE INDEX scrape_run_by_source ON listings.scrape_run (source_key, started_at DESC, id DESC);

-- The search profile (D-26): one list of terms, each a role or a skill. The profile row exists
-- once the terms were seeded from config or saved by the user.
CREATE TABLE listings.search_profile (
    id         smallint PRIMARY KEY CHECK (id = 1),
    updated_at timestamptz NOT NULL
);
CREATE TABLE listings.search_term (
    position integer PRIMARY KEY,
    term     text NOT NULL CHECK (length(term) BETWEEN 1 AND 100),
    kind     text NOT NULL CHECK (kind IN ('role', 'skill'))
);
CREATE UNIQUE INDEX search_term_unique ON listings.search_term (lower(term));

-- The canonical job (D-20): one listing per job, whatever the number of sources showing it.
CREATE TABLE listings.listing (
    id                  uuid PRIMARY KEY,
    title               text        NOT NULL,
    company             text        NOT NULL,
    title_key           text        NOT NULL,
    company_key         text        NOT NULL,
    city_key            text        NOT NULL DEFAULT '',
    origin_source       text        NOT NULL REFERENCES listings.source (key),
    work_mode           text        NOT NULL CHECK (work_mode IN ('remote', 'hybrid', 'onsite', 'unknown')),
    location_text       text        NOT NULL DEFAULT '',
    -- [{"name": "Vienna", "country": "AT", "point": {"lat": 48.2, "lon": 16.37}}]
    cities              jsonb       NOT NULL DEFAULT '[]',
    countries           text[]      NOT NULL DEFAULT '{}',
    -- geo.Scope: {"kind": "regions", "regions": ["EU"], "countries": [], "timezone": {...}, "text": "EU only"}
    remote_scope        jsonb       NOT NULL DEFAULT '{"kind": "unknown"}',
    seniority           text        NOT NULL DEFAULT 'unknown'
        CHECK (seniority IN ('intern', 'junior', 'mid', 'senior', 'lead', 'unknown')),
    employment_type     text        NOT NULL DEFAULT 'unknown'
        CHECK (employment_type IN ('full_time', 'part_time', 'contract', 'b2b', 'internship', 'unknown')),
    -- Money in the currency's minor unit, never a float (general rules §5).
    salary_min          bigint,
    salary_max          bigint,
    salary_currency     text CHECK (salary_currency ~ '^[A-Z]{3}$'),
    salary_period       text CHECK (salary_period IN ('hour', 'day', 'month', 'year')),
    salary_text         text        NOT NULL DEFAULT '',
    tech                text[]      NOT NULL DEFAULT '{}',
    description         text        NOT NULL DEFAULT '',
    posted_at           timestamptz NOT NULL,
    posted_at_estimated boolean     NOT NULL DEFAULT false,
    discovered_at       timestamptz NOT NULL,
    last_seen_at        timestamptz NOT NULL,
    -- Discovered during its source's first successful run (A-09): stored, never notified.
    seed                boolean     NOT NULL DEFAULT false,
    -- The commit-ordered position in the alerts feed (listings.feed_clock); set in the
    -- transaction that discovers the listing.
    feed_seq            bigint,
    search              tsvector GENERATED ALWAYS AS
        (to_tsvector('simple'::regconfig, title || ' ' || company || ' ' || description)) STORED
);
CREATE INDEX listing_by_posted ON listings.listing (posted_at DESC, id DESC);
CREATE INDEX listing_by_discovered ON listings.listing (discovered_at);
CREATE INDEX listing_by_work_mode ON listings.listing (work_mode, posted_at DESC);
CREATE INDEX listing_tech ON listings.listing USING gin (tech);
CREATE INDEX listing_countries ON listings.listing USING gin (countries);
CREATE INDEX listing_search ON listings.listing USING gin (search);
CREATE INDEX listing_dedupe ON listings.listing (company_key, title_key, discovered_at DESC);
CREATE INDEX listing_feed ON listings.listing (feed_seq, id) WHERE feed_seq IS NOT NULL;

-- One row per occurrence of a job on a source.
CREATE TABLE listings.posting (
    id            uuid PRIMARY KEY,
    listing_id    uuid        NOT NULL REFERENCES listings.listing (id),
    source_key    text        NOT NULL REFERENCES listings.source (key),
    external_id   text        NOT NULL,
    url           text        NOT NULL,
    title         text        NOT NULL,
    posted_at     timestamptz,
    first_seen_at timestamptz NOT NULL,
    last_seen_at  timestamptz NOT NULL,
    CONSTRAINT posting_external_id UNIQUE (source_key, external_id)
);
CREATE INDEX posting_by_listing ON listings.posting (listing_id);
CREATE INDEX posting_by_source_seen ON listings.posting (source_key, last_seen_at DESC);

-- The feed's commit-ordered counter: an intake transaction that discovered listings takes the
-- next value as its last statement and holds the row lock until it commits, so feed_seq values
-- become visible in commit order and a reader never skips one.
CREATE TABLE listings.feed_clock (
    id    smallint PRIMARY KEY CHECK (id = 1),
    value bigint   NOT NULL
);
INSERT INTO listings.feed_clock (id, value) VALUES (1, 0);

-- +goose Down
DROP TABLE listings.feed_clock;
DROP TABLE listings.posting;
DROP TABLE listings.listing;
DROP TABLE listings.search_term;
DROP TABLE listings.search_profile;
DROP TABLE listings.scrape_run;
DROP TABLE listings.source;
