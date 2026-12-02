-- Deterministic listings for test stacks (the browser tests of later slices). The test
-- environment never scrapes (Listings.SchedulerEnabled is false in config.test.yml); apply this
-- file with infra/homelab/test/seed-listings.sh after the stack is up. Idempotent: fixed ids,
-- ON CONFLICT DO NOTHING. Posting times are relative to now(), so the listings are always within
-- the default 72-hour window. Checked against the schema by the listings module's tests.
BEGIN;

INSERT INTO listings.source (key, interval_minutes, next_run_at, created_at, updated_at) VALUES
    ('remoteok', 30, now() + interval '1 day', now(), now()),
    ('remotive', 360, now() + interval '1 day', now(), now()),
    ('arbeitnow', 60, now() + interval '1 day', now(), now())
ON CONFLICT (key) DO NOTHING;

WITH clock AS (
    UPDATE listings.feed_clock SET value = value + 1 WHERE id = 1 RETURNING value
)
INSERT INTO listings.listing (id, title, company, title_key, company_key, city_key, origin_source, work_mode,
    location_text, cities, countries, remote_scope, seniority, employment_type, salary_min, salary_max,
    salary_currency, salary_period, salary_text, tech, required_languages, description, posted_at, posted_at_estimated,
    discovered_at, last_seen_at, seed, feed_seq)
SELECT v.id::uuid, v.title, v.company, v.title_key, v.company_key, v.city_key, v.origin, v.work_mode, v.location,
    v.cities::jsonb, v.countries::text[], v.scope::jsonb, v.seniority, v.employment, v.salary_min, v.salary_max,
    v.currency, v.period, v.salary_text, v.tech::text[], v.required_languages::text[], v.description, now() - v.age, false, now() - v.age,
    now(), false, (SELECT value FROM clock)
FROM (VALUES
    ('019ac000-0000-7000-8000-000000000001', 'Senior Go Engineer', 'Seed Acme', 'senior go engineer', 'seed acme', '',
     'remoteok', 'remote', 'Europe', '[]', '{}',
     '{"kind": "regions", "regions": ["EUROPE"], "text": "Europe"}', 'senior', 'full_time',
     6000000::bigint, 8000000::bigint, 'EUR', 'year', '€60k–80k', '{Go,PostgreSQL,Kubernetes}', '{en}',
     'We build backend services in Go on Kubernetes, with PostgreSQL.', interval '2 hours'),
    ('019ac000-0000-7000-8000-000000000002', 'Backend Developer (Go)', 'Seed Beta', 'backend developer go', 'seed beta', 'budapest',
     'arbeitnow', 'hybrid', 'Budapest, Hungary',
     '[{"name": "Budapest", "country": "HU", "point": {"lat": 47.4984, "lon": 19.0404}}]', '{HU}',
     '{"kind": "unknown"}', 'mid', 'full_time',
     80000000::bigint, 120000000::bigint, 'HUF', 'month', '800 000 – 1 200 000 Ft/hó', '{Go,Docker,AWS}', '{en,hu}',
     'Hybrid work in Budapest: Go, Docker and AWS.', interval '5 hours'),
    ('019ac000-0000-7000-8000-000000000003', 'Java Entwickler', 'Seed Gamma', 'java entwickler', 'seed gamma', 'vienna',
     'arbeitnow', 'onsite', 'Wien, Österreich',
     '[{"name": "Vienna", "country": "AT", "point": {"lat": 48.2085, "lon": 16.3721}}]', '{AT}',
     '{"kind": "unknown"}', 'senior', 'full_time',
     NULL, NULL, NULL, NULL, '', '{Java,Spring,Kafka}', '{de}',
     'Vor Ort in Wien: Java, Spring Boot und Kafka.', interval '10 hours'),
    ('019ac000-0000-7000-8000-000000000004', 'React Frontend Developer', 'Seed Delta', 'react frontend developer', 'seed delta', '',
     'remoteok', 'remote', 'USA only', '[]', '{US}',
     '{"kind": "countries", "countries": ["US"], "text": "USA only"}', 'unknown', 'contract',
     NULL, NULL, NULL, NULL, '', '{React,TypeScript}', '{en}',
     'Remote within the USA: React and TypeScript.', interval '20 hours'),
    ('019ac000-0000-7000-8000-000000000005', 'Full Stack Engineer', 'Seed Epsilon', 'full stack engineer', 'seed epsilon', '',
     'remotive', 'remote', 'Worldwide', '[]', '{}',
     '{"kind": "worldwide", "text": "Worldwide"}', 'junior', 'full_time',
     NULL, NULL, NULL, NULL, '', '{TypeScript,Node.js,Go}', '{en}',
     'Anywhere in the world: TypeScript, Node.js and some Go.', interval '30 hours'),
    ('019ac000-0000-7000-8000-000000000006', 'DevOps Engineer', 'Seed Zeta', 'devops engineer', 'seed zeta', 'eisenstadt',
     'arbeitnow', 'hybrid', 'Eisenstadt, Austria',
     '[{"name": "Eisenstadt", "country": "AT", "point": {"lat": 47.8456, "lon": 16.5233}}]', '{AT}',
     '{"kind": "unknown"}', 'lead', 'full_time',
     NULL, NULL, NULL, NULL, '', '{Terraform,Kubernetes,Azure}', '{de,en}',
     'Hybrid near Sopron: Terraform, Kubernetes and Azure.', interval '50 hours')
) AS v(id, title, company, title_key, company_key, city_key, origin, work_mode, location, cities, countries, scope,
       seniority, employment, salary_min, salary_max, currency, period, salary_text, tech, required_languages, description, age)
ON CONFLICT (id) DO NOTHING;

INSERT INTO listings.posting (id, listing_id, source_key, external_id, url, title, posted_at, first_seen_at, last_seen_at)
SELECT p.id::uuid, p.listing::uuid, p.source, p.external_id, p.url, l.title, l.posted_at, l.discovered_at, now()
FROM (VALUES
    ('019ac000-0000-7000-9000-000000000001', '019ac000-0000-7000-8000-000000000001', 'remoteok', 'seed-1', 'https://remoteok.com/remote-jobs/seed-1'),
    ('019ac000-0000-7000-9000-000000000007', '019ac000-0000-7000-8000-000000000001', 'remotive', 'seed-7', 'https://remotive.com/remote-jobs/software-dev/seed-7'),
    ('019ac000-0000-7000-9000-000000000002', '019ac000-0000-7000-8000-000000000002', 'arbeitnow', 'seed-2', 'https://www.arbeitnow.com/jobs/seed-2'),
    ('019ac000-0000-7000-9000-000000000003', '019ac000-0000-7000-8000-000000000003', 'arbeitnow', 'seed-3', 'https://www.arbeitnow.com/jobs/seed-3'),
    ('019ac000-0000-7000-9000-000000000004', '019ac000-0000-7000-8000-000000000004', 'remoteok', 'seed-4', 'https://remoteok.com/remote-jobs/seed-4'),
    ('019ac000-0000-7000-9000-000000000005', '019ac000-0000-7000-8000-000000000005', 'remotive', 'seed-5', 'https://remotive.com/remote-jobs/software-dev/seed-5'),
    ('019ac000-0000-7000-9000-000000000006', '019ac000-0000-7000-8000-000000000006', 'arbeitnow', 'seed-6', 'https://www.arbeitnow.com/jobs/seed-6')
) AS p(id, listing, source, external_id, url)
JOIN listings.listing l ON l.id = p.listing::uuid
ON CONFLICT DO NOTHING;

COMMIT;
