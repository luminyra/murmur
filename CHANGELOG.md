# Changelog

All notable changes to this project are documented in this file. The format
is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this
project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- console: `/console/mcp` serves the console's API as MCP tools, for an AI that works as the operator who signed it in: every method of `AdminService`, with the operator's own token, roles and audit log. The audit log names the MCP client. It is on where the console is.

### Fixed

- The connection of a request refused for its token closes at once, without waiting for the rest of the body.

### Dependencies

- Requires `dock v0.3.2-0.20270102174245-3353e4b0f7b3` and `dock/prototools v0.0.0-20270102154130-1453c1c01ab1`.

## [0.7.0] - 2027-01-01

Released as `v0.7.0`.

### Added

- Bounds per app: `AppRules.bounds` of `UpdateApp` lowers how many characters a post and a comment have, how many attachments and tags a post has, and how many authors a user subscribes to. `AppSettings.highest` tells how high each may be: as before, 10,000 and 2,000 characters, 20 attachments, 10 tags, and `subscriptions.max_per_user`. An app that sets none works as before. Lower bounds hold for what is new, from users and the backend; posts, comments and subscriptions from before stay. Set none until every instance runs this version: one of the version before keeps to the highest, and drops them when it saves the rules of an app.

### Changed

- The message about a text with too many characters, or too many attachments or tags, for the app says how many it takes.

### Dependencies

- Requires murmur api 0.4.0.

## [api 0.4.0] - 2027-01-01

Released as `api/v0.4.0`.

### Added

- api: `AppRules.bounds`, `AppSettings.highest` and the message `Bounds`. Servers before `v0.7.0` do not know them.

## [0.6.0] - 2027-01-01

Released as `v0.6.0`.

### Added

- Appeals, in apps whose reports are on: murmur keeps a copy of each post and comment that an operator or the app's backend takes down. Its author lists them with the reason (`ListTakedowns`) and objects to each once (`AppealTakedown`); operators list, open and answer the appeals (`ListAppeals`, `GetAppeal`, `SettleAppeal` of `AdminService`). The copies are kept for `retention.reports`, and until an appeal that waits is answered. There are none of what was taken down before.
- The reason of a takedown is shown to its author.
- Events `appeal.created` and `appeal.settled`. An app whose webhook takes every event gets the new types.
- Migration `0002_takedowns` adds the table of takedowns. Instances of the version before keep working beside it.

### Dependencies

- Requires murmur api 0.3.0, event 0.3.0 and sdk/go 0.2.0.

## [sdk/kotlin 0.3.0, sdk/swift 0.2.0, sdk/typescript 0.2.0] - 2027-01-01

Released as `sdk/kotlin/v0.3.0`, `sdk/swift/v0.2.0` and `sdk/typescript/v0.2.0`.

### Added

- clients: `listTakedowns` and `appealTakedown`. They need murmur v0.6.0.

## [sdk/go 0.2.0] - 2027-01-01

Released as `sdk/go/v0.2.0`.

### Added

- sdk: `Events.AppealCreated` and `Events.AppealSettled`. Servers before `v0.6.0` do not send them.

### Dependencies

- sdk: murmur api 0.3.0 and event 0.3.0.

## [api 0.3.0, event 0.3.0] - 2027-01-01

Released as `api/v0.3.0` and `event/v0.3.0`.

### Added

- api: `FeedService.ListTakedowns` and `AppealTakedown`, `AdminService.ListAppeals`, `GetAppeal` and `SettleAppeal`, and `Overview.open_appeal_count`. Servers before `v0.6.0` do not know them.
- event: `appeal.created` and `appeal.settled`, with `AppealData`.

## [sdk/typescript 0.1.1] - 2026-12-31

Released as `sdk/typescript/v0.1.1`.

### Added

- clients: The TypeScript client is on npm: `npm install @luminyra/murmur`.

## [sdk/kotlin 0.2.0] - 2026-12-31

Released as `sdk/kotlin/v0.2.0`.

### Added

- clients: The Kotlin client is a Kotlin Multiplatform library for the JVM, Android and iOS.

### Changed

- clients: **Breaking** in Kotlin: `httpClient` is a Ktor `HttpClient` instead of an `OkHttpClient`, network failures are `kotlinx.io.IOException` (still `java.io.IOException` on the JVM and Android), and Android needs API 26.

## [0.5.0] - 2026-12-31

Released as `v0.5.0`.

### Dependencies

- Require `dove v0.7.0`, `murmur/sdk v0.3.0`, `ward/sdk v0.15.0`.

### Added

- An app that ward deleted without murmur hearing of it goes too, once ward left it out of its answers for a day of hourly checks. Nothing is removed while ward does not answer, or when most apps are missing.

### Changed

- clients: A request takes at most 30 seconds, in Swift 30 seconds without data, plus the wait of a long poll. TypeScript waited without a limit; set `timeoutMs` for another one.

### Fixed

- clients: A response with an enum value newer than the client no longer fails in Swift or loses the value in Kotlin. Swift has `.unknown(String)`, so a `switch` needs a `default`. Kotlin enums are value classes with the same constants, whose `name` is what the server sent: `entries` and `valueOf` are gone, and a `when` needs an `else`.
- clients: Kotlin refuses an enrollment key with a service prefix, such as `berth_enroll_`, as TypeScript and Swift do.

## [sdk 0.3.0] - 2026-12-31

Released as `sdk/v0.3.0`.

### Added

- sdk: `sdk/admin` calls murmur's operator API from a trusted backend, with the operator's Ward access token on each call through `AsOperator`.

## [0.4.2] - 2026-12-30

Released as `v0.4.2`.

### Changed

- Use shared Consul configuration, operator identity checks, admin CORS and unary RPC middleware selection.

## [0.4.1, api 0.2.1, sdk 0.2.1] - 2026-12-29

Released as `v0.4.1`, `api/v0.2.1`, `sdk/v0.2.1`.

### Dependencies

- [`murmur`](https://github.com/luminyra/murmur/compare/v0.4.0...v0.4.1) updates its Go module dependencies, including `obs/otelcask v0.1.6`, `veto v0.4.1`, `wake v0.4.0`.
- [`api`](https://github.com/luminyra/murmur/compare/api/v0.2.0...api/v0.2.1) updates its Go module dependencies, including `trans/rest v0.7.1`.
- [`sdk`](https://github.com/luminyra/murmur/compare/sdk/v0.2.0...sdk/v0.2.1) updates its Go module dependencies, including `resil v0.8.1`.

## [0.4.0] - 2026-12-28

Released as `v0.4.0`.

### Added

- A [one-time upgrade from v0.1.0](README.md#moving-apps-out-of-the-file) keeps the existing database and imports the app configuration separately. Old reactions stay private because their original visibility was never recorded. The script rebuilds daily totals from retained rows and identifies backend takedowns from surviving audit records.

- **When ward deletes an app, murmur deletes everything of it**: its settings and keys at once, and then its posts, comments, reactions, audiences, subscriptions and reports. It hears of it over NATS with `ward.events`, or by a webhook of ward's configuration, and needs a ward that sends `app.deleted`. There is nothing to configure and no database change; apps deleted before are not found by it.

### Fixed

- Retrying a successful post or comment with the same request ID returns the original even when the current word list would reject it. Deleted content and posts the caller can no longer see still return `MURMUR_NOT_FOUND`.

### Changed

- The standalone `web/` directory has been removed. Use the [murmur management pages in Deck](https://github.com/luminyra/deck/tree/main/modules/murmur).

## [0.3.0] - 2026-12-27

Released as `v0.3.0`.

### Changed

- Web console: the settings of an app are called App settings, and stand in the order that every console has: its status, what the service does for it, its webhook, the keys for its backends, its key at ward, and deleting it. An app is set up rather than added, as it is made at ward.
- Web console: a case, a post, a comment, a user and the word list open in a dialog over the list, each with an address of its own. The list keeps its filters and its place. What was typed there and not saved is asked about before it is lost.

## [0.2.0] - 2026-12-27

Released as `v0.2.0`.

This version needs a new database: `0001_init.sql` changed in place, and a database of v0.1.0 fails cask's checksum check. `murmur import` moves the apps of the old configuration file into it.

### Changed

- **Breaking:** the apps are in the database, and operators change them through `AdminService` while murmur runs: `[[apps]]` and `ward.secret_keys` are refused in the configuration, and `[secrets]`, with a key from `murmur keygen`, is required. Move them with `murmur import old.toml -yes -config murmur.toml`. murmur shows the names and icons that ward has of the apps.
- **Breaking:** an app has one word list, which is in the database, in place of files that murmur read again. `murmur import` makes one of them.
- **Breaking:** `webhooks.allow_networks`, a list of networks, takes the place of `webhooks.allow_private_networks`. murmur checks the address that it connects to, and calls internal networks only when they are listed.
- Each reaction is kept as what its kind was when it was set: making a private kind public shows only what is set from then on, and leaves what was set before known to its user alone, in no count, list or event.
- `ListApps` lists the apps by ID, those that are turned off among them, with their icons.
- **Breaking:** murmur reads ward's events on the subjects of a ward that puts the app in them, `ward.events.*.*.deleted`, through a new durable consumer. To miss none of its events: replace ward first; wait until ward has sent all it had staged before (`SELECT count(*) FROM event_outbox WHERE sent IS NULL AND dead IS NULL` in ward's database was 0 once since the new ward started); let the old murmur handle what waits on its old durable; and replace murmur then, within the time that ward's stream keeps events, 7 days by default. The new durable begins at the start of the stream. Delete the old ones, whose filters lack the app, afterwards.
- An app ID may have a dot with events on: the app is one token of the subject, with such a byte as `%XX`.

### Added

- The access token of a session that ward ended, or of a user or machine that it disabled or deleted, is refused at once, instead of working on until it expires, up to 15 minutes. murmur remembers them for `ward.token_ttl`, over a consumer of its own of each replica on ward's stream, `<ward.events.group>-ended-<ward.events.replica>`, which it makes anew at each start: NATS permissions that name murmur's consumers have to allow `CONSUMER.CREATE`, `DELETE`, `INFO` and `MSG.NEXT` of this one too.
- A web console in `web/`, a static site in English and Simplified Chinese for the API below: an overview, the queue of reports, posts and comments, what one user did, and the audit log, for one app at a time. An administrator dismisses reports and takes posts and comments down, for a reason, after the console has said what will happen; it also says so before it opens anything that is not for everyone, which is recorded. It has an image of its own (`web/Dockerfile`) and can be embedded in [deck](https://github.com/luminyra/deck). It shows an app that is turned off or has a problem as such.
- The console's page Settings adds, sets up, turns off and deletes apps, for operators with one of `console.settings_roles`; every other operator reads it. It has an app's reactions, reporting, limits and other rules, its word list, with an editor that takes the whole 1 MiB and leads to the line that is wrong, its webhook, ward key and the keys of its backends. It says before it saves what a change does to users or to the backend, and writes over nothing that somebody else saved meanwhile.
- `AdminService` adds, changes, turns off and deletes apps: `CreateApp`, `GetApp`, `UpdateApp`, `DeleteApp`, `SetWardKey`, `ListAppKeys`, `CreateAppKey`, `RevokeAppKey`, `GetWebhook`, `SaveWebhook`, `DeleteWebhook`, `GetWordList` and `SaveWordList`. Changing needs a role of its own, `console.settings_roles`, `murmur.settings` by default, which neither includes `murmur.admin` nor is part of it; every operator may read. A change holds for every replica within about a second. Secrets are sealed in the database and never shown, and the audit log has the names of what was changed.
- `murmur import` and `murmur keygen`. The import replaces `${VAR}` in the old file, as murmur did.
- `murmur user delete APP [ID...] [-yes]` finds the users and machines whom ward deleted without murmur hearing of it, and with `-yes` deletes what murmur keeps of them, as the event would have. It asks ward with the app's ward key, which `SetWardKey` sets.
- An API for a web console of murmur's operators, `murmur.admin.v1.AdminService` under `/v1/admin/`, off until `[console]` names its ward app: an overview of each app, lists of posts and comments by author, audience, day and state, takedowns with a reason, reports, what one user did, and the audit log. Operators with `murmur.viewer` read what is for everyone, and of the rest who, when and for whom; those with `murmur.admin` also open the rest, take down and settle. Lists hold no text that is not for everyone; an admin who opens such a post, comment or case, or reads the notes of reports about it, is recorded in the audit log. `console.read_posts = "reported"` shows operators the text of what was reported alone.
- Reports, per app and off by default: `ReportPost` and `ReportComment` of `FeedService`, with a kind of the app's and a note, once per user while open, and limited by `limits.reports`. Operators settle all open reports of a thing at once; so does the backend by deleting it. Settled ones are kept for `retention.reports`, 90 days by default.
- Events `report.created` and `report.settled`, and `operator` in the data of `post.deleted` and `comment.deleted`, which is true for what an operator took down; `deletedBy` is `backend` for it, as before. An app whose webhook takes every event gets the new types once its reports are on.
- `Events.ReportCreated` and `Events.ReportSettled` of the SDK.
- `Events.AppID` of the SDK: a receiver that serves one app names it, and events of any other are logged and dropped.
- `data.userId` in every event, under the name that all services' events share: the author of a post or comment, as `authorId`.
- The README says what is left to the app about the files of posts, with an example.

### Fixed

- A request over HTTP with a body is checked for its caller before the body is read, and a body may take `http.body_timeout`, 10 seconds, instead of 30. Anyone without a token could hold a connection for that long.
- murmur starts while NATS is down, and connects in the background: its events stay in the outbox until they are published. NATS is no longer a condition of `/readyz`, so an outage does not take murmur out of discovery; the metric `messaging.client.connected` and the log tell of it.
- After a restart of PostgreSQL the first requests no longer fail with an internal error: murmur does not use a pooled connection that the server has closed, with the driver of `cask/postgres`, and begins a transaction again when its connection is lost meanwhile.

### Security

- An error about the configuration no longer quotes a value that is malformed or lacks its quotation marks, which may be a secret, and one about `nats.url` does not quote the address, which may hold a password.
- **Breaking:** `telemetry.otlp_endpoint` must be `host:port` or a gRPC target such as `dns:///collector:4317`; one with `http://`, `https://` or a password is refused at the start, without quoting it. A `nats.url` needs a scheme or a port, as in `nats://nats` or `nats:4222`: a password in its place was looked up as the name of a server, and the log told it.
- `murmur check` finds a malformed `nats.url`, such as a host name alone, and so does the start, before it connects to anything. Until now only the attempt to connect did.

## [sdk 0.2.0] - 2026-12-27

Released as `sdk/v0.2.0`.

### Added

- sdk: `Events.ReportCreated` and `Events.ReportSettled`.
- sdk: `Events.AppID`: a receiver that serves one app names it, and events of any other are logged and dropped.

### Changed

- sdk: requires api v0.2.0, event v0.2.0 and dove/envelope v0.2.0.

## [event 0.2.0, api 0.2.0] - 2026-12-27

Released as `event/v0.2.0`, `api/v0.2.0`.

### Added

- event: `ReportCreated` and `ReportSettled` with `ReportData`, `userId` in the data, and `operator`, which is true for what an operator took down.
- api: `murmur.admin.v1.AdminService`, for the operators of murmur, and `ReportPost` and `ReportComment`.

### Changed

- event: requires dove/envelope v0.2.0.

## [0.1.0] - 2026-12-24

Released as `v0.1.0`.

### Added

- murmur, a feed service for the apps of ward: posts, comments with replies, reactions and the lists of them, over gRPC and HTTP/JSON, with PostgreSQL. Each app, one `[[apps]]` table, has posts, audiences, reactions, limits, word lists, keys and events of its own.
- `FeedService`, for users and machines with ward's access tokens or quay's signed identity, and for backends in the place of a user (`Murmur-User-Id`): create, read, list and delete posts, comment, react, subscribe, and count.
- `BackendService`, for an app's backend with its `murmur_sk_` keys, not to be routed by a gateway: post and comment as any author, read and take down any post or comment for a reason, and write audiences, hidden pairs and subscriptions.
- Audiences of up to 100,000 members under names the app chooses. The whole membership is replaced at a revision, in parts when it is large, and single memberships change at revisions of the same line; the highest revision of each user stands, whatever the order of the calls. Posting is for the backend, the owner or the members. Deleting an audience hides its posts from all but their authors.
- Hidden pairs, at revisions: two users who see nothing of each other, in every call.
- Subscriptions, written by the backend at revisions or, with `subscriptions = "users"`, by the users.
- Posts with a text, attachments, tags, a place, refs and attributes, for everyone, up to five audiences or the author alone, made once for each request ID. `attachment_prefix` keeps users to files of their own.
- Reactions named per app, public with a count or private and listable.
- Lists of what a user may see, whom they follow, an author, a tag, an audience and a private reaction, the newest first, paged by key and read from indexes.
- Word lists per app that mask or refuse texts and reload, limits per user across replicas, and an audit trail of what backends took down.
- Events `post.created`, `post.deleted`, `comment.created`, `comment.deleted` and `reaction.added`, to NATS JetStream and signed webhooks, with the IDs of everyone concerned and no text.
- Users and machines whom ward deletes, told of over NATS or by webhook, lose what they left, in batches.
- `murmur check`, discovery with Consul, workload identity, telemetry, and routes for quay in [deploy/quay.toml](deploy/quay.toml).

## [sdk 0.1.0] - 2026-12-24

Released as `sdk/v0.1.0`.

### Added

- sdk: `Dial` and `Connect`, helpers for audiences, hidden pairs and subscriptions, `PostAs`, `CommentAs`, `DeletePost`, `DeleteComment` and `ForUser`, and `Events` with `Webhook`, `Dove` and `NewConsumer`.

## [event 0.1.0, api 0.1.0] - 2026-12-24

Released as `event/v0.1.0`, `api/v0.1.0`.

### Added

- api: the package `murmur.v1`.
- event: the types, subjects and bodies of the events.
