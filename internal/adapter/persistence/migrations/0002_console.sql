-- What the operators' console reads, and reports. The statements are quick
-- but for the indexes, the first counts and the tombstones, which read the
-- tables of posts and comments once.

-- Who deleted a post or a comment, author, post_author, backend, operator or
-- user_deleted, and why, for whoever took it down. Empty of one that is not
-- deleted, and of one deleted before this was kept. taken_down is that it was
-- the backend or an operator.
ALTER TABLE posts
	ADD COLUMN deleted_by    TEXT    NOT NULL DEFAULT '',
	ADD COLUMN delete_reason TEXT    NOT NULL DEFAULT '',
	ADD COLUMN taken_down    BOOLEAN NOT NULL DEFAULT false;

ALTER TABLE comments
	ADD COLUMN deleted_by    TEXT    NOT NULL DEFAULT '',
	ADD COLUMN delete_reason TEXT    NOT NULL DEFAULT '',
	ADD COLUMN taken_down    BOOLEAN NOT NULL DEFAULT false;

-- What the backends took down is known from the audit log.
UPDATE posts p SET deleted_by = 'backend', delete_reason = a.reason, taken_down = true FROM murmur_audit a
	WHERE p.deleted_at IS NOT NULL AND a.action = 'post.delete' AND a.stream COLLATE "C" = p.app_id AND a.resource_id COLLATE "C" = p.id;

UPDATE comments c SET deleted_by = 'backend', delete_reason = a.reason, taken_down = true FROM murmur_audit a
	WHERE c.deleted_at IS NOT NULL AND a.action = 'comment.delete' AND a.stream COLLATE "C" = c.app_id AND a.resource_id COLLATE "C" = c.id;

-- The console's lists: what is there, and, apart, what was deleted and what
-- was taken down, of an app or of one author. The posts that an author or an
-- audience has are in listings.
CREATE INDEX posts_live ON posts (app_id, created_at, id) WHERE deleted_at IS NULL;

CREATE INDEX posts_gone ON posts (app_id, taken_down, created_at, id) WHERE deleted_at IS NOT NULL;

CREATE INDEX posts_gone_author ON posts (app_id, author, taken_down, created_at, id) WHERE deleted_at IS NOT NULL;

CREATE INDEX comments_live ON comments (app_id, created_at, id) WHERE deleted_at IS NULL;

CREATE INDEX comments_live_author ON comments (app_id, author, created_at, id) WHERE deleted_at IS NULL;

CREATE INDEX comments_gone ON comments (app_id, taken_down, created_at, id) WHERE deleted_at IS NOT NULL;

CREATE INDEX comments_gone_author ON comments (app_id, author, taken_down, created_at, id) WHERE deleted_at IS NOT NULL;

-- comments_live_author does what it did.
DROP INDEX comments_author;

-- What was taken down last.
CREATE INDEX murmur_audit_takedowns ON murmur_audit (stream, occurred_at, id) WHERE action IN ('post.delete', 'comment.delete');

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

-- The days before this start with what is still known of them.
INSERT INTO daily_counts (app_id, day, slot, posts, comments)
	SELECT app_id, (created_at AT TIME ZONE 'UTC')::date, 0, sum(post), sum(1 - post) FROM (
		SELECT app_id, created_at, 1 AS post FROM posts WHERE created_at > now() - interval '31 days'
		UNION ALL SELECT app_id, created_at, 0 FROM comments WHERE created_at > now() - interval '31 days'
	) made GROUP BY 1, 2;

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
