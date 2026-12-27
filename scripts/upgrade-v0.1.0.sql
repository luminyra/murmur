-- One-time upgrade from murmur v0.1.0. Stop every replica and back up first.
-- Run with psql -X -v ON_ERROR_STOP=1 on the service schema, then import the apps.
BEGIN;
-- Pin the service schema and use the same lock as cask's DB.Migrate.
SELECT set_config('search_path', quote_ident(current_schema()) || ', pg_temp', true);
SET LOCAL lock_timeout = '10s';
SELECT pg_advisory_xact_lock(-5764036340135294143);
LOCK TABLE cask_migrations IN EXCLUSIVE MODE;
DO $check$
BEGIN
    IF (SELECT count(*) FROM cask_migrations) <> 1 OR NOT EXISTS (
        SELECT FROM cask_migrations
        WHERE version = 1 AND name = '0001_init.sql' AND finished_at IS NOT NULL
          AND checksum = '01f205680415715f68dab29748fadb3233e6f907a2445685b7eb10ee182fae07'
    ) THEN
        RAISE EXCEPTION 'expected the completed murmur v0.1.0 schema';
    END IF;
END
$check$;

-- The apps of ward that murmur serves. What ward calls an app is asked of ward,
-- not kept here. settings is a JSON object of the app's rules: who writes the
-- subscriptions, the reactions, the kinds of report and the rate limits.
-- ward_key is one of the app's secret keys at ward, sealed with the key of
-- murmur's [secrets] and bound to the app, and ward_key_hint its end. revision
-- is that of settings_revision when the row was changed last, here and below.
CREATE TABLE apps (
	app_id        TEXT        COLLATE "C" PRIMARY KEY,
	enabled       BOOLEAN     NOT NULL,
	settings      JSONB       NOT NULL,
	ward_key      TEXT        NOT NULL DEFAULT '',
	ward_key_hint TEXT        NOT NULL DEFAULT '',
	revision      BIGINT      NOT NULL,
	created_at    TIMESTAMPTZ NOT NULL,
	updated_at    TIMESTAMPTZ NOT NULL
);

-- The murmur_sk_ keys of the apps' backends, of which only the SHA-256 is kept,
-- in hex, and the end, to tell them apart.
CREATE TABLE app_keys (
	id         TEXT        COLLATE "C" PRIMARY KEY,
	app_id     TEXT        COLLATE "C" NOT NULL REFERENCES apps (app_id) ON DELETE CASCADE,
	name       TEXT        NOT NULL,
	digest     TEXT        NOT NULL UNIQUE,
	hint       TEXT        NOT NULL,
	created_at TIMESTAMPTZ NOT NULL,
	created_by TEXT        NOT NULL DEFAULT ''
);

CREATE INDEX app_keys_app ON app_keys (app_id, created_at, id);

-- Where the events of an app go. settings is a JSON object of the names and
-- values that are no secret. secrets is one of those that are, sealed with the
-- key of murmur's [secrets] and bound to the app, the revision and settings, so
-- that it opens in no other row and beside no other settings. hints says of each
-- by name what may be shown of it, such as its end.
CREATE TABLE app_webhooks (
	app_id     TEXT        COLLATE "C" PRIMARY KEY REFERENCES apps (app_id) ON DELETE CASCADE,
	enabled    BOOLEAN     NOT NULL,
	settings   JSONB       NOT NULL,
	secrets    TEXT        NOT NULL DEFAULT '',
	hints      JSONB       NOT NULL DEFAULT '{}',
	revision   BIGINT      NOT NULL,
	updated_at TIMESTAMPTZ NOT NULL
);

-- The words that an app's texts are checked against, in the text format of comb,
-- and whether they are masked or refused. Without a row, all pass.
CREATE TABLE app_filters (
	app_id     TEXT        COLLATE "C" PRIMARY KEY REFERENCES apps (app_id) ON DELETE CASCADE,
	mode       TEXT        NOT NULL,
	words      TEXT        NOT NULL,
	revision   BIGINT      NOT NULL,
	updated_at TIMESTAMPTZ NOT NULL
);

-- One row, which every change of the four tables above counts up, so that the
-- replicas see that there is one. Its lock lets one change at a time happen.
CREATE TABLE settings_revision (
	id       BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
	revision BIGINT  NOT NULL
);

INSERT INTO settings_revision (revision) VALUES (1);

ALTER TABLE posts
    ADD COLUMN deleted_by TEXT NOT NULL DEFAULT '',
    ADD COLUMN delete_reason TEXT NOT NULL DEFAULT '',
    ADD COLUMN taken_down BOOLEAN NOT NULL DEFAULT false;

ALTER TABLE comments
    ADD COLUMN deleted_by TEXT NOT NULL DEFAULT '',
    ADD COLUMN delete_reason TEXT NOT NULL DEFAULT '',
    ADD COLUMN taken_down BOOLEAN NOT NULL DEFAULT false;

-- Only successful backend takedowns left an audit record in v0.1.0.
-- Other tombstones keep their deletion time and an unknown actor.
UPDATE posts p SET deleted_by = 'backend', delete_reason = a.reason, taken_down = true
FROM murmur_audit a
WHERE p.deleted_at IS NOT NULL AND p.app_id = a.stream AND p.id = a.resource_id
  AND a.action = 'post.delete' AND a.resource_type = 'post'
  AND a.actor_kind = 'service' AND a.actor_id = p.app_id AND a.outcome = 'success';

UPDATE comments c SET deleted_by = 'backend', delete_reason = a.reason, taken_down = true
FROM murmur_audit a
WHERE c.deleted_at IS NOT NULL AND c.app_id = a.stream AND c.id = a.resource_id
  AND a.action = 'comment.delete' AND a.resource_type = 'comment'
  AND a.actor_kind = 'service' AND a.actor_id = c.app_id AND a.outcome = 'success';

-- The old app rules could change at any time. Every existing reaction stays
-- private, including withdrawn ones. The old counters included private rows,
-- so the set of public counts starts empty. New writes specify privacy.
ALTER TABLE reactions ADD COLUMN private BOOLEAN NOT NULL DEFAULT true;
ALTER TABLE reactions ALTER COLUMN private DROP DEFAULT;
DROP INDEX reactions_users;
CREATE INDEX reactions_users ON reactions (app_id, post_id, reaction, created_at, user_id) WHERE active AND NOT private;
DELETE FROM reaction_counts;

-- comments_live_author below also serves the old index's lookups.
DROP INDEX comments_author;

-- The operators' lists: what is there, and, apart, what was deleted and what
-- was taken down, of an app or of one author. The posts that an author or an
-- audience has are in listings.
CREATE INDEX posts_live ON posts (app_id, created_at, id) WHERE deleted_at IS NULL;

CREATE INDEX posts_gone ON posts (app_id, taken_down, created_at, id) WHERE deleted_at IS NOT NULL;

CREATE INDEX posts_gone_author ON posts (app_id, author, taken_down, created_at, id) WHERE deleted_at IS NOT NULL;

CREATE INDEX comments_live ON comments (app_id, created_at, id) WHERE deleted_at IS NULL;

CREATE INDEX comments_live_author ON comments (app_id, author, created_at, id) WHERE deleted_at IS NULL;

CREATE INDEX comments_gone ON comments (app_id, taken_down, created_at, id) WHERE deleted_at IS NOT NULL;

CREATE INDEX comments_gone_author ON comments (app_id, author, taken_down, created_at, id) WHERE deleted_at IS NOT NULL;

-- How many posts and comments were made on each day of UTC, deleted since or
-- not. A day of an app is spread over 16 rows, by the connection that counts,
-- so that those who post at once do not wait for each other.
CREATE TABLE daily_counts (
	app_id   TEXT     COLLATE "C" NOT NULL,
	day      DATE     NOT NULL,
	slot     SMALLINT NOT NULL,
	posts    BIGINT   NOT NULL DEFAULT 0,
	comments BIGINT   NOT NULL DEFAULT 0,
	PRIMARY KEY (app_id, day, slot)
) WITH (fillfactor = 85);

-- Each surviving row counts once on its original UTC day, even if deleted.
-- Earlier cleanups left no evidence of rows removed from these two tables.
INSERT INTO daily_counts (app_id, day, slot, posts, comments)
SELECT app_id, (created_at AT TIME ZONE 'UTC')::date, pg_backend_pid() % 16,
       count(*) FILTER (WHERE post), count(*) FILTER (WHERE NOT post)
FROM (
    SELECT app_id, created_at, true AS post FROM posts
    UNION ALL
    SELECT app_id, created_at, false FROM comments
) made
GROUP BY 1, 2;

-- What was reported: a post (subject 1) or a comment (2), with the reports of
-- it that are open together, or were settled together. subject_id is the ID
-- of either. content is a copy, and visibility and audiences are those of the
-- post. report_count and kinds, the count of each, are moved with the
-- reports. Settled cases are kept for retention.reports.
CREATE TABLE report_cases (
	app_id        TEXT        COLLATE "C" NOT NULL,
	id            TEXT        COLLATE "C" NOT NULL,
	subject       SMALLINT    NOT NULL,
	subject_id    TEXT        COLLATE "C" NOT NULL,
	post_id       TEXT        COLLATE "C" NOT NULL,
	author        TEXT        COLLATE "C" NOT NULL,
	content       JSONB       NOT NULL,
	visibility    SMALLINT    NOT NULL,
	audiences     JSONB       NOT NULL DEFAULT '[]',
	made_at       TIMESTAMPTZ NOT NULL,
	report_count  BIGINT      NOT NULL DEFAULT 0,
	kinds         JSONB       NOT NULL DEFAULT '{}',
	first_at      TIMESTAMPTZ NOT NULL,
	last_at       TIMESTAMPTZ NOT NULL,
	settled_at    TIMESTAMPTZ,
	resolution    TEXT        NOT NULL DEFAULT '',
	settled_by    TEXT        NOT NULL DEFAULT '',
	settled_by_id TEXT        NOT NULL DEFAULT '',
	settle_reason TEXT        NOT NULL DEFAULT '',
	PRIMARY KEY (app_id, id)
) WITH (fillfactor = 85);

-- One case of a thing is open at a time.
CREATE UNIQUE INDEX report_cases_open_subject ON report_cases (app_id, subject_id) WHERE settled_at IS NULL;

CREATE INDEX report_cases_subject ON report_cases (app_id, subject_id);

CREATE INDEX report_cases_open ON report_cases (app_id, last_at, id) INCLUDE (report_count) WHERE settled_at IS NULL;

CREATE INDEX report_cases_settled ON report_cases (app_id, settled_at, id) WHERE settled_at IS NOT NULL;

CREATE INDEX report_cases_open_author ON report_cases (app_id, author, last_at, id) WHERE settled_at IS NULL;

CREATE INDEX report_cases_settled_author ON report_cases (app_id, author, settled_at, id) WHERE settled_at IS NOT NULL;

CREATE INDEX report_cases_old ON report_cases (settled_at) WHERE settled_at IS NOT NULL;

-- The reports, one of each user in a case. Of a user whom ward deleted, the
-- report stays without who made it and their note.
CREATE TABLE reports (
	app_id     TEXT        COLLATE "C" NOT NULL,
	id         TEXT        COLLATE "C" NOT NULL,
	case_id    TEXT        COLLATE "C" NOT NULL,
	reporter   TEXT        COLLATE "C" NOT NULL,
	kind       TEXT        NOT NULL,
	note       TEXT        NOT NULL DEFAULT '',
	created_at TIMESTAMPTZ NOT NULL,
	PRIMARY KEY (app_id, id)
);

CREATE UNIQUE INDEX reports_once ON reports (app_id, case_id, reporter) WHERE reporter <> '';

CREATE INDEX reports_case ON reports (app_id, case_id, created_at, id);

CREATE INDEX reports_reporter ON reports (app_id, reporter, created_at, id) WHERE reporter <> '';

-- What was taken down last.
CREATE INDEX murmur_audit_takedowns ON murmur_audit (stream, occurred_at, id) WHERE action IN ('post.delete', 'comment.delete');

-- Only record the new baseline if every statement above succeeded.
UPDATE cask_migrations
SET checksum = '226602693792a3000373d11d39b54eb3448cf45828a78788a495b41a45817cbc'
WHERE version = 1;
COMMIT;
