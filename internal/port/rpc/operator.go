package rpc

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"github.com/luminyra/trans"
	"github.com/luminyra/trans/rpc/mw"
	"github.com/luminyra/wake"
	ward "github.com/luminyra/ward/sdk"
	"google.golang.org/grpc"
)

// adminPrefix begins the methods of AdminService, which only operators call.
const adminPrefix = "/murmur.admin.v1.AdminService/"

var (
	errNotOperator = ErrorDomain.Error(trans.PermissionDenied, "MURMUR_FORBIDDEN", "You need one of the console's roles, which ward gives.")
	errViewerOnly  = ErrorDomain.Error(trans.PermissionDenied, "MURMUR_FORBIDDEN", "This needs one of the console's admin roles, which you do not have.")
	errNoSettings  = ErrorDomain.Error(trans.PermissionDenied, "MURMUR_FORBIDDEN", "Changing settings needs one of the console's settings roles, which you do not have.")
)

// viewerMethods are the methods of AdminService that change nothing, which
// every operator may call, and settingsMethods those that change how murmur
// serves apps, which need a role of their own. Any other method, a new one
// included, needs an admin.
var viewerMethods = map[string]bool{
	"GetOperator": true, "ListApps": true, "GetOverview": true,
	"GetApp": true, "ListAppKeys": true, "GetWebhook": true, "GetWordList": true,
	"ListPosts": true, "GetPost": true, "ListPostComments": true, "ListComments": true, "GetComment": true,
	"ListCases": true, "GetCase": true, "ListCaseReports": true,
	"GetUserActivity": true, "ListUserReports": true, "ListAuditEvents": true,
}

var settingsMethods = map[string]bool{
	"CreateApp": true, "UpdateApp": true, "SetWardKey": true, "DeleteApp": true, "CreateAppKey": true, "RevokeAppKey": true,
	"SaveWebhook": true, "DeleteWebhook": true, "SaveWordList": true,
}

// Operators authenticates the people who use the console: by ward's access
// tokens of the console's app, and by nothing else.
type Operators struct {
	// Verifier checks access tokens of the console's app. It has no gateway
	// secrets, so that a gateway's signed headers do not make an operator.
	Verifier *ward.Verifier
	// AdminRoles are the roles in that app that let someone take down and
	// settle, SettingsRoles those that let them change settings, and
	// ViewerRoles those that only let them read, as the others do too.
	AdminRoles, SettingsRoles, ViewerRoles []string
}

// Operator is who is calling.
type Operator struct {
	ID   string
	Name string
	// Admin says that they may take down and settle, and open what is not
	// for everyone, and Settings that they may change settings.
	Admin, Settings bool
}

type operatorKey struct{}

func operatorOf(ctx context.Context) Operator {
	op, _ := ctx.Value(operatorKey{}).(Operator)
	return op
}

// authorize lets an operator through to a method that their roles allow, and
// names them in the audit log. A machine is no operator.
func (o *Operators) authorize(ctx context.Context, method string) (context.Context, error) {
	id, ok := ward.FromContext(ctx)
	if !ok || id.UserID == "" || id.IsMachine() {
		return ctx, errNotOperator
	}
	op := Operator{ID: id.UserID, Name: id.Username, Admin: id.HasRole(o.AdminRoles...), Settings: id.HasRole(o.SettingsRoles...)}
	if op.Name == "" {
		op.Name = id.Email
	}
	method = strings.TrimPrefix(method, adminPrefix)
	switch {
	case !op.Admin && !op.Settings && !id.HasRole(o.ViewerRoles...):
		return ctx, errNotOperator
	case viewerMethods[method]:
	case settingsMethods[method]:
		if !op.Settings {
			return ctx, errNoSettings
		}
	case !op.Admin:
		return ctx, errViewerOnly
	}
	ctx = wake.WithOrigin(ctx, wake.Origin{Actor: wake.UserActor(op.ID), Client: wake.Client{IP: mw.PeerIP(ctx)}})
	return context.WithValue(ctx, operatorKey{}, op), nil
}

// middleware authenticates and authorizes the calls of AdminService. A
// streaming one, of which there is none, is refused.
func (o *Operators) middleware(logger *slog.Logger) []mw.Server {
	roles := mw.Server{Unary: func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		ctx, err := o.authorize(ctx, info.FullMethod)
		if err != nil {
			return nil, err
		}
		return next(ctx, req)
	}}
	return []mw.Server{mw.Authenticate(o.Verifier.Authenticate), mw.Log(logger, mw.LogConfig{}), roles, mw.MapErrors(ToPublic)}
}

// split sends the calls of AdminService through admin, and the others
// through apps.
func split(admin, apps []mw.Server) mw.Server {
	adminUnary, _ := mw.ServerChain(admin...)
	unary, stream := mw.ServerChain(apps...)
	return mw.Server{
		Unary: func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
			chain := unary
			if strings.HasPrefix(info.FullMethod, adminPrefix) {
				chain = adminUnary
			}
			for _, step := range slices.Backward(chain) {
				after := next
				next = func(ctx context.Context, req any) (any, error) { return step(ctx, req, info, after) }
			}
			return next(ctx, req)
		},
		Stream: func(impl any, ss grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) error {
			if strings.HasPrefix(info.FullMethod, adminPrefix) {
				return errNotOperator
			}
			for _, step := range slices.Backward(stream) {
				after := next
				next = func(impl any, ss grpc.ServerStream) error { return step(impl, ss, info, after) }
			}
			return next(impl, ss)
		},
	}
}
