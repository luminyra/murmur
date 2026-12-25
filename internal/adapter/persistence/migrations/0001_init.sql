-- murmur's tables. Everything belongs to an app of ward, whose ID leads every
-- key and every index that serves a list, so that no statement about one app
-- reads a row of another. IDs compare by byte (COLLATE "C"): an index serves
-- a join only between columns of one collation, and pages are ordered by
-- them.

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

-- comment_count is moved by the statements that add and remove comments, and
-- is in no index, so that its updates stay on the page. A deleted post keeps
-- no content, but its request, so that a late retry finds it, until
-- retention.deleted; swept says that nothing of its comments and reactions is
-- left. audience_keys are the keys of its audiences, in the order of
-- audiences, their names.
CREATE TABLE posts (
	app_id        TEXT        COLLATE "C" NOT NULL,
	id            TEXT        COLLATE "C" NOT NULL,
	author        TEXT        COLLATE "C" NOT NULL,
	by_backend    BOOLEAN     NOT NULL,
	request_id    TEXT        COLLATE "C" NOT NULL,
	text          TEXT        NOT NULL,
	attachments   JSONB       NOT NULL DEFAULT '[]',
	tags          JSONB       NOT NULL DEFAULT '[]',
	place         TEXT        NOT NULL DEFAULT '',
	refs          JSONB       NOT NULL DEFAULT '[]',
	attributes    JSONB       NOT NULL DEFAULT '{}',
	visibility    SMALLINT    NOT NULL,
	audiences     JSONB       NOT NULL DEFAULT '[]',
	audience_keys BIGINT[]    NOT NULL DEFAULT '{}',
	comment_count BIGINT      NOT NULL DEFAULT 0 CHECK (comment_count >= 0),
	created_at    TIMESTAMPTZ NOT NULL,
	deleted_at    TIMESTAMPTZ,
	swept         BOOLEAN     NOT NULL DEFAULT false,
	-- Who deleted it, author, backend, operator or user_deleted, and why, for
	-- whoever took it down. taken_down is that it was the backend or an operator.
	deleted_by    TEXT    NOT NULL DEFAULT '',
	delete_reason TEXT    NOT NULL DEFAULT '',
	taken_down    BOOLEAN NOT NULL DEFAULT false,
	PRIMARY KEY (app_id, id),
	UNIQUE (app_id, author, by_backend, request_id)
) WITH (fillfactor = 85);

CREATE INDEX posts_leftovers ON posts (deleted_at) WHERE deleted_at IS NOT NULL AND NOT swept;

CREATE INDEX posts_tombstones ON posts (deleted_at) WHERE swept;

-- Where each post that is not deleted is listed: once in each of its scopes,
-- which are its author ('u:' and their ID), everyone ('*') or its audiences
-- ('a:' and the key), and in each of them once under the empty tag, for the
-- lists of any tag, and once under each of its tags. So every list is the
-- newest of one range of the primary key, or of several that it merges.
CREATE TABLE listings (
	app_id        TEXT        COLLATE "C" NOT NULL,
	scope         TEXT        COLLATE "C" NOT NULL,
	tag           TEXT        COLLATE "C" NOT NULL,
	created_at    TIMESTAMPTZ NOT NULL,
	post_id       TEXT        COLLATE "C" NOT NULL,
	author        TEXT        COLLATE "C" NOT NULL,
	visibility    SMALLINT    NOT NULL,
	audience_keys BIGINT[]    NOT NULL DEFAULT '{}',
	PRIMARY KEY (app_id, scope, tag, created_at, post_id)
);

CREATE INDEX listings_post ON listings (app_id, post_id);

-- reply_count is moved as comment_count is. A deleted comment keeps no text,
-- but its request, as a post does.
CREATE TABLE comments (
	app_id          TEXT        COLLATE "C" NOT NULL,
	id              TEXT        COLLATE "C" NOT NULL,
	post_id         TEXT        COLLATE "C" NOT NULL,
	post_author     TEXT        COLLATE "C" NOT NULL,
	author          TEXT        COLLATE "C" NOT NULL,
	by_backend      BOOLEAN     NOT NULL,
	request_id      TEXT        COLLATE "C" NOT NULL,
	text            TEXT        NOT NULL,
	reply_to        TEXT        COLLATE "C" NOT NULL DEFAULT '',
	reply_to_author TEXT        COLLATE "C" NOT NULL DEFAULT '',
	reply_count     BIGINT      NOT NULL DEFAULT 0 CHECK (reply_count >= 0),
	created_at      TIMESTAMPTZ NOT NULL,
	deleted_at      TIMESTAMPTZ,
	-- Who deleted it, author, post_author, backend, operator or user_deleted, and why, for
	-- whoever took it down. taken_down is that it was the backend or an operator.
	deleted_by    TEXT    NOT NULL DEFAULT '',
	delete_reason TEXT    NOT NULL DEFAULT '',
	taken_down    BOOLEAN NOT NULL DEFAULT false,
	PRIMARY KEY (app_id, id),
	UNIQUE (app_id, author, by_backend, request_id)
) WITH (fillfactor = 90);

CREATE INDEX comments_post ON comments (app_id, post_id, created_at, id);

CREATE INDEX comments_replies ON comments (app_id, post_id, reply_to, created_at, id);

CREATE INDEX comments_tombstones ON comments (deleted_at) WHERE deleted_at IS NOT NULL;

-- Who has which reaction on which post. One taken back stays, not active, so
-- that only the first time is told of. private says that the reaction was a
-- private one of the app when it was last set: the user who has it is the only
-- one to know, also once the app has made it public. created_at is when it was
-- last set, and post_created_at the time of the post, which orders a user's
-- list.
CREATE TABLE reactions (
	app_id          TEXT        COLLATE "C" NOT NULL,
	post_id         TEXT        COLLATE "C" NOT NULL,
	reaction        TEXT        COLLATE "C" NOT NULL,
	user_id         TEXT        COLLATE "C" NOT NULL,
	active          BOOLEAN     NOT NULL,
	private         BOOLEAN     NOT NULL,
	created_at      TIMESTAMPTZ NOT NULL,
	post_created_at TIMESTAMPTZ NOT NULL,
	PRIMARY KEY (app_id, post_id, reaction, user_id)
);

CREATE INDEX reactions_users ON reactions (app_id, post_id, reaction, created_at, user_id) WHERE active AND NOT private;

CREATE INDEX reactions_posts ON reactions (app_id, user_id, reaction, active, post_created_at, post_id);

-- How many users have a reaction on a post that is not private, moved with their
-- rows.
CREATE TABLE reaction_counts (
	app_id   TEXT   COLLATE "C" NOT NULL,
	post_id  TEXT   COLLATE "C" NOT NULL,
	reaction TEXT   COLLATE "C" NOT NULL,
	count    BIGINT NOT NULL CHECK (count >= 0),
	PRIMARY KEY (app_id, post_id, reaction)
) WITH (fillfactor = 85);

-- The audiences, by name. key names what posts and members belong to: a
-- deletion gives the name another one. A deleted audience stays, with
-- revision = deleted_at_revision, so that late changes find it.
CREATE SEQUENCE audience_keys;

CREATE TABLE audiences (
	app_id            TEXT     COLLATE "C" NOT NULL,
	name              TEXT     COLLATE "C" NOT NULL,
	key               BIGINT   NOT NULL DEFAULT nextval('audience_keys'),
	owner             TEXT     COLLATE "C" NOT NULL DEFAULT '',
	posting           SMALLINT NOT NULL DEFAULT 1,
	revision          BIGINT   NOT NULL DEFAULT 0,
	settings_revision BIGINT   NOT NULL DEFAULT 0,
	members_revision  BIGINT   NOT NULL DEFAULT 0,
	deleted_revision  BIGINT   NOT NULL DEFAULT 0,
	member_count      BIGINT   NOT NULL DEFAULT 0 CHECK (member_count >= 0),
	PRIMARY KEY (app_id, name),
	UNIQUE (app_id, key)
) WITH (fillfactor = 85);

-- The members of the audiences. One removed at a revision after the
-- audience's members_revision stays, not a member, so that a late change
-- finds it; of the rows of older revisions, only members are there.
CREATE TABLE memberships (
	app_id       TEXT    COLLATE "C" NOT NULL,
	audience_key BIGINT  NOT NULL,
	user_id      TEXT    COLLATE "C" NOT NULL,
	member       BOOLEAN NOT NULL,
	revision     BIGINT  NOT NULL,
	PRIMARY KEY (app_id, audience_key, user_id)
);

CREATE INDEX memberships_user ON memberships (app_id, user_id, member, audience_key);

-- The parts of a replacement that wait for the others.
CREATE TABLE audience_parts (
	app_id     TEXT        COLLATE "C" NOT NULL,
	name       TEXT        COLLATE "C" NOT NULL,
	revision   BIGINT      NOT NULL,
	part       INTEGER     NOT NULL,
	parts      INTEGER     NOT NULL,
	user_ids   TEXT[]      NOT NULL,
	created_at TIMESTAMPTZ NOT NULL,
	PRIMARY KEY (app_id, name, revision, part)
);

CREATE INDEX audience_parts_created ON audience_parts (created_at);

-- The pairs of users of whom the backend said whether they are hidden from
-- each other, a row for each side.
CREATE TABLE hidden_pairs (
	app_id   TEXT    COLLATE "C" NOT NULL,
	user_id  TEXT    COLLATE "C" NOT NULL,
	peer_id  TEXT    COLLATE "C" NOT NULL,
	hidden   BOOLEAN NOT NULL,
	revision BIGINT  NOT NULL,
	PRIMARY KEY (app_id, user_id, peer_id)
);

-- Who subscribes to whom. One that ended stays, not active, with its
-- revision, which is 0 where users subscribe themselves.
CREATE TABLE subscriptions (
	app_id     TEXT        COLLATE "C" NOT NULL,
	subscriber TEXT        COLLATE "C" NOT NULL,
	author     TEXT        COLLATE "C" NOT NULL,
	active     BOOLEAN     NOT NULL,
	revision   BIGINT      NOT NULL,
	created_at TIMESTAMPTZ NOT NULL,
	PRIMARY KEY (app_id, subscriber, author)
);

CREATE INDEX subscriptions_authors ON subscriptions (app_id, subscriber, active, created_at, author);

CREATE INDEX subscriptions_subscribers ON subscriptions (app_id, author, active, created_at, subscriber);

-- What murmur counts of a user, moved with the subscriptions, and, once ward
-- deleted them, when, and when nothing was left of them here.
CREATE TABLE people (
	app_id        TEXT   COLLATE "C" NOT NULL,
	user_id       TEXT   COLLATE "C" NOT NULL,
	subscribers   BIGINT NOT NULL DEFAULT 0 CHECK (subscribers >= 0),
	subscriptions BIGINT NOT NULL DEFAULT 0 CHECK (subscriptions >= 0),
	deleted_at    TIMESTAMPTZ,
	forgotten_at  TIMESTAMPTZ,
	PRIMARY KEY (app_id, user_id)
) WITH (fillfactor = 85);

CREATE INDEX people_leaving ON people (deleted_at) WHERE deleted_at IS NOT NULL AND forgotten_at IS NULL;

CREATE INDEX people_forgotten ON people (forgotten_at) WHERE forgotten_at IS NOT NULL;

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

-- The following tables belong to libraries and are their Schema() verbatim.

-- dove/outbox: murmur's events, for NATS JetStream, with events.enabled.
CREATE TABLE IF NOT EXISTS murmur_events_lanes (lane INTEGER PRIMARY KEY, owner VARCHAR(64) NULL, expires BIGINT NOT NULL DEFAULT 0);

CREATE TABLE IF NOT EXISTS murmur_events (seq BIGSERIAL PRIMARY KEY, lane INTEGER NOT NULL, key_hash CHAR(64) NOT NULL DEFAULT '', envelope BYTEA NOT NULL, sent BIGINT NULL, attempts INTEGER NOT NULL DEFAULT 0, retry_at BIGINT NOT NULL DEFAULT 0, last_error TEXT NULL, dead BIGINT NULL);

CREATE INDEX IF NOT EXISTS murmur_events_unsent ON murmur_events(lane,seq) WHERE sent IS NULL AND dead IS NULL;

CREATE INDEX IF NOT EXISTS murmur_events_sent ON murmur_events(sent);

CREATE TABLE IF NOT EXISTS murmur_events_dedup (claim_key CHAR(64) PRIMARY KEY, owner VARCHAR(64) NOT NULL, done INTEGER NOT NULL, expires BIGINT NOT NULL);

-- hail: the events that apps take by webhook.
CREATE TABLE IF NOT EXISTS murmur_webhooks (
	seq        BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	id         TEXT        NOT NULL,
	tenant     TEXT        NOT NULL,
	order_key  TEXT        NULL,
	event_type TEXT        NOT NULL DEFAULT '',
	headers    JSONB       NOT NULL DEFAULT '{}',
	payload    BYTEA       NOT NULL,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	attempts   INTEGER     NOT NULL DEFAULT 0,
	due_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
	last_error TEXT        NULL,
	-- A failed dead-letter write, retried without sending the event again.
	dead_letter_pending BOOLEAN NOT NULL DEFAULT false
);

CREATE INDEX IF NOT EXISTS murmur_webhooks_due ON murmur_webhooks (tenant, due_at, seq);

CREATE INDEX IF NOT EXISTS murmur_webhooks_key ON murmur_webhooks (tenant, order_key, seq);

CREATE TABLE IF NOT EXISTS murmur_webhooks_leases (
	tenant     TEXT        PRIMARY KEY,
	owner      TEXT        NOT NULL,
	expires_at TIMESTAMPTZ NOT NULL,
	strikes    INTEGER     NOT NULL DEFAULT 0
);

-- resil: the counters of the rate limits.
CREATE TABLE IF NOT EXISTS murmur_limits (
	counter_key TEXT PRIMARY KEY,
	total BIGINT NOT NULL,
	expires_ms BIGINT NOT NULL
);

-- wake: the audit log of what the backends took down.
CREATE TABLE IF NOT EXISTS murmur_audit (
	id uuid PRIMARY KEY,
	stream text NOT NULL,
	seq bigint NOT NULL DEFAULT 0,
	occurred_at timestamptz NOT NULL,
	recorded_at timestamptz NOT NULL,
	actor_kind text NOT NULL,
	actor_id text NOT NULL,
	on_behalf_of_kind text NOT NULL DEFAULT '',
	on_behalf_of_id text NOT NULL DEFAULT '',
	action text NOT NULL,
	resource_type text NOT NULL,
	resource_id text NOT NULL DEFAULT '',
	parent_type text NOT NULL DEFAULT '',
	parent_id text NOT NULL DEFAULT '',
	outcome text NOT NULL,
	reason text NOT NULL DEFAULT '',
	request_id text NOT NULL DEFAULT '',
	trace_id text NOT NULL DEFAULT '',
	client_ip text NOT NULL DEFAULT '',
	user_agent text NOT NULL DEFAULT '',
	attrs json NOT NULL DEFAULT '{}',
	prev_hash text NOT NULL DEFAULT '',
	hash text NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS murmur_audit_chain ON murmur_audit (stream, seq) WHERE seq > 0;

CREATE INDEX IF NOT EXISTS murmur_audit_stream ON murmur_audit (stream, occurred_at, id);

CREATE INDEX IF NOT EXISTS murmur_audit_time ON murmur_audit (occurred_at, id);

CREATE INDEX IF NOT EXISTS murmur_audit_actor ON murmur_audit (actor_id, occurred_at, id);

CREATE INDEX IF NOT EXISTS murmur_audit_resource ON murmur_audit (resource_type, resource_id, occurred_at, id);

CREATE INDEX IF NOT EXISTS murmur_audit_request ON murmur_audit (request_id) WHERE request_id <> '';

CREATE INDEX IF NOT EXISTS murmur_audit_trace ON murmur_audit (trace_id) WHERE trace_id <> '';

CREATE TABLE IF NOT EXISTS murmur_audit_heads (
	stream text PRIMARY KEY,
	seq bigint NOT NULL,
	hash text NOT NULL,
	purged_seq bigint NOT NULL DEFAULT 0,
	purged_hash text NOT NULL DEFAULT ''
);

CREATE OR REPLACE FUNCTION murmur_audit_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'wake: % is append-only', TG_TABLE_NAME;
END
$$;

CREATE OR REPLACE TRIGGER murmur_audit_append_only BEFORE UPDATE ON murmur_audit
	FOR EACH ROW EXECUTE FUNCTION murmur_audit_append_only();

-- What was taken down last.
CREATE INDEX murmur_audit_takedowns ON murmur_audit (stream, occurred_at, id) WHERE action IN ('post.delete', 'comment.delete');
