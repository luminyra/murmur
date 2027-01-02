//go:build integration

package e2e

import (
	"slices"
	"testing"

	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	murmursdk "github.com/luminyra/murmur/sdk/go"
)

const (
	forAudiences = murmurv1.Visibility_VISIBILITY_AUDIENCES
	forAuthor    = murmurv1.Visibility_VISIBILITY_AUTHOR
)

// Who sees which post, in every call that names or lists one.
func TestVisibility(t *testing.T) {
	t.Parallel()
	e := start(t)
	// ann writes. bo is her friend, cy in the team, dee both, flo a
	// stranger; hal is both, but hidden from her; ivy was a friend.
	e.members("friends:ann", 5, "bo", "dee", "hal")
	e.members("team", 1, "ann", "cy", "dee", "hal")
	if o, err := e.shop.SetMemberships(t.Context(), murmursdk.Membership{Audience: "friends:ann", UserID: "ivy", Member: true, Revision: 4}); err != nil || o[0] != murmursdk.Stale {
		t.Fatalf("ivy comes late: %v, %v", o, err)
	}
	e.hide("hal", "ann", 1, true)
	for name, s := range map[string]murmursdk.Settings{"friends:ann": {Owner: "ann", Posting: murmursdk.PostingOwner}, "team": {Posting: murmursdk.PostingMembers}} {
		if _, err := e.shop.PutAudience(t.Context(), name, s, 6); err != nil {
			t.Fatal(err)
		}
	}
	content := func(v murmurv1.Visibility, audiences ...string) *murmurv1.PostContent {
		return &murmurv1.PostContent{Text: "text", Tags: []string{"#T 1"}, Visibility: v, Audiences: audiences}
	}
	posts := map[string]string{
		"everyone": e.post("ann", content(0)),
		"friends":  e.post("ann", content(forAudiences, "friends:ann")),
		"team":     e.post("ann", content(forAudiences, "team")),
		"both":     e.post("ann", content(forAudiences, "team", "friends:ann")),
		"author":   e.post("ann", content(forAuthor)),
	}
	comments := map[string]string{}
	for kind, id := range posts {
		comments[kind] = e.comment("ann", id, "")
	}
	names := map[string][]string{"ann": {"friends:ann", "team"}, "bo": {"friends:ann"}, "cy": {"team"}, "dee": {"friends:ann", "team"}}
	for viewer, seen := range map[string][]string{
		"ann": {"everyone", "friends", "team", "both", "author"}, "bo": {"everyone", "friends", "both"}, "cy": {"everyone", "team", "both"},
		"dee": {"everyone", "friends", "team", "both"}, "flo": {"everyone"}, "hal": nil, "ivy": {"everyone"},
	} {
		ctx := e.as(viewer)
		var want, wantFriends, wantTeam []string
		for kind, id := range posts {
			reason, whole := notFound, ""
			if slices.Contains(seen, kind) {
				want, reason = append(want, id), ""
				// The list of an audience is for its members, and its author.
				if (kind == "friends" || kind == "both") && slices.Contains(names[viewer], "friends:ann") {
					wantFriends = append(wantFriends, id)
				}
				if (kind == "team" || kind == "both") && slices.Contains(names[viewer], "team") {
					wantTeam = append(wantTeam, id)
				}
			}
			if whole = reason; whole == "" && viewer != "ann" {
				whole = "MURMUR_NOT_YOURS"
			}
			what := viewer + " and the post for " + kind + ": "
			p, err := e.GetPost(ctx, &murmurv1.GetPostRequest{Id: id})
			e.expect(what+"get", err, reason)
			if kind == "both" && err == nil && !slices.Equal(p.GetContent().GetAudiences(), names[viewer]) {
				t.Errorf("%s: audiences %v", what, p.GetContent().GetAudiences())
			}
			for _, reaction := range []string{"like", "keep"} {
				_, err = e.AddReaction(ctx, &murmurv1.AddReactionRequest{PostId: id, Reaction: reaction})
				e.expect(what+reaction, err, reason)
			}
			_, err = e.ListReactions(ctx, &murmurv1.ListReactionsRequest{PostId: id, Reaction: "like"})
			e.expect(what+"who likes it", err, reason)
			_, err = e.RemoveReaction(ctx, &murmurv1.RemoveReactionRequest{PostId: id, Reaction: "like"})
			e.expect(what+"unlike", err, reason)
			_, err = e.ListComments(ctx, &murmurv1.ListCommentsRequest{PostId: id})
			e.expect(what+"comments", err, reason)
			_, err = e.AddComment(ctx, &murmurv1.AddCommentRequest{PostId: id, RequestId: "c-" + kind, Text: "x"})
			e.expect(what+"comment", err, reason)
			_, err = e.AddComment(ctx, &murmurv1.AddCommentRequest{PostId: id, RequestId: "r-" + kind, Text: "x", ReplyTo: comments[kind]})
			e.expect(what+"reply", err, reason)
			if viewer != "ann" {
				_, err = e.DeleteComment(ctx, &murmurv1.DeleteCommentRequest{PostId: id, Id: comments[kind]})
				e.expect(what+"delete a comment", err, whole)
				_, err = e.DeletePost(ctx, &murmurv1.DeletePostRequest{Id: id})
				e.expect(what+"delete", err, whole)
			}
		}
		if viewer != "ann" {
			_, err := e.Subscribe(ctx, &murmurv1.SubscribeRequest{UserId: "ann"})
			refused := ""
			if viewer == "hal" {
				refused = notFound
			}
			e.expect(viewer+" subscribes", err, refused)
		}
		for name, l := range map[string]struct {
			req  *murmurv1.ListPostsRequest
			want []string
		}{
			"all":       {&murmurv1.ListPostsRequest{}, want},
			"tag":       {&murmurv1.ListPostsRequest{Tags: []string{"t1"}}, want},
			"author":    {&murmurv1.ListPostsRequest{Author: "ann"}, want},
			"following": {&murmurv1.ListPostsRequest{Following: true}, want},
			"kept":      {&murmurv1.ListPostsRequest{Reaction: "keep"}, want},
			"friends":   {&murmurv1.ListPostsRequest{Audience: "friends:ann"}, wantFriends},
			"team":      {&murmurv1.ListPostsRequest{Audience: "team"}, wantTeam},
			"none":      {&murmurv1.ListPostsRequest{Audience: "nobody's"}, nil},
			"other tag": {&murmurv1.ListPostsRequest{Tags: []string{"t2"}}, nil},
		} {
			got := e.list(ctx, 2, l.req)
			slices.Sort(got)
			slices.Sort(l.want)
			if !slices.Equal(got, l.want) {
				t.Errorf("%s lists by %s %v, not %v", viewer, name, got, l.want)
			}
		}
		p, err := e.GetPerson(ctx, &murmurv1.GetPersonRequest{UserId: "ann"})
		if err != nil || p.GetPostCount() != int64(len(want)) {
			t.Errorf("%s counts %v, %v", viewer, p, err)
		}
	}

	// Who may post to an audience: its owner, its members, or the backend.
	for _, x := range []struct{ user, audience, want string }{
		{"bo", "friends:ann", "MURMUR_AUDIENCE_REFUSED"}, {"flo", "team", "MURMUR_AUDIENCE_REFUSED"}, {"cy", "team", ""}, {"cy", "nobody's", "MURMUR_AUDIENCE_REFUSED"},
	} {
		_, err := e.CreatePost(e.as(x.user), &murmurv1.CreatePostRequest{RequestId: "to-" + x.audience, Content: content(forAudiences, x.audience)})
		e.expect(x.user+" posts to "+x.audience, err, x.want)
	}
	_, _, err := e.shop.PostAs(t.Context(), "official", "1", murmursdk.ToAudiences("news", "friends:ann", "team"))
	e.expect("the backend posts", err, "")
	_, _, err = e.shop.PostAs(t.Context(), "official", "2", murmursdk.ToAudiences("news", "nobody's"))
	e.expect("the backend posts to no audience", err, "MURMUR_AUDIENCE_NOT_FOUND")

	// Who leaves an audience sees its posts no more, and who is no longer
	// hidden sees them again.
	e.members("friends:ann", 7, "dee")
	e.hide("ann", "hal", 2, false)
	if got := e.list(e.as("bo"), 9, &murmurv1.ListPostsRequest{Author: "ann"}); !slices.Equal(got, []string{posts["everyone"]}) {
		t.Errorf("bo after leaving: %v", got)
	}
	if got := e.list(e.as("hal"), 9, &murmurv1.ListPostsRequest{Author: "ann"}); len(got) != 3 {
		t.Errorf("hal, shown again: %v", got)
	}
	// Deleting an audience hides its posts from all but their authors, also
	// from the members of one made later under the name.
	if _, err := e.shop.DeleteAudience(t.Context(), "team", 8); err != nil {
		t.Fatal(err)
	}
	e.members("team", 9, "cy", "dee", "hal")
	for viewer, want := range map[string]int{"ann": 5, "cy": 1, "dee": 3} {
		if got := e.list(e.as(viewer), 9, &murmurv1.ListPostsRequest{Author: "ann"}); len(got) != want {
			t.Errorf("%s after the team was deleted: %v, want %d", viewer, got, want)
		}
	}
	if got := e.list(e.as("cy"), 9, &murmurv1.ListPostsRequest{Audience: "team"}); len(got) != 0 {
		t.Errorf("the new team: %v", got)
	}
}

// Two hidden users see nothing of each other on what a third shows both.
func TestHiddenPairs(t *testing.T) {
	t.Parallel()
	e := start(t)
	post := e.post("ann", murmursdk.Everyone("text"))
	other := e.post("ann", murmursdk.Everyone("other"))
	byBo, byCy := e.comment("bo", post, ""), e.comment("cy", post, "")
	reply := e.comment("ann", post, byBo)
	for _, u := range []string{"bo", "cy", "dee"} {
		if _, err := e.AddReaction(e.as(u), &murmurv1.AddReactionRequest{PostId: post, Reaction: "like"}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Subscribe(e.as(u), &murmurv1.SubscribeRequest{UserId: "ann"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range [][2]string{{"bo", "cy"}, {"cy", "bo"}} {
		if _, err := e.Subscribe(e.as(x[0]), &murmurv1.SubscribeRequest{UserId: x[1]}); err != nil {
			t.Fatal(err)
		}
	}
	e.hide("cy", "bo", 1, true)
	for viewer, x := range map[string]struct {
		comments, likes []string
		subscriptions   int
	}{
		"ann": {[]string{byBo, byCy, reply}, []string{"dee", "cy", "bo"}, 0},
		"bo":  {[]string{byBo, reply}, []string{"dee", "bo"}, 1},
		"cy":  {[]string{byCy, reply}, []string{"dee", "cy"}, 1},
		"dee": {[]string{byBo, byCy, reply}, []string{"dee", "cy", "bo"}, 1},
	} {
		var got []string
		comments, err := e.ListComments(e.as(viewer), &murmurv1.ListCommentsRequest{PostId: post})
		for _, c := range comments.GetComments() {
			got = append(got, c.GetId())
		}
		if err != nil || !slices.Equal(got, x.comments) {
			t.Errorf("%s sees comments %v, %v; want %v", viewer, got, err, x.comments)
		}
		likes, err := e.ListReactions(e.as(viewer), &murmurv1.ListReactionsRequest{PostId: post, Reaction: "like"})
		if err != nil || !slices.Equal(likes.GetUserIds(), x.likes) {
			t.Errorf("%s sees likes %v, %v; want %v", viewer, likes.GetUserIds(), err, x.likes)
		}
		subs, err := e.ListSubscriptions(e.as(viewer), &murmurv1.ListSubscriptionsRequest{})
		if err != nil || len(subs.GetSubscriptions()) != x.subscriptions {
			t.Errorf("%s subscribes to %v, %v", viewer, subs, err)
		}
	}
	if subs, err := e.ListSubscribers(e.as("bo"), &murmurv1.ListSubscribersRequest{}); err != nil || len(subs.GetSubscribers()) != 0 {
		t.Errorf("bo's subscribers: %v, %v", subs, err)
	}
	if p, err := e.GetPerson(e.as("bo"), &murmurv1.GetPersonRequest{UserId: "cy"}); err != nil || p.GetSubscriberCount() != 0 || p.GetSubscribed() {
		t.Errorf("bo sees cy: %v, %v", p, err)
	}
	_, err := e.AddComment(e.as("cy"), &murmurv1.AddCommentRequest{PostId: post, RequestId: "r", Text: "x", ReplyTo: byBo})
	e.expect("cy answers bo", err, notFound)
	_, err = e.DeleteComment(e.as("cy"), &murmurv1.DeleteCommentRequest{PostId: post, Id: byBo})
	e.expect("cy deletes bo's comment", err, notFound)
	// Nor does the backend make them answer each other.
	_, _, err = e.shop.CommentAs(t.Context(), "cy", murmursdk.Comment{PostID: post, ReplyTo: byBo, Text: "x", RequestID: "r2"})
	e.expect("cy answers bo by the backend", err, notFound)
	_, _, err = e.shop.CommentAs(t.Context(), "cy", murmursdk.Comment{PostID: other, ReplyTo: byBo, Text: "x", RequestID: "r3"})
	e.expect("a reply on another post", err, notFound)
	_, _, err = e.shop.CommentAs(t.Context(), "dee", murmursdk.Comment{PostID: post, ReplyTo: byBo, Text: "x", RequestID: "r4"})
	e.expect("dee answers bo by the backend", err, "")
}

// Nothing of one app reaches another, though they share their users.
func TestAppsApart(t *testing.T) {
	t.Parallel()
	e := start(t)
	e.members("team", 1, "ann", "bo")
	if _, err := e.blog.ReplaceMembers(t.Context(), "team", 1, []string{"bo"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.shop.PutAudience(t.Context(), "team", murmursdk.Settings{Posting: murmursdk.PostingMembers}, 2); err != nil {
		t.Fatal(err)
	}
	post := e.post("ann", &murmurv1.PostContent{Text: "text", Tags: []string{"x"}})
	team := e.post("ann", &murmurv1.PostContent{Text: "text", Visibility: forAudiences, Audiences: []string{"team"}})
	comment := e.comment("bo", post, "")
	if _, err := e.Subscribe(e.as("bo"), &murmurv1.SubscribeRequest{UserId: "ann"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.AddReaction(e.as("bo"), &murmurv1.AddReactionRequest{PostId: post, Reaction: "keep"}); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"ann", "bo"} {
		ctx := e.in(blog, user)
		for _, id := range []string{post, team} {
			_, err := e.GetPost(ctx, &murmurv1.GetPostRequest{Id: id})
			e.expect("get", err, notFound)
			_, err = e.DeletePost(ctx, &murmurv1.DeletePostRequest{Id: id})
			e.expect("delete", err, notFound)
			_, err = e.AddReaction(ctx, &murmurv1.AddReactionRequest{PostId: id, Reaction: "like"})
			e.expect("like", err, notFound)
			_, err = e.AddComment(ctx, &murmurv1.AddCommentRequest{PostId: id, RequestId: "c", Text: "x"})
			e.expect("comment", err, notFound)
			_, err = e.ListComments(ctx, &murmurv1.ListCommentsRequest{PostId: id})
			e.expect("comments", err, notFound)
			_, err = e.DeleteComment(ctx, &murmurv1.DeleteCommentRequest{PostId: id, Id: comment})
			e.expect("delete a comment", err, notFound)
		}
		for name, req := range map[string]*murmurv1.ListPostsRequest{
			"all": {}, "tag": {Tags: []string{"x"}}, "author": {Author: "ann"}, "team": {Audience: "team"}, "following": {Following: true}, "kept": {Reaction: "keep"},
		} {
			if got := e.list(ctx, 9, req); len(got) != 0 {
				t.Errorf("%s lists by %s in blog: %v", user, name, got)
			}
		}
		if p, err := e.GetPerson(ctx, &murmurv1.GetPersonRequest{UserId: "ann"}); err != nil || p.GetPostCount()+p.GetSubscriberCount() != 0 {
			t.Errorf("ann in blog: %v, %v", p, err)
		}
	}
	_, err := e.blog.Post(t.Context(), post)
	e.expect("blog's backend gets", err, notFound)
	_, err = e.blog.Comment(t.Context(), comment)
	e.expect("blog's backend gets a comment", err, notFound)
	e.expect("blog's backend deletes", e.blog.DeletePost(t.Context(), post, "spam"), notFound)
	e.expect("blog's backend deletes a comment", e.blog.DeleteComment(t.Context(), comment, "spam"), notFound)
	_, _, err = e.blog.CommentAs(t.Context(), "bo", murmursdk.Comment{PostID: post, RequestID: "c", Text: "x"})
	e.expect("blog's backend comments", err, notFound)
	// Hiding, deleting and the same request in blog change nothing in shop.
	if _, err := e.blog.SetHiddenPairs(t.Context(), murmursdk.HiddenPair{UserID: "ann", PeerID: "bo", Hidden: true, Revision: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.blog.DeleteAudience(t.Context(), "team", 5); err != nil {
		t.Fatal(err)
	}
	if got := e.list(e.as("bo"), 9, &murmurv1.ListPostsRequest{}); len(got) != 2 {
		t.Errorf("bo in shop: %v", got)
	}
	for _, app := range []string{shop, blog} {
		resp, err := e.CreatePost(e.in(app, "ann"), &murmurv1.CreatePostRequest{RequestId: "same", Content: murmursdk.Everyone(app)})
		if err != nil || resp.GetDuplicate() || resp.GetPost().GetContent().GetText() != app {
			t.Errorf("the same request in %s: %v, %v", app, resp, err)
		}
	}
}
