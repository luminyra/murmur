// Package filter checks texts against an app's word list with comb, masking
// or rejecting the words it finds.
package filter

import (
	"github.com/luminyra/comb"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/application/settings"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// Filter implements feeds.Filter.
type Filter struct {
	Words *comb.Matcher
	Mode  settings.Mode
}

// Unusable is the filter of an app whose word list cannot be read: no text
// passes unchecked.
type Unusable struct{}

var (
	_ feeds.Filter = Filter{}
	_ feeds.Filter = Unusable{}
)

// Check implements feeds.Filter.
func (f Filter) Check(text string) (string, error) {
	switch {
	case f.Mode == settings.Mask:
		return f.Words.Mask(text, '*'), nil
	case f.Mode == settings.Reject && f.Words.Contains(text):
		return "", feed.ErrRejected
	}
	return text, nil
}

// Check implements feeds.Filter.
func (Unusable) Check(string) (string, error) { return "", feed.ErrAppUnusable }
