package rpc

import (
	"context"

	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// Backend implements BackendService.
type Backend struct {
	murmurv1.UnimplementedBackendServiceServer
	Service *feeds.Service
	Auth    *Auth
}

var _ murmurv1.BackendServiceServer = (*Backend)(nil)

func (s *Backend) CreatePost(ctx context.Context, r *murmurv1.BackendServiceCreatePostRequest) (*murmurv1.BackendServiceCreatePostResponse, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	p, duplicate, err := s.Service.CreatePostAs(ctx, app, r.GetAuthor(), r.GetRequestId(), contentOf(r.GetContent()))
	if err != nil {
		return nil, err
	}
	return &murmurv1.BackendServiceCreatePostResponse{Post: postOf(p), Duplicate: duplicate}, nil
}

func (s *Backend) GetPost(ctx context.Context, r *murmurv1.BackendServiceGetPostRequest) (*murmurv1.Post, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.Service.GetPost(ctx, feeds.User{App: app}, r.GetId())
	if err != nil {
		return nil, err
	}
	return postOf(p), nil
}

func (s *Backend) DeletePost(ctx context.Context, r *murmurv1.BackendServiceDeletePostRequest) (*murmurv1.BackendServiceDeletePostResponse, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Service.TakeDownPost(ctx, app, r.GetId(), "", r.GetReason()); err != nil {
		return nil, err
	}
	return &murmurv1.BackendServiceDeletePostResponse{}, nil
}

func (s *Backend) AddComment(ctx context.Context, r *murmurv1.BackendServiceAddCommentRequest) (*murmurv1.BackendServiceAddCommentResponse, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	c, duplicate, err := s.Service.AddCommentAs(ctx, app, r.GetAuthor(), r.GetPostId(), r.GetRequestId(), r.GetText(), r.GetReplyTo())
	if err != nil {
		return nil, err
	}
	return &murmurv1.BackendServiceAddCommentResponse{Comment: commentOf(c), Duplicate: duplicate}, nil
}

func (s *Backend) GetComment(ctx context.Context, r *murmurv1.BackendServiceGetCommentRequest) (*murmurv1.Comment, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.Service.GetComment(ctx, app, r.GetId())
	if err != nil {
		return nil, err
	}
	return commentOf(c), nil
}

func (s *Backend) DeleteComment(ctx context.Context, r *murmurv1.BackendServiceDeleteCommentRequest) (*murmurv1.BackendServiceDeleteCommentResponse, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.Service.TakeDownComment(ctx, app, r.GetId(), "", r.GetReason()); err != nil {
		return nil, err
	}
	return &murmurv1.BackendServiceDeleteCommentResponse{}, nil
}

func (s *Backend) PutAudience(ctx context.Context, r *murmurv1.PutAudienceRequest) (*murmurv1.PutAudienceResponse, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	settings := feed.Settings{Owner: r.GetOwner(), Posting: feed.Posting(r.GetPosting())}
	if settings.Posting == 0 {
		settings.Posting = feed.PostingBackend
	}
	o, err := s.Service.PutAudience(ctx, feeds.PutAudience{App: app, Name: r.GetName(), Settings: settings, Revision: r.GetRevision()})
	if err != nil {
		return nil, err
	}
	return &murmurv1.PutAudienceResponse{Outcome: murmurv1.Outcome(o)}, nil
}

func (s *Backend) GetAudience(ctx context.Context, r *murmurv1.GetAudienceRequest) (*murmurv1.Audience, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	a, err := s.Service.GetAudience(ctx, app, r.GetName())
	if err != nil {
		return nil, err
	}
	return audienceOf(a), nil
}

func (s *Backend) DeleteAudience(ctx context.Context, r *murmurv1.DeleteAudienceRequest) (*murmurv1.DeleteAudienceResponse, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	o, err := s.Service.DeleteAudience(ctx, feeds.DeleteAudience{App: app, Name: r.GetName(), Revision: r.GetRevision()})
	if err != nil {
		return nil, err
	}
	return &murmurv1.DeleteAudienceResponse{Outcome: murmurv1.Outcome(o)}, nil
}

func (s *Backend) ReplaceMembers(ctx context.Context, r *murmurv1.ReplaceMembersRequest) (*murmurv1.ReplaceMembersResponse, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	o, err := s.Service.ReplaceMembers(ctx, feeds.ReplaceMembers{
		App: app, Name: r.GetAudience(), Revision: r.GetRevision(), Users: r.GetUserIds(), Part: int(r.GetPart()), Parts: int(r.GetParts()),
	})
	if err != nil {
		return nil, err
	}
	return &murmurv1.ReplaceMembersResponse{Outcome: murmurv1.Outcome(o)}, nil
}

func (s *Backend) SetMemberships(ctx context.Context, r *murmurv1.SetMembershipsRequest) (*murmurv1.SetMembershipsResponse, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	outcomes, err := s.Service.SetMemberships(ctx, app, each(r.GetMemberships(), func(m *murmurv1.Membership) feeds.Membership {
		return feeds.Membership{Audience: m.GetAudience(), User: m.GetUserId(), On: m.GetMember(), Revision: m.GetRevision()}
	}))
	if err != nil {
		return nil, err
	}
	return &murmurv1.SetMembershipsResponse{Outcomes: outcomesOf(outcomes)}, nil
}

func (s *Backend) SetHiddenPairs(ctx context.Context, r *murmurv1.SetHiddenPairsRequest) (*murmurv1.SetHiddenPairsResponse, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	outcomes, err := s.Service.SetHiddenPairs(ctx, app, each(r.GetPairs(), func(p *murmurv1.HiddenPair) feeds.HiddenPair {
		return feeds.HiddenPair{User: p.GetUserId(), Peer: p.GetPeerId(), On: p.GetHidden(), Revision: p.GetRevision()}
	}))
	if err != nil {
		return nil, err
	}
	return &murmurv1.SetHiddenPairsResponse{Outcomes: outcomesOf(outcomes)}, nil
}

func (s *Backend) SetSubscriptions(ctx context.Context, r *murmurv1.SetSubscriptionsRequest) (*murmurv1.SetSubscriptionsResponse, error) {
	app, err := s.Auth.Backend(ctx)
	if err != nil {
		return nil, err
	}
	outcomes, err := s.Service.SetSubscriptions(ctx, app, each(r.GetSubscriptions(), func(c *murmurv1.SubscriptionChange) feeds.SubscriptionChange {
		return feeds.SubscriptionChange{Subscriber: c.GetSubscriber(), Author: c.GetAuthor(), On: c.GetSubscribed(), Revision: c.GetRevision()}
	}))
	if err != nil {
		return nil, err
	}
	return &murmurv1.SetSubscriptionsResponse{Outcomes: outcomesOf(outcomes)}, nil
}
