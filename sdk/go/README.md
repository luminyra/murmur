# murmur/sdk

What a Go backend uses [murmur](https://github.com/luminyra/murmur) with, without murmur's server.

```sh
go get github.com/luminyra/murmur/sdk/go
```

The package is named `murmur`:

```go
import murmur "github.com/luminyra/murmur/sdk/go"
```

| To | Use |
|---|---|
| Call murmur with one of the app's `murmur_sk_` keys | `Dial(ClientConfig)`, `Connect(ClientConfig, rpc.ClientOptions)` |
| Tell who is in an audience | `Client.ReplaceMembers`, `Client.SetMemberships` |
| Say who may post to it, delete it, look at it | `Client.PutAudience`, `Client.DeleteAudience`, `Client.Audience` |
| Hide users from each other | `Client.SetHiddenPairs` |
| Subscribe users to authors | `Client.SetSubscriptions` |
| Post and comment as anyone | `Client.PostAs` with `Everyone` or `ToAudiences`, `Client.CommentAs` |
| Read and take down any post or comment | `Client.Post`, `Client.Comment`, `Client.DeletePost`, `Client.DeleteComment` |
| See and do what a user may, such as report a post | `Client.Feed` with a context from `ForUser` |
| Receive events | `Events` with `Webhook` (HTTP, Standard Webhooks signatures) or `Events.Dove`, `NewConsumer`, `Subjects` (NATS). An app names itself in `Events.AppID`, and over NATS reads [the consumer made for it](https://github.com/luminyra/dove#let-an-app-read-its-own-events-alone) |

An empty `AppID` takes the events of every app and says nothing about it: over a webhook or a consumer that several apps share, always set it. With a wrong one every event is logged, acknowledged and dropped, and does not come again: compare it with the app's ID at ward.

The event types are in [`github.com/luminyra/murmur/event`](../event).

```go
client, err := murmur.Dial(murmur.ClientConfig{Address: "murmur.internal:9090", Key: os.Getenv("MURMUR_KEY")})
if err != nil {
	return err
}
outcomes, err := client.SetMemberships(ctx, murmur.Membership{
	Audience: "team:" + team.ID, UserID: userID, Member: true, Revision: team.Version,
})
```

Each change carries a revision that your backend raises, and may be sent late, twice and out of order: the highest one stands. `Applied`, `Unchanged` and `Stale` all mean that murmur is at least as new as the change. An error that matches `ErrConflict` or `ErrLimit` names the first change that murmur refused: the others took effect, and sending it again does not help. After any other error, send all of them again.

The methods split what one call cannot carry: memberships, pairs and subscriptions into calls of 1,000, and the members of a replacement into parts of 10,000, which take effect together.

Every call carries the app's key, in place of an authorization that `ctx` already carries, such as a user's ward token; `ctx` itself is left as it is. `Connect` takes the options of [trans/rpc](https://github.com/luminyra/trans) instead of gRPC dial options: with a discoverer, `Address` may be `disc:///murmur`, and [obs/oteltrans](https://github.com/luminyra/obs) `Client` adds tracing, a default deadline, retries and a breaker. All of murmur's methods are idempotent, so all are retried.

The same event may arrive twice with the same ID: drop one already handled. When a function fails, murmur sends the event again; one that does not decode is logged and dropped, since no retry would help.

## License

[MIT](../LICENSE)

## Operator API (`sdk/admin`)

`Admin` covers the console's apps, settings, content moderation and audit. The server checks the operator's roles. Keep using `murmur.Client.Backend` with `murmur_sk_` for app operations and `Feed` with `ForUser` for user calls. The server registers this service only when its console is configured. Use the operator's Ward access token for that console app.

Import the [admin subpackage](admin) in a trusted Go backend from a revision
that includes it. Keep credentials off the frontend. Dial once, share the
connection across requests and call `Close` at shutdown. Use `Connect` with
`rpc.ClientOptions` for service discovery (`disc:///murmur`), custom TLS or
interceptors. TLS is on by default.

```go
import (
    "context"
    adminv1 "github.com/luminyra/murmur/api/gen/go/murmur/admin/v1"
    "github.com/luminyra/murmur/sdk/go/admin"
)

func listApps(ctx context.Context, c *admin.Client, token string) (*adminv1.ListAppsResponse, error) {
    return c.Admin.ListApps(admin.AsOperator(ctx, token), &adminv1.ListAppsRequest{})
}
```

Create `c` with `admin.Dial(admin.ClientConfig{Address: "murmur.example.org:9090"})`
and check the error. Pass a context with a deadline and the raw token without
`Bearer `. Calls replace outgoing authorization and remove delegated identities.
A missing or malformed credential returns `admin.ErrOperatorToken` locally.
The server authenticates the operator and enforces permissions. Use
`c.Admin.GetOperator` to read the caller's role before showing controls.
