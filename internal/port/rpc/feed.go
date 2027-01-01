package rpc

import (
	"context"

	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// Feed implements FeedService.
type Feed struct {
	murmurv1.UnimplementedFeedServiceServer
	Service *feeds.Service
	Auth    *Auth
}

var _ murmurv1.FeedServiceServer = (*Feed)(nil)

func (s *Feed) CreatePost(ctx context.Context, r *murmurv1.CreatePostRequest) (*murmurv1.CreatePostResponse, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	p, duplicate, err := s.Service.CreatePost(ctx, u, r.GetRequestId(), contentOf(r.GetContent()))
	if err != nil {
		return nil, err
	}
	return &murmurv1.CreatePostResponse{Post: postOf(p), Duplicate: duplicate}, nil
}

func (s *Feed) GetPost(ctx context.Context, r *murmurv1.GetPostRequest) (*murmurv1.Post, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.Service.GetPost(ctx, u, r.GetId())
	if err != nil {
		return nil, err
	}
	return postOf(p), nil
}

func (s *Feed) ListPosts(ctx context.Context, r *murmurv1.ListPostsRequest) (*murmurv1.ListPostsResponse, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	l, err := s.Service.ListPosts(ctx, u, feeds.PostFilter{
		Following: r.GetFollowing(), Author: r.GetAuthor(), Audience: r.GetAudience(), Reaction: r.GetReaction(), Tags: r.GetTags(),
	}, page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &murmurv1.ListPostsResponse{Posts: each(l.Items, postOf), NextPageToken: l.Next}, nil
}

func (s *Feed) DeletePost(ctx context.Context, r *murmurv1.DeletePostRequest) (*murmurv1.DeletePostResponse, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Service.DeletePost(ctx, u, r.GetId()); err != nil {
		return nil, err
	}
	return &murmurv1.DeletePostResponse{}, nil
}

func (s *Feed) AddReaction(ctx context.Context, r *murmurv1.AddReactionRequest) (*murmurv1.ReactionSummary, error) {
	return s.react(ctx, r.GetPostId(), r.GetReaction(), true)
}

func (s *Feed) RemoveReaction(ctx context.Context, r *murmurv1.RemoveReactionRequest) (*murmurv1.ReactionSummary, error) {
	return s.react(ctx, r.GetPostId(), r.GetReaction(), false)
}

func (s *Feed) react(ctx context.Context, postID, reaction string, active bool) (*murmurv1.ReactionSummary, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	v, err := s.Service.SetReaction(ctx, u, postID, reaction, active)
	if err != nil {
		return nil, err
	}
	return reactionOf(v), nil
}

func (s *Feed) ListReactions(ctx context.Context, r *murmurv1.ListReactionsRequest) (*murmurv1.ListReactionsResponse, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	l, err := s.Service.ListReactions(ctx, u, r.GetPostId(), r.GetReaction(), page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &murmurv1.ListReactionsResponse{UserIds: each(l.Items, func(x feeds.Reactor) string { return x.UserID }), NextPageToken: l.Next}, nil
}

func (s *Feed) AddComment(ctx context.Context, r *murmurv1.AddCommentRequest) (*murmurv1.AddCommentResponse, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	c, duplicate, err := s.Service.AddComment(ctx, u, r.GetPostId(), r.GetRequestId(), r.GetText(), r.GetReplyTo())
	if err != nil {
		return nil, err
	}
	return &murmurv1.AddCommentResponse{Comment: commentOf(c), Duplicate: duplicate}, nil
}

func (s *Feed) ListComments(ctx context.Context, r *murmurv1.ListCommentsRequest) (*murmurv1.ListCommentsResponse, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	l, err := s.Service.ListComments(ctx, u, r.GetPostId(), feeds.CommentFilter{ReplyTo: r.GetReplyTo(), Top: r.GetTopLevel()}, page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &murmurv1.ListCommentsResponse{Comments: each(l.Items, commentOf), NextPageToken: l.Next}, nil
}

func (s *Feed) DeleteComment(ctx context.Context, r *murmurv1.DeleteCommentRequest) (*murmurv1.DeleteCommentResponse, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Service.DeleteComment(ctx, u, r.GetPostId(), r.GetId()); err != nil {
		return nil, err
	}
	return &murmurv1.DeleteCommentResponse{}, nil
}

func (s *Feed) report(ctx context.Context, c feeds.AddReport) (*murmurv1.Report, bool, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, false, err
	}
	c.User = u
	r, err := s.Service.Report(ctx, c)
	if err != nil {
		return nil, false, err
	}
	return &murmurv1.Report{Id: r.ID, Kind: r.Kind, CreateTime: timestamp(r.CreatedAt)}, r.Duplicate, nil
}

func (s *Feed) ReportPost(ctx context.Context, r *murmurv1.ReportPostRequest) (*murmurv1.ReportPostResponse, error) {
	report, duplicate, err := s.report(ctx, feeds.AddReport{PostID: r.GetPostId(), Kind: r.GetKind(), Note: r.GetNote()})
	if err != nil {
		return nil, err
	}
	return &murmurv1.ReportPostResponse{Report: report, Duplicate: duplicate}, nil
}

func (s *Feed) ReportComment(ctx context.Context, r *murmurv1.ReportCommentRequest) (*murmurv1.ReportCommentResponse, error) {
	// Without an ID it would be a report of the post.
	if err := feed.CheckID("id", r.GetId()); err != nil {
		return nil, err
	}
	report, duplicate, err := s.report(ctx, feeds.AddReport{PostID: r.GetPostId(), CommentID: r.GetId(), Kind: r.GetKind(), Note: r.GetNote()})
	if err != nil {
		return nil, err
	}
	return &murmurv1.ReportCommentResponse{Report: report, Duplicate: duplicate}, nil
}

func (s *Feed) ListTakedowns(ctx context.Context, r *murmurv1.ListTakedownsRequest) (*murmurv1.ListTakedownsResponse, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	l, err := s.Service.Takedowns(ctx, u, page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &murmurv1.ListTakedownsResponse{Takedowns: each(l.Items, takedownOf), NextPageToken: l.Next}, nil
}

func (s *Feed) AppealTakedown(ctx context.Context, r *murmurv1.AppealTakedownRequest) (*murmurv1.Takedown, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.Service.Appeal(ctx, u, r.GetId(), r.GetText())
	if err != nil {
		return nil, err
	}
	return takedownOf(t), nil
}

// takedownOf leaves out who took it down, and who answered.
func takedownOf(t feed.Takedown) *murmurv1.Takedown {
	out := &murmurv1.Takedown{
		Id: t.SubjectID(), PostId: t.PostID, CommentId: t.CommentID, Content: wireContent(t.Content), Time: timestamp(t.At), Reason: t.Reason,
	}
	if a := t.Appeal; !a.At.IsZero() {
		out.Appeal = &murmurv1.Appeal{Text: a.Text, CreateTime: timestamp(a.At), SettleTime: timestamp(a.SettledAt), Granted: a.Granted, Reply: a.Reply}
	}
	return out
}

func (s *Feed) Subscribe(ctx context.Context, r *murmurv1.SubscribeRequest) (*murmurv1.Subscription, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	v, err := s.Service.Subscribe(ctx, u, r.GetUserId(), true)
	if err != nil {
		return nil, err
	}
	return subscriptionOf(v), nil
}

func (s *Feed) Unsubscribe(ctx context.Context, r *murmurv1.UnsubscribeRequest) (*murmurv1.UnsubscribeResponse, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.Service.Subscribe(ctx, u, r.GetUserId(), false); err != nil {
		return nil, err
	}
	return &murmurv1.UnsubscribeResponse{}, nil
}

func (s *Feed) subscriptions(ctx context.Context, subscribers bool, p feeds.Page) ([]*murmurv1.Subscription, string, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, "", err
	}
	l, err := s.Service.ListSubscriptions(ctx, u, subscribers, p)
	return each(l.Items, subscriptionOf), l.Next, err
}

func (s *Feed) ListSubscriptions(ctx context.Context, r *murmurv1.ListSubscriptionsRequest) (*murmurv1.ListSubscriptionsResponse, error) {
	list, next, err := s.subscriptions(ctx, false, page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &murmurv1.ListSubscriptionsResponse{Subscriptions: list, NextPageToken: next}, nil
}

func (s *Feed) ListSubscribers(ctx context.Context, r *murmurv1.ListSubscribersRequest) (*murmurv1.ListSubscribersResponse, error) {
	list, next, err := s.subscriptions(ctx, true, page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &murmurv1.ListSubscribersResponse{Subscribers: list, NextPageToken: next}, nil
}

func (s *Feed) GetPerson(ctx context.Context, r *murmurv1.GetPersonRequest) (*murmurv1.Person, error) {
	u, err := s.Auth.User(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.Service.GetPerson(ctx, u, r.GetUserId())
	if err != nil {
		return nil, err
	}
	return &murmurv1.Person{UserId: p.ID, PostCount: p.Posts, SubscriberCount: p.Subscribers, SubscriptionCount: p.Subscriptions, Subscribed: p.Subscribed}, nil
}
