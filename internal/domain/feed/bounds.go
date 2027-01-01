package feed

import (
	"fmt"
	"unicode/utf8"
)

// Bound is something of which an app may take less than murmur does.
type Bound string

// The bounds.
const (
	// PostText and CommentText are the characters of a text, and PostFiles and
	// PostTags how many attachments and tags a post has.
	PostText    Bound = "post_text"
	CommentText Bound = "comment_text"
	PostFiles   Bound = "attachments"
	PostTags    Bound = "tags"
	// Subscriptions is how many authors a user subscribes to. The most of them
	// is a setting of the deployment.
	Subscriptions Bound = "subscriptions"
)

// ContentBounds are the bounds of what users write, each of which has a most.
var ContentBounds = []Bound{PostText, CommentText, PostFiles, PostTags}

// Most returns the highest that one of the ContentBounds may be, which is also
// what an app has that sets none.
func (b Bound) Most() int {
	switch b {
	case PostText:
		return MaxPostText
	case CommentText:
		return MaxCommentText
	case PostFiles:
		return MaxAttachments
	case PostTags:
		return MaxTags
	}
	return 0
}

// Least returns the lowest that b may be. Zero attachments or tags
// turn them off.
func (b Bound) Least() int {
	if b == PostFiles || b == PostTags {
		return 0
	}
	return 1
}

// Bounds are the most that an app takes. They hold for what is new: what was
// taken before stays as it is. One of the ContentBounds that is not there is at
// its Most.
type Bounds map[Bound]int

func (b Bounds) of(x Bound) int {
	if n, ok := b[x]; ok {
		return n
	}
	return x.Most()
}

// CheckPost checks the cleaned content of a new post.
func (b Bounds) CheckPost(c Content) error {
	if err := b.checkText(PostText, c.Text); err != nil {
		return err
	}
	if most := b.of(PostFiles); len(c.Attachments) > most {
		return Invalid("attachments", fmt.Sprintf("are too many: at most %d", most))
	}
	if most := b.of(PostTags); len(c.Tags) > most {
		return Invalid("tags", fmt.Sprintf("are too many: at most %d", most))
	}
	return nil
}

// CheckComment checks the cleaned text of a new comment.
func (b Bounds) CheckComment(text string) error { return b.checkText(CommentText, text) }

func (b Bounds) checkText(x Bound, text string) error {
	if most := b.of(x); utf8.RuneCountInString(text) > most {
		return Invalid("text", fmt.Sprintf("is too long: at most %d characters", most))
	}
	return nil
}
