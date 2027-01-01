package rpc

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/luminyra/conf/stored"
	adminv1 "github.com/luminyra/murmur/api/gen/go/murmur/admin/v1"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/application/settings"
	"github.com/luminyra/murmur/internal/domain/feed"
	ward "github.com/luminyra/ward/sdk/go"
)

// The methods of AdminService about the apps, their keys, webhooks and word
// lists. None of them returns a secret, but for CreateAppKey the key that it
// made.

// InUse tells which settings are in use, as *live.Settings does.
type InUse interface {
	InUse(app string) (settings.App, bool)
	WebhookProblem(app string) error
	FilterProblem(app string) error
}

// problem says in English why settings are not in use, without a value of them.
func problem(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, stored.ErrSealed):
		return "The secrets cannot be opened with the keys of [secrets] in murmur's configuration. Enter them again."
	case errors.Is(err, feed.ErrInvalid):
		return "The stored settings are not valid for this version of murmur. Save them again."
	}
	return "The stored settings cannot be read. Save them again."
}

// inUse returns a with the rules that murmur uses in place of those that it
// cannot read, from which an operator goes on who saves it anew. Without any it
// has none.
func (s *Admin) inUse(a settings.App) settings.App {
	if a.Problem != nil {
		if now, ok := s.Live.InUse(a.ID); ok {
			a.Rules = now.Rules
		}
	}
	return a
}

func (s *Admin) view(a settings.App, p ward.AppProfile) *adminv1.App {
	out := &adminv1.App{AppId: a.ID, Name: p.Name, IconUrl: p.IconURL, Enabled: a.Enabled, ReportsEnabled: a.Reports, ReportKinds: a.ReportKinds, Problem: problem(a.Problem)}
	if a.Problem != nil {
		_, inUse := s.Live.InUse(a.ID)
		out.Stopped = !inUse
	}
	return out
}

func (s *Admin) ListApps(ctx context.Context, _ *adminv1.ListAppsRequest) (*adminv1.ListAppsResponse, error) {
	apps, err := s.Settings.Apps(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(apps))
	for i, a := range apps {
		ids[i], apps[i] = a.ID, s.inUse(a)
	}
	profiles := s.Settings.Profiles(ctx, ids...)
	return &adminv1.ListAppsResponse{
		Apps:         each(apps, func(a settings.App) *adminv1.App { return s.view(a, profiles[a.ID]) }),
		ReportedOnly: s.Console.ReportedOnly,
	}, nil
}

func (s *Admin) appSettings(ctx context.Context, a settings.App, err error) (*adminv1.AppSettings, error) {
	if err != nil {
		return nil, err
	}
	a = s.inUse(a)
	out := &adminv1.AppSettings{
		App: s.view(a, s.Settings.Profiles(ctx, a.ID)[a.ID]), Revision: a.Revision, Rules: rulesOf(a.Rules), WardKeyHint: a.WardKeyHint,
		CreateTime: timestamp(a.CreateTime), UpdateTime: timestamp(a.UpdateTime), Highest: highest(s.Settings.MaxSubscriptions),
	}
	if _, err := a.OpenWardKey(s.Settings.Secrets); err != nil {
		out.WardKeyProblem = problem(err)
	}
	return out, nil
}

// highest returns the most that the bounds of an app may be.
func highest(subscriptions int) *adminv1.Bounds {
	all := feed.Bounds{feed.Subscriptions: subscriptions}
	for _, b := range feed.ContentBounds {
		all[b] = b.Most()
	}
	return boundsOf(all)
}

// boundsOf leaves out the bounds that are not there.
func boundsOf(all feed.Bounds) *adminv1.Bounds {
	one := func(b feed.Bound) *int32 {
		n, ok := all[b]
		if !ok {
			return nil
		}
		return new(int32(min(n, math.MaxInt32))) //nolint:gosec // bounded.
	}
	return &adminv1.Bounds{
		PostText: one(feed.PostText), CommentText: one(feed.CommentText), Attachments: one(feed.PostFiles), Tags: one(feed.PostTags),
		Subscriptions: one(feed.Subscriptions),
	}
}

func rulesOf(r settings.Rules) *adminv1.AppRules {
	rate := func(a feeds.Action) *adminv1.Rate {
		return &adminv1.Rate{Max: int32(min(r.Limits[a].Max, math.MaxInt32)), WindowSeconds: int64(r.Limits[a].Window / time.Second)} //nolint:gosec // bounded.
	}
	return &adminv1.AppRules{
		Machines: r.Machines, UserSubscriptions: r.UserSubscriptions, AttachmentPrefix: r.AttachmentPrefix,
		Reactions: each(r.Reactions, func(x feeds.Reaction) *adminv1.ReactionKind {
			return &adminv1.ReactionKind{Name: x.Name, Private: x.Private}
		}),
		ReportsEnabled: r.Reports, ReportKinds: r.ReportKinds,
		Limits: &adminv1.Limits{
			Posts: rate(feeds.Posting), Comments: rate(feeds.Commenting), Reactions: rate(feeds.Reacting),
			Subscriptions: rate(feeds.Subscribing), Reports: rate(feeds.Reporting),
		},
		Bounds: boundsOf(r.Bounds),
	}
}

func (s *Admin) GetApp(ctx context.Context, r *adminv1.GetAppRequest) (*adminv1.AppSettings, error) {
	a, err := s.Settings.App(ctx, r.GetAppId())
	return s.appSettings(ctx, a, err)
}

func (s *Admin) CreateApp(ctx context.Context, r *adminv1.CreateAppRequest) (*adminv1.AppSettings, error) {
	a, err := s.Settings.CreateApp(ctx, settings.CreateApp{App: r.GetAppId()})
	return s.appSettings(ctx, a, err)
}

func (s *Admin) UpdateApp(ctx context.Context, r *adminv1.UpdateAppRequest) (*adminv1.AppSettings, error) {
	x := r.GetRules()
	if x == nil {
		return nil, feed.Invalid("rules", "must be given, all of them: those that are left out are turned off")
	}
	c := settings.UpdateApp{App: r.GetAppId(), Revision: r.GetRevision(), Enabled: r.GetEnabled(),
		Machines: x.GetMachines(), UserSubscriptions: x.GetUserSubscriptions(), AttachmentPrefix: x.GetAttachmentPrefix(),
		Reactions: each(x.GetReactions(), func(k *adminv1.ReactionKind) feeds.Reaction {
			return feeds.Reaction{Name: k.GetName(), Private: k.GetPrivate()}
		}),
		Reports: x.GetReportsEnabled(), ReportKinds: x.GetReportKinds(), Limits: map[feeds.Action]settings.Rate{}, Bounds: feed.Bounds{}}
	l := x.GetLimits()
	for action, rate := range map[feeds.Action]*adminv1.Rate{
		feeds.Posting: l.GetPosts(), feeds.Commenting: l.GetComments(), feeds.Reacting: l.GetReactions(),
		feeds.Subscribing: l.GetSubscriptions(), feeds.Reporting: l.GetReports(),
	} {
		if rate != nil {
			seconds := min(max(rate.GetWindowSeconds(), 0), int64(365*24*time.Hour/time.Second)) // which Validate refuses.
			c.Limits[action] = settings.Rate{Max: int(rate.GetMax()), Window: time.Duration(seconds) * time.Second}
		}
	}
	if b := x.GetBounds(); b != nil {
		for bound, n := range map[feed.Bound]*int32{
			feed.PostText: b.PostText, feed.CommentText: b.CommentText, feed.PostFiles: b.Attachments, feed.PostTags: b.Tags,
			feed.Subscriptions: b.Subscriptions,
		} {
			if n != nil {
				c.Bounds[bound] = int(*n)
			}
		}
	}
	a, err := s.Settings.UpdateApp(ctx, c)
	return s.appSettings(ctx, a, err)
}

func (s *Admin) SetWardKey(ctx context.Context, r *adminv1.SetWardKeyRequest) (*adminv1.AppSettings, error) {
	a, err := s.Settings.SetWardKey(ctx, settings.SetWardKey{App: r.GetAppId(), Key: r.GetKey()})
	return s.appSettings(ctx, a, err)
}

func (s *Admin) DeleteApp(ctx context.Context, r *adminv1.DeleteAppRequest) (*adminv1.DeleteAppResponse, error) {
	return &adminv1.DeleteAppResponse{}, s.Settings.DeleteApp(ctx, r.GetAppId())
}

func keyOf(k settings.Key) *adminv1.AppKey {
	return &adminv1.AppKey{KeyId: k.ID, Name: k.Name, Hint: k.Hint, CreateTime: timestamp(k.CreateTime), CreatedBy: k.CreatedBy}
}

func (s *Admin) ListAppKeys(ctx context.Context, r *adminv1.ListAppKeysRequest) (*adminv1.ListAppKeysResponse, error) {
	keys, err := s.Settings.Keys(ctx, r.GetAppId())
	if err != nil {
		return nil, err
	}
	return &adminv1.ListAppKeysResponse{Keys: each(keys, keyOf)}, nil
}

func (s *Admin) CreateAppKey(ctx context.Context, r *adminv1.CreateAppKeyRequest) (*adminv1.CreateAppKeyResponse, error) {
	k, err := s.Settings.CreateKey(ctx, settings.CreateKey{App: r.GetAppId(), Name: r.GetName()})
	if err != nil {
		return nil, err
	}
	return &adminv1.CreateAppKeyResponse{Key: keyOf(k.Key), Secret: k.Secret}, nil
}

func (s *Admin) RevokeAppKey(ctx context.Context, r *adminv1.RevokeAppKeyRequest) (*adminv1.RevokeAppKeyResponse, error) {
	return &adminv1.RevokeAppKeyResponse{}, s.Settings.RevokeKey(ctx, r.GetAppId(), r.GetKeyId())
}

func (s *Admin) webhook(w settings.Webhook, err error) (*adminv1.WebhookSettings, error) {
	if err != nil {
		return nil, err
	}
	out := &adminv1.WebhookSettings{Enabled: w.Enabled, Revision: w.Revision, Settings: w.Plain, SecretHints: w.Hints, UpdateTime: timestamp(w.UpdateTime)}
	switch _, sealed := w.Secrets(s.Settings.Secrets, w.Binding()); {
	case w.Problem != nil:
		out.Problem = problem(w.Problem)
	case sealed != nil: // also of one that is turned off.
		out.Problem = problem(sealed)
	default:
		out.Problem = problem(s.Live.WebhookProblem(w.App))
	}
	return out, nil
}

func (s *Admin) GetWebhook(ctx context.Context, r *adminv1.GetWebhookRequest) (*adminv1.WebhookSettings, error) {
	return s.webhook(s.Settings.Webhook(ctx, r.GetAppId()))
}

func (s *Admin) SaveWebhook(ctx context.Context, r *adminv1.SaveWebhookRequest) (*adminv1.WebhookSettings, error) {
	return s.webhook(s.Settings.SaveWebhook(ctx, settings.SaveWebhook{
		App: r.GetAppId(), Revision: r.GetRevision(), Enabled: r.GetEnabled(),
		Plain: r.GetSettings(), Secrets: r.GetSecrets(), Keep: r.GetKeepSecrets(),
	}))
}

func (s *Admin) DeleteWebhook(ctx context.Context, r *adminv1.DeleteWebhookRequest) (*adminv1.DeleteWebhookResponse, error) {
	return &adminv1.DeleteWebhookResponse{}, s.Settings.DeleteWebhook(ctx, r.GetAppId())
}

var modes = map[settings.Mode]adminv1.WordListMode{
	settings.Off: adminv1.WordListMode_WORD_LIST_MODE_OFF, settings.Mask: adminv1.WordListMode_WORD_LIST_MODE_MASK,
	settings.Reject: adminv1.WordListMode_WORD_LIST_MODE_REJECT,
}

func (s *Admin) wordList(f settings.Filter, err error) (*adminv1.WordList, error) {
	if err != nil {
		return nil, err
	}
	return &adminv1.WordList{Mode: modes[f.Mode], Words: f.Words, Revision: f.Revision, Problem: problem(s.Live.FilterProblem(f.App)), UpdateTime: timestamp(f.UpdateTime)}, nil
}

func (s *Admin) GetWordList(ctx context.Context, r *adminv1.GetWordListRequest) (*adminv1.WordList, error) {
	return s.wordList(s.Settings.Filter(ctx, r.GetAppId()))
}

func (s *Admin) SaveWordList(ctx context.Context, r *adminv1.SaveWordListRequest) (*adminv1.WordList, error) {
	c := settings.SaveFilter{App: r.GetAppId(), Revision: r.GetRevision(), Words: r.GetWords()}
	for mode, wire := range modes {
		if wire == r.GetMode() {
			c.Mode = mode
		}
	}
	return s.wordList(s.Settings.SaveFilter(ctx, c))
}
