-- What was taken down of a post (subject 1) or a comment (2), whose ID is id,
-- in an app that takes reports, with a copy, and the appeal of its author,
-- once appealed_at is set. settled_at is when an operator answered it. One
-- that does not wait is kept for retention.reports.
CREATE TABLE takedowns (
	app_id      TEXT        COLLATE "C" NOT NULL,
	id          TEXT        COLLATE "C" NOT NULL,
	subject     SMALLINT    NOT NULL,
	post_id     TEXT        COLLATE "C" NOT NULL,
	author      TEXT        COLLATE "C" NOT NULL,
	content     JSONB       NOT NULL,
	visibility  SMALLINT    NOT NULL,
	audiences   JSONB       NOT NULL DEFAULT '[]',
	made_at     TIMESTAMPTZ NOT NULL,
	taken_at    TIMESTAMPTZ NOT NULL,
	taken_by    TEXT        NOT NULL,
	taken_by_id TEXT        NOT NULL,
	reason      TEXT        NOT NULL,
	appeal      TEXT        NOT NULL DEFAULT '',
	appealed_at TIMESTAMPTZ,
	settled_at  TIMESTAMPTZ,
	settled_by  TEXT        NOT NULL DEFAULT '',
	granted     BOOLEAN     NOT NULL DEFAULT false,
	reply       TEXT        NOT NULL DEFAULT '',
	PRIMARY KEY (app_id, id)
);

CREATE INDEX takedowns_author ON takedowns (app_id, author, taken_at, id);

CREATE INDEX takedowns_waiting ON takedowns (app_id, appealed_at, id) WHERE appealed_at IS NOT NULL AND settled_at IS NULL;

CREATE INDEX takedowns_settled ON takedowns (app_id, settled_at, id) WHERE settled_at IS NOT NULL;

CREATE INDEX takedowns_done ON takedowns ((GREATEST(taken_at, settled_at))) WHERE appealed_at IS NULL OR settled_at IS NOT NULL;
