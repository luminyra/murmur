// Package murmur is what a Go backend needs to use murmur, the feed service:
//
//   - Dial calls murmur's API with one of the app's keys: tell it of
//     audiences, hidden pairs and subscriptions, each at a revision, post and
//     comment as anyone, and take posts and comments down. ForUser reads and
//     acts as one of the app's users.
//   - Events receives what murmur tells of: posts, comments, reactions and
//     reports, by webhook, through Webhook, or over NATS, through
//     NewConsumer.
//
// A client of an end user, such as a web or mobile app, calls FeedService
// with the user's ward access token over HTTP/JSON and needs none of it.
//
// The package is named murmur and its path ends in sdk, so import it by name:
//
//	import murmur "github.com/luminyra/murmur/sdk/go"
package murmur
