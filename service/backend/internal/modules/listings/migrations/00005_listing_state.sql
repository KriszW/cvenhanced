-- +goose Up
-- The user's own marks on listings (A-18 item 1, D-29): saved, applied or dismissed with a note,
-- and whether the user has seen the listing. One row per user and listing, made on the first mark.
-- A new table only (expand).
CREATE TABLE listings.listing_state (
    user_id      text        NOT NULL,
    listing_id   uuid        NOT NULL REFERENCES listings.listing (id),
    state        text        NOT NULL DEFAULT 'none' CHECK (state IN ('none', 'saved', 'applied', 'dismissed')),
    note         text        NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    state_set_at timestamptz,
    seen_at      timestamptz,
    PRIMARY KEY (user_id, listing_id)
);

-- +goose Down
DROP TABLE listings.listing_state;
