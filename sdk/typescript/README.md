# @luminyra/murmur

Posts, comments, reactions, reports, profiles and subscriptions.
Browser ES modules with TypeScript declarations and no runtime dependencies.

## Install from source

With Node 22 or later, run `npm ci`, `npm test` and `npm pack` in
`sdk/typescript`. In your application install the resulting archive.

```sh
npm install /path/to/luminyra-murmur-0.1.0.tgz
```

## Usage

```ts
import { MurmurClient } from '@luminyra/murmur'

const murmur = new MurmurClient({ baseUrl: '/murmur', accessToken })
const page = await murmur.listPosts({ tags: ['music', 'games'] })
```

Each tag is sent as its own query parameter. Use the cursor returned
by the service to continue through the feed.

Use the service's HTTPS base URL including any gateway prefix. The sample
paths assume a same-origin gateway. HTTP is allowed only on localhost.
Supply the user's short-lived `accessToken` as a string or a callback
returning the latest token, optionally async. Never ship machine credentials.
You can inject `fetch` for testing.

HTTP failures throw `HttpError` with `status`, `code`, `message`, `details`
and `retryAfter`. Pass an optional `AbortSignal` last to cancel a request.
Fetch and abort errors propagate directly. Writes are never retried automatically.
A request takes at most 30 seconds, plus the wait of a long poll. Set `timeoutMs` for
another limit, or 0 for none but your signal.

## Contracts

The `Murmur` type namespace follows ProtoJSON with lowerCamelCase,
decimal strings for 64-bit integers, Base64 bytes, enum names and timestamp
strings. Path fields are required. The server enforces business rules.

Review access and HTTP bindings before changing the shared user method
list in [sdk/contract/rpc.json](../../sdk/contract/rpc.json). Run `npm run generate` after
changing this list or the service's [protobuf contracts](../../api/proto).
The [generator](tool/generate.mjs) is the same file in every service.
Change it in [luminyra/.github](https://github.com/luminyra/.github/blob/main/sdk/generate.mjs)
and copy it over. Check in the generated source. `npm test` checks for drift, compiles the
package and its typed consumer, and runs mock transport tests.

## Feed, interactions and media

```ts
import { MurmurFeed, resolveMedia } from '@luminyra/murmur'
const feed = new MurmurFeed(murmur)
for await (const post of feed.posts({ following: true, pageSize: 20 }, signal)) {
  const urls = await resolveMedia(crate, post.content?.attachments ?? [], { signal })
  render(post, urls)
}
await feed.publish(draft.requestId, { text: draft.text, attachments: [completedFile] }, signal)
await feed.setReaction(postId, 'like', true, signal)
await feed.comment(reply.requestId, postId, reply.text, { replyTo, signal })
```

Use one feed per account. `posts` and `comments({ postId, replyTo }, signal)` fetch lazily, preserve filters, skip duplicate IDs and reject repeated cursors. Break to stop fetching. Reaction writes for the same post and reaction run in order. Persist a stable request ID per draft across retries. Publish the author's completed Crate files by key and MIME type. Murmur verifies ownership. Supply a user Crate client to resolve up to 20 attachments, optionally with `variant`. Missing, inaccessible, expired or unsafe URLs produce `undefined` in their original positions. Do not persist signed URLs or assume every reader has file access.
