package feed

import (
	"errors"
	"strings"
	"testing"
)

func TestBounds(t *testing.T) {
	low := Bounds{PostText: 3, CommentText: 2, PostFiles: 0, PostTags: 1}
	for name, c := range map[string]struct {
		bounds  Bounds
		content Content
		field   string // at fault, or empty
	}{
		"none set":      {nil, Content{Text: strings.Repeat("字", MaxPostText), Attachments: make([]Attachment, MaxAttachments), Tags: make([]string, MaxTags)}, ""},
		"at each":       {low, Content{Text: "字字字", Tags: []string{"a"}}, ""},
		"a long text":   {low, Content{Text: "字字字字"}, "text"},
		"a file":        {low, Content{Attachments: make([]Attachment, 1)}, "attachments"},
		"too many tags": {low, Content{Text: "x", Tags: []string{"a", "b"}}, "tags"},
	} {
		err := c.bounds.CheckPost(c.content)
		if field, _ := Field.Outer(err); (err == nil) != (c.field == "") || err != nil && (!errors.Is(err, ErrInvalid) || field != c.field) {
			t.Errorf("%s: %v, want %q", name, err, c.field)
		}
	}
	if err := low.CheckComment("字字"); err != nil {
		t.Error(err)
	}
	if err := low.CheckComment("字字字"); !errors.Is(err, ErrInvalid) {
		t.Errorf("a long comment: %v", err)
	}
	if err := Bounds(nil).CheckComment(strings.Repeat("x", MaxCommentText)); err != nil {
		t.Error(err)
	}
}
