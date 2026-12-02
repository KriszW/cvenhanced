-- +goose Up

-- Job listings the owner saved (captured by the browser extension or added in the web app) and
-- their place in the application tracker. Text that is unknown is ''; dates that are unknown are
-- NULL. Lists are JSON arrays. The keys are derived from the addresses (domain.AddressKey) and
-- search_text from the title and company (textsearch.Fold), both written by the service.
CREATE TABLE jobs.listing (
    id               uuid PRIMARY KEY,
    owner_id         uuid NOT NULL,
    source           text NOT NULL,
    url              text NOT NULL DEFAULT '',
    canonical_url    text NOT NULL DEFAULT '',
    url_key          text,
    canonical_key    text,
    dedupe_key       text,
    title            text NOT NULL DEFAULT '',
    company          text NOT NULL DEFAULT '',
    location         text NOT NULL DEFAULT '',
    employment_type  text NOT NULL DEFAULT '',
    workplace_type   text NOT NULL DEFAULT '',
    salary_text      text NOT NULL DEFAULT '',
    description_text text NOT NULL DEFAULT '',
    requirements     jsonb NOT NULL DEFAULT '[]',
    nice_to_have     jsonb NOT NULL DEFAULT '[]',
    responsibilities jsonb NOT NULL DEFAULT '[]',
    benefits         jsonb NOT NULL DEFAULT '[]',
    extra_info       jsonb NOT NULL DEFAULT '[]',
    language         text NOT NULL DEFAULT '',
    posted_at        timestamptz,
    apply_url        text NOT NULL DEFAULT '',
    detection        text NOT NULL,
    confidence       double precision NOT NULL DEFAULT 0,
    captured_at      timestamptz NOT NULL,
    status           text NOT NULL DEFAULT 'saved',
    applied_at       timestamptz,
    notes            text NOT NULL DEFAULT '',
    deadline         date,
    edited_fields    text[] NOT NULL DEFAULT '{}',
    search_text      text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL
);

-- One listing per page and owner: the canonical address, else the address.
CREATE UNIQUE INDEX listing_owner_dedupe_key ON jobs.listing (owner_id, dedupe_key) WHERE dedupe_key IS NOT NULL;
CREATE INDEX listing_owner_url_key ON jobs.listing (owner_id, url_key) WHERE url_key IS NOT NULL;
CREATE INDEX listing_owner_canonical_key ON jobs.listing (owner_id, canonical_key) WHERE canonical_key IS NOT NULL;
-- Lists: newest first, with or without a status filter.
CREATE INDEX listing_owner_created ON jobs.listing (owner_id, created_at DESC, id DESC);
CREATE INDEX listing_owner_status_created ON jobs.listing (owner_id, status, created_at DESC, id DESC);

-- Every status change of a listing, kept forever (the first entry is the listing being saved).
CREATE TABLE jobs.listing_status_change (
    id          uuid PRIMARY KEY,
    listing_id  uuid NOT NULL REFERENCES jobs.listing (id),
    owner_id    uuid NOT NULL,
    from_status text,
    to_status   text NOT NULL,
    at          timestamptz NOT NULL,
    recorded_at timestamptz NOT NULL
);
CREATE INDEX listing_status_change_listing ON jobs.listing_status_change (listing_id, recorded_at, id);

-- Listings are retired (archived), never deleted, and their history is kept: the app role may
-- read, insert and update, not delete.
REVOKE DELETE ON jobs.listing, jobs.listing_status_change FROM app_runtime;

-- +goose Down
DROP TABLE jobs.listing_status_change;
DROP TABLE jobs.listing;
