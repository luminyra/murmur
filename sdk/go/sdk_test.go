package murmur_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/luminyra/dove"
	"github.com/luminyra/hail"
	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	"github.com/luminyra/murmur/event"
	murmur "github.com/luminyra/murmur/sdk/go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

const key = "murmur_sk_0123456789abcdef0123456789abcdef"

// server records what the client sends, and answers each change with the
// outcome that its revision numbers.
type server struct {
	murmurv1.UnimplementedBackendServiceServer
	calls []string
	parts []*murmurv1.ReplaceMembersRequest
	fail  int // the call to fail, from 1
}

func (s *server) saw(ctx context.Context, what string) error {
	md, _ := metadata.FromIncomingContext(ctx)
	s.calls = append(s.calls, strings.Join(md.Get("authorization"), ",")+" "+strings.Join(md.Get("murmur-user-id"), ",")+" "+strings.TrimSpace(what))
	if len(s.calls) == s.fail {
		return errors.New("down")
	}
	return nil
}

func (s *server) CreatePost(ctx context.Context, r *murmurv1.BackendServiceCreatePostRequest) (*murmurv1.BackendServiceCreatePostResponse, error) {
	return &murmurv1.BackendServiceCreatePostResponse{Post: &murmurv1.Post{Id: "p1", Author: r.GetAuthor(), Content: r.GetContent()}, Duplicate: r.GetRequestId() == "again"}, s.saw(ctx, "post")
}

func (s *server) GetPost(ctx context.Context, r *murmurv1.BackendServiceGetPostRequest) (*murmurv1.Post, error) {
	return &murmurv1.Post{Id: r.GetId()}, s.saw(ctx, "get")
}

func (s *server) DeletePost(ctx context.Context, r *murmurv1.BackendServiceDeletePostRequest) (*murmurv1.BackendServiceDeletePostResponse, error) {
	return &murmurv1.BackendServiceDeletePostResponse{}, s.saw(ctx, "delete "+r.GetId()+" "+r.GetReason())
}

func (s *server) AddComment(ctx context.Context, r *murmurv1.BackendServiceAddCommentRequest) (*murmurv1.BackendServiceAddCommentResponse, error) {
	return &murmurv1.BackendServiceAddCommentResponse{Comment: &murmurv1.Comment{Id: "c1", Author: r.GetAuthor(), ReplyTo: r.GetReplyTo()}}, s.saw(ctx, "comment")
}

func (s *server) GetComment(ctx context.Context, r *murmurv1.BackendServiceGetCommentRequest) (*murmurv1.Comment, error) {
	return &murmurv1.Comment{Id: r.GetId()}, s.saw(ctx, "get comment")
}

func (s *server) DeleteComment(ctx context.Context, r *murmurv1.BackendServiceDeleteCommentRequest) (*murmurv1.BackendServiceDeleteCommentResponse, error) {
	return &murmurv1.BackendServiceDeleteCommentResponse{}, s.saw(ctx, "delete comment "+r.GetId()+" "+r.GetReason())
}

func (s *server) PutAudience(ctx context.Context, r *murmurv1.PutAudienceRequest) (*murmurv1.PutAudienceResponse, error) {
	return &murmurv1.PutAudienceResponse{Outcome: murmur.Outcome(r.GetRevision())}, s.saw(ctx, "put "+r.GetOwner()+" "+r.GetPosting().String())
}

func (s *server) GetAudience(ctx context.Context, r *murmurv1.GetAudienceRequest) (*murmurv1.Audience, error) {
	return &murmurv1.Audience{Name: r.GetName()}, s.saw(ctx, "audience")
}

func (s *server) DeleteAudience(ctx context.Context, r *murmurv1.DeleteAudienceRequest) (*murmurv1.DeleteAudienceResponse, error) {
	return &murmurv1.DeleteAudienceResponse{Outcome: murmur.Outcome(r.GetRevision())}, s.saw(ctx, "delete audience")
}

func (s *server) ReplaceMembers(ctx context.Context, r *murmurv1.ReplaceMembersRequest) (*murmurv1.ReplaceMembersResponse, error) {
	s.parts = append(s.parts, r)
	o := murmur.Outcome(r.GetRevision())
	if o == murmur.Applied && r.GetPart() < r.GetParts()-1 {
		o = murmurv1.Outcome_OUTCOME_PENDING
	}
	return &murmurv1.ReplaceMembersResponse{Outcome: o}, s.saw(ctx, "replace")
}

func (s *server) SetMemberships(ctx context.Context, r *murmurv1.SetMembershipsRequest) (*murmurv1.SetMembershipsResponse, error) {
	resp := &murmurv1.SetMembershipsResponse{}
	for _, m := range r.GetMemberships() {
		resp.Outcomes = append(resp.Outcomes, murmur.Outcome(m.GetRevision()))
	}
	return resp, s.saw(ctx, "memberships "+strconv.Itoa(len(r.GetMemberships())))
}

func (s *server) SetHiddenPairs(ctx context.Context, r *murmurv1.SetHiddenPairsRequest) (*murmurv1.SetHiddenPairsResponse, error) {
	p := r.GetPairs()[0]
	return &murmurv1.SetHiddenPairsResponse{Outcomes: []murmur.Outcome{murmur.Outcome(p.GetRevision())}}, s.saw(ctx, fmt.Sprintln("pair", p.GetUserId(), p.GetPeerId(), p.GetHidden()))
}

func (s *server) SetSubscriptions(ctx context.Context, r *murmurv1.SetSubscriptionsRequest) (*murmurv1.SetSubscriptionsResponse, error) {
	c := r.GetSubscriptions()[0]
	return &murmurv1.SetSubscriptionsResponse{}, s.saw(ctx, fmt.Sprintln("subscription", c.GetSubscriber(), c.GetAuthor(), c.GetSubscribed()))
}

type feed struct {
	murmurv1.UnimplementedFeedServiceServer
	s *server
}

func (f feed) GetPost(ctx context.Context, r *murmurv1.GetPostRequest) (*murmurv1.Post, error) {
	return &murmurv1.Post{Id: r.GetId()}, f.s.saw(ctx, "feed")
}

func dial(t *testing.T) (*server, *murmur.Client) {
	t.Helper()
	lis, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s, gs := &server{}, grpc.NewServer()
	murmurv1.RegisterBackendServiceServer(gs, s)
	murmurv1.RegisterFeedServiceServer(gs, feed{s: s})
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(gs.Stop)
	c, err := murmur.Dial(murmur.ClientConfig{Address: lis.Addr().String(), Key: key, Insecure: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return s, c
}

func TestDial(t *testing.T) {
	for _, cfg := range []murmur.ClientConfig{{Key: key}, {Address: "x:1"}, {Address: "x:1", Key: "bk_1"}, {Address: "disc:///murmur", Key: key}} {
		if c, err := murmur.Dial(cfg); err == nil {
			_ = c.Close()
			t.Errorf("%+v accepted", cfg.Address)
		}
	}
}

func TestPosting(t *testing.T) {
	s, c := dial(t)
	// The key replaces a user's token that the context carries.
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer token")
	p, duplicate, err := c.PostAs(ctx, "official", "again", murmur.ToAudiences("hi", "team"))
	if err != nil || !duplicate || p.GetAuthor() != "official" || p.GetContent().GetVisibility() != murmurv1.Visibility_VISIBILITY_AUDIENCES {
		t.Errorf("%v, %v, %v", p, duplicate, err)
	}
	if m, _, err := c.CommentAs(ctx, "official", murmur.Comment{PostID: "p1", ReplyTo: "c0", Text: "hi", RequestID: "1"}); err != nil || m.GetReplyTo() != "c0" {
		t.Errorf("%v, %v", m, err)
	}
	if p, err := c.Post(ctx, "p1"); err != nil || p.GetId() != "p1" {
		t.Errorf("%v, %v", p, err)
	}
	if m, err := c.Comment(ctx, "c1"); err != nil || m.GetId() != "c1" {
		t.Errorf("%v, %v", m, err)
	}
	if err := errors.Join(c.DeletePost(ctx, "p1", "spam"), c.DeleteComment(ctx, "c1", "rude")); err != nil {
		t.Error(err)
	}
	if _, err := c.Feed.GetPost(murmur.ForUser(ctx, "ann"), &murmurv1.GetPostRequest{Id: "p1"}); err != nil {
		t.Error(err)
	}
	auth := "Bearer " + key
	if want := []string{auth + "  post", auth + "  comment", auth + "  get", auth + "  get comment", auth + "  delete p1 spam", auth + "  delete comment c1 rude", auth + " ann feed"}; !slices.Equal(s.calls, want) {
		t.Errorf("%q", s.calls)
	}
}

func TestRegisters(t *testing.T) {
	s, c := dial(t)
	ctx := t.Context()
	if o, err := c.PutAudience(ctx, "a", murmur.Settings{Owner: "ann", Posting: murmur.PostingOwner}, 1); o != murmur.Applied || err != nil {
		t.Errorf("%v, %v", o, err)
	}
	if o, err := c.PutAudience(ctx, "a", murmur.Settings{}, 4); o != murmur.Conflict || !errors.Is(err, murmur.ErrConflict) {
		t.Errorf("%v, %v", o, err)
	}
	if o, err := c.DeleteAudience(ctx, "a", 3); o != murmur.Stale || err != nil {
		t.Errorf("%v, %v", o, err)
	}
	if a, err := c.Audience(ctx, "a"); err != nil || a.GetName() != "a" {
		t.Errorf("%v, %v", a, err)
	}

	users := make([]string, 25_000)
	for i := range users {
		users[len(users)-1-i] = fmt.Sprintf("u%05d", i)
	}
	if o, err := c.ReplaceMembers(ctx, "a", 1, append(users, users[0])); o != murmur.Applied || err != nil {
		t.Errorf("%v, %v", o, err)
	}
	total := 0
	for i, p := range s.parts {
		if total += len(p.GetUserIds()); p.GetPart() != int32(i) || p.GetParts() != 3 || !slices.IsSorted(p.GetUserIds()) {
			t.Errorf("part %d of %d", p.GetPart(), p.GetParts())
		}
	}
	if len(s.parts) != 3 || total != len(users) {
		t.Errorf("%d parts of %d users", len(s.parts), total)
	}
	s.parts = nil
	if o, err := c.ReplaceMembers(ctx, "a", 3, users); o != murmur.Stale || err != nil || len(s.parts) != 1 {
		t.Errorf("stale: %v, %v, %d parts", o, err, len(s.parts))
	}
	if o, err := c.ReplaceMembers(ctx, "a", 4, nil); o != murmur.Conflict || !errors.Is(err, murmur.ErrConflict) {
		t.Errorf("%v, %v", o, err)
	}

	changes := make([]murmur.Membership, 1_500)
	for i := range changes {
		changes[i] = murmur.Membership{Audience: "a", UserID: strconv.Itoa(i), Member: true, Revision: 1}
	}
	changes[2].Revision, changes[1_200].Revision = 5, 4
	o, err := c.SetMemberships(ctx, changes...)
	if len(o) != 1_500 || o[1_200] != murmur.Conflict || !errors.Is(err, murmur.ErrLimit) || !strings.Contains(err.Error(), "a, 2") {
		t.Errorf("%d outcomes, %v", len(o), err)
	}
	s.fail = len(s.calls) + 2
	if o, err := c.SetMemberships(ctx, changes...); len(o) != 1_000 || err == nil || errors.Is(err, murmur.ErrLimit) {
		t.Errorf("%d outcomes, %v", len(o), err)
	}
	if o, err := c.SetHiddenPairs(ctx, murmur.HiddenPair{UserID: "a", PeerID: "b", Hidden: true, Revision: 2}); err != nil || o[0] != murmur.Unchanged {
		t.Errorf("%v, %v", o, err)
	}
	if o, err := c.SetSubscriptions(ctx, murmur.Subscription{Subscriber: "a", Author: "b", Subscribed: true, Revision: 1}); err == nil {
		t.Errorf("an answer without outcomes: %v", o)
	}
	if last := s.calls[len(s.calls)-2:]; !strings.HasSuffix(last[0], "pair a b true") || !strings.HasSuffix(last[1], "subscription a b true") {
		t.Errorf("%q", last)
	}
	if o, err := c.SetHiddenPairs(ctx); err != nil || len(o) != 0 {
		t.Errorf("nothing: %v, %v", o, err)
	}
}

func TestEvents(t *testing.T) {
	var got []string
	post := func(_ context.Context, m event.Message[event.PostData]) error {
		got = append(got, m.ID+" "+string(m.Type)+" "+m.Data.PostID)
		return nil
	}
	comment := func(_ context.Context, m event.Message[event.CommentData]) error {
		got = append(got, m.ID+" "+string(m.Type)+" "+m.Data.CommentID)
		if m.Data.CommentID == "bad" {
			return errors.New("down")
		}
		return nil
	}
	events := murmur.Events{PostCreated: post, PostDeleted: post, CommentCreated: comment, CommentDeleted: comment,
		ReactionAdded: func(_ context.Context, m event.Message[event.ReactionData]) error {
			got = append(got, m.ID+" "+string(m.Type)+" "+m.Data.Reaction)
			return nil
		},
		ReportCreated: func(_ context.Context, m event.Message[event.ReportData]) error {
			got = append(got, m.ID+" "+string(m.Type)+" "+m.Data.Kind)
			return nil
		},
		ReportSettled: func(_ context.Context, m event.Message[event.SettledData]) error {
			got = append(got, m.ID+" "+string(m.Type)+" "+string(m.Data.Resolution))
			return nil
		}}
	body := func(typ event.Type) string {
		return `{"type":"` + string(typ) + `","data":{"postId":"p","commentId":"c","reaction":"like","kind":"spam","resolution":"dismissed"}}`
	}
	for _, typ := range event.Types {
		if err := events.Dove()(t.Context(), dove.Message{ID: "e", Payload: []byte(body(typ))}); err != nil {
			t.Error(err)
		}
	}
	if err := events.Handle(t.Context(), "e", []byte(body("post.pinned"))); err != nil {
		t.Errorf("a type of tomorrow: %v", err)
	}
	if err := events.Handle(t.Context(), "e", []byte("{")); !errors.Is(err, event.ErrMalformed) {
		t.Error(err)
	}
	if want := []string{"e post.created p", "e post.deleted p", "e comment.created c", "e comment.deleted c", "e reaction.added like", "e report.created spam", "e report.settled dismissed"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if murmur.Subjects("", "shop") != "murmur.events.shop.>" || murmur.NewConsumer(nil, events, dove.ConsumerConfig{}) == nil {
		t.Error("Subjects, NewConsumer")
	}

	for _, secrets := range [][]string{nil, {"nope"}} {
		if _, err := (murmur.Webhook{Secrets: secrets}).Handler(); err == nil {
			t.Errorf("secrets %q accepted", secrets)
		}
	}
	secret := hail.NewSecret()
	h, err := murmur.Webhook{Secrets: []string{secret.Encode()}, Events: events}.Handler()
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		body   string
		secret hail.Secret
		want   int
	}{
		"good": {body(event.PostCreated), secret, 204}, "forged": {body(event.PostCreated), hail.NewSecret(), 401}, "malformed": {"{", secret, 204},
		"failing": {`{"type":"comment.created","data":{"commentId":"bad"}}`, secret, 500},
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(c.body))
		hail.SetHeaders(req.Header, "e", time.Now(), []byte(c.body), c.secret)
		w := httptest.NewRecorder()
		if h.ServeHTTP(w, req); w.Code != c.want {
			t.Errorf("%s: %d, want %d", name, w.Code, c.want)
		}
	}
}
