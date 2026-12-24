package feed

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/luminyra/errs"
)

var now = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func TestNewPost(t *testing.T) {
	many := func(n int) (tags []string) {
		for i := range n {
			tags = append(tags, strings.Repeat("x", i+1))
		}
		return tags
	}
	attributes := map[string]string{}
	for _, k := range many(17) {
		attributes[k] = ""
	}
	file := Attachment{Key: "ann/1", ContentType: "image/webp"}
	for name, c := range map[string]struct {
		content Content
		field   string // at fault, or empty
	}{
		"text":                  {Content{Text: "x", Visibility: Everyone}, ""},
		"file alone":            {Content{Attachments: []Attachment{file}, Visibility: AuthorOnly}, ""},
		"ref alone":             {Content{Refs: []Ref{{Kind: "a_b", ID: "1"}}, Visibility: Everyone}, ""},
		"nothing":               {Content{Text: " \n", Tags: []string{"x"}, Visibility: Everyone}, "text"},
		"longest":               {Content{Text: strings.Repeat("字", MaxPostText), Visibility: Everyone}, ""},
		"too long":              {Content{Text: strings.Repeat("字", MaxPostText+1), Visibility: Everyone}, "text"},
		"not UTF-8":             {Content{Text: "\xff", Visibility: Everyone}, "text"},
		"control characters":    {Content{Text: "a\x00b", Visibility: Everyone}, "text"},
		"a place of two lines":  {Content{Text: "x", Place: "a\nb", Visibility: Everyone}, "place"},
		"another's file":        {Content{Attachments: []Attachment{{Key: "bo/1", ContentType: "image/webp"}}, Visibility: Everyone}, "attachments.key"},
		"the prefix alone":      {Content{Attachments: []Attachment{{Key: "ann/", ContentType: "image/webp"}}, Visibility: Everyone}, "attachments.key"},
		"a file twice":          {Content{Attachments: []Attachment{file, file}, Visibility: Everyone}, "attachments.key"},
		"a key with a space":    {Content{Attachments: []Attachment{{Key: "ann/a b", ContentType: "image/webp"}}, Visibility: Everyone}, "attachments.key"},
		"no key":                {Content{Attachments: []Attachment{{ContentType: "image/webp"}}, Visibility: Everyone}, "attachments.key"},
		"no media type":         {Content{Attachments: []Attachment{{Key: "ann/1", ContentType: "webp"}}, Visibility: Everyone}, "attachments.content_type"},
		"too many files":        {Content{Attachments: make([]Attachment, MaxAttachments+1), Visibility: Everyone}, "attachments"},
		"too many tags":         {Content{Text: "x", Tags: many(MaxTags + 1), Visibility: Everyone}, "tags"},
		"a long tag":            {Content{Text: "x", Tags: []string{strings.Repeat("x", MaxTag+1)}, Visibility: Everyone}, "tags"},
		"an empty tag":          {Content{Text: "x", Tags: []string{"# "}, Visibility: Everyone}, "tags"},
		"a tag not UTF-8":       {Content{Text: "x", Tags: []string{"\xff"}, Visibility: Everyone}, "tags"},
		"a tag of control":      {Content{Text: "x", Tags: []string{"a\x00"}, Visibility: Everyone}, "tags"},
		"too many refs":         {Content{Refs: make([]Ref, MaxRefs+1), Visibility: Everyone}, "refs"},
		"a ref's kind":          {Content{Refs: []Ref{{Kind: "A", ID: "1"}}, Visibility: Everyone}, "refs.kind"},
		"a ref's ID":            {Content{Refs: []Ref{{Kind: "a"}}, Visibility: Everyone}, "refs.id"},
		"a ref's title":         {Content{Refs: []Ref{{Kind: "a", ID: "1", Title: strings.Repeat("x", MaxRefTitle+1)}}, Visibility: Everyone}, "refs.title"},
		"too many attributes":   {Content{Text: "x", Attributes: attributes, Visibility: Everyone}, "attributes"},
		"an attribute's key":    {Content{Text: "x", Attributes: map[string]string{"a b": ""}, Visibility: Everyone}, "attributes"},
		"an attribute's value":  {Content{Text: "x", Attributes: map[string]string{"a": strings.Repeat("x", MaxAttributeValue+1)}, Visibility: Everyone}, "attributes"},
		"no visibility":         {Content{Text: "x"}, "visibility"},
		"audiences":             {Content{Text: "x", Visibility: ToAudiences, Audiences: []string{"b", "a", "b"}}, ""},
		"no audience":           {Content{Text: "x", Visibility: ToAudiences}, "audiences"},
		"an audience's name":    {Content{Text: "x", Visibility: ToAudiences, Audiences: []string{"a b"}}, "audiences"},
		"audience for everyone": {Content{Text: "x", Visibility: Everyone, Audiences: []string{"a"}}, "audiences"},
	} {
		p, err := NewPost("shop", "ann", "r", false, c.content, "ann/", now)
		field, _ := Field.Outer(err)
		if (err == nil) != (c.field == "") || err != nil && (!errors.Is(err, ErrInvalid) || field != c.field) {
			t.Errorf("%s: %v (%s), want %q", name, err, field, c.field)
		}
		if name == "audiences" && !slices.Equal(p.Audiences, []string{"a", "b"}) {
			t.Errorf("audiences %v", p.Audiences)
		}
	}
	for name, ids := range map[string][2]string{"no author": {"", "r"}, "no request": {"ann", ""}, "a long author": {strings.Repeat("x", MaxID+1), "r"}} {
		if _, err := NewPost("shop", ids[0], ids[1], false, Content{Text: "x", Visibility: Everyone}, "", now); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := NewComment(ids[0], ids[1], false, "x", Post{}, nil, now); !errors.Is(err, ErrInvalid) {
			t.Errorf("comment, %s: %v", name, err)
		}
	}
}

func TestCleanTags(t *testing.T) {
	got, err := CleanTags([]string{"#Go Lang", "golang", "＃北京", "É"})
	if err != nil || !slices.Equal(got, []string{"golang", "北京", "é"}) {
		t.Errorf("%q, %v", got, err)
	}
}

func TestComment(t *testing.T) {
	post := Post{App: "shop", ID: "p", Author: "ann"}
	first, err := NewComment("bo", "r", false, " x\r\ny ", post, nil, now)
	if err != nil || first.Text != "x\ny" || first.ReplyTo != "" || first.PostAuthor != "ann" {
		t.Fatalf("%+v, %v", first, err)
	}
	reply, err := NewComment("cy", "r", true, "x", post, &first, now)
	if err != nil || reply.ReplyTo != first.ID || reply.ReplyToAuthor != "bo" {
		t.Fatalf("%+v, %v", reply, err)
	}
	for _, text := range []string{"", " ", strings.Repeat("x", MaxCommentText+1)} {
		if _, err := NewComment("bo", "r", false, text, post, nil, now); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", text, err)
		}
	}
	if ev := reply.DeletedBy(ByPostAuthor, "", now); ev.EventName() != CommentDeleted || ev.By != ByPostAuthor || ev.ID == reply.Created().ID {
		t.Errorf("%+v", ev)
	}
}

func TestSettings(t *testing.T) {
	for s, ok := range map[Settings]bool{
		{Posting: PostingBackend}: true, {Posting: PostingMembers, Owner: "u"}: true, {Posting: PostingOwner, Owner: "u"}: true,
		{Posting: PostingOwner}: false, {}: false, {Posting: 9}: false, {Posting: PostingMembers, Owner: "a b"}: false,
	} {
		if err := s.Validate(); (err == nil) != ok {
			t.Errorf("%+v: %v", s, err)
		}
	}
	if CheckRevision("revision", 0) == nil || CheckRevision("revision", 1) != nil {
		t.Error("CheckRevision")
	}
	if CheckReaction("name", "like_2") != nil || CheckReaction("name", "Like") == nil || CheckReaction("name", "") == nil {
		t.Error("CheckReaction")
	}
}

// FuzzStates checks that a yes or no settles on the highest revision,
// whatever the order in which its changes arrive.
func FuzzStates(f *testing.F) {
	f.Add([]byte{1, 2, 3}, uint8(1))
	f.Add([]byte{200, 3, 3, 9, 1}, uint8(3))
	f.Fuzz(func(t *testing.T, revisions []byte, turn uint8) {
		// What a revision says is always the same: the backend's row was.
		at := func(r byte) State { return State{On: r%3 == 0, Revision: int64(r) + 1} }
		var a, b State
		var top byte
		for i, r := range revisions {
			top = max(top, r)
			a, _ = a.Set(at(r))
			other := revisions[(len(revisions)-1-i+int(turn))%len(revisions)]
			var o Outcome
			if b, o = b.Set(at(other)); o == Conflict {
				t.Fatalf("a conflict of %d", other)
			}
		}
		if a != b || len(revisions) > 0 && a != at(top) {
			t.Fatalf("%v: %+v, %+v", revisions, a, b)
		}
	})
}

func TestNames(t *testing.T) {
	var got []string
	for o := Applied; o <= Pending+1; o++ {
		got = append(got, o.String())
	}
	if !slices.Equal(got, []string{"applied", "unchanged", "stale", "conflict", "limit", "pending", "unknown"}) {
		t.Error(got)
	}
	err := Invalid("text", "is required")
	if public, _ := errs.Public.Outer(err); public != "text: is required" {
		t.Error(public)
	}
}
