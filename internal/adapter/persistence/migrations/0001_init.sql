-- murmur's tables. Everything belongs to an app of ward, whose ID leads every
-- key and every index that serves a list, so that no statement about one app
-- reads a row of another. IDs compare by byte (COLLATE "C"): an index serves
-- a join only between columns of one collation, and pages are ordered by
-- them.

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
	PRIMARY KEY (app_id, id),
	UNIQUE (app_id, author, by_backend, request_id)
) WITH (fillfactor = 90);

CREATE INDEX comments_post ON comments (app_id, post_id, created_at, id);

CREATE INDEX comments_replies ON comments (app_id, post_id, reply_to, created_at, id);

CREATE INDEX comments_author ON comments (app_id, author) WHERE deleted_at IS NULL;

CREATE INDEX comments_tombstones ON comments (deleted_at) WHERE deleted_at IS NOT NULL;

-- Who has which reaction on which post. One taken back stays, not active, so
-- that only the first time is told of. created_at is when it was last set,
-- and post_created_at the time of the post, which orders a user's list.
CREATE TABLE reactions (
	app_id          TEXT        COLLATE "C" NOT NULL,
	post_id         TEXT        COLLATE "C" NOT NULL,
	reaction        TEXT        COLLATE "C" NOT NULL,
	user_id         TEXT        COLLATE "C" NOT NULL,
	active          BOOLEAN     NOT NULL,
	created_at      TIMESTAMPTZ NOT NULL,
	post_created_at TIMESTAMPTZ NOT NULL,
	PRIMARY KEY (app_id, post_id, reaction, user_id)
);

CREATE INDEX reactions_users ON reactions (app_id, post_id, reaction, created_at, user_id) WHERE active;

CREATE INDEX reactions_posts ON reactions (app_id, user_id, reaction, active, post_created_at, post_id);

-- How many users have a reaction on a post, moved with their rows.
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
