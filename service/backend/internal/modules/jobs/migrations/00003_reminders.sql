-- +goose Up

-- Deadline and follow-up reminders of job listings (D-30, D-31). The reminders land in the in-app
-- inbox: the shared base's notification tables (migration source `notifications`), written by the
-- base's Notify in the transaction that records the reminder here.

-- When the owner's reminders come. No row: the defaults (domain.DefaultReminderSettings).
CREATE TABLE jobs.reminder_settings (
    owner_id             uuid PRIMARY KEY,
    enabled              boolean NOT NULL,
    -- Days before a saved listing's deadline (0 = the day itself), largest first.
    deadline_days_before integer[] NOT NULL,
    -- Days after applying; NULL = no follow-up.
    follow_up_after_days integer,
    -- IANA zone in which "today" is counted.
    time_zone            text NOT NULL,
    created_at           timestamptz NOT NULL,
    updated_at           timestamptz NOT NULL
);

-- Every reminder created: at most one per listing, kind and due day (the idempotency key that
-- keeps a job running twice, or next to another instance, from repeating one).
CREATE TABLE jobs.reminder (
    id              uuid PRIMARY KEY,
    owner_id        uuid NOT NULL,
    listing_id      uuid NOT NULL REFERENCES jobs.listing (id),
    kind            text NOT NULL,
    -- The day the reminder is for, in the owner's zone (a calendar date).
    due_on          date NOT NULL,
    -- deadline: days left when it was created (0 = today); follow_up: days since applying.
    days            integer NOT NULL,
    deadline        date,
    applied_on      date,
    -- The inbox notification it created (the base's notification table; no foreign key across
    -- migration sources). NULL while unknown.
    notification_id uuid,
    created_at      timestamptz NOT NULL
);
CREATE UNIQUE INDEX reminder_once ON jobs.reminder (listing_id, kind, due_on);
CREATE INDEX reminder_owner_created ON jobs.reminder (owner_id, created_at DESC);

-- Kept, never deleted: the app role may read, insert and update, not delete.
REVOKE DELETE ON jobs.reminder_settings, jobs.reminder FROM app_runtime;

-- +goose Down
DROP TABLE jobs.reminder;
DROP TABLE jobs.reminder_settings;
