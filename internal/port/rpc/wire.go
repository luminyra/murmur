package rpc

import (
	"time"

	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func timestamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

func contentOf(c *murmurv1.PostContent) feed.Content {
	out := feed.Content{
		Text: c.GetText(), Tags: c.GetTags(), Place: c.GetPlace(), Attributes: c.GetAttributes(),
		Visibility: feed.Visibility(c.GetVisibility()), Audiences: c.GetAudiences(),
	}
	if out.Visibility == 0 {
		out.Visibility = feed.Everyone
	}
	for _, a := range c.GetAttachments() {
		out.Attachments = append(out.Attachments, feed.Attachment{Key: a.GetKey(), ContentType: a.GetContentType()})
	}
	for _, r := range c.GetRefs() {
		out.Refs = append(out.Refs, feed.Ref{Kind: r.GetKind(), ID: r.GetId(), Title: r.GetTitle()})
	}
	return out
}

func postOf(p feeds.PostView) *murmurv1.Post {
	content := &murmurv1.PostContent{
		Text: p.Text, Tags: p.Tags, Place: p.Place, Attributes: p.Attributes, Visibility: murmurv1.Visibility(p.Visibility), Audiences: p.Audiences,
	}
	for _, a := range p.Attachments {
		content.Attachments = append(content.Attachments, &murmurv1.Attachment{Key: a.Key, ContentType: a.ContentType})
	}
	for _, r := range p.Refs {
		content.Refs = append(content.Refs, &murmurv1.Ref{Kind: r.Kind, Id: r.ID, Title: r.Title})
	}
	out := &murmurv1.Post{Id: p.ID, Author: p.Author, Content: content, CommentCount: p.Comments, CreateTime: timestamp(p.CreatedAt)}
	for _, r := range p.Reactions {
		out.Reactions = append(out.Reactions, reactionOf(r))
	}
	return out
}

func reactionOf(r feeds.ReactionView) *murmurv1.ReactionSummary {
	return &murmurv1.ReactionSummary{Reaction: r.Name, Count: r.Count, Mine: r.Mine}
}

func commentOf(c feeds.CommentView) *murmurv1.Comment {
	return &murmurv1.Comment{
		Id: c.ID, PostId: c.PostID, Author: c.Author, Text: c.Text, ReplyTo: c.ReplyTo, ReplyToAuthor: c.ReplyToAuthor,
		ReplyCount: c.Replies, CreateTime: timestamp(c.CreatedAt),
	}
}

func subscriptionOf(v feeds.SubscriptionView) *murmurv1.Subscription {
	return &murmurv1.Subscription{UserId: v.UserID, CreateTime: timestamp(v.Since), Subscribed: v.Subscribed}
}

func audienceOf(a feed.Audience) *murmurv1.Audience {
	return &murmurv1.Audience{
		Name: a.Name, Owner: a.Owner, Posting: murmurv1.Posting(a.Posting), MemberCount: a.Members,
		Revision: a.Revision, SettingsRevision: a.SettingsAt, MembersRevision: replacedAt(a),
	}
}

// replacedAt is the revision of the last replacement of the members, 0 when
// what is there came after a deletion alone.
func replacedAt(a feed.Audience) int64 {
	if a.MembersAt > a.DeletedAt {
		return a.MembersAt
	}
	return 0
}

func outcomesOf(outcomes []feed.Outcome) []murmurv1.Outcome {
	out := make([]murmurv1.Outcome, len(outcomes))
	for i, o := range outcomes {
		out[i] = murmurv1.Outcome(o)
	}
	return out
}

// each maps the items of a page.
func each[T, M any](items []T, to func(T) M) []M {
	out := make([]M, len(items))
	for i, x := range items {
		out[i] = to(x)
	}
	return out
}

func page(size int32, token string) feeds.Page { return feeds.Page{Size: int(size), Token: token} }
