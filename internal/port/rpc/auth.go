// Package rpc serves murmur.v1.FeedService, for users and machines with
// ward's access tokens or a gateway's signed identity, and for an app's
// backend in the place of one of its users, and murmur.v1.BackendService,
// for backends with murmur's keys, and, when the console is configured,
// murmur.admin.v1.AdminService, for its operators, over gRPC and, through
// trans's gateway, HTTP/JSON.
package rpc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/luminyra/dock/httptools"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/application/settings"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/seal"
	"github.com/luminyra/trans"
	"github.com/luminyra/trans/rpc/mw"
	"github.com/luminyra/wake"
	ward "github.com/luminyra/ward/sdk/go"
	"github.com/luminyra/ward/sdk/go/apps"
	"google.golang.org/grpc/metadata"
)

// ErrorDomain qualifies murmur's error reasons.
const ErrorDomain trans.Domain = "murmur.luminyra.dev"

// UserHeader names, in a call of FeedService made with an app's key, the user
// in whose place the backend calls.
const UserHeader = "Murmur-User-Id"

var (
	errNoApp      = ErrorDomain.Error(trans.PermissionDenied, "MURMUR_UNKNOWN_APP", "The token is for no app that murmur serves.")
	errNotBackend = ErrorDomain.Error(trans.PermissionDenied, "MURMUR_FORBIDDEN", "Only an app's backend, with one of its keys, may do that.")
	errNoUser     = ErrorDomain.Error(trans.InvalidArgument, "MURMUR_INVALID_ARGUMENT", "Name the user, once, in the Murmur-User-Id header.")
	errUnusable   = ErrorDomain.Error(trans.Unavailable, "MURMUR_APP_UNUSABLE", "The settings of the app cannot be read, so murmur cannot serve it now. Try again later.")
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
	"MURMUR_APPEALED":                 trans.FailedPrecondition,
	"MURMUR_APPEAL_SETTLED":           trans.FailedPrecondition,
	"MURMUR_UNKNOWN_APP":              trans.PermissionDenied,
	"MURMUR_APP_EXISTS":               trans.AlreadyExists,
	"MURMUR_APP_IN_USE":               trans.FailedPrecondition,
	"MURMUR_APP_UNUSABLE":             trans.Unavailable,
	"MURMUR_SETTINGS_CHANGED":         trans.Aborted,
	"MURMUR_WARD_UNAVAILABLE":         trans.Unavailable,
	"MURMUR_INTERNAL_ADDRESS":         trans.InvalidArgument,
})

// Apps are the apps that murmur serves at the moment, as *live.Settings.
type Apps interface {
	// Serve returns nil when murmur serves an app now, feed.ErrAppUnusable when
	// it cannot, and feed.ErrNotFound when it does not. machines says whether
	// ward's machines may use its feed.
	Serve(app string) (machines bool, err error)
	// Key returns the app whose key has the digest that apps.KeyDigest makes.
	Key(digest string) (app string, ok bool)
}

// Verifier checks the access tokens of the apps that murmur serves, or the
// Identity-* headers that a gateway signed, as *apps.Verifier of ward's SDK.
type Verifier interface {
	Authenticate(ctx context.Context, authorization string) (context.Context, error)
}

// Auth authenticates calls: an app's backend by one of the app's keys, and
// others by ward's access token, or by the Identity-* headers that a gateway
// signed, when the verifier has gateway secrets.
type Auth struct {
	Apps     Apps
	Verifier Verifier
}

// ForwardHeaders are the headers that the HTTP gateway passes on to the
// RPCs: a gateway's signed identity, the user a backend acts for, and that an
// operator's call came over MCP, from which client.
var ForwardHeaders = append(slices.Clone(ward.GatewayHeaders), UserHeader, httptools.HeaderVia, httptools.HeaderClient)

type backendKey struct{}

// Authenticate fits mw.Authenticate.
func (a *Auth) Authenticate(ctx context.Context, authorization string) (context.Context, error) {
	scheme, token, _ := strings.Cut(authorization, " ")
	if !strings.EqualFold(scheme, "Bearer") || !strings.HasPrefix(token, settings.KeyPrefix) {
		ctx, err := a.Verifier.Authenticate(ctx, authorization)
		if errors.Is(err, apps.ErrNotServed) {
			err = fmt.Errorf("%w: %w", errNoApp, err)
		}
		return ctx, err
	}
	// The digest of a random key tells nothing of the key, so that looking it up
	// needs no constant time.
	app, ok := a.Apps.Key(apps.KeyDigest(token))
	if !ok {
		return ctx, errUnknownKey
	}
	if _, err := a.serve(app); err != nil {
		return ctx, err
	}
	// What a backend takes down is recorded as the app's doing.
	ctx = wake.WithOrigin(ctx, wake.Origin{Actor: wake.ServiceActor(app), Client: wake.Client{IP: mw.PeerIP(ctx)}})
	return context.WithValue(ctx, backendKey{}, app), nil
}

// serve returns why murmur does not serve an app now, as callers are told.
func (a *Auth) serve(app string) (machines bool, err error) {
	machines, err = a.Apps.Serve(app)
	switch {
	case errors.Is(err, feed.ErrNotFound):
		err = errNoApp
	case errors.Is(err, feed.ErrAppUnusable):
		err = errUnusable
	}
	return machines, err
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
	machines, err := a.serve(id.AppID)
	if err != nil {
		return feeds.User{}, err
	}
	if feed.CheckID("user", id.UserID) != nil {
		return feeds.User{}, errNoApp
	}
	if id.IsMachine() && !machines {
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
	return []mw.Server{mw.UnaryService(adminPrefix, operators.middleware(logger), apps, errNotOperator)}
}
