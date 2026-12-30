# murmur/event

What [murmur](https://github.com/luminyra/murmur) tells other services of: the types, NATS subjects and JSON bodies of the events it publishes to NATS JetStream and posts to apps' webhooks.

```sh
go get github.com/luminyra/murmur/event
```

The module depends on the standard library and dove's event envelope alone, so any service can decode murmur's events without murmur's gRPC contract.

| Type | Data |
|---|---|
| `post.created`, `post.deleted` | `PostData`: `postId`, `authorId`, `userId`, `visibility`, `audiences`, `refs`, `attachments`, `createTime`, and of a deletion `deletedBy` and `reason` |
| `comment.created`, `comment.deleted` | `CommentData`: `commentId`, `authorId`, `userId`, `postId`, `postAuthorId`, `replyTo`, `replyToAuthorId`, `createTime`, and of a deletion `deletedBy` and `reason` |
| `reaction.added` | `ReactionData`: `postId`, `postAuthorId`, `userId`, `reaction`, `createTime` |
| `report.created` | `ReportData`: `caseId`, `reportId`, `userId`, `postId`, `commentId`, `authorId`, `kind`, `createTime` |
| `report.settled` | `SettledData`: `caseId`, `postId`, `commentId`, `authorId`, `userId`, `resolution`, `reason`, `operator`, `reportCount`, `settleTime` |

Each data starts with `appId`, and `userId` is whom the event is about: the author, who reacted, or who reported. None has what anyone wrote: no text, tag, place, title of a ref, attribute, or note of a report. `reason` is what the app's own backend gave, or an operator of murmur's console: `deletedBy` is `backend` for both, and `operator` is true for the latter.

`TypeOf` tells what an event is, `Decode[event.CommentData]` reads it, and their errors on a body that is not an event match `ErrMalformed`. An event may arrive twice with the same ID, and murmur may add types: drop what you have handled, and ignore what you do not know. The [SDK](../sdk/go) receives the events by webhook or with dove.

## License

[MIT](../LICENSE)
