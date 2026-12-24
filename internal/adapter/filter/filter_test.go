package filter_test

import (
	"errors"
	"testing"

	"github.com/luminyra/comb"
	"github.com/luminyra/murmur/internal/adapter/filter"
	"github.com/luminyra/murmur/internal/domain/feed"
)

func TestCheck(t *testing.T) {
	live, err := comb.Watch(func() (comb.List, error) {
		return comb.List{Words: []comb.Word{{Text: "badword"}}}, nil
	}, comb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		mode       filter.Mode
		text, want string
		err        error
	}{
		{filter.Off, "a badword", "a badword", nil},
		{filter.Mask, "a badword", "a *******", nil},
		{filter.Mask, "a word", "a word", nil},
		{filter.Reject, "a B-A-D-word", "", feed.ErrRejected},
		{filter.Reject, "a word", "a word", nil},
	} {
		got, err := filter.Filter{Live: live, Mode: c.mode}.Check(c.text)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s %q: %q, %v", c.mode, c.text, got, err)
		}
	}
	if got, err := (filter.Filter{Live: &comb.Live{}, Mode: filter.Reject}).Check("badword"); got != "badword" || err != nil {
		t.Errorf("without a list: %q, %v", got, err)
	}
}
