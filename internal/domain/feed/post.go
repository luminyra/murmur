package feed

import (
	"crypto/rand"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/luminyra/writ"
)

// Visibility says who sees a post. Its author always does.
type Visibility int32

// The visibilities, as they are stored.
const (
	// Everyone is everyone signed in to the app.
	Everyone Visibility = 1
	// ToAudiences is the members of the post's audiences.
	ToAudiences Visibility = 2
	// AuthorOnly is its author alone.
	AuthorOnly Visibility = 3
)

// Attachment is a file that a post shows, which murmur never opens.
type Attachment struct {
	Key         string `json:"key"`
	ContentType string `json:"content_type"`
}

// Ref points to something outside murmur that a post is about.
type Ref struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
}

// Content is what a post says and to whom.
type Content struct {
	Text        string
	Attachments []Attachment
	Tags        []string
	Place       string
	Refs        []Ref
	Attributes  map[string]string
	Visibility  Visibility
	// Audiences are names, with ToAudiences alone.
	Audiences []string
}

// Post is a post. It never changes: it is there, or deleted. Its text is
// not editable, because everything that hangs on it was said of the text as
// it was: the comments and reactions, the decision of whoever reviewed it,
// and the events, which carry no text by which a consumer could tell one
// version from another.
type Post struct {
	App, ID, Author string
	// RequestID makes the post once for its author, apart for those that the
	// backend posts as them, with ByBackend.
	RequestID string
	ByBackend bool
	Content
	CreatedAt time.Time
	// Deleted posts keep only who made them, when, for whom and by which
	// request, so that a late retry does not publish them again.
	Deleted bool
}

// NewPost returns the post that author makes of c, not yet stored. prefix,
// unless it is empty, starts the key of every attachment.
func NewPost(app, author, requestID string, byBackend bool, c Content, prefix string, now time.Time) (Post, error) {
	if err := CheckID("author", author); err != nil {
		return Post{}, err
	}
	if err := CheckID("request_id", requestID); err != nil {
		return Post{}, err
	}
	c, err := c.clean(prefix)
	if err != nil {
		return Post{}, err
	}
	return Post{
		App: app, ID: "pst_" + strings.ToLower(rand.Text()), Author: author, RequestID: requestID, ByBackend: byBackend,
		Content: c, CreatedAt: now,
	}, nil
}

func (c Content) clean(prefix string) (Content, error) {
	var err error
	if c.Text, err = CleanText("text", c.Text, MaxPostText, true); err != nil {
		return c, err
	}
	if c.Text == "" && len(c.Attachments) == 0 && len(c.Refs) == 0 {
		return c, Invalid("text", "is required in a post without attachments and refs")
	}
	if err := checkAttachments(c.Attachments, prefix); err != nil {
		return c, err
	}
	if c.Tags, err = CleanTags(c.Tags); err != nil {
		return c, err
	}
	if c.Place, err = CleanText("place", c.Place, MaxPlace, false); err != nil {
		return c, err
	}
	if c.Refs, err = cleanRefs(c.Refs); err != nil {
		return c, err
	}
	if err := checkAttributes(c.Attributes); err != nil {
		return c, err
	}
	c.Attachments, c.Attributes = slices.Clone(c.Attachments), maps.Clone(c.Attributes)
	return c.address()
}

// address checks for whom the post is, and sorts its audiences.
func (c Content) address() (Content, error) {
	switch c.Visibility {
	case Everyone, AuthorOnly:
		if len(c.Audiences) > 0 {
			return c, Invalid("audiences", "go with the visibility AUDIENCES")
		}
		return c, nil
	case ToAudiences:
	default:
		return c, Invalid("visibility", "is unknown")
	}
	if len(c.Audiences) == 0 || len(c.Audiences) > MaxAudiences {
		return c, Invalid("audiences", "must be 1 to 5")
	}
	for _, name := range c.Audiences {
		if err := CheckID("audiences", name); err != nil {
			return c, err
		}
	}
	c.Audiences = slices.Compact(slices.Sorted(slices.Values(c.Audiences)))
	return c, nil
}

func checkAttachments(list []Attachment, prefix string) error {
	if len(list) > MaxAttachments {
		return Invalid("attachments", "are too many")
	}
	seen := make(map[string]bool, len(list))
	for _, a := range list {
		if err := checkASCII("attachments.key", a.Key, MaxAttachmentKey); err != nil {
			return err
		}
		if rest, ok := strings.CutPrefix(a.Key, prefix); !ok || rest == "" {
			return Invalid("attachments.key", "must be a file of the author's")
		}
		if seen[a.Key] {
			return Invalid("attachments.key", "must differ")
		}
		seen[a.Key] = true
		if len(a.ContentType) > MaxContentType || !contentType.MatchString(a.ContentType) {
			return Invalid("attachments.content_type", "must be a media type such as image/webp")
		}
	}
	return nil
}

func cleanRefs(refs []Ref) ([]Ref, error) {
	if len(refs) > MaxRefs {
		return nil, Invalid("refs", "are too many")
	}
	var out []Ref
	for _, r := range refs {
		if len(r.Kind) > MaxRefKind || !refKind.MatchString(r.Kind) {
			return nil, Invalid("refs.kind", "must be lower snake case of at most 40 characters")
		}
		if err := CheckID("refs.id", r.ID); err != nil {
			return nil, err
		}
		title, err := CleanText("refs.title", r.Title, MaxRefTitle, false)
		if err != nil {
			return nil, err
		}
		out = append(out, Ref{Kind: r.Kind, ID: r.ID, Title: title})
	}
	return out, nil
}

func checkAttributes(attributes map[string]string) error {
	if len(attributes) > MaxAttributes {
		return Invalid("attributes", "are too many")
	}
	for k, v := range attributes {
		if len(k) > MaxAttributeKey || !attributeKey.MatchString(k) {
			return Invalid("attributes", "need keys of 1 to 64 letters, digits, '_', '-', '.' and ':'")
		}
		if len(v) > MaxAttributeValue || !utf8.ValidString(v) || strings.ContainsFunc(v, unicode.IsControl) {
			return Invalid("attributes", "need values of at most 512 bytes of UTF-8 without control characters")
		}
	}
	return nil
}

// Actor says who deleted something.
type Actor string

// The actors, as the database keeps them. The events name them so too, but
// for ByOperator, which they tell as ByBackend with a mark.
const (
	ByAuthor      Actor = "author"
	ByPostAuthor  Actor = "post_author"
	ByBackend     Actor = "backend"
	ByOperator    Actor = "operator"
	ByUserDeleted Actor = "user_deleted"
)

// TakesDown reports whether what a deletes is taken down, for a reason,
// rather than deleted by, or with, whoever wrote it.
func (a Actor) TakesDown() bool { return a == ByBackend || a == ByOperator }

// The names of the domain events.
const (
	PostCreated    = "post.created"
	PostDeleted    = "post.deleted"
	CommentCreated = "comment.created"
	CommentDeleted = "comment.deleted"
	ReactionAdded  = "reaction.added"
	ReportCreated  = "report.created"
	ReportSettled  = "report.settled"
	AppealCreated  = "appeal.created"
	AppealSettled  = "appeal.settled"
)

// PostChanged tells that a post was created or deleted. ID identifies the
// event for those who receive it, and Post is the post as it was made. By
// and Reason are those of a deletion.
type PostChanged struct {
	writ.EventMeta
	ID     string
	Post   Post
	By     Actor
	Reason string
}

// Created returns the event of p's creation.
func (p Post) Created() *PostChanged {
	return &PostChanged{Name: PostCreated, Aggregate: p.ID, At: p.CreatedAt, ID: newEventID(), Post: p}
}

// DeletedBy returns the event of p's deletion.
func (p Post) DeletedBy(by Actor, reason string, now time.Time) *PostChanged {
	return &PostChanged{Name: PostDeleted, Aggregate: p.ID, At: now, ID: newEventID(), Post: p, By: by, Reason: reason}
}

// ReactionSet tells that User set Reaction on a post for the first time.
type ReactionSet struct {
	writ.EventMeta
	ID                            string
	App, PostID, PostAuthor, User string
	Reaction                      string
}

// FirstReaction returns the event that user set reaction on a post of
// author for the first time.
func FirstReaction(app, postID, author, user, reaction string, now time.Time) *ReactionSet {
	return &ReactionSet{
		Name: ReactionAdded, Aggregate: postID, At: now, ID: newEventID(),
		App: app, PostID: postID, PostAuthor: author, User: user, Reaction: reaction,
	}
}

func newEventID() string { return uuid.NewV7().String() }
