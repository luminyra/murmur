package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	adminv1 "github.com/luminyra/murmur/api/gen/go/murmur/admin/v1"
	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	"github.com/luminyra/murmur/internal/application/console"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/application/settings"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/wake"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Admin implements AdminService. The middleware has let in only operators
// whose roles allow the method; see Operators.
type Admin struct {
	adminv1.UnimplementedAdminServiceServer
	Console *console.Service
	// Service is what operators take down and settle with, and Settings what
	// they set murmur up with. Live says what of that is in use.
	Service  *feeds.Service
	Settings *settings.Service
	Live     InUse
}

var _ adminv1.AdminServiceServer = (*Admin)(nil)

func (s *Admin) GetOperator(ctx context.Context, _ *adminv1.GetOperatorRequest) (*adminv1.Operator, error) {
	op := operatorOf(ctx)
	return &adminv1.Operator{UserId: op.ID, Name: op.Name, Admin: op.Admin, Settings: op.Settings}, nil
}

func (s *Admin) GetOverview(ctx context.Context, r *adminv1.GetOverviewRequest) (*adminv1.Overview, error) {
	o, err := s.Console.Overview(ctx, r.GetAppId())
	if err != nil {
		return nil, err
	}
	return &adminv1.Overview{
		Days: each(o.Days, func(d console.Day) *adminv1.DayCount {
			return &adminv1.DayCount{Date: d.Date.Format(time.DateOnly), PostCount: d.Posts, CommentCount: d.Comments}
		}),
		OpenCaseCount: o.OpenCases, OpenReportCount: o.OpenReports, OpenAppealCount: o.OpenAppeals,
		Takedowns: each(o.Takedowns, func(t console.Takedown) *adminv1.Takedown {
			return &adminv1.Takedown{
				Subject: adminv1.Subject(t.Subject), PostId: t.PostID, CommentId: t.CommentID, Author: t.Author, Reason: t.Reason,
				Time: timestamp(t.At), Actor: actors[t.By], ActorId: t.ByID,
			}
		}),
	}, nil
}

func (s *Admin) ListPosts(ctx context.Context, r *adminv1.ListPostsRequest) (*adminv1.ListPostsResponse, error) {
	l, err := s.Console.Posts(ctx, readerOf(ctx), r.GetAppId(), filterOf(r), page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &adminv1.ListPostsResponse{Posts: each(l.Items, adminPost), NextPageToken: l.Next}, nil
}

func (s *Admin) GetPost(ctx context.Context, r *adminv1.GetPostRequest) (*adminv1.Post, error) {
	p, err := s.Console.Post(ctx, readerOf(ctx), r.GetAppId(), r.GetId())
	if err != nil {
		return nil, err
	}
	return adminPost(p), nil
}

func (s *Admin) ListPostComments(ctx context.Context, r *adminv1.ListPostCommentsRequest) (*adminv1.ListPostCommentsResponse, error) {
	l, err := s.Console.PostComments(ctx, readerOf(ctx), r.GetAppId(), r.GetPostId(), page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &adminv1.ListPostCommentsResponse{Comments: each(l.Items, adminComment), NextPageToken: l.Next}, nil
}

func (s *Admin) TakeDownPost(ctx context.Context, r *adminv1.TakeDownPostRequest) (*adminv1.Post, error) {
	if _, err := s.Console.App(r.GetAppId()); err != nil {
		return nil, err
	}
	if err := s.Service.TakeDownPost(ctx, r.GetAppId(), r.GetId(), operatorOf(ctx).ID, r.GetReason()); err != nil {
		return nil, err
	}
	p, err := s.Console.PostSummary(ctx, readerOf(ctx), r.GetAppId(), r.GetId())
	if err != nil {
		return nil, err
	}
	return adminPost(p), nil
}

func (s *Admin) ListComments(ctx context.Context, r *adminv1.ListCommentsRequest) (*adminv1.ListCommentsResponse, error) {
	l, err := s.Console.Comments(ctx, readerOf(ctx), r.GetAppId(), filterOf(r), page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &adminv1.ListCommentsResponse{Comments: each(l.Items, adminComment), NextPageToken: l.Next}, nil
}

func (s *Admin) GetComment(ctx context.Context, r *adminv1.GetCommentRequest) (*adminv1.Comment, error) {
	c, err := s.Console.Comment(ctx, readerOf(ctx), r.GetAppId(), r.GetId())
	if err != nil {
		return nil, err
	}
	return adminComment(c), nil
}

func (s *Admin) TakeDownComment(ctx context.Context, r *adminv1.TakeDownCommentRequest) (*adminv1.Comment, error) {
	if _, err := s.Console.App(r.GetAppId()); err != nil {
		return nil, err
	}
	if err := s.Service.TakeDownComment(ctx, r.GetAppId(), r.GetId(), operatorOf(ctx).ID, r.GetReason()); err != nil {
		return nil, err
	}
	c, err := s.Console.CommentSummary(ctx, readerOf(ctx), r.GetAppId(), r.GetId())
	if err != nil {
		return nil, err
	}
	return adminComment(c), nil
}

func (s *Admin) ListCases(ctx context.Context, r *adminv1.ListCasesRequest) (*adminv1.ListCasesResponse, error) {
	l, err := s.Console.Cases(ctx, readerOf(ctx), r.GetAppId(), console.CaseFilter{Settled: r.GetSettled(), Author: r.GetAuthor()}, page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &adminv1.ListCasesResponse{Cases: each(l.Items, caseOf), NextPageToken: l.Next}, nil
}

func (s *Admin) GetCase(ctx context.Context, r *adminv1.GetCaseRequest) (*adminv1.Case, error) {
	c, err := s.Console.Case(ctx, readerOf(ctx), r.GetAppId(), r.GetId())
	if err != nil {
		return nil, err
	}
	return caseOf(c), nil
}

func (s *Admin) ListCaseReports(ctx context.Context, r *adminv1.ListCaseReportsRequest) (*adminv1.ListCaseReportsResponse, error) {
	l, err := s.Console.CaseReports(ctx, readerOf(ctx), r.GetAppId(), r.GetCaseId(), page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &adminv1.ListCaseReportsResponse{Reports: each(l.Items, reportOf), NextPageToken: l.Next}, nil
}

func (s *Admin) SettleCase(ctx context.Context, r *adminv1.SettleCaseRequest) (*adminv1.Case, error) {
	if _, err := s.Console.App(r.GetAppId()); err != nil {
		return nil, err
	}
	c := feeds.SettleCase{App: r.GetAppId(), ID: r.GetId(), Operator: operatorOf(ctx).ID, Reason: r.GetReason()}
	for from, to := range resolutions {
		if to == r.GetResolution() {
			c.Resolution = from
		}
	}
	if err := s.Service.Settle(ctx, c); err != nil {
		return nil, err
	}
	v, err := s.Console.CaseSummary(ctx, readerOf(ctx), r.GetAppId(), r.GetId())
	if err != nil {
		return nil, err
	}
	return caseOf(v), nil
}

func (s *Admin) ListAppeals(ctx context.Context, r *adminv1.ListAppealsRequest) (*adminv1.ListAppealsResponse, error) {
	l, err := s.Console.Appeals(ctx, readerOf(ctx), r.GetAppId(), r.GetSettled(), page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &adminv1.ListAppealsResponse{Appeals: each(l.Items, adminAppeal), NextPageToken: l.Next}, nil
}

func (s *Admin) GetAppeal(ctx context.Context, r *adminv1.GetAppealRequest) (*adminv1.Appeal, error) {
	a, err := s.Console.Appeal(ctx, readerOf(ctx), r.GetAppId(), r.GetId())
	if err != nil {
		return nil, err
	}
	return adminAppeal(a), nil
}

func (s *Admin) SettleAppeal(ctx context.Context, r *adminv1.SettleAppealRequest) (*adminv1.Appeal, error) {
	if _, err := s.Console.App(r.GetAppId()); err != nil {
		return nil, err
	}
	c := feeds.SettleAppeal{App: r.GetAppId(), ID: r.GetId(), Operator: operatorOf(ctx).ID, Granted: r.GetGranted(), Reply: r.GetReply()}
	if err := s.Service.AnswerAppeal(ctx, c); err != nil {
		return nil, err
	}
	a, err := s.Console.AppealSummary(ctx, readerOf(ctx), r.GetAppId(), r.GetId())
	if err != nil {
		return nil, err
	}
	return adminAppeal(a), nil
}

func (s *Admin) GetUserActivity(ctx context.Context, r *adminv1.GetUserActivityRequest) (*adminv1.UserActivity, error) {
	a, err := s.Console.Activity(ctx, readerOf(ctx), r.GetAppId(), r.GetUserId())
	if err != nil {
		return nil, err
	}
	c := a.Counts
	return &adminv1.UserActivity{
		UserId: r.GetUserId(), DeleteTime: timestamp(c.DeletedAt), PostCount: c.Posts, CommentCount: c.Comments,
		TakenDownPostCount: c.PostsTakenDown, TakenDownCommentCount: c.CommentsTakenDown,
		ReportCount: c.Reports, OpenCaseCount: c.OpenCases, SettledCaseCount: c.SettledCases,
		SubscriberCount: c.Subscribers, SubscriptionCount: c.Subscriptions,
		Posts: each(a.Posts, adminPost), Comments: each(a.Comments, adminComment), Reports: each(a.Reports, reportOf), Cases: each(a.Cases, caseOf),
	}, nil
}

func (s *Admin) ListUserReports(ctx context.Context, r *adminv1.ListUserReportsRequest) (*adminv1.ListUserReportsResponse, error) {
	l, err := s.Console.UserReports(ctx, readerOf(ctx), r.GetAppId(), r.GetUserId(), page(r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, err
	}
	return &adminv1.ListUserReportsResponse{Reports: each(l.Items, reportOf), NextPageToken: l.Next}, nil
}

func (s *Admin) ListAuditEvents(ctx context.Context, r *adminv1.ListAuditEventsRequest) (*adminv1.ListAuditEventsResponse, error) {
	if r.GetPageSize() < 0 || r.GetPageSize() > 100 {
		return nil, feed.Invalid("page_size", "must be from 0 to 100")
	}
	for field, v := range map[string]string{"app_id": r.GetAppId(), "actor_id": r.GetActorId(), "action": r.GetAction(), "resource_id": r.GetResourceId()} {
		if v == "" {
			continue
		}
		if err := feed.CheckID(field, v); err != nil {
			return nil, err
		}
	}
	q := wake.Query{
		Stream: r.GetAppId(), ActorID: r.GetActorId(), Action: r.GetAction(), ResourceID: r.GetResourceId(),
		Since: moment(r.GetSince()), Until: moment(r.GetUntil()), Limit: int(r.GetPageSize()), Cursor: r.GetPageToken(),
	}
	if !q.Since.IsZero() && !q.Until.IsZero() && !q.Since.Before(q.Until) {
		return nil, feed.Invalid("until", "must be after since")
	}
	if _, err := q.Position(); err != nil {
		return nil, feed.ErrPageToken
	}
	l, err := s.Console.AuditEvents(ctx, q)
	if err != nil {
		return nil, err
	}
	return &adminv1.ListAuditEventsResponse{Events: each(l.Events, auditEvent), NextPageToken: l.Next}, nil
}

func auditEvent(e wake.Event) *adminv1.AuditEvent {
	out := &adminv1.AuditEvent{
		Id: e.ID, AppId: e.Stream, Time: timestamp(e.OccurredAt), ActorKind: string(e.Actor.Kind), ActorId: e.Actor.ID,
		Action: e.Action, ResourceType: e.Resource.Type, ResourceId: e.Resource.ID, Outcome: string(e.Outcome), Reason: e.Reason,
		Attributes: map[string]string{}, ClientIp: e.Client.IP,
	}
	for k, v := range e.Attrs {
		switch v := v.(type) {
		case string:
			out.Attributes[k] = v
		case json.Number:
			out.Attributes[k] = v.String()
		case bool:
			out.Attributes[k] = strconv.FormatBool(v)
		default:
			out.Attributes[k] = fmt.Sprint(v)
		}
	}
	return out
}

func moment(t *timestamppb.Timestamp) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.AsTime()
}

func readerOf(ctx context.Context) console.Reader {
	return console.Reader{Admin: operatorOf(ctx).Admin}
}

// filterOf returns the filter of a list of posts or of comments.
func filterOf(r interface {
	GetAuthor() string
	GetAudience() string
	GetState() adminv1.State
	GetSince() *timestamppb.Timestamp
	GetUntil() *timestamppb.Timestamp
}) console.Filter {
	f := console.Filter{Author: r.GetAuthor(), Audience: r.GetAudience(), State: console.State(r.GetState()), Since: moment(r.GetSince()), Until: moment(r.GetUntil())}
	if f.State == 0 {
		f.State = console.Live
	}
	return f
}

var actors = map[feed.Actor]adminv1.Actor{
	feed.ByAuthor: adminv1.Actor_ACTOR_AUTHOR, feed.ByPostAuthor: adminv1.Actor_ACTOR_POST_AUTHOR, feed.ByBackend: adminv1.Actor_ACTOR_BACKEND,
	feed.ByOperator: adminv1.Actor_ACTOR_OPERATOR, feed.ByUserDeleted: adminv1.Actor_ACTOR_USER_DELETED,
}

var resolutions = map[feed.Resolution]adminv1.Resolution{
	feed.Dismissed: adminv1.Resolution_RESOLUTION_DISMISSED, feed.TakenDown: adminv1.Resolution_RESOLUTION_TAKEN_DOWN,
}

// withheldOf names why something is left out. The numbers of the states, the
// subjects and the reasons are those of the API.
func withheldOf(w console.Withheld) adminv1.Withheld { return adminv1.Withheld(w) }

func deletionOf(d console.Deletion) *adminv1.Deletion {
	if d.State() == console.Live {
		return nil
	}
	return &adminv1.Deletion{Time: timestamp(d.At), Actor: actors[d.By], Reason: d.Reason}
}

func adminPost(p console.Post) *adminv1.Post {
	return &adminv1.Post{
		Id: p.ID, Author: p.Author, Content: wireContent(p.Content), Withheld: withheldOf(p.Withheld), TextCut: p.Cut,
		Reactions: each(p.Reactions, reactionOf), CommentCount: p.Comments, CreateTime: timestamp(p.CreatedAt), ByBackend: p.ByBackend,
		State: adminv1.State(p.Deletion.State()), Deletion: deletionOf(p.Deletion), OpenCaseId: p.OpenCase, OpenReportCount: p.OpenReports,
	}
}

func adminComment(c console.Comment) *adminv1.Comment {
	return &adminv1.Comment{
		Id: c.ID, PostId: c.PostID, PostAuthor: c.PostAuthor, Author: c.Author, Text: c.Text, Withheld: withheldOf(c.Withheld), TextCut: c.Cut,
		ReplyTo: c.ReplyTo, ReplyToAuthor: c.ReplyToAuthor, ReplyCount: c.Replies, CreateTime: timestamp(c.CreatedAt), ByBackend: c.ByBackend,
		Visibility: murmurv1.Visibility(c.Visibility), Audiences: c.Audiences,
		State: adminv1.State(c.Deletion.State()), Deletion: deletionOf(c.Deletion), OpenCaseId: c.OpenCase, OpenReportCount: c.OpenReports,
	}
}

func caseOf(c console.Case) *adminv1.Case {
	out := &adminv1.Case{
		Id: c.ID, Subject: adminv1.Subject(c.Subject), PostId: c.PostID, CommentId: c.CommentID, Author: c.Author,
		Content: wireContent(c.Content), Withheld: withheldOf(c.Withheld), TextCut: c.Cut,
		SubjectCreateTime: timestamp(c.MadeAt), SubjectState: adminv1.State(c.State), ReportCount: c.Reports,
		Kinds:           each(c.Kinds, func(k console.KindCount) *adminv1.KindCount { return &adminv1.KindCount{Kind: k.Kind, Count: k.Count} }),
		FirstReportTime: timestamp(c.FirstAt), LastReportTime: timestamp(c.LastAt),
	}
	if x := c.Settled; !x.At.IsZero() {
		out.Settlement = &adminv1.Settlement{Resolution: resolutions[x.Resolution], Time: timestamp(x.At), Actor: actors[x.By], ActorId: x.ByID, Reason: x.Reason}
	}
	return out
}

func reportOf(r console.Report) *adminv1.Report {
	return &adminv1.Report{
		Id: r.ID, CaseId: r.CaseID, Reporter: r.Reporter, Kind: r.Kind, Note: r.Note, CreateTime: timestamp(r.CreatedAt),
		Subject: adminv1.Subject(r.Subject), PostId: r.PostID, CommentId: r.CommentID, Author: r.Author, Resolution: resolutions[r.Resolution],
		NoteWithheld: withheldOf(r.NoteWithheld),
	}
}

func adminAppeal(a console.Appeal) *adminv1.Appeal {
	t, x := a.Takedown, a.Appeal
	out := &adminv1.Appeal{
		Id: t.SubjectID(), Subject: adminv1.Subject(t.Subject), PostId: t.PostID, CommentId: t.CommentID, Author: t.Author,
		Content: wireContent(t.Content), Withheld: withheldOf(a.Withheld), TextCut: a.Cut, SubjectCreateTime: timestamp(t.MadeAt),
		Takedown: &adminv1.Settlement{Resolution: adminv1.Resolution_RESOLUTION_TAKEN_DOWN, Time: timestamp(t.At), Actor: actors[t.By], ActorId: t.ByID, Reason: t.Reason},
		Text:     x.Text, CreateTime: timestamp(x.At),
	}
	if !x.SettledAt.IsZero() {
		out.Answer = &adminv1.AppealAnswer{Granted: x.Granted, Reply: x.Reply, Time: timestamp(x.SettledAt), ActorId: x.SettledBy}
	}
	return out
}
