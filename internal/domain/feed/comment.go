package feed

import (
	"crypto/rand"
	"strings"
	"time"

	"github.com/luminyra/writ"
)

// Comment is a comment on a post, or a reply to another comment of it. It
// never changes, and outlives the comment it answers.
type Comment struct {
	App, ID            string
	PostID, PostAuthor string
	Author             string
	// RequestID makes the comment once, as that of a Post does.
	RequestID string
	ByBackend bool
	Text      string
	// ReplyTo is the comment it answers, and ReplyToAuthor its author; both
	// are empty when it answers the post.
	ReplyTo, ReplyToAuthor string
	CreatedAt              time.Time
	// Deleted comments keep no text.
	Deleted bool
}

// NewComment returns the comment that author makes on post, answering
// replyTo unless it is nil, not yet stored.
func NewComment(author, requestID string, byBackend bool, text string, post Post, replyTo *Comment, now time.Time) (Comment, error) {
	if err := CheckID("author", author); err != nil {
		return Comment{}, err
	}
	if err := CheckID("request_id", requestID); err != nil {
		return Comment{}, err
	}
	text, err := CleanText("text", text, MaxCommentText, true)
	if err != nil {
		return Comment{}, err
	}
	if text == "" {
		return Comment{}, Invalid("text", "is required")
	}
	c := Comment{
		App: post.App, ID: "cmt_" + strings.ToLower(rand.Text()), PostID: post.ID, PostAuthor: post.Author,
		Author: author, RequestID: requestID, ByBackend: byBackend, Text: text, CreatedAt: now,
	}
	if replyTo != nil {
		c.ReplyTo, c.ReplyToAuthor = replyTo.ID, replyTo.Author
	}
	return c, nil
}

// CommentChanged tells that a comment was created or deleted, as PostChanged
// does of a post.
type CommentChanged struct {
	writ.EventMeta
	ID      string
	Comment Comment
	By      Actor
	Reason  string
}

// Created returns the event of c's creation.
func (c Comment) Created() *CommentChanged {
	return &CommentChanged{Name: CommentCreated, Aggregate: c.ID, At: c.CreatedAt, ID: newEventID(), Comment: c}
}

// DeletedBy returns the event of c's deletion.
func (c Comment) DeletedBy(by Actor, reason string, now time.Time) *CommentChanged {
	return &CommentChanged{Name: CommentDeleted, Aggregate: c.ID, At: now, ID: newEventID(), Comment: c, By: by, Reason: reason}
}
