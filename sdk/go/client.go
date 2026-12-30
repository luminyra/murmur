package murmur

import (
	"context"
	"errors"
	"strings"

	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	"github.com/luminyra/trans/rpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

const (
	keyPrefix = "murmur_sk_"
	// userKey names the user a backend acts for in a call's metadata, as
	// murmur's Murmur-User-Id header.
	userKey = "murmur-user-id"
)

// ClientConfig says how a backend reaches murmur.
type ClientConfig struct {
	// Address is murmur's gRPC address: host:port, or disc:///murmur with a
	// discoverer.
	Address string `toml:"address" json:"address" env:"ADDRESS" required:"true" usage:"murmur's gRPC address, host:port or disc:///murmur"`
	// Key is one of the app's murmur_sk_ keys in murmur's configuration.
	Key string `toml:"key" json:"key" env:"KEY" secret:"true" required:"true" usage:"the app's murmur_sk_ key"`
	// Insecure connects without TLS, inside a private network only: the key
	// is sent in the clear.
	Insecure bool `toml:"insecure" json:"insecure" env:"INSECURE" usage:"connect without TLS, inside a private network only"`
}

// Client calls murmur as the backend of one app. It is safe for concurrent
// use. Every call may be sent again: what carries a request ID or a revision
// takes effect once.
type Client struct {
	conn *grpc.ClientConn
	// Backend is murmur's BackendService, which the methods of Client call.
	Backend murmurv1.BackendServiceClient
	// Feed is murmur's FeedService: call it with a context from ForUser.
	Feed murmurv1.FeedServiceClient
}

// Dial returns a client of the murmur that cfg names. It connects when first
// used. opts add to the connection, such as interceptors. Statuses come back
// as murmur returned them.
func Dial(cfg ClientConfig, opts ...grpc.DialOption) (*Client, error) {
	return Connect(cfg, rpc.ClientOptions{DialOptions: opts, TrustStatus: true})
}

// Connect returns a client of the murmur that cfg names over a connection
// that github.com/luminyra/trans/rpc dials with opts. It connects when first
// used. cfg.Address may be disc:///murmur when opts.Discoverer can resolve
// it, and opts carry the interceptors and stats handlers of the calls, such
// as those that github.com/luminyra/obs/oteltrans.Client returns. The calls
// use TLS, from opts.TLS when it is set, unless cfg.Insecure.
func Connect(cfg ClientConfig, opts rpc.ClientOptions) (*Client, error) {
	if cfg.Address == "" {
		return nil, errors.New("murmur: Address is required")
	}
	if !strings.HasPrefix(cfg.Key, keyPrefix) {
		return nil, errors.New("murmur: Key must be one of the app's keys, starting with murmur_sk_")
	}
	conn, err := rpc.DialTLS(cfg.Address, cfg.Insecure, opts)
	if err != nil {
		return nil, err
	}
	// The key replaces an authorization that a context carries, such as a
	// user's token, with which murmur would act for that user, whomever the
	// call names.
	cc := rpc.WithKey(conn, cfg.Key)
	return &Client{conn: conn, Backend: murmurv1.NewBackendServiceClient(cc), Feed: murmurv1.NewFeedServiceClient(cc)}, nil
}

// Close closes the connection.
func (c *Client) Close() error { return c.conn.Close() }

// ForUser makes the calls of Client.Feed with the context act as the user
// userID of the app: they see what that user sees, and may do what they may.
func ForUser(ctx context.Context, userID string) context.Context {
	md, _ := metadata.FromOutgoingContext(ctx)
	md = md.Copy()
	md.Set(userKey, userID)
	return metadata.NewOutgoingContext(ctx, md)
}

// Everyone returns the content of a post with text for everyone signed in to
// the app.
func Everyone(text string) *murmurv1.PostContent {
	return &murmurv1.PostContent{Text: text, Visibility: murmurv1.Visibility_VISIBILITY_EVERYONE}
}

// ToAudiences returns the content of a post with text for the members of
// audiences.
func ToAudiences(text string, audiences ...string) *murmurv1.PostContent {
	return &murmurv1.PostContent{Text: text, Visibility: murmurv1.Visibility_VISIBILITY_AUDIENCES, Audiences: audiences}
}

// PostAs publishes a post as author, who may be anyone, such as an official
// account that is no ward user. The same requestID again for the author
// returns the first post, and true.
func (c *Client) PostAs(ctx context.Context, author, requestID string, content *murmurv1.PostContent) (*murmurv1.Post, bool, error) {
	resp, err := c.Backend.CreatePost(ctx, &murmurv1.BackendServiceCreatePostRequest{Author: author, RequestId: requestID, Content: content})
	return resp.GetPost(), resp.GetDuplicate(), err
}

// Comment is a comment to add.
type Comment struct {
	// PostID is the post it is on, and ReplyTo the comment of it that it
	// answers, or empty.
	PostID, ReplyTo string
	Text            string
	// RequestID makes the comment once for its author.
	RequestID string
}

// CommentAs adds a comment as author. The same RequestID again for the
// author returns the first comment, and true.
func (c *Client) CommentAs(ctx context.Context, author string, m Comment) (*murmurv1.Comment, bool, error) {
	resp, err := c.Backend.AddComment(ctx, &murmurv1.BackendServiceAddCommentRequest{
		Author: author, PostId: m.PostID, ReplyTo: m.ReplyTo, Text: m.Text, RequestId: m.RequestID,
	})
	return resp.GetComment(), resp.GetDuplicate(), err
}

// Post returns any post of the app, whoever may see it, such as one that was
// reported.
func (c *Client) Post(ctx context.Context, id string) (*murmurv1.Post, error) {
	return c.Backend.GetPost(ctx, &murmurv1.BackendServiceGetPostRequest{Id: id})
}

// Comment returns any comment of the app.
func (c *Client) Comment(ctx context.Context, id string) (*murmurv1.Comment, error) {
	return c.Backend.GetComment(ctx, &murmurv1.BackendServiceGetCommentRequest{Id: id})
}

// DeletePost takes a post down, for a reason that the post.deleted event and
// murmur's audit trail carry.
func (c *Client) DeletePost(ctx context.Context, id, reason string) error {
	_, err := c.Backend.DeletePost(ctx, &murmurv1.BackendServiceDeletePostRequest{Id: id, Reason: reason})
	return err
}

// DeleteComment takes a comment down, as DeletePost does a post.
func (c *Client) DeleteComment(ctx context.Context, id, reason string) error {
	_, err := c.Backend.DeleteComment(ctx, &murmurv1.BackendServiceDeleteCommentRequest{Id: id, Reason: reason})
	return err
}
