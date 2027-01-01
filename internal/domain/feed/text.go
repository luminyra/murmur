package feed

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The most of each input: characters of a text, bytes of an ID, a key or a
// value, or a number of things.
const (
	MaxID             = 128
	MaxPostText       = 10_000
	MaxCommentText    = 2_000
	MaxAttachments    = 20
	MaxAttachmentKey  = 512
	MaxContentType    = 127
	MaxTags           = 10
	MaxTag            = 50
	MaxPlace          = 100
	MaxRefs           = 10
	MaxRefKind        = 40
	MaxRefTitle       = 200
	MaxAttributes     = 16
	MaxAttributeKey   = 64
	MaxAttributeValue = 512
	MaxAudiences      = 5
	MaxReason         = 500
	MaxReportNote     = 500
	MaxAppeal         = 1_000
)

var (
	contentType  = regexp.MustCompile(`^[a-zA-Z0-9!#$&^_.+-]+/[a-zA-Z0-9!#$&^_.+-]+$`)
	refKind      = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	attributeKey = regexp.MustCompile(`^[a-zA-Z0-9_.:-]+$`)
	reactionName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

// CleanText returns text as it is kept, with \n line ends and no space
// around it, after checking that it holds up to most characters and no
// control characters; newlines and tabs pass where multiline allows.
func CleanText(field, text string, most int, multiline bool) (string, error) {
	if !utf8.ValidString(text) {
		return "", Invalid(field, "must be UTF-8")
	}
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if utf8.RuneCountInString(text) > most {
		return "", Invalid(field, "is too long")
	}
	for _, r := range text {
		if unicode.IsControl(r) && (!multiline || r != '\n' && r != '\t') {
			return "", Invalid(field, "must not hold control characters")
		}
	}
	return text, nil
}

func checkASCII(field, s string, most int) error {
	switch {
	case s == "":
		return Invalid(field, "is required")
	case len(s) > most:
		return Invalid(field, "is too long")
	}
	for i := range len(s) {
		if s[i] <= ' ' || s[i] > '~' {
			return Invalid(field, "must be printable ASCII without spaces")
		}
	}
	return nil
}

// CheckID checks an ID or a name that a caller gave: of a user, a post, a
// comment, a request or an audience.
func CheckID(field, id string) error { return checkASCII(field, id, MaxID) }

// CheckReaction checks the name of a reaction.
func CheckReaction(field, name string) error {
	if !reactionName.MatchString(name) {
		return Invalid(field, "must be 1 to 32 characters of lower snake case")
	}
	return nil
}

// CheckReportKind checks the name of a kind of report.
func CheckReportKind(field, name string) error { return CheckReaction(field, name) }

// CleanTags returns tags as posts keep them and lists compare them: without
// '#', spaces and case, each once, in the order given.
func CleanTags(tags []string) ([]string, error) {
	if len(tags) > MaxTags {
		return nil, Invalid("tags", "are too many")
	}
	var out []string
	seen := make(map[string]bool, len(tags))
	for _, tag := range tags {
		if !utf8.ValidString(tag) {
			return nil, Invalid("tags", "must be UTF-8")
		}
		tag = strings.ToLower(strings.Map(func(r rune) rune {
			if r == '#' || r == '＃' || unicode.IsSpace(r) {
				return -1
			}
			return r
		}, tag))
		switch {
		case tag == "":
			return nil, Invalid("tags", "must hold more than '#' and spaces")
		case utf8.RuneCountInString(tag) > MaxTag:
			return nil, Invalid("tags", "are too long")
		case strings.ContainsFunc(tag, unicode.IsControl):
			return nil, Invalid("tags", "must not hold control characters")
		}
		if !seen[tag] {
			seen[tag] = true
			out = append(out, tag)
		}
	}
	return out, nil
}
