// Package mcp serves the API of murmur's console as the tools of an MCP
// server, for an AI that an operator signed in. A tool is a method of
// murmur.admin.v1.AdminService: a call goes through the HTTP gateway with the
// operator's own token, as one of the console does.
package mcp

import (
	_ "embed"
	"log/slog"
	"maps"
	"net/http"

	"github.com/luminyra/dock"
	"github.com/luminyra/dock/httptools"
	"github.com/luminyra/dock/prototools"
	adminv1 "github.com/luminyra/murmur/api/gen/go/murmur/admin/v1"
)

// Path is where the console's MCP endpoint is.
const Path = "/console/mcp"

// comments has the comments of murmur's .proto files. scripts/generate.sh
// writes it.
//
//go:embed comments.binpb
var comments []byte

const instructions = `murmur has the feeds of apps: posts, comments, reactions and subscriptions of their users, and what they report. ` +
	`list_apps has the app IDs. list_cases has the reports that wait for a decision, and list_appeals the appeals. ` +
	`Reading needs any role of murmur's console. Taking down, settling and opening what is not for everyone need an admin role, and settings a settings role; neither includes the other. ` +
	`Lists leave out the text of what is not for everyone, and withheld says why. An admin who opens such a thing by itself reads it, and the audit log records that, so open only what is needed. ` +
	`Changes take effect at once and are recorded under the operator.`

// What arguments and answers mean that many tools have.
const (
	appID     = "The app's ID at ward, from list_apps."
	postID    = "The post's ID, from list_posts."
	commentID = "The comment's ID, from list_comments or list_post_comments."
	caseID    = "The case's ID, from list_cases."
	appealID  = "The appeal's ID, from list_appeals."
	changed   = " When somebody changed it since, it fails with MURMUR_SETTINGS_CHANGED: read it again."
	recorded  = " When it is not for everyone, an admin's call reads it and is recorded in the audit log, and a viewer gets no text."
)

// service says of each method what its .proto file does not.
func service() prototools.Service {
	write, destroy := httptools.Write(), httptools.Destroy()
	s := prototools.Service{
		Descriptor: adminv1.File_murmur_admin_v1_admin_proto.Services().ByName("AdminService"),
		Comments:   comments,
		Methods: map[string]prototools.Method{
			"GetOperator": {Description: "Returns who is calling, and whether they may take down and settle (admin), and change settings (settings)."},

			"GetApp": {Description: "Returns an app's settings: whether it is on, its rules, limits and bounds, how high each bound may be, and the revision that update_app takes. Of its key at ward it tells only how it ends."},
			"CreateApp": {
				Annotations: write, Required: []string{"appId"},
				Description: "Adds an app of ward to those that murmur serves, once ward says that it has it. It starts turned on, without reactions, reports, a word list and a webhook, and with the default limits. Needs a settings role.",
				Fields:      map[string]string{"appId": "The app's ID at ward."},
			},
			"UpdateApp": {
				Annotations: write, Required: []string{"revision", "enabled", "rules"},
				Description: "Replaces all settings of an app at once, which hold within about a second. Read them with get_app, change what should change and give all of them back: of the rules, what is left out is turned off, and a limit or a bound gets its default. With enabled false the app's backends and users are refused, and its webhook gets nothing, not even later; what there is of it stays. Needs a settings role.",
				Fields:      map[string]string{"revision": "The revision that get_app returned." + changed},
			},
			"SetWardKey": {
				Annotations: write, Required: []string{"key"},
				Description: `Sets the app's secret key at ward, with which the command "murmur user delete" asks who was deleted, or removes it. ward is asked first whether it is one of the app's. Needs a settings role.`,
			},
			"DeleteApp": {
				Annotations: destroy,
				Description: "Deletes an app from murmur with its keys, webhook and word list, for good. Only one that has never been used can be deleted: any other fails with MURMUR_APP_IN_USE, and can be turned off with update_app. The app at ward stays. Needs a settings role.",
			},

			"CreateAppKey": {
				Annotations: write, Required: []string{"name"},
				Description: "Makes a key for the app's backends. The answer has the key itself in secret, this once: nobody can read it again. Needs a settings role.",
			},
			"RevokeAppKey": {
				Annotations: destroy,
				Description: "Deletes a key for good. Backends that use it are refused within about a second. Needs a settings role.",
				Fields:      map[string]string{"keyId": "The key's ID, from list_app_keys."},
			},

			"SaveWebhook": {
				Annotations: write, Required: []string{"revision", "enabled", "keepSecrets"},
				Description: "Sets up the webhook of an app or replaces all its settings. Read them with get_webhook and give back what should stay: a secret that is neither in secrets nor in keepSecrets is dropped. An address in an internal network fails with MURMUR_INTERNAL_ADDRESS, unless the configuration allows it. Needs a settings role.",
				Fields: map[string]string{
					"revision":    "The revision that get_webhook returned, 0 for one that is not set up." + changed,
					"settings":    "events: the events that it gets, such as \"post.created, comment.*\". All when it is left out. The types are post.created, post.deleted, comment.created, comment.deleted, reaction.added, report.created and report.settled.",
					"secrets":     "The secrets that are new: url, the https address; secret, whsec_ and the key that signs; previous_secret, which signs too while the receiver moves to a new one.",
					"keepSecrets": "The names of the secrets that stay as they are, from secretHints of get_webhook; any other is dropped.",
				},
			},
			"DeleteWebhook": {
				Annotations: destroy,
				Description: "Deletes the webhook of an app with its secrets, for good. What waits to be sent to it is dropped. To stop it for a while, use save_webhook with enabled false. Needs a settings role.",
			},

			"SaveWordList": {
				Annotations: write, Required: []string{"revision", "mode", "words"},
				Description: "Replaces the whole list of words that the app's texts are checked against, and what happens to a text that has one. Read it with get_word_list first: a word that is left out is no longer checked. It holds for texts posted from then on. Needs a settings role.",
				Fields: map[string]string{
					"revision": "The revision that get_word_list returned, 0 when none was ever saved." + changed,
					"mode":     "What happens to a text that has one of the words.",
					"words":    "All words, one to a line, at most 1 MiB.",
				},
			},

			"ListPosts": {
				Description: "Lists the posts of an app in one state, the newest first, with the start of the text of what is for everyone. A page may be short or empty and still have a next one.",
				Fields:      map[string]string{"author": "Only posts of this user, by their ID at ward.", "state": "Only posts in this state."},
			},
			"GetPost":          {Description: "Opens a post with its whole text, audience, reactions and open case." + recorded, Fields: map[string]string{"id": postID}},
			"ListPostComments": {Description: "Opens a page of the comments of a post, the oldest first. When the post is not for everyone, each page that an admin reads is recorded in the audit log, and a viewer gets no texts.", Fields: map[string]string{"postId": postID}},
			"TakeDownPost": {
				Annotations: destroy, Required: []string{"reason"},
				Description: "Deletes a post with its comments, for good: nothing brings it back. It settles the open case of the post. In an app that takes reports, the author can read the reason and appeal. Needs an admin role.",
				Fields:      map[string]string{"id": postID, "reason": "Why: 1 to 500 characters, which the app's backend gets and its author may read."},
			},
			"ListComments": {
				Description: "Lists the comments of an app in one state, the newest first, with the start of the text of those on posts for everyone. A page may be short or empty and still have a next one.",
				Fields:      map[string]string{"author": "Only comments of this user, by their ID at ward.", "state": "Only comments in this state."},
			},
			"GetComment": {Description: "Opens a comment with its whole text." + recorded, Fields: map[string]string{"id": commentID}},
			"TakeDownComment": {
				Annotations: destroy, Required: []string{"reason"},
				Description: "Deletes a comment for good: nothing brings it back. It settles the open case of the comment. In an app that takes reports, the author can read the reason and appeal. Needs an admin role.",
				Fields:      map[string]string{"id": commentID, "reason": "Why: 1 to 500 characters, which the app's backend gets and its author may read."},
			},

			"ListCases": {
				Description: "Lists the cases of an app that are open, or the settled ones: each is a post or a comment with everything that users reported about it.",
				Fields: map[string]string{
					"settled": "The settled ones, in place of the open ones.",
					"author":  "Only cases about posts and comments of this user, by their ID at ward.",
				},
			},
			"GetCase":         {Description: "Opens a case: a copy of what was reported as it was then, its state now, the kinds of report and the author's record." + recorded, Fields: map[string]string{"id": caseID}},
			"ListCaseReports": {Fields: map[string]string{"caseId": caseID}},
			"SettleCase": {
				Annotations: destroy, Required: []string{"resolution"},
				Description: "Decides an open case and closes all its reports, for good: RESOLUTION_DISMISSED does nothing about what was reported, and RESOLUTION_TAKEN_DOWN deletes it, as take_down_post does. Settling again another way fails with MURMUR_CASE_SETTLED. Needs an admin role.",
				Fields:      map[string]string{"id": caseID, "reason": "Why: at most 500 characters, and at least 1 to take down, which the author may then read."},
			},

			"ListAppeals": {Description: "Lists the appeals of authors against takedowns that wait for an answer, or the settled ones, the latest first."},
			"GetAppeal":   {Description: "Opens an appeal, with a copy of what was taken down, the reason and what the author says." + recorded, Fields: map[string]string{"id": appealID}},
			"SettleAppeal": {
				Annotations: write, Required: []string{"granted", "reply"},
				Description: "Answers an appeal for good; its author reads the reply. It brings nothing back: when it is granted, the author may post again. Settling it again the other way fails with MURMUR_APPEAL_SETTLED. Needs an admin role.",
				Fields:      map[string]string{"id": appealID, "granted": "Whether the author is right."},
			},

			"GetUserActivity": {
				Description: "Returns what one user did in an app: counts, and the latest posts, comments and takedowns. It is empty for somebody of whom murmur never heard.",
				Fields:      map[string]string{"userId": "The user's ID at ward."},
			},
			"ListUserReports": {
				Description: "Lists the reports that a user made, the newest first. Those against them are in list_cases with them as the author. Notes about what is not for everyone are for admins alone, and reading a page with one is recorded in the audit log.",
				Fields:      map[string]string{"userId": "The user's ID at ward."},
			},

			"ListAuditEvents": {
				Description: "Lists what operators and the apps' backends did, the newest first: what was taken down, settled and opened, and changes of settings. It never has what anyone wrote.",
				Fields: map[string]string{
					"action":     "Only this action: post.delete, comment.delete, case.settle, post.read, post.read_comments, comment.read, case.read, case.read_reports, user.read_reports, appeal.read, appeal.settle, app.create, app.update, app.ward_key, app.delete, key.create, key.revoke, webhook.save, webhook.delete or filter.save.",
					"resourceId": "Only what is about this post, comment, case, user or app, by its ID.",
				},
			},
		},
	}
	describe(s, "appId", appID)
	return s
}

// describe says what an argument is that many methods of s have, where a
// method does not say it itself.
func describe(s prototools.Service, arg, text string) {
	for i := range s.Descriptor.Methods().Len() {
		d := s.Descriptor.Methods().Get(i)
		if d.Input().Fields().ByJSONName(arg) == nil {
			continue
		}
		m := s.Methods[string(d.Name())]
		fields := map[string]string{arg: text}
		maps.Copy(fields, m.Fields)
		m.Fields = fields
		s.Methods[string(d.Name())] = m
	}
}

// New returns the endpoint. gateway serves AdminService over HTTP/JSON, and
// authenticate lets through those who signed in to the console's app.
func New(gateway http.Handler, authenticate func(http.Handler) http.Handler, version string, logger *slog.Logger) (http.Handler, error) {
	tools, err := service().Tools()
	if err != nil {
		return nil, err
	}
	return httptools.New(httptools.Config{
		Handler: gateway, Tools: tools, Authenticate: authenticate,
		Server: dock.Options{Name: "murmur", Version: version, Instructions: instructions, Logger: logger},
	})
}
