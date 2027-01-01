// Package event is what murmur tells other services: the events it publishes
// to NATS JetStream and posts to an app's webhook endpoint, of posts,
// comments, reactions, reports and appeals. They name everyone an app may want to notify, and
// never carry what anyone wrote.
//
// It is a module of its own that imports the standard library and dove's
// event envelope alone, so that any service can decode murmur's events
// without murmur's gRPC contract. The Events of
// github.com/luminyra/murmur/sdk/go give each event to a function of its type;
// Decode and TypeOf decode a body by hand.
package event

import (
	"cmp"
	"time"

	"github.com/luminyra/dove/envelope"
)

// Type says what an event tells of. murmur may add types, which a receiver
// acknowledges and ignores. Its Matches and MatchesAny compare it with
// patterns such as "comment.*".
type Type = envelope.Type

// The types of event.
const (
	// PostCreated tells of a new post. Its data is PostData.
	PostCreated Type = "post.created"
	// PostDeleted tells of a post deleted, with its comments, of which no
	// event of their own tells. Its data is PostData.
	PostDeleted Type = "post.deleted"
	// CommentCreated tells of a new comment or reply. Its data is
	// CommentData.
	CommentCreated Type = "comment.created"
	// CommentDeleted tells of a comment deleted. Its data is CommentData.
	CommentDeleted Type = "comment.deleted"
	// ReactionAdded tells of the first time a user set a public reaction on
	// a post; not of one set again after it was taken back. Its data is
	// ReactionData.
	ReactionAdded Type = "reaction.added"
	// ReportCreated tells that a user reported a post or a comment, in an
	// app whose reports are on. Its data is ReportData.
	ReportCreated Type = "report.created"
	// ReportSettled tells that all open reports of a post or a comment were
	// settled, once for all of them. Its data is SettledData.
	ReportSettled Type = "report.settled"
	// AppealCreated tells that the author of something that was taken down
	// appealed. Its data is AppealData.
	AppealCreated Type = "appeal.created"
	// AppealSettled tells that an operator answered the appeal, which its
	// author reads with ListTakedowns. Its data is AppealData.
	AppealSettled Type = "appeal.settled"
)

// Types lists every type murmur sends.
var Types = []Type{PostCreated, PostDeleted, CommentCreated, CommentDeleted, ReactionAdded, ReportCreated, ReportSettled, AppealCreated, AppealSettled}

// DefaultSubjectPrefix comes before the app and the type in the NATS subject
// of an event, when murmur's events.subject_prefix is not set.
const DefaultSubjectPrefix = "murmur.events"

// Subject returns the NATS subject that murmur publishes the events of type
// t of app on: prefix, the app and the type, joined by dots, such as
// murmur.events.<app>.post.created. An empty prefix means
// DefaultSubjectPrefix.
func Subject(prefix, app string, t Type) string {
	return envelope.Subject(cmp.Or(prefix, DefaultSubjectPrefix), app, t)
}

// Subjects returns the NATS subject filter of every event of app under
// prefix: murmur.events.<app>.> by default. An empty app takes every app's.
func Subjects(prefix, app string) string {
	return envelope.Subjects(cmp.Or(prefix, DefaultSubjectPrefix), app)
}

// The headers of an event published to NATS, besides dove's envelope:
// Dove-Id, the event's ID, and Dove-Key, which names the post and orders the
// events about it.
const (
	// HeaderType holds the event's Type.
	HeaderType = "Murmur-Event-Type"
	// HeaderApp holds the ID of the app.
	HeaderApp = "Murmur-App-Id"
	// HeaderPost holds the ID of the post.
	HeaderPost = "Murmur-Post-Id"
)

// Message is the body of an event, whose Data is that of its Type. ID is the
// Dove-Id header of a NATS message, or the webhook-id header of a webhook.
type Message[D any] = envelope.Message[D]

// The visibilities of a post.
const (
	Everyone  = "everyone"
	Audiences = "audiences"
	Author    = "author"
)

// Actor says who deleted a post or a comment.
type Actor string

// The actors.
const (
	// ByAuthor is its author.
	ByAuthor Actor = "author"
	// ByPostAuthor is the author of the post that the comment was on.
	ByPostAuthor Actor = "post_author"
	// ByBackend is the app's backend, or, where Operator says so, one of
	// murmur's operators. Either gave a reason.
	ByBackend Actor = "backend"
	// ByUserDeleted is murmur itself, after ward deleted the author.
	ByUserDeleted Actor = "user_deleted"
)

// PostData is a post that was created or deleted.
type PostData struct {
	AppID    string `json:"appId"`
	PostID   string `json:"postId"`
	AuthorID string `json:"authorId"`
	// UserID is the AuthorID, under the name that every service's events
	// share.
	UserID string `json:"userId"`
	// Visibility is everyone, audiences or author, and Audiences are the
	// names of the audiences.
	Visibility string   `json:"visibility"`
	Audiences  []string `json:"audiences,omitempty"`
	// Refs are what the post is about, without their titles.
	Refs []Ref `json:"refs,omitempty"`
	// Attachments are the post's files, which nobody sees any more once it
	// is deleted.
	Attachments []Attachment `json:"attachments,omitempty"`
	CreateTime  time.Time    `json:"createTime"`
	// DeletedBy and Reason are those of post.deleted: who deleted it, and
	// what the backend gave as its reason.
	DeletedBy Actor  `json:"deletedBy,omitempty"`
	Reason    string `json:"reason,omitempty"`
	// Operator says that one of murmur's operators took it down, not the
	// app's backend, which DeletedBy names for both.
	Operator bool `json:"operator,omitempty"`
}

// Ref is something outside murmur that a post is about.
type Ref struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// Attachment is a file of a post.
type Attachment struct {
	Key         string `json:"key"`
	ContentType string `json:"contentType"`
}

// CommentData is a comment that was created or deleted.
type CommentData struct {
	AppID        string `json:"appId"`
	CommentID    string `json:"commentId"`
	PostID       string `json:"postId"`
	PostAuthorID string `json:"postAuthorId"`
	AuthorID     string `json:"authorId"`
	// UserID is the AuthorID, under the name that every service's events
	// share.
	UserID string `json:"userId"`
	// ReplyTo is the comment it answers, and ReplyToAuthorID that comment's
	// author; both are empty when it answers the post.
	ReplyTo         string    `json:"replyTo,omitempty"`
	ReplyToAuthorID string    `json:"replyToAuthorId,omitempty"`
	CreateTime      time.Time `json:"createTime"`
	// DeletedBy, Reason and Operator are those of comment.deleted, as in
	// PostData.
	DeletedBy Actor  `json:"deletedBy,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Operator  bool   `json:"operator,omitempty"`
}

// ReactionData is a reaction that a user set on a post for the first time.
type ReactionData struct {
	AppID        string `json:"appId"`
	PostID       string `json:"postId"`
	PostAuthorID string `json:"postAuthorId"`
	UserID       string `json:"userId"`
	// Reaction is its name in the app's configuration, such as like.
	Reaction   string    `json:"reaction"`
	CreateTime time.Time `json:"createTime"`
}

// ReportData is a report that a user made of a post or a comment.
type ReportData struct {
	AppID string `json:"appId"`
	// CaseID names all reports of the same thing that are open together, and
	// is that of the report.settled that closes them.
	CaseID   string `json:"caseId"`
	ReportID string `json:"reportId"`
	// UserID is who reported.
	UserID string `json:"userId"`
	// PostID is the post that was reported, or that the comment CommentID,
	// which was, is on.
	PostID    string `json:"postId"`
	CommentID string `json:"commentId,omitempty"`
	// AuthorID is who wrote what was reported.
	AuthorID string `json:"authorId"`
	// Kind is one of the app's configuration, such as spam.
	Kind       string    `json:"kind"`
	CreateTime time.Time `json:"createTime"`
}

// Resolution says how reports were settled.
type Resolution string

// The resolutions.
const (
	// Dismissed is an operator's: nothing was done.
	Dismissed Resolution = "dismissed"
	// TakenDown is that what was reported is gone: an operator or the app's
	// backend took it down, or an operator found the reports right after its
	// author had deleted it.
	TakenDown Resolution = "taken_down"
	// UserDeleted is murmur's own, after ward deleted the author.
	UserDeleted Resolution = "user_deleted"
)

// SettledData is the reports of a post or a comment that were settled.
type SettledData struct {
	AppID string `json:"appId"`
	// CaseID is that of the report.created of each.
	CaseID    string `json:"caseId"`
	PostID    string `json:"postId"`
	CommentID string `json:"commentId,omitempty"`
	AuthorID  string `json:"authorId"`
	// UserID is the AuthorID, under the name that every service's events
	// share.
	UserID     string     `json:"userId"`
	Resolution Resolution `json:"resolution"`
	// Reason is that of whoever settled them, and Operator says that it was
	// one of murmur's operators.
	Reason   string `json:"reason,omitempty"`
	Operator bool   `json:"operator,omitempty"`
	// ReportCount is how many reports there were.
	ReportCount int64     `json:"reportCount"`
	SettleTime  time.Time `json:"settleTime"`
}

// AppealData is an appeal against the takedown of a post or a comment.
type AppealData struct {
	AppID string `json:"appId"`
	// PostID is the post that was taken down, or that the comment CommentID,
	// which was, is on.
	PostID    string `json:"postId"`
	CommentID string `json:"commentId,omitempty"`
	// UserID is who wrote it, and appealed.
	UserID     string    `json:"userId"`
	CreateTime time.Time `json:"createTime"`
	// Granted, Reply and SettleTime are those of appeal.settled.
	Granted    bool       `json:"granted,omitempty"`
	Reply      string     `json:"reply,omitempty"`
	SettleTime *time.Time `json:"settleTime,omitempty"`
}

// ErrMalformed marks a body that is not an event, which no retry can handle:
// a consumer should drop it.
var ErrMalformed = envelope.ErrMalformed

// TypeOf returns the type of the event in body.
func TypeOf(body []byte) (Type, error) { return envelope.TypeOf(body) }

// Decode decodes body, the event whose ID is id, as a Message of D, the data
// of its type.
func Decode[D any](id string, body []byte) (Message[D], error) {
	return envelope.Decode[D](id, body)
}
