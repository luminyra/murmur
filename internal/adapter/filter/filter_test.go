package filter_test

import (
	"errors"
	"testing"

	"github.com/luminyra/murmur/internal/adapter/filter"
	"github.com/luminyra/murmur/internal/application/settings"
	"github.com/luminyra/murmur/internal/domain/feed"
)

func TestCheck(t *testing.T) {
	words, err := settings.Compile("# those that are refused\n[ads]\nbadword\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		mode       settings.Mode
		text, want string
		err        error
	}{
		{settings.Off, "a badword", "a badword", nil},
		{settings.Mask, "a badword", "a *******", nil},
		{settings.Mask, "a word", "a word", nil},
		{settings.Reject, "a B-A-D-word", "", feed.ErrRejected},
		{settings.Reject, "a word", "a word", nil},
	} {
		got, err := filter.Filter{Words: words, Mode: c.mode}.Check(c.text)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s %q: %q, %v", c.mode, c.text, got, err)
		}
	}
	if got, err := (filter.Unusable{}).Check("a word"); got != "" || !errors.Is(err, feed.ErrAppUnusable) {
		t.Errorf("a list that cannot be read: %q, %v", got, err)
	}
}
