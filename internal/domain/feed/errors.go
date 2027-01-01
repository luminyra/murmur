package feed

import "github.com/luminyra/errs"

// The errors of the domain. Each has a stable code, the reason of an API
// error, and a message meant for whoever reads the response.
var (
	// ErrNotFound does not say whether there is no such thing or one that
	// the caller may not see.
	ErrNotFound         = sentinel("MURMUR_NOT_FOUND", "Not found.")
	ErrInvalid          = sentinel("MURMUR_INVALID_ARGUMENT", "The request is invalid.")
	ErrPageToken        = sentinel("MURMUR_INVALID_PAGE_TOKEN", "The page token is not one of this list.")
	ErrNotYours         = sentinel("MURMUR_NOT_YOURS", "Only its author may delete it.")
	ErrAudienceRefused  = sentinel("MURMUR_AUDIENCE_REFUSED", "You may not post to this audience.")
	ErrAudienceNotFound = sentinel("MURMUR_AUDIENCE_NOT_FOUND", "The app has no audience of that name.")
	ErrUnknownReaction  = sentinel("MURMUR_UNKNOWN_REACTION", "The app has no such reaction.")
	ErrPrivateReaction  = sentinel("MURMUR_PRIVATE_REACTION", "Only each user knows of this reaction of theirs.")
	ErrRejected         = sentinel("MURMUR_CONTENT_REJECTED", "The text contains words that are not allowed.")
	ErrRateLimited      = sentinel("MURMUR_RATE_LIMITED", "Too many for now. Try again later.")
	ErrUserDeleted      = sentinel("MURMUR_USER_DELETED", "The user was deleted.")
	ErrMachine          = sentinel("MURMUR_MACHINE_REFUSED", "The app does not let machines use its feed.")
	ErrTooManySubs      = sentinel("MURMUR_TOO_MANY_SUBSCRIPTIONS", "You subscribe to as many authors as you may.")
	ErrReportsOff       = sentinel("MURMUR_REPORTS_OFF", "The app does not take reports here.")
	ErrCaseSettled      = sentinel("MURMUR_CASE_SETTLED", "The case was settled another way.")
	ErrAppealed         = sentinel("MURMUR_APPEALED", "You appealed this before.")
	ErrAppealSettled    = sentinel("MURMUR_APPEAL_SETTLED", "The appeal was settled another way.")
	// ErrByBackend and ErrByUsers refuse a change of subscriptions to those
	// of the two who do not write them in the app.
	ErrByBackend = sentinel("MURMUR_SUBSCRIPTIONS_BY_BACKEND", "The app's backend decides who subscribes to whom.")
	ErrByUsers   = sentinel("MURMUR_SUBSCRIPTIONS_BY_USERS", "The app's users decide whom they subscribe to.")

	// ErrAppExists refuses to add an app that murmur serves already, and
	// ErrAppInUse to delete one of which something is kept.
	ErrAppExists = sentinel("MURMUR_APP_EXISTS", "murmur serves the app already.")
	ErrAppInUse  = sentinel("MURMUR_APP_IN_USE", "The app has posts, audiences or users here. Turn it off instead.")
	// ErrAppGone refuses to begin something in an app that was deleted.
	ErrAppGone = sentinel("MURMUR_UNKNOWN_APP", "murmur does not serve the app.")
	// ErrAppUnusable refuses what is of an app whose settings cannot be read,
	// for the caller to try again.
	ErrAppUnusable = sentinel("MURMUR_APP_UNUSABLE", "The settings of the app cannot be read, so murmur cannot serve it now. Try again later.")
	// ErrSettingsChanged refuses a change of settings that somebody else
	// changed since they were read.
	ErrSettingsChanged = sentinel("MURMUR_SETTINGS_CHANGED", "The settings were changed meanwhile. Read them again.")
	// ErrWardUnavailable marks a check that needs ward's answer.
	ErrWardUnavailable = sentinel("MURMUR_WARD_UNAVAILABLE", "ward did not answer, so this could not be checked. Try again.")
)

// InternalAddress refuses a setting whose address murmur does not call. It
// matches ErrInvalid, with a code of its own.
func InternalAddress(field string) error {
	message := field + ": is an address in an internal network, which murmur does not call unless webhooks.allow_networks in its configuration lists it"
	return errs.Wrap(ErrInvalid, message, errs.Code.Attr("MURMUR_INTERNAL_ADDRESS"), errs.Public.Attr(message), Field.Attr(field))
}

// Field names the request field an error is about.
const Field errs.Key[string] = "field"

func sentinel(code, public string) error {
	return errs.Sentinel(code, errs.Code.Attr(code), errs.Public.Attr(public))
}

// Invalid returns an error matching ErrInvalid about field, with message for
// whoever reads the response.
func Invalid(field, message string) error {
	return errs.Wrap(ErrInvalid, message, errs.Public.Attr(field+": "+message), Field.Attr(field))
}
