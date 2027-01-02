<img align="right" src="https://images.luminyra.dev/luminyra/github/murmur/logo-v5.webp" alt="Three overlapping speech bubbles in teal, coral and gold." width="96" height="96">

# murmur

murmur is the feed service of the Luminyra platform: posts, comments, reactions and the lists of them, for any app whose users sign in with [ward](https://github.com/luminyra/ward). It is named after the murmur of many voices. Your backend tells murmur who may see what, as named audiences and hidden pairs; murmur keeps to it in every call, and knows nothing of friends, groups or contacts itself.

- **Posts.** A text, attachments, tags, a place, references to things of your app, and small attributes of your own, for everyone, for a few audiences or for the author alone.
- **Audiences.** Groups of user IDs under names that you choose, such as `friends:u1` or `team:7`, of up to 100,000 members, written by your backend alone.
- **Hidden pairs.** Two users whom your backend hides from each other see nothing of each other and cannot answer each other, in any call.
- **Safe to send in any order.** What your backend tells carries a revision. The highest one stands, whether calls arrive late, twice or out of order, and sending everything again [brings murmur up to date](#starting-late-and-catching-up).
- **Reactions of your own.** Each app names its reactions, such as a public `like` with a count, or a private `save` that only its user sees and lists. murmur gives none a meaning.
- **Comments** with replies, counted and paged.
- **Lists.** Everything a user may see, whom they follow, an author, a tag, an audience, or what they saved: the newest first, in pages without gaps or repeats, each read from an index.
- **Once.** A post or a comment carries a request ID, so that a retry makes no second one, on any replica.
- **Safety.** Word lists per app that mask or refuse, and reload; rate limits per user, shared by the replicas; takedowns with a reason, in an audit trail.
- **Reports**, for the apps that want them: users report posts and comments, and operators settle all reports of a thing at once.
- **A console for operators.** In [Deck](https://github.com/luminyra/deck), operators sign in at ward to go through reports, posts and comments and take down what breaks the rules, with a record of who opened what is not for everyone. Its API is off by default.
- **Events.** Posts, comments, first reactions and reports go to NATS JetStream and to your webhook, with the IDs of everyone you may want to notify, and never with what anyone wrote.
- **Apps kept apart.** Nothing of one app reaches another, also when they share ward's users.
- **Clean goodbyes.** When ward deletes a user, murmur deletes what they left, in the background.

<p align="center"><img src="https://images.luminyra.dev/luminyra/github/murmur/cover-v2.webp" alt="Colored arcs frame three ceramic speech bubbles in teal, coral and gold." width="640"></p>

**Client SDKs** · [TypeScript](sdk/typescript) · [Swift](sdk/swift) · [Kotlin](sdk/kotlin)

Use these clients for posts, comments and follows. Keep application secrets on the backend with the [Go SDK](sdk/go).

## Contents

- [Status](#status) · [Quick start](#quick-start) · [Audiences](#audiences) · [Revisions](#revisions) · [Hidden pairs](#hidden-pairs) · [Subscriptions](#subscriptions) · [Starting late and catching up](#starting-late-and-catching-up)
- [Posts](#posts) · [Comments](#comments) · [Reactions](#reactions) · [Lists](#lists) · [Safety](#safety) · [Reports](#reports) · [Operators](#operators) · [Apps](#apps) · [Secrets](#secrets) · [Events](#events) · [Deleted users](#deleted-users)
- [API](#api) · [Behind quay, with ward](#behind-quay-with-ward) · [Go SDK](#go-sdk) · [Configuration](#configuration) · [Operating murmur](#operating-murmur) · [Where it stops scaling](#where-it-stops-scaling) · [Limitations](#limitations) · [Development](#development)

## Status

Released as v0.x. The configuration, the API and the error codes may change before 1.0.

| Module | What it is |
|---|---|
| `github.com/luminyra/murmur` | The service |
| [`github.com/luminyra/murmur/api`](api) | The protobuf API and its Go bindings |
| [`github.com/luminyra/murmur/event`](event) | The events murmur sends, for services that decode them without the SDK or gRPC |
| [`github.com/luminyra/murmur/sdk/go`](sdk/go) | The Go client of backends and the event receivers, package `murmur` |

## Quick start

murmur needs PostgreSQL, a ward, and NATS with JetStream for its events and ward's. `make dev` runs murmur, PostgreSQL and NATS with Compose. The first time, it writes `deploy/murmur.local.toml` from [deploy/murmur.toml](deploy/murmur.toml). Name the ward app that operators sign in to first:

```sh
make dev                          # Writes deploy/murmur.local.toml and stops
$EDITOR deploy/murmur.local.toml  # console.app
make dev                          # murmur on :8080 (HTTP), :9090 (gRPC) and :9100 (metrics, probes, ward's webhooks)
```

Add your app of ward, with the access token of an operator who has the role `murmur.settings`, and make a key for its backend:

```sh
admin=(-H "Authorization: Bearer $OPERATOR_TOKEN" -H "Content-Type: application/json")
curl -s localhost:8080/v1/admin/apps "${admin[@]}" -d "{\"appId\": \"$APP_ID\"}"
curl -s "localhost:8080/v1/admin/apps/$APP_ID/keys" "${admin[@]}" -d '{"name": "backend"}'
# {"key":{"keyId":"01a2…","name":"backend","hint":"••••Q7KD",…},"secret":"murmur_sk_…"}   the key, shown this once
```

The app has no reactions yet: [set its rules](#apps), such as a `like`, for the last example below.

Your backend makes a team and posts to it, with the app's key:

```sh
backend=(-H "Authorization: Bearer $MURMUR_KEY" -H "Content-Type: application/json")
curl -s localhost:8080/v1/backend/audiences:replaceMembers "${backend[@]}" -d '{"audience": "team:7", "userIds": ["ann", "bo"], "revision": "1"}'
# {"outcome":"OUTCOME_APPLIED"}
curl -s localhost:8080/v1/backend/posts "${backend[@]}" -d '{
  "author": "official", "requestId": "welcome:7",
  "content": {"text": "Welcome!", "visibility": "VISIBILITY_AUDIENCES", "audiences": ["team:7"]}
}'
```

A member reads and answers, with their ward access token:

```sh
user=(-H "Authorization: Bearer $ACCESS_TOKEN" -H "Content-Type: application/json")
curl -s localhost:8080/v1/feed/posts "${user[@]}"
curl -s -X PUT localhost:8080/v1/feed/posts/pst_…/reactions/like "${user[@]}" -d '{}'
curl -s localhost:8080/v1/feed/posts/pst_…/comments "${user[@]}" -d '{"requestId": "5f1c…", "text": "Hello"}'
```

<a href="https://images.luminyra.dev/luminyra/github/murmur/demo-v2.webp"><img src="https://images.luminyra.dev/luminyra/github/murmur/demo-v2.webp" alt="The backend sets friends:ann to Bo, Dee and Hal, sets team to Ann, Cy, Dee and Hal, and hides Ann and Hal from each other. Bo sees Ann’s public, friends-only and shared-audience posts. Cy sees the public, team-only and shared-audience posts. Flo sees only the public post. Hal sees none." width="960"></a>

## Audiences

An audience is a group of users of one app under a name of 1 to 128 bytes that the app chooses. murmur reads nothing into the name. Only the app's backend writes audiences:

| Call | What it does |
|---|---|
| `PutAudience` | Sets who may post to it: the `BACKEND` alone (the default), its `OWNER`, one named user, member or not, or its `MEMBERS` |
| `ReplaceMembers` | Sets its whole membership, as it was at a revision |
| `SetMemberships` | Adds and removes single members, up to 1,000 a call, of any audiences |
| `DeleteAudience` | Deletes it |
| `GetAudience` | Returns its settings, number of members and revisions |

Each makes the audience if there is none, so no call has to come first. A few patterns:

| To share with | Make | Posting |
|---|---|---|
| One's contacts | `contacts:<user>` for each user, with their contacts as members | `OWNER`, the user |
| A group | `group:<id>`, with its members | `MEMBERS` |
| Readers of a channel | `channel:<id>`, with its readers | `OWNER`, or `BACKEND` |

A post is for everyone signed in to the app, for one to five audiences, or for its author alone, and its author always sees it. It is for whoever is a member when they look, not when it was posted: who joins sees the earlier posts, and who leaves no longer sees any. A post shows its reader only those names of its audiences that they are a member of.

A membership of more than 10,000 is sent in numbered parts of one revision, in any order, which take effect together with the last to arrive; the SDK does it for you. Parts whose others do not come are dropped after `retention.parts`.

**Deleting an audience hides its posts from all but their authors, for good.** An audience made later under the same name is a new one, without the old posts.

## Revisions

Every change of audiences, hidden pairs and subscriptions carries a `revision`: a positive number that your backend raises whenever that state changes, such as the version of the row it comes from. The backend is the source of truth and murmur a copy, and a copy must not depend on the order of delivery. The rule is one: **the highest revision stands.**

All changes of one audience share one line of revisions, and the three kinds mix by this:

- Of each user, the highest revision stands, whether a `SetMemberships` for them or a `ReplaceMembers`, which speaks for every user, those it does not list too.
- When both have the same revision, the replacement stands: it is the audience as it was at that revision, with every single change up to it.
- A deletion takes the settings and members of its own and lower revisions away. What has a higher one stays, or makes the audience again.
- The settings are apart from the members: those of the highest revision stand.

So a backend may send single changes as they happen and a full replacement now and then, such as every night, from the same version counter. A pair, and a subscription, each have a line of revisions of their own.

Each change has an outcome:

| Outcome | Meaning | Do |
|---|---|---|
| `APPLIED` | It took effect | |
| `UNCHANGED` | murmur had it: a replay | |
| `STALE` | murmur has something newer: it came late | |
| `PENDING` | A part that waits for the others | Send the others |
| `CONFLICT` | Another state has this revision, and stands | Fix the backend: it gave one revision to two states. Send the right one at a higher revision |
| `LIMIT` | The audience has `audiences.max_members`, or the user as many subscriptions as the app allows | |

One item that is not applied holds up no other of its call. Two full replacements of one revision are not compared: the first stands, and the second is `UNCHANGED`.

## Hidden pairs

`SetHiddenPairs` hides two users from each other, always both ways, or shows them again. While hidden, neither sees the other's posts, comments, reactions or subscriptions, in lists or by ID, and neither can comment on, reply to, react to or subscribe to the other: it is all `MURMUR_NOT_FOUND`, as if it were not there. The backend cannot make them answer each other either. Counts stay whole: a post's number of likes includes that of someone hidden from its reader. Nothing is deleted, so showing them again brings everything back, subscriptions too.

## Subscriptions

The following list holds the posts of whom a user subscribes to, and their own. Who writes the subscriptions is a setting of the app, so that no two writers overrule each other:

- `subscriptions = "backend"`, the default: the backend does, with `SetSubscriptions`, up to 1,000 a call, each at its revision.
- `subscriptions = "users"`: each user does for themselves, with `Subscribe` and `Unsubscribe`. murmur is then where they are kept. The backend may do it in a user's place.

A user subscribes to at most `subscriptions.max_per_user` authors, 2,000 by default, or fewer where the app's `bounds.subscriptions` says so. Who has more when it is lowered keeps them, and adds none until there is room. Subscribing gives no right to see anything: a post for an audience shows up only for its members.

## Starting late and catching up

A murmur that starts after your app did, that lost its database, or whose changes were lost with a queue is brought up to date through the same calls. Send, in any order and as often as you like, all that is true now, each at its present revision:

1. `PutAudience` and `ReplaceMembers` for every audience.
2. `DeleteAudience` for every audience deleted since murmur last knew, if you keep them; one that was never told of needs nothing.
3. `SetHiddenPairs` for every pair of which you ever decided, with `hidden: false` for those shown again.
4. `SetSubscriptions` likewise, unless users write them.

A database restored from a backup also lacks the users that ward deleted since: what they wrote is back, and ward does not tell of them again by itself. Stop murmur, restore, delete its consumers of the stream, whose names start with `ward.events.group`, and start it: it then hears every deletion the stream still holds, 7 days of them unless ward keeps them for another time, and hearing of one twice does no harm. Those with `-ended-` in their names may stay. `nats consumer ls WARD_EVENTS` and `nats consumer rm WARD_EVENTS <name>` do it. Deletions older than that, and those told by webhook, have to be sent again, as `user.deleted`, to `ward.webhook`. Do this too before users read.

Go on sending changes as they happen meanwhile. What is older than what murmur has is `STALE` and does nothing, so a resync never undoes a newer change, and one that stops half way is simply run again. Start it before users read: until a hidden pair is told, its two see each other. Keep a revision for what ended, too. If a contact row is deleted, its version must live on, or the removal has no revision higher than the addition.

## Posts

These are the most that murmur takes. An app may take fewer characters, attachments and tags, by the `bounds` of its [rules](#apps).

| Field | Bounds |
|---|---|
| `text` | 10,000 characters. A post needs a text, an attachment or a ref |
| `attachments` | 20 keys of files, with their media types. murmur never opens them |
| `tags` | 10 of 50 characters, kept and compared without `#`, spaces and case |
| `place` | 100 characters |
| `refs` | 10 things a post is about: a `kind`, an `id` and a `title` for clients that do not know the kind |
| `attributes` | 16 short strings of your own |

- **Attachments.** Upload files elsewhere, such as to [crate](https://github.com/luminyra/crate), and post their keys. With `attachment_prefix = "{author}/"`, a user posts only files whose keys start with their own ID. Whoever may see the post learns the keys; whether that opens the files is up to the store. See [files of posts](#files-of-posts).
- **Attributes** of a user's post are what their client said. For ones that you rely on, let your backend post in the user's name.
- **Request IDs.** The same `request_id` of the same author returns the first post or comment with `duplicate`, even after the word list changes. IDs of users and of backends are apart. A retry still requires access to the post. For `retention.deleted` after deletion, retries return `MURMUR_NOT_FOUND`.
- **A post cannot be edited.** Comments, reactions, and the decision of whoever reviewed it were about the text as it was, and events carry no text by which you could tell that it changed. Delete it and post again.
- **Lowering a bound** of the app holds for posts and comments made from then on, by users and the backend alike. Longer ones from before are read, listed and deleted as ever, and the retry of a request that made one returns it. As nothing can be edited, none has to fit later; who deletes one to post it again keeps to the new bound.
- **Posting as anyone.** `BackendService.CreatePost` takes any author ID, also one that is no ward user, such as an official account, and any audience.
- **Deleting.** An author deletes their posts, and the backend any, for a reason. The content is gone at once; the comments and reactions follow in the background.

### Files of posts

murmur stores keys and asks nobody about them: not whether the file is there, nor whose it is. `attachment_prefix` keeps users to keys of their own, but not to files that exist. And murmur deletes no files. Both are for your app, which knows where its files are and what else uses them:

- To be sure of the files, let your backend make the posts: it checks the keys with the store, then calls `CreatePost` in the user's place (`murmur.ForUser` in the SDK). Give users no route to `POST /v1/feed/posts` or, over gRPC, to `CreatePost`.
- On `post.deleted`, which has the post's `attachments`, delete the files that no other post has. The event comes whoever deleted the post, and also when ward deleted its author; it may come twice.

[An example](https://github.com/luminyra/quay/blob/main/examples/chain/cmd/app/posts.go) does both with [crate](https://github.com/luminyra/crate), for files in several posts, posts that are replaced to change them, and events that come twice or late. [How it works](https://github.com/luminyra/quay/tree/main/examples/chain#files-in-posts).

## Comments

A comment is on a post or answers another comment of it with `reply_to`. `ListComments` returns them the oldest first: all of them, only those that answer the post (`top_level`), or the replies to one. Posts count their comments, replies included, and comments their replies. A comment is deleted by its author, the author of the post, or the backend. The replies to it stay, and name a comment that is no longer there.

## Reactions

```toml
reactions = [{ name = "like" }, { name = "save", private = true }]
```

A user has each reaction of the app on a post once. A public one is counted, and `ListReactions` says who has it. A private one is known to its user alone: others, the backend included, see neither a count nor who, no event tells of it, and `ListPosts` with `reaction` lists the posts it is on. Setting one twice, or taking it back twice, changes nothing. The first time a user sets a public reaction on a post is an event, and setting it again after taking it back is not.

## Lists

`ListPosts` returns what the caller may see, the newest first:

| Filter | The posts |
|---|---|
| none | For everyone, for the caller's audiences, and their own |
| `following` | Of whom they subscribe to, and their own |
| `author` | Of one user |
| `audience` | For one audience, for its members; others find their own |
| `reaction` | On which they have a private reaction, by the time of the post |
| `tags` | With one of up to 10 tags; goes with any of the above |

Pages hold up to 100. A page continues after the last post of the one before, by time and ID, so posts made meanwhile neither shift nor repeat it. There is no ranking, and there are no recommendations. `GetPerson` counts a user's posts that the caller may see, up to 10,000, and their subscriptions both ways.

## Safety

- **Word lists.** An app's [word list](#apps) checks texts, places and titles of refs against [comb](https://github.com/luminyra/comb) word lists, also those that backends post. `mask` puts asterisks in place of the words, and `reject` refuses with `MURMUR_CONTENT_REJECTED`; both refuse a tag with a listed word. A new list holds for what is posted from then on.
- **Limits.** An app's `limits` bound what a user posts, comments, reacts and subscribes per window, counted in PostgreSQL across replicas. A retry of a request that succeeded does not count. While the counters cannot be reached, each replica limits on its own. Calls of `BackendService` are not limited.
- **Taking down.** `DeletePost` and `DeleteComment` of `BackendService` need a reason, and so do [operators](#operators). The event carries it, and an audit record is written in the same transaction, in `murmur_audit`, whose rows cannot be updated ([wake](https://github.com/luminyra/wake)), kept for `retention.audit`.

## Reports

An app's users report posts and comments to murmur's operators once its [rules](#apps) have `reportsEnabled` and the `reportKinds` that they choose from, such as `spam`, `abuse` and `other`, which your client words.

- **Who.** `ReportPost` and `ReportComment` take a kind and a note of up to 500 characters, of something that the caller may see; anything else is `MURMUR_NOT_FOUND`. A backend reports in a user's place with `ForUser`. Without `reportsEnabled` they fail with `MURMUR_REPORTS_OFF`.
- **Once.** While a user's report of a thing is open, reporting it again returns that one, with `duplicate`. `limits.reports` bounds the others, 20 an hour by default.
- **Cases.** All open reports of one thing are a case, with a copy of the post or the comment as it was at the first report: its author may delete the original, and the case stays open.
- **Settling** closes every report of the case. An operator [dismisses](#operators) them, or takes the thing down. Whatever takes it down settles them, `DeletePost` and `DeleteComment` of the backend too. A report after that opens another case.
- **Appeals.** In an app that takes reports, what an operator or the backend takes down is kept as a copy for its author, who finds it, with the reason, in `ListTakedowns` and may object once with `AppealTakedown`. An operator [answers](#operators). Nothing comes back by itself: of a granted appeal, the author may post again. `appeal.created` and `appeal.settled` tell of it. Available from v0.6.0, for what is taken down since then.
- **Events.** `report.created` tells of each report and `report.settled` once of the case, with the same `caseId`. Neither has the note. Thank the reporters, or tell the author, on them.
- **Kept.** Open cases stay until they are settled, and settled ones for `retention.reports`, 90 days by default.

An app that decides itself leaves reports off, and builds its own from these parts:

1. A client reports a post or a comment to your backend by its ID.
2. Your backend checks that the reporter may see it: `FeedService.GetPost` in the reporter's place (`ForUser`) fails for what they may not.
3. It keeps a copy for whoever decides, read with `BackendService.GetPost` or `GetComment`, since the author may delete the original.
4. The decision is `DeletePost` or `DeleteComment` with the reason. The event comes back with `deletedBy: "backend"`, on which you close the case and tell the author.
5. `post.deleted` and `comment.deleted` by anyone else close cases whose object is gone.

To review posts before many see them, consume `post.created`, read each post, and take down what fails. To open a case from a post of your own, such as an appeal, point to it with a ref: `{"kind": "report", "id": "…"}`.

## Operators

[Deck](https://github.com/luminyra/deck#deploy) shows the following pages for one app at a time in English and Simplified Chinese.

| Page | What it has |
|---|---|
| Overview | The open reports that have waited longest, posts and comments per day of the last 30 days, and what was taken down lately |
| Reports | A queue of what was reported, each post or comment once, and what was settled. A case has the content as it was when reported, who reported it and why, and the author's record. **Dismiss** it, or **take down** what it is about |
| Appeals | What authors say against a takedown, with the copy and the reason. An admin grants or denies it with a reply, which the author reads |
| Posts, comments | By author, audience, state and day. A post has its audience, reactions, comments and open case. **Take down** |
| A user | Their latest posts and comments, what of theirs was taken down, and the reports about them and by them |
| Settings | Everything of an [app](#apps): whether it is on, its reactions, reporting, limits and other rules, its word list, webhook, ward key and keys. An operator with `murmur.settings` changes it, adds apps and deletes them; everyone else reads it |
| Audit log | Who opened, took down, settled and set up what, of all apps |

Set `MURMUR_SERVER` in Deck to murmur's HTTP service root. Deck calls `AdminService` under `/v1/admin/`. It is off until `console.app` names Deck's ward app.

```toml
[console]
app = "01J9ZQ4M3V6B7N8P9R0S1T2U3W"         # the console's ward app, which murmur cannot serve
admin_roles = ["murmur.admin"]             # the default
settings_roles = ["murmur.settings"]       # the default
viewer_roles = ["murmur.viewer"]           # the default
cors_origins = ["https://console.example.com"]
read_posts = "all"                         # or "reported"
```

- **Who may do what.** The browser calls with ward's access token of `console.app`, and murmur checks it and its roles in that app at each call. A viewer reads what is for everyone; reading the rest, taking down and settling need an admin role, and changing [apps](#apps) a settings role. Neither of the two includes the other: give both to who does both. An app's keys, its users' tokens, machines and a gateway's signed identity do not work here, nor does an operator's token anywhere else in murmur. An operator sees all of murmur's apps.
- **What they read.** Lists show the start of the text of what is for everyone. Of a post for audiences or for its author alone, and of the comments on it, they show who, when, for whom and how much; the content is for admins alone, once they open it, by itself. A viewer gets no more of it in the detail, the comments of the post or a case than in the list. The notes of reports may quote what they are about, and are withheld from viewers likewise. With `read_posts = "reported"`, operators get the content of what was reported alone, also after its case is settled. Nothing is left to read of what was deleted, but for the copy in a case. `withheld`, and `noteWithheld` of a report, say which of these it is: `WITHHELD_NEEDS_ADMIN` for a viewer.
- **The audit log** records which admin opened a post, its comments, a comment or a case that is not for everyone (`post.read`, `post.read_comments`, `comment.read`, `case.read`), or read notes about such things, once for each call (`case.read_reports`, `user.read_reports`), who took down what (`post.delete`, `comment.delete`) and who settled what (`case.settle`), in the transaction that does it, for `retention.audit`. It never holds what anyone wrote.
- **Taking down** does what the backend's deletion does, events included. Its `deletedBy` is `backend`, as receivers know it, with `operator: true` beside it.
- **Lists** are read from indexes, in pages. One that filters what no index has together, such as an author's posts for an audience, looks at 5,000 rows a page at most: a page may then be short, or empty, and still have a next one.

### For an AI

With `console.app` set, `/console/mcp` on `http.addr` serves the same operations as tools over MCP (Streamable HTTP), one for each method of `AdminService`, such as `list_cases` and `take_down_post`. Deck's [MCP endpoint](https://github.com/luminyra/deck#mcp-operate-deck-from-an-ai) reaches it there; an MCP client of your own can too.

- **It is the operator's own access.** It takes the same token of `console.app`, and a tool call goes through the API above in the operator's name. Roles, what is withheld, revisions and the audit log are the same. Whoever signs in may list the tools.
- **Nothing is asked twice.** A tool that deletes, or settles a case, is marked destructive, and takes effect at once.
- **The audit log** has such a call with `mcp` and the client's name as the `user_agent` in `murmur_audit`.

## Apps

Which apps of ward murmur serves, and how, is in the database. Operators change it on the [console](#operators)'s page Settings, or with `AdminService`, while murmur runs, and a change holds for every replica within about a second.

| Of an app | Calls | What it is |
|---|---|---|
| Itself | `CreateApp`, `UpdateApp`, `DeleteApp` | Its ID at ward, and whether it is on. murmur asks ward for its name and icon |
| Rules | `UpdateApp` | All of them at once: an update without `rules` is refused, and what is left out of them is turned off or gets its default. `machines`: whether ward's machines may use the feed. `userSubscriptions`: whether users subscribe themselves, rather than the backend. `attachmentPrefix`, such as `{author}/`. Up to 10 `reactions`. `reportsEnabled` with up to 30 `reportKinds`. `limits` of posts, comments, reactions, subscriptions and reports. `bounds`, the most that the app takes: characters of a post (`postText`, 1 to 10,000) and a comment (`commentText`, 1 to 2,000), `attachments` (0 to 20) and `tags` (0 to 10) of a post, and `subscriptions` of a user, up to `subscriptions.max_per_user`. Those left out are as high as they may be, which `highest` of the app's settings tells |
| Keys | `CreateAppKey`, `RevokeAppKey` | Up to 20 `murmur_sk_` keys of its backends. murmur keeps the SHA-256 of each; the key is in the answer that makes it, and nowhere after |
| Webhook | `SaveWebhook`, `DeleteWebhook` | Where its [events](#events) go. The setting `events`, such as `post.created, comment.*`, or all without it; the secrets `url`, `secret` (`whsec_…`) and `previous_secret`, which signs too while the receiver moves from it |
| Word list | `SaveWordList` | Its words, a line each in [comb](https://github.com/luminyra/comb)'s format, up to 1 MiB, and what happens to a text with one: `OFF`, `MASK` or `REJECT` |
| Ward key | `SetWardKey` | One of its secret keys at ward, for [`murmur user delete`](#deleted-users). An `rk_` key, which only reads, is enough |

- **Who may change it.** An operator with one of `console.settings_roles`. Every operator may read it, without secrets. Give the role with care: who has it can make a key for an app's backend, and do with it all that `BackendService` allows.
- **Two at a time.** What was read has a `revision`, which a save gives back. When somebody saved meanwhile, it fails with `MURMUR_SETTINGS_CHANGED`: read it again. A revision never comes back, not even when something was deleted and set up anew.
- **Turned off,** an app's backends and users are refused with `MURMUR_UNKNOWN_APP`, and its webhook gets nothing, not even later. What there is of it stays, and goes with its users, or with the app [when ward deletes it](#deleted-users). Here, only an app that was never used can be deleted.
- **What cannot be used,** as after a change of the database by hand, holds back nothing else. An app, a webhook or a word list goes on as it was, and the answers say so in `problem`. A murmur that starts with it has nothing from before: it refuses an app without usable rules, and the texts of one without a usable word list, with `MURMUR_APP_UNUSABLE` (503), and keeps the events of a webhook until it can send them. Saving again repairs it.
- **Reactions.** Each is kept as what its kind was when it was set. Making a private kind public holds for what is set from then on: what was set before stays known to its user alone, who still sees it as theirs, and is in no count, list or event. Such a user makes theirs public by taking it back and setting it again. Making a public kind private hides all of it, and what was set while it was public shows again if the kind is made public again. One removed from the list is no longer shown, and is back when it is listed again.
- **Internal networks are out of reach.** murmur posts webhooks only to public addresses, and checks the address that a name resolves to when it connects. For an app on a network of your own, list that network in the configuration file, which operators cannot change: `webhooks.allow_networks = ["10.1.2.0/24"]`.
- **The audit log** has each change with the names of what was changed, and no value: `app.create`, `app.update`, `app.ward_key`, `app.delete`, `key.create`, `key.revoke`, `webhook.save`, `webhook.delete` and `filter.save`.

## Secrets

The URLs and secrets of webhooks and the apps' ward keys are sealed in the database with a key that is in the configuration:

```toml
[secrets]
key_file = "/run/secrets/murmur-key"   # or key = "…": 32 bytes in base64, from murmur keygen
```

They can be used and replaced, but not read back: an answer has the end of one, if it is long enough, and the host of a URL. Each is bound to its app, its revision and the settings beside it, so that nobody who can only write to the database has it used elsewhere.

- **Keep a copy** apart from the database's backups. Without the key, murmur starts and says which secrets must be entered again.
- **To replace it**, make a new one with `murmur keygen`, set it as `key` with another `key_id`, move the old one to `previous = { "1" = "…" }`, and restart every replica. At its start murmur seals everything with the new key. A replica that still ran with the old key may have saved something meanwhile, so once all have the new one, restart one more time: when its log says `every stored secret is sealed with the current key`, the old one can go.

## Events

With `events.enabled`, murmur publishes to NATS JetStream on `murmur.events.<app>.<type>`, in the stream `MURMUR_EVENTS`, which it creates. An app's [webhook](#apps) takes those that its `events` name.

| Type | When | Data |
|---|---|---|
| `post.created` | A post was made | `PostData`: the post, its author, `visibility`, `audiences`, `refs` without titles, `attachments` |
| `post.deleted` | A post was deleted, with its comments, of which no event tells | `PostData`, with `deletedBy` and the backend's `reason` |
| `comment.created` | A comment or reply was made | `CommentData`: the comment, its post, and the authors of the comment, the post (`postAuthorId`) and the comment it answers (`replyToAuthorId`) |
| `comment.deleted` | A comment was deleted | `CommentData`, with `deletedBy` and `reason` |
| `reaction.added` | A user set a public reaction on a post for the first time | `ReactionData`: the post, its author, the user, the reaction |
| `report.created` | A user [reported](#reports) a post or a comment | `ReportData`: the case, the report, who reported, the post, the comment, its author, the kind |
| `report.settled` | All open reports of a thing were settled, once for all of them | `SettledData`: the case, the post, the comment, its author, `resolution`, `reason`, how many reports |

`deletedBy` is `author`, `post_author`, `backend` or `user_deleted`; what an operator took down says `backend`, with `operator: true`. `resolution` is `dismissed`, `taken_down` or, when ward deleted the author, `user_deleted`. No event has a text, a tag, a place, a title, an attribute or the note of a report: read the post when you need them.

An event is staged in the transaction of its change and sent after it commits, at least once: drop one whose ID you have handled. The events about one post arrive in order. Messages carry `Murmur-Event-Type`, `Murmur-App-Id` and `Murmur-Post-Id`, besides dove's `Dove-Id`, the event's ID, and `Dove-Key`. Webhooks are signed as [Standard Webhooks](https://www.standardwebhooks.com) describes and tried for `webhooks.lifetime`; endpoints in internal networks need `webhooks.allow_networks`.

An event tells what happened, not who may still see it. Before you notify someone, you may ask whether they still see the post: `GetPost` in their place.

## Deleted users

An access token is good until it expires, also after ward ended its session or disabled its user. With `ward.events`, murmur remembers what ward ended for `ward.token_ttl`, which has to be ward's `tokens.access_ttl`, and answers such a token with 401. Each replica reads the events for this over a consumer of its own, `<ward.events.group>-ended-<ward.events.replica>`, which it makes anew at each start; the replica's name is `POD_NAME` or the host's by default. By webhook, only the replica that it reaches remembers.

murmur hears of users whom ward deleted by ward's `user.deleted` events, over NATS (`ward.events`) or by webhook (`ward.webhook`), and of deleted machines by `machine.deleted`. From then on they can do nothing, whatever token is left, and their posts, comments, reactions, subscriptions, memberships and hidden pairs are deleted, `cleanup.batch` rows to a transaction. Each post and comment has its event, by `user_deleted`, so that you can delete the files. The cases about what they wrote go too, with their copies, those still open with a `report.settled` by `user_deleted`; the reports that they made stay and count, without their ID and note. Without either source, murmur warns at its start, and what a deleted user left stays.

**When ward deletes an app**, with `app.deleted`, murmur asks ward whether the app is gone, and then deletes everything of it: first the app with its keys, webhook, word list and settings, so that from then on nothing of it is served, and then its posts, comments, reactions, audiences, subscriptions, hidden pairs and reports, `cleanup.batch` rows at a time. No event tells of them, as the app has no backend left. The audit log has it as `app.delete` by `ward`, and is kept for `retention.audit`. ward sends the event over NATS (`ward.events`), and to a webhook of its own configuration, whose secret goes in `ward.webhook.secrets`; the app's own webhook at ward cannot hear of it. murmur may also have missed the event, as when it was down for longer than ward's stream keeps it, 7 days, or hears of none: every hour, each replica asks ward which of the apps it still has, and one that is missing for 24 checks in a row, about a day, goes in the same way. The first miss is logged as a warning with the app, and a restart starts the count again. While ward does not answer, nothing counts, and when most apps are missing, or the console's own app, nothing is removed and the log has an error each time: ward may then be the wrong one, or run on old data.

**Deletions that murmur missed**, as in an outage longer than ward keeps its events or because murmur is newer than the deletion, `murmur user delete` finds, also while murmur runs:

```sh
murmur user delete APP -config murmur.toml                # says who would go, and what of them
murmur user delete APP -yes -config murmur.toml           # looks again, and deletes it for good
murmur user delete APP ID... [-yes] -config murmur.toml   # only these; the flags come after the IDs
```

It asks ward about every user and machine that murmur has something of, with the app's [ward key](#apps), and does what the event would have done. It asks ward's HTTP side beside `auth.jwks_url`, when that ends with `/.well-known/jwks.json`, else at `auth.issuer`. The murmur that serves then deletes what they left, in the background. bell, till, coffer and mast share [the rules](https://github.com/luminyra/ward/tree/main/sdk/go#users-deleted-unheard): whoever ward gives no clear answer about is left alone, an ID that ward does not make is skipped, and **do not use `-yes` after ward was restored from a backup** before you compared the lines. It ends with 0 when all was listed or deleted, 1 when somebody was left unsettled, and 2 for a mistake in the arguments or the configuration.

Stop telling murmur of a deleted user: a later replacement that still lists them makes them a member again, which harms nothing, but stays.

## API

gRPC on `grpc.addr` and HTTP/JSON on `http.addr`, from [api/proto/murmur/v1](api/proto/murmur/v1) and [api/proto/murmur/admin/v1](api/proto/murmur/admin/v1):

| Service | HTTP | Callers |
|---|---|---|
| `FeedService` | `/v1/feed/…` | Users with ward's access tokens or quay's signed identity; machines, where the app sets `machines`; backends with a key in the place of the user in the `Murmur-User-Id` header, who then see and may do what that user may |
| `BackendService` | `/v1/backend/…` | Backends with one of the app's `murmur_sk_` keys, which names the app |
| `AdminService` | `/v1/admin/…`, and [as MCP tools](#for-an-ai) `/console/mcp` | [Operators](#operators) with ward's access tokens of `console.app` and a role, when it is set |

| `FeedService` | HTTP |
|---|---|
| `CreatePost`, `ListPosts` | `POST`, `GET /v1/feed/posts` |
| `GetPost`, `DeletePost` | `GET`, `DELETE /v1/feed/posts/{id}` |
| `AddReaction`, `RemoveReaction`, `ListReactions` | `PUT`, `DELETE`, `GET /v1/feed/posts/{post_id}/reactions/{reaction}` |
| `AddComment`, `ListComments` | `POST`, `GET /v1/feed/posts/{post_id}/comments` |
| `DeleteComment` | `DELETE /v1/feed/posts/{post_id}/comments/{id}` |
| `ReportPost`, `ReportComment` | `POST /v1/feed/posts/{post_id}/reports`, `POST /v1/feed/posts/{post_id}/comments/{id}/reports` |
| `Subscribe`, `Unsubscribe` | `PUT`, `DELETE /v1/feed/subscriptions/{user_id}` |
| `ListSubscriptions`, `ListSubscribers` | `GET /v1/feed/subscriptions`, `GET /v1/feed/subscribers` |
| `GetPerson` | `GET /v1/feed/people/{user_id}` |

| `BackendService` | HTTP |
|---|---|
| `CreatePost`; `GetPost`; `DeletePost` | `POST /v1/backend/posts`; `GET /v1/backend/posts/{id}`; `POST /v1/backend/posts/{id}:delete` |
| `AddComment`; `GetComment`; `DeleteComment` | `POST /v1/backend/posts/{post_id}/comments`; `GET /v1/backend/comments/{id}`; `POST /v1/backend/comments/{id}:delete` |
| `PutAudience`, `GetAudience`, `DeleteAudience`, `ReplaceMembers` | `POST /v1/backend/audiences:put`, `GET …:get?name=`, `POST …:delete`, `POST …:replaceMembers` |
| `SetMemberships`, `SetHiddenPairs`, `SetSubscriptions` | `POST /v1/backend/memberships:set`, `/v1/backend/hiddenPairs:set`, `/v1/backend/subscriptions:set` |

| `AdminService` | HTTP |
|---|---|
| `GetOperator`, `ListApps`, `ListAuditEvents` | `GET /v1/admin/operator`, `/v1/admin/apps`, `/v1/admin/audit` |
| `GetOverview` | `GET /v1/admin/apps/{app_id}/overview` |
| `ListPosts`; `GetPost`; `ListPostComments`; `TakeDownPost` | `GET /v1/admin/apps/{app_id}/posts`; `GET …/posts/{id}`; `GET …/posts/{post_id}/comments`; `POST …/posts/{id}:takeDown` |
| `ListComments`; `GetComment`; `TakeDownComment` | `GET /v1/admin/apps/{app_id}/comments`; `GET …/comments/{id}`; `POST …/comments/{id}:takeDown` |
| `ListCases`; `GetCase`; `ListCaseReports`; `SettleCase` | `GET /v1/admin/apps/{app_id}/cases`; `GET …/cases/{id}`; `GET …/cases/{case_id}/reports`; `POST …/cases/{id}:settle` |
| `GetUserActivity`, `ListUserReports` | `GET /v1/admin/apps/{app_id}/users/{user_id}/activity`, `…/reports` |
| `CreateApp`; `GetApp`, `UpdateApp`, `DeleteApp`; `SetWardKey` | `POST /v1/admin/apps`; `GET`, `PUT`, `DELETE /v1/admin/apps/{app_id}`; `POST /v1/admin/apps/{app_id}:setWardKey` |
| `ListAppKeys`, `CreateAppKey`; `RevokeAppKey` | `GET`, `POST /v1/admin/apps/{app_id}/keys`; `DELETE …/keys/{key_id}` |
| `GetWebhook`, `SaveWebhook`, `DeleteWebhook` | `GET`, `PUT`, `DELETE /v1/admin/apps/{app_id}/webhook` |
| `GetWordList`, `SaveWordList` | `GET`, `PUT /v1/admin/apps/{app_id}/wordList` |

Every method but those that change settings may be sent again, and says so in its `idempotency_level`, by which [trans](https://github.com/luminyra/trans) retries it. Errors carry a `google.rpc.ErrorInfo` of the domain `murmur.luminyra.dev`; over HTTP it is in `details` of the problem document:

| Reason | HTTP | Meaning |
|---|---|---|
| `MURMUR_NOT_FOUND` | 404 | There is no such thing, or the caller may not see it |
| `MURMUR_INVALID_ARGUMENT`, `MURMUR_INVALID_PAGE_TOKEN` | 400 | The message names the field |
| `MURMUR_UNKNOWN_REACTION`, `MURMUR_CONTENT_REJECTED` | 400 | The app has no such reaction; a listed word |
| `MURMUR_UNAUTHENTICATED` | 401 | The key is not one of murmur's |
| `MURMUR_FORBIDDEN`, `MURMUR_UNKNOWN_APP`, `MURMUR_MACHINE_REFUSED`, `MURMUR_USER_DELETED` | 403 | Who is calling may not |
| `MURMUR_NOT_YOURS`, `MURMUR_AUDIENCE_REFUSED`, `MURMUR_PRIVATE_REACTION` | 403 | What the caller may see but not do; an audience they may not post to, or that is not there |
| `MURMUR_AUDIENCE_NOT_FOUND` | 404 | The backend posted to an audience that is not there |
| `MURMUR_TOO_MANY_SUBSCRIPTIONS`, `MURMUR_SUBSCRIPTIONS_BY_BACKEND`, `MURMUR_SUBSCRIPTIONS_BY_USERS` | 400 | See [Subscriptions](#subscriptions) |
| `MURMUR_REPORTS_OFF`, `MURMUR_CASE_SETTLED` | 400 | The app takes no reports; the case was settled another way |
| `MURMUR_RATE_LIMITED` | 429 | See [Safety](#safety) |
| `MURMUR_APP_UNUSABLE` | 503 | The [settings](#apps) of the app cannot be read |
| `MURMUR_SETTINGS_CHANGED`, `MURMUR_APP_EXISTS` | 409 | Somebody saved the settings meanwhile; murmur serves the app already |
| `MURMUR_APP_IN_USE`, `MURMUR_INTERNAL_ADDRESS` | 400 | See [Apps](#apps) |
| `MURMUR_WARD_UNAVAILABLE` | 503 | ward did not answer whether it has the app, or whether the key is the app's |

## Behind quay, with ward

[deploy/quay.toml](deploy/quay.toml) holds the clusters and routes to merge into [quay](https://github.com/luminyra/quay)'s configuration. Only `FeedService` is routed:

| Route | Match | To |
|---|---|---|
| `murmur` | prefix `/v1/feed` | murmur's HTTP listener, `http.addr` |
| `murmur-grpc` | prefix `/murmur.v1.FeedService` | murmur's gRPC listener, found in Consul |

`BackendService` stays inside: give no route that covers `/v1/backend` or `/murmur.v1.BackendService`, such as one for `/v1`. Its keys are the only thing it asks for. `AdminService` needs a route for a console whose browser cannot reach murmur itself: one for `/v1/admin`, on a host of the operators', that passes the `Authorization` header on, since murmur takes no signed identity there.

1. **The identity.** Give quay's `auth.identity` secret, base64 of 32 bytes, to murmur as `auth.gateway_secrets`. murmur then takes the caller from the `Identity-*` headers that quay signed. Without it, it checks the access token, which quay passes on only if the provider sets `forward_credential`.
2. **The provider.** The `ward` provider of the routes accepts the apps that murmur serves:

   ```toml
   [[auth.providers]]
   name = "ward"
   ward.issuer = "https://auth.example.com"
   ward.apps = ["<app ID>"]
   ```

3. **Discovery.** Set murmur's `[discovery]` to register its gRPC address in the Consul of quay's `[discovery.consul]`; or give the cluster `endpoints`.
4. **mutual TLS.** With murmur's `[identity]`, both of its listeners ask for a certificate: set `protocol = "h2"` on the gRPC cluster, and `server_name = "murmur"` and `upstream_tls` on both.

In ward, murmur needs no key of its own:

1. The app: its ID, the one that you [added](#apps), is the audience of its access tokens. Any session's token works; murmur asks for no scope or role.
2. Deleted users: with `nats.url` set, ward publishes them to `WARD_EVENTS`, which murmur reads with `ward.events.enabled`. Otherwise, add a webhook that reaches murmur's internal listener, and put its secret in `ward.webhook.app_secrets.<app>`:

   ```sh
   curl -s "${admin[@]}" -d '{"url": "http://murmur.internal:9100/hooks/ward", "eventTypes": ["user.deleted", "machine.deleted"], "enabled": true}' "$base/v1/apps/${app}/webhooks"
   ```

3. Machines: create them in ward as usual, and set `machines = true` for the app.

## Go SDK

```go
import murmur "github.com/luminyra/murmur/sdk/go"

client, err := murmur.Dial(murmur.ClientConfig{Address: "murmur.internal:9090", Key: os.Getenv("MURMUR_KEY")})
_, err = client.SetMemberships(ctx,
	murmur.Membership{Audience: "contacts:" + a, UserID: b, Member: true, Revision: contact.Version},
	murmur.Membership{Audience: "contacts:" + b, UserID: a, Member: true, Revision: contact.Version},
)
post, duplicate, err := client.PostAs(ctx, "official", "news:"+news.ID, murmur.Everyone(news.Text))
err = client.DeletePost(ctx, post.GetId(), "breaks rule 3")

handler, err := murmur.Webhook{Secrets: []string{secret}, Events: murmur.Events{
	CommentCreated: func(ctx context.Context, m event.Message[event.CommentData]) error { … },
}}.Handler()
```

See [sdk](sdk/go).

## Configuration

Every setting is in [deploy/murmur.toml](deploy/murmur.toml). The apps are [in the database](#apps). Settings can also be set with a `MURMUR_` variable; `murmur -h` lists them. With `MURMUR_CONSUL_KEY`, the configuration comes from Consul.

| Section | What it sets |
|---|---|
| `secrets` | The key that seals [secrets](#secrets) in the database: `key` or `key_file`, `key_id`, `previous` |
| `auth` | ward's `issuer`, `jwks_url`, and quay's `gateway_secrets` |
| `ward` | Where ward's deletions and ended sessions come from: `events` over NATS, `webhook` on the internal listener; `token_ttl` |
| `console` | The [operators' API](#operators), off until `app` names its ward app: `admin_roles`, `settings_roles`, `viewer_roles`, `cors_origins`, `read_posts` |
| `audiences`, `subscriptions` | `max_members` of an audience, `max_per_user` of a user's subscriptions, which an app may lower |
| `database`, `nats`, `events` | Storage and events |
| `webhooks` | `allow_networks`: the internal networks that webhooks may be in; how long they are tried |
| `cleanup`, `retention` | Deletions in the background, and how long tombstones, parts, settled cases and audit records are kept |
| `http`, `grpc`, `internal`, `log`, `telemetry`, `lifecycle` | Listeners, observability through [obs](https://github.com/luminyra/obs), and shutdown |
| `discovery` | Registers murmur's gRPC `address` in Consul while it is ready, through [disc](https://github.com/luminyra/disc) |
| `identity` | murmur's identity among the platform's services ([seal/workload](https://github.com/luminyra/seal/tree/main/workload)): both listeners serve mutual TLS as `spiffe://<trust_domain>/murmur`, and murmur reads ward's keys with its certificate |

`murmur check -config murmur.toml` validates the configuration. `murmur keygen` prints a key for `[secrets]`.

murmur reads the configuration again on `SIGHUP`, and when the Consul key changes. `ward.webhook.secrets` and `app_secrets` take effect at once; a change of anything else is logged and waits for a restart, and one that does not validate is logged and ignored.

### Moving apps out of the file

Through v0.1.0 murmur read `[[apps]]` from the configuration file. Keep it as `old.toml`, along with its word lists and environment variables. Write `murmur.toml` with `[secrets]` and without `[[apps]]`, `ward.secret_keys` and `webhooks.allow_private_networks`. Set `webhooks.allow_networks` for any internal destinations. For an empty database, skip straight to the import.

**To keep a v0.1.0 database**, pause app deletions during the rollout. If you use NATS and need a ward that includes the app in event subjects, first use a compatible version that does not yet publish `app.deleted`. Upgrade consumers before enabling that event. Follow the [v0.2.0 event cutover](CHANGELOG.md#020---2026-12-27) to drain ward's old outbox and murmur's old consumer, and finish this upgrade within the stream retention window. Pause incoming writes, let queued events and webhooks drain, then stop all murmur replicas and back up the database and configuration. From the murmur directory, connect `psql` to the database and schema named by `murmur.toml` and run the [one-time upgrade](scripts/upgrade-v0.1.0.sql).

```sh
psql -X -v ON_ERROR_STOP=1 -f scripts/upgrade-v0.1.0.sql
```

The script checks the completed v0.1.0 migration and changes the schema and its checksum in one transaction. A second run fails. If a lock takes longer than ten seconds, the transaction rolls back. Check that all writers have stopped before retrying. Review these effects before resuming traffic.

- **Every old reaction becomes private.** v0.1.0 kept no per-reaction privacy flag. Neither the latest app rules nor the old totals establish what was public. Users keep their own reactions, including withdrawals. Public counts and lists start empty. Retrying an active reaction keeps it private. A user who removes it and adds it again gets the current rule, which can produce a new public event. The upgrade leaves existing event and webhook queues intact.
- Deleted posts and comments stay deleted. A matching successful backend audit record restores the takedown and its reason. Where that evidence is missing, the actor and reason stay blank.
- Daily totals count every retained post and comment on its original UTC day, including deleted rows. Earlier cleanup may have removed rows, so historical totals can be incomplete.

Import the apps once, before starting murmur. Run both commands where the old word list paths resolve. Check the preview against the apps and rules used by the old deployment.

```sh
murmur import old.toml -config murmur.toml        # Says what it would move, and changes nothing
murmur import old.toml -yes -config murmur.toml   # Moves it, all or nothing
```

The keys of backends go on working. Each app's word lists become one list. Names stay behind, since murmur shows what ward calls an app. If the import fails after the upgrade, fix the configuration and retry the import alone. Verify access, filters and reaction visibility before reopening traffic. To roll back before serving writes, restore the backup and the old configuration together.

## Operating murmur

murmur keeps everything in PostgreSQL and migrates it at its start. Run as many replicas as you like: request IDs, counts, limits and revisions hold across them. `/livez`, `/readyz` and `/metrics` are on `internal.addr`, which clients must not reach.

NATS may be away, also when murmur starts: murmur connects in the background and stays ready, its events wait in the database, and ward's wait in their stream. The log says `not connected to NATS yet`, `connected to NATS`, `disconnected from NATS` and `reconnected to NATS`, and `messaging.client.connected` (in Prometheus `messaging_client_connected{messaging_system="nats"}`) is 1 or 0: alert on it.

| Metric | Labels | What it counts |
|---|---|---|
| `murmur_events_total` | `app`, `type` | Posts and comments made and deleted, first reactions, reports and settled cases |
| `murmur_changes_total` | `kind` (`audience`, `membership`, `pair`, `subscription`), `outcome` | What the backends' changes came to. `conflict` and `limit` are worth an alert |
| `resil_calls_total` | `resil_policy` (`murmur.posts`, …) | Decisions of the limits |

Every use case is also measured and traced by its name, such as `feeds.ListPosts`. No label holds an ID of a user or an audience, and no log what anyone wrote.

## Where it stops scaling

murmur writes a post once and works out who sees it when they read: fan-out on read. A new member sees the past, a deletion or a hidden pair holds at once, and an author of a million readers costs no more than one of ten. The price is at the reader: a page reads the newest posts of each range that it merges, one range for each audience of the reader, or for each author that they follow. No list scans a table; [tests](internal/adapter/persistence/plans_integration_test.go) check the plans of all of them on 240,000 posts, custom and generic.

Measured on that data with PostgreSQL 17 on a laptop, warm, for a first page of 20:

| List | Ranges | Time | Pages of 8 KiB looked at |
|---|---|---|---|
| Everything, a member of 105 audiences | 107 | 0.9 ms | 2,400 |
| Everything, a member of 1,000 | 1,002 | 5 ms | 14,000 |
| Everything, a member of 2,000 | 2,002 | 10 ms | 27,000 |
| Following 200 authors | 201 | 5 ms | 14,000 |
| Following 1,000 | 1,001 | 22 ms | 55,000 |
| Following 2,000 | 2,001 | 48 ms | 110,000 |

- **Users in many audiences.** The cost grows with the audiences of the reader, not with their size. It is fine for hundreds and bearable for a few thousand. murmur does not bound how many a user is in. Where someone has 10,000 contacts, each with an audience, a feed written to each reader when a post is made is the better design, and murmur is not it.
- **Following many.** The same, which is why `subscriptions.max_per_user` is there.
- **What a reader may not see** at the head of a range is read and skipped: someone hidden from an author who writes most of an app's posts, or a prolific author who posts to audiences that the reader is not in.
- **Tags.** A post has a row for each of its scopes and tags: one with 10 tags for 5 audiences has 66, and most have two or four. Ten tags in a query are ten times the ranges.
- **One busy post.** Its reactions of one kind take turns at the row of their count, and its comments at the post's, one transaction at a time.
- **Large audiences.** Replacing 100,000 members takes under a second in one transaction, during which other changes of that audience, and posts to it, wait. Prefer single changes, and replace now and then.
- **One database.** Lists are not sharded. Apps are independent of each other, so give a large one a murmur of its own.

## Limitations

- Posts and comments cannot be edited, pinned, ordered by anything but time, or searched. There are no drafts, reposts or polls; refs and attributes let an app build some of them.
- Mentions are the app's: murmur does not look for `@name`.
- Backends cannot list posts of all users, only read them by ID or list in a user's place.
- Counts include what a reader may not see: comments and reactions of someone hidden from them.
- Someone who comments at the very moment they are hidden from the author may still get it in. It is hidden with the pair.
- With `events.enabled = false` and no webhook, nothing tells of files to delete.
- The [console](#operators) learns only by opening a post, a comment or a case for whom it is, unless a list had it: from a link of elsewhere it asks before it opens, also what is for everyone. It lists open cases by their newest report, as the API does.
- With `[identity]`, murmur's listeners ask for a client certificate, which a browser has not: a console then needs a gateway in front of `/v1/admin/`.
- Operators see that something was deleted, by whom and why, for `retention.deleted`, and what the audit log says of it for `retention.audit`.
- A case shows the first report's copy; reports do not hide a post before someone decides.

## Development

murmur needs Go 1.27 and builds against the other Luminyra modules through the workspace's `go.work`, which the Makefile finds by itself.

```sh
make check        # Formatting, module, vet, go fix and caskvet checks; race tests with coverage
make integration  # Integration and end-to-end tests against a disposable PostgreSQL
make lint         # golangci-lint with .golangci.yml
make generate     # Regenerate the API bindings with buf
make run          # Run murmur with deploy/murmur.local.toml, or CONFIG=<file>
make image        # The murmur:dev image, built from the workspace root
```

`make integration` starts PostgreSQL with Compose, unless `MURMUR_TEST_DATABASE_URL` names one. `MURMUR_TEST_PLANS=1` logs the plans of the lists.

The domain, in [internal/domain/feed](internal/domain/feed), has the rules of posts and the registers of revisions. The use cases in [internal/application/feeds](internal/application/feeds) are [writ](https://github.com/luminyra/writ) commands and queries, one command per file. Each command runs in one transaction, in which its events are staged in the `murmur_events` outbox and in hail's queue. [internal/adapter/persistence](internal/adapter/persistence) says in one place, `visible`, who sees what.

Tests hold the registers against a model of the rules above: random histories, sent in random orders, repeated, in parts and at once. The end-to-end tests run murmur in process, one replica or two, against PostgreSQL and an embedded NATS server, with tokens signed as ward signs them.

## License

[MIT](LICENSE)
