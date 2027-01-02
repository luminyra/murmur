//go:build integration

package e2e

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	murmursdk "github.com/luminyra/murmur/sdk/go"
)

// Any number of calls at once, on two replicas: each user's reaction counts
// once, and is told of once, and each request makes one post or comment.
func TestConcurrency(t *testing.T) {
	t.Parallel()
	e := start(t)
	replicas := []murmurv1.FeedServiceClient{e, e.connect(e.run())}
	post := e.post("ann", murmursdk.Everyone("text"))
	const people = 20
	all := func(fn func(client murmurv1.FeedServiceClient, who string, i int) error) {
		t.Helper()
		var wg sync.WaitGroup
		for i := range people * 4 {
			wg.Go(func() {
				if err := fn(replicas[i%2], fmt.Sprintf("p%02d", i/4), i); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	likes := func() int64 {
		t.Helper()
		p, err := e.GetPost(e.as("p00"), &murmurv1.GetPostRequest{Id: post})
		if err != nil {
			t.Fatal(err)
		}
		return p.GetReactions()[0].GetCount()
	}
	like := func(on bool) func(murmurv1.FeedServiceClient, string, int) error {
		return func(c murmurv1.FeedServiceClient, who string, _ int) error {
			var err error
			if on {
				_, err = c.AddReaction(e.as(who), &murmurv1.AddReactionRequest{PostId: post, Reaction: "like"})
			} else {
				_, err = c.RemoveReaction(e.as(who), &murmurv1.RemoveReactionRequest{PostId: post, Reaction: "like"})
			}
			return err
		}
	}
	all(like(true))
	if n := likes(); n != people {
		t.Errorf("%d likes of %d people", n, people)
	}
	all(func(c murmurv1.FeedServiceClient, who string, i int) error { return like(i%3 == 0)(c, who, i) })
	if n, rows := likes(), e.count("SELECT count(*) FROM reactions WHERE post_id = $1 AND active", post); n != int64(rows) {
		t.Errorf("%d likes counted, %d there", n, rows)
	}
	all(like(false))
	if n := likes(); n != 0 {
		t.Errorf("%d likes after all were taken back", n)
	}
	all(like(true))

	var made sync.Map
	var firsts sync.Map
	all(func(c murmurv1.FeedServiceClient, who string, i int) error {
		resp, err := c.CreatePost(e.as(who), &murmurv1.CreatePostRequest{RequestId: "same", Content: murmursdk.Everyone("once")})
		made.Store(resp.GetPost().GetId(), true)
		if !resp.GetDuplicate() {
			firsts.Store(i, true)
		}
		return err
	})
	parent := e.comment("ann", post, "")
	all(func(c murmurv1.FeedServiceClient, who string, i int) error {
		resp, err := c.AddComment(e.as(who), &murmurv1.AddCommentRequest{PostId: post, RequestId: "same", Text: "once", ReplyTo: parent})
		made.Store(resp.GetComment().GetId(), true)
		if !resp.GetDuplicate() {
			firsts.Store(i+1000, true)
		}
		return err
	})
	size := func(m *sync.Map) (n int) {
		m.Range(func(any, any) bool { n++; return true })
		return n
	}
	if size(&made) != 2*people || size(&firsts) != 2*people {
		t.Errorf("%d posts and comments of %d people, %d of them first", size(&made), people, size(&firsts))
	}
	comments, err := e.ListComments(e.as("ann"), &murmurv1.ListCommentsRequest{PostId: post, TopLevel: true})
	if err != nil || len(comments.GetComments()) != 1 || comments.GetComments()[0].GetReplyCount() != people {
		t.Errorf("replies: %v, %v", comments, err)
	}
	if p, _ := e.GetPost(e.as("ann"), &murmurv1.GetPostRequest{Id: post}); p.GetCommentCount() != people+1 {
		t.Errorf("%d comments", p.GetCommentCount())
	}

	// Subscribing both ways at once.
	all(func(c murmurv1.FeedServiceClient, _ string, i int) error {
		a, b := "p00", "p01"
		if i%2 == 0 {
			a, b = b, a
		}
		var err error
		if i%8 < 4 {
			_, err = c.Subscribe(e.as(a), &murmurv1.SubscribeRequest{UserId: b})
		} else {
			_, err = c.Unsubscribe(e.as(a), &murmurv1.UnsubscribeRequest{UserId: b})
		}
		return err
	})
	if me, err := e.GetPerson(e.as("p00"), &murmurv1.GetPersonRequest{UserId: "p00"}); err != nil ||
		int(me.GetSubscriptionCount()) != e.count("SELECT count(*) FROM subscriptions WHERE active AND subscriber = 'p00'") ||
		int(me.GetSubscriberCount()) != e.count("SELECT count(*) FROM subscriptions WHERE active AND author = 'p00'") {
		t.Errorf("p00: %v, %v", me, err)
	}

	// Comments, and the deletion of the post under them.
	doomed := e.post("ann", murmursdk.Everyone("text"))
	all(func(c murmurv1.FeedServiceClient, who string, i int) error {
		var err error
		switch {
		case i == people*2:
			_, err = c.DeletePost(e.as("ann"), &murmurv1.DeletePostRequest{Id: doomed})
		case i%2 == 0:
			_, err = c.AddComment(e.as(who), &murmurv1.AddCommentRequest{PostId: doomed, RequestId: fmt.Sprint(i), Text: "x"})
		default:
			_, err = c.AddReaction(e.as(who), &murmurv1.AddReactionRequest{PostId: doomed, Reaction: "like"})
		}
		if r := reason(err); r == notFound {
			return nil
		}
		return err
	})
	e.eventually("nothing is left of a deleted post", func() bool {
		return e.count("SELECT (SELECT count(*) FROM comments WHERE post_id = $1) + (SELECT count(*) FROM reactions WHERE post_id = $1) + (SELECT count(*) FROM listings WHERE post_id = $1)", doomed) == 0 &&
			e.count("SELECT count(*) FROM posts WHERE id = $1 AND swept", doomed) == 1
	})
	e.eventually("each first like is told of", func() bool {
		n := 0
		for _, x := range e.hook.all() {
			if x.typ == "reaction.added" && strings.Contains(x.body, post) {
				n++
			}
		}
		if n > people {
			t.Fatalf("%d first likes of %d people", n, people)
		}
		return n == people
	})
}

// Every list, in pages of any size, holds each row once and in order, also
// when rows share a time and when new ones come meanwhile.
func TestPaging(t *testing.T) {
	t.Parallel()
	e := start(t)
	ctx := e.as("vic")
	e.members("team", 1, "vic")
	if _, err := e.Subscribe(ctx, &murmurv1.SubscribeRequest{UserId: "ann"}); err != nil {
		t.Fatal(err)
	}
	authors := []string{"ann", "bo", "vic"}
	var all []string
	for i := range 23 {
		c := &murmurv1.PostContent{Text: "text", Tags: []string{"x", fmt.Sprint("y", i%2)}}
		if i%4 == 1 {
			c.Visibility, c.Audiences = forAudiences, []string{"team"}
		}
		p, _, err := e.shop.PostAs(t.Context(), authors[i%3], fmt.Sprint(i), c)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, p.GetId())
		if _, err := e.AddReaction(ctx, &murmurv1.AddReactionRequest{PostId: p.GetId(), Reaction: "keep"}); err != nil {
			t.Fatal(err)
		}
	}
	// Seven posts to a moment.
	for i, id := range all {
		for _, stmt := range []string{"UPDATE posts SET created_at = %s WHERE id = $1", "UPDATE listings SET created_at = %s WHERE post_id = $1", "UPDATE reactions SET post_created_at = %s WHERE post_id = $1"} {
			if _, err := e.db.ExecContext(t.Context(), fmt.Sprintf(stmt, fmt.Sprintf("timestamptz '2026-12-01 00:00:00.123456Z' + interval '%d microseconds'", i/7)), id); err != nil {
				t.Fatal(err)
			}
		}
	}
	order := func(keep func(i int) bool) []string {
		type row struct {
			moment int
			id     string
		}
		var rows []row
		for i, id := range all {
			if keep(i) {
				rows = append(rows, row{i / 7, id})
			}
		}
		slices.SortFunc(rows, func(a, b row) int {
			if a.moment != b.moment {
				return b.moment - a.moment
			}
			return strings.Compare(b.id, a.id)
		})
		var out []string
		for _, r := range rows {
			out = append(out, r.id)
		}
		return out
	}
	each := func(int) bool { return true }
	for name, l := range map[string]struct {
		req  *murmurv1.ListPostsRequest
		want []string
	}{
		"everything":     {&murmurv1.ListPostsRequest{}, order(each)},
		"both tags":      {&murmurv1.ListPostsRequest{Tags: []string{"Y0", "#y1", "x"}}, order(each)},
		"a tag":          {&murmurv1.ListPostsRequest{Tags: []string{"y1"}}, order(func(i int) bool { return i%2 == 1 })},
		"an author":      {&murmurv1.ListPostsRequest{Author: "bo"}, order(func(i int) bool { return i%3 == 1 })},
		"an audience":    {&murmurv1.ListPostsRequest{Audience: "team"}, order(func(i int) bool { return i%4 == 1 })},
		"audience, tag":  {&murmurv1.ListPostsRequest{Audience: "team", Tags: []string{"y0"}}, nil},
		"following":      {&murmurv1.ListPostsRequest{Following: true}, order(func(i int) bool { return i%3 != 1 })},
		"following, tag": {&murmurv1.ListPostsRequest{Following: true, Tags: []string{"y0"}}, order(func(i int) bool { return i%3 != 1 && i%2 == 0 })},
		"kept":           {&murmurv1.ListPostsRequest{Reaction: "keep"}, order(each)},
		"kept, tag":      {&murmurv1.ListPostsRequest{Reaction: "keep", Tags: []string{"y0"}}, order(func(i int) bool { return i%2 == 0 })},
	} {
		for _, size := range []int32{1, 4, 7, 50} {
			if got := e.list(ctx, size, l.req); !slices.Equal(got, l.want) {
				t.Errorf("%s by %d:\n%v, not\n%v", name, size, got, l.want)
			}
		}
	}
	first, err := e.ListPosts(ctx, &murmurv1.ListPostsRequest{PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	e.post("ann", murmursdk.Everyone("new"))
	second, err := e.ListPosts(ctx, &murmurv1.ListPostsRequest{PageSize: 10, PageToken: first.GetNextPageToken()})
	if err != nil || second.GetPosts()[0].GetId() != order(each)[10] {
		t.Errorf("the second page: %v, %v", second, err)
	}
	for _, token := range []string{"bm9wZQ", "!", "eyJ0IjotMSwiaSI6IngifQ"} {
		_, err = e.ListPosts(ctx, &murmurv1.ListPostsRequest{PageToken: token})
		e.expect("a token of nothing", err, "MURMUR_INVALID_PAGE_TOKEN")
	}
	for name, req := range map[string]*murmurv1.ListPostsRequest{
		"two sources": {Following: true, Author: "ann"}, "a public reaction": {Reaction: "like"},
	} {
		_, err = e.ListPosts(ctx, req)
		e.expect(name, err, "MURMUR_INVALID_ARGUMENT")
	}
	_, err = e.ListPosts(ctx, &murmurv1.ListPostsRequest{Reaction: "laugh"})
	e.expect("an unknown reaction", err, "MURMUR_UNKNOWN_REACTION")

	pages := func(read func(token string) ([]string, string, error)) (out []string) {
		t.Helper()
		for token := ""; ; {
			ids, next, err := read(token)
			if err != nil || len(ids) > 2 {
				t.Fatal(ids, err)
			}
			if out = append(out, ids...); next == "" {
				return out
			}
			token = next
		}
	}
	// Comments, the oldest first; in threads; and who reacted and subscribed,
	// the latest first.
	var comments, top, replies, people []string
	for i := range 9 {
		replyTo := ""
		if i%3 == 2 {
			replyTo = comments[0]
		}
		id := e.comment("bo", all[0], replyTo)
		if comments = append(comments, id); replyTo == "" {
			top = append(top, id)
		} else {
			replies = append(replies, id)
		}
	}
	for name, l := range map[string]struct {
		req  *murmurv1.ListCommentsRequest
		want []string
	}{"flat": {&murmurv1.ListCommentsRequest{}, comments}, "top": {&murmurv1.ListCommentsRequest{TopLevel: true}, top}, "replies": {&murmurv1.ListCommentsRequest{ReplyTo: comments[0]}, replies}} {
		if got := pages(func(token string) (ids []string, _ string, _ error) {
			resp, err := e.ListComments(ctx, &murmurv1.ListCommentsRequest{PostId: all[0], PageSize: 2, PageToken: token, ReplyTo: l.req.GetReplyTo(), TopLevel: l.req.GetTopLevel()})
			for _, c := range resp.GetComments() {
				ids = append(ids, c.GetId())
			}
			return ids, resp.GetNextPageToken(), err
		}); !slices.Equal(got, l.want) {
			t.Errorf("%s comments %v, not %v", name, got, l.want)
		}
	}
	for i := range 5 {
		who := fmt.Sprint("f", i)
		people = append([]string{who}, people...)
		if _, err := e.Subscribe(e.as(who), &murmurv1.SubscribeRequest{UserId: "vic"}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.AddReaction(e.as(who), &murmurv1.AddReactionRequest{PostId: all[0], Reaction: "like"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := pages(func(token string) (ids []string, _ string, _ error) {
		resp, err := e.ListSubscribers(ctx, &murmurv1.ListSubscribersRequest{PageSize: 2, PageToken: token})
		for _, s := range resp.GetSubscribers() {
			ids = append(ids, s.GetUserId())
		}
		return ids, resp.GetNextPageToken(), err
	}); !slices.Equal(got, people) {
		t.Errorf("subscribers %v, not %v", got, people)
	}
	if got := pages(func(token string) ([]string, string, error) {
		resp, err := e.ListReactions(ctx, &murmurv1.ListReactionsRequest{PostId: all[0], Reaction: "like", PageSize: 2, PageToken: token})
		return resp.GetUserIds(), resp.GetNextPageToken(), err
	}); !slices.Equal(got, people) {
		t.Errorf("likes %v, not %v", got, people)
	}
}

// What a post and its comments hold, and what becomes of them.
func TestPostsAndComments(t *testing.T) {
	t.Parallel()
	e := start(t)
	content := &murmurv1.PostContent{
		Text: "  line\r\nline  ", Attachments: []*murmurv1.Attachment{{Key: "ann/1.webp", ContentType: "image/webp"}}, Tags: []string{"#Go Lang", "golang"},
		Place: "here", Refs: []*murmurv1.Ref{{Kind: "event", Id: "7", Title: "Party"}}, Attributes: map[string]string{"mood": "good"}, Visibility: forAuthor,
	}
	resp, err := e.CreatePost(e.as("ann"), &murmurv1.CreatePostRequest{RequestId: "1", Content: content})
	if err != nil {
		t.Fatal(err)
	}
	p := resp.GetPost()
	got := p.GetContent()
	if p.GetAuthor() != "ann" || got.GetText() != "line\nline" || got.GetAttachments()[0].GetKey() != "ann/1.webp" || !slices.Equal(got.GetTags(), []string{"golang"}) ||
		got.GetPlace() != "here" || got.GetRefs()[0].GetTitle() != "Party" || got.GetAttributes()["mood"] != "good" || got.GetVisibility() != forAuthor ||
		len(p.GetReactions()) != 2 || p.GetReactions()[1].GetReaction() != "keep" || p.GetCreateTime() == nil {
		t.Errorf("%v", p)
	}
	for name, c := range map[string]*murmurv1.PostContent{
		"nothing": {}, "another's file": {Attachments: []*murmurv1.Attachment{{Key: "bo/1.webp", ContentType: "image/webp"}}},
		"no media type": {Attachments: []*murmurv1.Attachment{{Key: "ann/1.webp", ContentType: "webp"}}}, "an unknown visibility": {Text: "x", Visibility: 65537},
		"audiences for everyone": {Text: "x", Audiences: []string{"a"}}, "no audience": {Text: "x", Visibility: forAudiences},
		"six audiences": {Text: "x", Visibility: forAudiences, Audiences: []string{"a", "b", "c", "d", "e", "f"}},
	} {
		_, err := e.CreatePost(e.as("ann"), &murmurv1.CreatePostRequest{RequestId: "bad", Content: c})
		e.expect(name, err, "MURMUR_INVALID_ARGUMENT")
	}
	_, err = e.CreatePost(e.as("ann"), &murmurv1.CreatePostRequest{Content: murmursdk.Everyone("x")})
	e.expect("no request ID", err, "MURMUR_INVALID_ARGUMENT")
	// The backend names files as it likes, and its request IDs are its own.
	if p, duplicate, err := e.shop.PostAs(t.Context(), "ann", "1", &murmurv1.PostContent{Attachments: []*murmurv1.Attachment{{Key: "press/1.webp", ContentType: "image/webp"}}}); err != nil || duplicate || p.GetId() == resp.GetPost().GetId() {
		t.Errorf("by the backend: %v, %v, %v", p, duplicate, err)
	}

	post := e.post("ann", murmursdk.Everyone("text"))
	first := e.comment("bo", post, "")
	reply := e.comment("cy", post, first)
	_, err = e.DeleteComment(e.as("bo"), &murmurv1.DeleteCommentRequest{PostId: post, Id: reply})
	e.expect("bo deletes cy's reply", err, "MURMUR_NOT_YOURS")
	for range 2 {
		_, err = e.DeleteComment(e.as("ann"), &murmurv1.DeleteCommentRequest{PostId: post, Id: reply})
		e.expect("ann deletes a comment on her post", err, "")
	}
	_, err = e.DeleteComment(e.as("dee"), &murmurv1.DeleteCommentRequest{PostId: post, Id: reply})
	e.expect("dee deletes what is gone", err, notFound)
	reply = e.comment("cy", post, first)
	_, err = e.DeleteComment(e.as("bo"), &murmurv1.DeleteCommentRequest{PostId: post, Id: first})
	e.expect("bo deletes his comment", err, "")
	_, err = e.AddComment(e.as("cy"), &murmurv1.AddCommentRequest{PostId: post, RequestId: "late", Text: "x", ReplyTo: first})
	e.expect("a reply to a deleted comment", err, notFound)
	comments, err := e.ListComments(e.as("dee"), &murmurv1.ListCommentsRequest{PostId: post, ReplyTo: first})
	if err != nil || len(comments.GetComments()) != 1 || comments.GetComments()[0].GetId() != reply || comments.GetComments()[0].GetReplyToAuthor() != "bo" {
		t.Errorf("the reply outlives it: %v, %v", comments, err)
	}
	if p, err := e.GetPost(e.as("dee"), &murmurv1.GetPostRequest{Id: post}); err != nil || p.GetCommentCount() != 1 {
		t.Errorf("after the deletions: %v, %v", p, err)
	}
	// A retry of what was deleted does not bring it back.
	for range 2 {
		_, err = e.DeletePost(e.as("ann"), &murmurv1.DeletePostRequest{Id: resp.GetPost().GetId()})
		e.expect("delete", err, "")
	}
	_, err = e.DeletePost(e.as("bo"), &murmurv1.DeletePostRequest{Id: resp.GetPost().GetId()})
	e.expect("bo deletes what is gone", err, notFound)
	_, err = e.CreatePost(e.as("ann"), &murmurv1.CreatePostRequest{RequestId: "1", Content: content})
	e.expect("a late retry", err, notFound)
	if n := e.count("SELECT count(*) FROM posts WHERE id = $1 AND text = '' AND attachments = '[]'", resp.GetPost().GetId()); n != 1 {
		t.Error("a deleted post keeps its content")
	}
	_, err = e.ListReactions(e.as("ann"), &murmurv1.ListReactionsRequest{PostId: post, Reaction: "keep"})
	e.expect("who kept it", err, "MURMUR_PRIVATE_REACTION")
	if kept, err := e.AddReaction(e.as("bo"), &murmurv1.AddReactionRequest{PostId: post, Reaction: "keep"}); err != nil || !kept.GetMine() || kept.GetCount() != 0 {
		t.Errorf("a private reaction: %v, %v", kept, err)
	}
	if p, _ := e.GetPost(e.as("ann"), &murmurv1.GetPostRequest{Id: post}); p.GetReactions()[1].GetCount() != 0 || p.GetReactions()[1].GetMine() {
		t.Errorf("ann learns of bo's private reaction: %v", p)
	}
	if v, err := e.shop.Post(context.Background(), post); err != nil || v.GetReactions()[1].GetCount() != 0 {
		t.Errorf("the backend learns of it: %v, %v", v, err)
	}
}
