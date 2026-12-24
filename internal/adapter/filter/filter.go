// Package filter checks texts against an app's word lists with comb, masking
// or rejecting the words it finds.
package filter

import (
	"github.com/luminyra/comb"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// Mode is what the filter does with a text that holds a listed word.
type Mode string

const (
	// Off checks nothing.
	Off Mode = "off"
	// Mask replaces each listed word with asterisks.
	Mask Mode = "mask"
	// Reject refuses the text with MURMUR_CONTENT_REJECTED.
	Reject Mode = "reject"
)

// Filter implements feeds.Filter with the current matcher of a comb.Live,
// whose word lists may be reloaded while it runs.
type Filter struct {
	Live *comb.Live
	Mode Mode
}

var _ feeds.Filter = Filter{}

// Check implements feeds.Filter.
func (f Filter) Check(text string) (string, error) {
	m := f.Live.Matcher()
	switch {
	case m == nil || f.Mode == Off:
		return text, nil
	case f.Mode == Mask:
		return m.Mask(text, '*'), nil
	case m.Contains(text):
		return "", feed.ErrRejected
	}
	return text, nil
}
