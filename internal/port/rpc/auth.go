// Package rpc serves murmur.v1.FeedService, for users and machines with
// ward's access tokens or a gateway's signed identity, and for an app's
// backend in the place of one of its users, and murmur.v1.BackendService,
// for backends with murmur's keys, and, when the console is configured,
// murmur.admin.v1.AdminService, for its operators, over gRPC and, through
// trans's gateway, HTTP/JSON.
package rpc

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"slices"
	"strings"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/seal"
	"github.com/luminyra/trans"
	"github.com/luminyra/trans/rpc/mw"
	"github.com/luminyra/wake"
	ward "github.com/luminyra/ward/sdk"
	"google.golang.org/grpc/metadata"
)

// ErrorDomain qualifies murmur's error reasons.
const ErrorDomain trans.Domain = "murmur.luminyra.dev"

// UserHeader names, in a call of FeedService made with an app's key, the user
// in whose place the backend calls.
const UserHeader = "Murmur-User-Id"

// KeyPrefix starts the keys of the apps' backends.
const KeyPrefix = "murmur_sk_"

var (
	errNoApp      = ErrorDomain.Error(trans.PermissionDenied, "MURMUR_UNKNOWN_APP", "The token is for no app that murmur serves.")
	errNotBackend = ErrorDomain.Error(trans.PermissionDenied, "MURMUR_FORBIDDEN", "Only an app's backend, with one of its keys, may do that.")
	errNoUser     = ErrorDomain.Error(trans.InvalidArgument, "MURMUR_INVALID_ARGUMENT", "Name the user, once, in the Murmur-User-Id header.")
	errUnknownKey = ErrorDomain.Error(trans.Unauthenticated, "MURMUR_UNAUTHENTICATED", "The key is not one of murmur's.")
)

// ToPublic turns murmur's domain errors into trans errors, whose reason is
// the error's MURMUR_ code and whose message is its public one. Other errors
// pass, and trans hides them.
var ToPublic = ErrorDomain.MapCodes(map[string]trans.Code{
	"MURMUR_NOT_FOUND":                trans.NotFound,
	"MURMUR_INVALID_ARGUMENT":         trans.InvalidArgument,
	"MURMUR_INVALID_PAGE_TOKEN":       trans.InvalidArgument,
	"MURMUR_NOT_YOURS":                trans.PermissionDenied,
	"MURMUR_AUDIENCE_REFUSED":         trans.PermissionDenied,
	"MURMUR_AUDIENCE_NOT_FOUND":       trans.NotFound,
	"MURMUR_UNKNOWN_REACTION":         trans.InvalidArgument,
	"MURMUR_PRIVATE_REACTION":         trans.PermissionDenied,
	"MURMUR_CONTENT_REJECTED":         trans.InvalidArgument,
	"MURMUR_RATE_LIMITED":             trans.ResourceExhausted,
	"MURMUR_USER_DELETED":             trans.PermissionDenied,
	"MURMUR_MACHINE_REFUSED":          trans.PermissionDenied,
	"MURMUR_TOO_MANY_SUBSCRIPTIONS":   trans.FailedPrecondition,
	"MURMUR_SUBSCRIPTIONS_BY_BACKEND": trans.FailedPrecondition,
	"MURMUR_SUBSCRIPTIONS_BY_USERS":   trans.FailedPrecondition,
	"MURMUR_REPORTS_OFF":              trans.FailedPrecondition,
	"MURMUR_CASE_SETTLED":             trans.FailedPrecondition,
})

// App says who may call for an app.
type App struct {
	// Keys are the keys of its backends.
	Keys []string
	// Machines lets ward's machines of the app call FeedService.
	Machines bool
}

// Auth authenticates calls: an app's backend by one of the app's keys, and
// others by ward's access token, or by the Identity-* headers that a gateway
// signed, when the verifier has gateway secrets.
type Auth struct {
	apps     map[string]App
	verifier *ward.Verifier
	keys     map[[sha256.Size]byte]string // the app of each key's hash
}

// ForwardHeaders are the headers that the HTTP gateway passes on to the
// RPCs: a gateway's signed identity, and the user a backend acts for.
var ForwardHeaders = append(slices.Clone(ward.GatewayHeaders), UserHeader)

// NewAuth returns an Auth of apps, by their IDs.
func NewAuth(apps map[string]App, verifier *ward.Verifier) *Auth {
	a := &Auth{apps: apps, verifier: verifier, keys: map[[sha256.Size]byte]string{}}
	for id, app := range apps {
		for _, k := range app.Keys {
			a.keys[sha256.Sum256([]byte(k))] = id
		}
	}
	return a
}

type backendKey struct{}

// app returns the app of a key, comparing hashes in constant time.
func (a *Auth) app(key string) (string, bool) {
	sum := sha256.Sum256([]byte(key))
	for h, app := range a.keys {
		if subtle.ConstantTimeCompare(h[:], sum[:]) == 1 {
			return app, true
		}
	}
	return "", false
}

// Authenticate fits mw.Authenticate.
func (a *Auth) Authenticate(ctx context.Context, authorization string) (context.Context, error) {
	scheme, token, _ := strings.Cut(authorization, " ")
	if !strings.EqualFold(scheme, "Bearer") || !strings.HasPrefix(token, KeyPrefix) {
		return a.verifier.Authenticate(ctx, authorization)
	}
	app, ok := a.app(token)
	if !ok {
		return ctx, errUnknownKey
	}
	// What a backend takes down is recorded as the app's doing.
	ctx = wake.WithOrigin(ctx, wake.Origin{Actor: wake.ServiceActor(app), Client: wake.Client{IP: mw.PeerIP(ctx)}})
	return context.WithValue(ctx, backendKey{}, app), nil
}

// Authorize fits mw.Authorize: a backend may call every method; others need
// the scopes, of which ward grants none of BackendService's.
func (a *Auth) Authorize(ctx context.Context, scopes ...string) error {
	if _, ok := ctx.Value(backendKey{}).(string); ok {
		return nil
	}
	if len(scopes) > 0 {
		return errNotBackend
	}
	return seal.RequireScopes(ctx)
}

// Backend returns the app of a call made with a key.
func (a *Auth) Backend(ctx context.Context) (string, error) {
	app, ok := ctx.Value(backendKey{}).(string)
	if !ok {
		return "", errNotBackend
	}
	return app, nil
}

// User returns the user of a call: who signed in, or whom a backend names.
func (a *Auth) User(ctx context.Context) (feeds.User, error) {
	if app, ok := ctx.Value(backendKey{}).(string); ok {
		md, _ := metadata.FromIncomingContext(ctx)
		users := md.Get(UserHeader)
		if len(users) != 1 || feed.CheckID("user", users[0]) != nil {
			return feeds.User{}, errNoUser
		}
		return feeds.User{App: app, ID: users[0]}, nil
	}
	id, ok := ward.FromContext(ctx)
	if !ok {
		return feeds.User{}, errNoApp
	}
	app, ok := a.apps[id.AppID]
	if !ok || feed.CheckID("user", id.UserID) != nil {
		return feeds.User{}, errNoApp
	}
	if id.IsMachine() && !app.Machines {
		return feeds.User{}, feed.ErrMachine
	}
	return feeds.User{App: id.AppID, ID: id.UserID}, nil
}

// Middleware returns the server's middleware: authentication, the request
// log, authorization and the error mapping. operators, when not nil, has its
// own for AdminService, whose credentials work nowhere else and which takes
// no others.
func Middleware(auth *Auth, operators *Operators, logger *slog.Logger) []mw.Server {
	apps := []mw.Server{
		mw.Authenticate(auth.Authenticate),
		mw.Log(logger, mw.LogConfig{}),
		mw.Authorize(auth.Authorize),
		mw.MapErrors(ToPublic),
	}
	if operators == nil {
		return apps
	}
	return []mw.Server{split(operators.middleware(logger), apps)}
}
