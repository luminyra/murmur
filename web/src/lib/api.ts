import { shareLook } from "@luminyra/console/lib/look";
import { serverURL } from "@luminyra/console/lib/server";
import { SessionOver, type WardProvider } from "@luminyra/console/lib/ward";
import type { Connection } from "@luminyra/console/embed";

import { problem, told } from "./problem";
import { i18n } from "./text";
import { ward } from "./ward";

// ApiError is a refusal of murmur's: its HTTP status, its reason, such as
// MURMUR_CASE_SETTLED, and what the console says of it; detail is murmur's own
// words, in English. Of something that was entered, field is which it is, and
// line or word what is wrong in a text.
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly detail = "",
    readonly field = "",
    readonly line = 0,
    readonly word = "",
  ) {
    super(message);
  }
}

// ConsoleConfig is config.json, beside index.html: the ward to sign in at,
// the console's app there, and where murmur's API is. A server is
// resolved against the console's own address, so "/" is its own origin, as
// behind one reverse proxy.
export interface ConsoleConfig extends WardProvider {
  server: string;
}

let settings: ConsoleConfig = { issuer: "", client_id: "", server: "" };
let bearer = ward.bearer;

// settled is the configuration in force.
export const settled = () => settings;

// connect takes the place of config.json and of signing in at ward, in a page
// that this console is embedded in.
export function connect(to: Connection) {
  settings = { ...to.ward, server: to.server };
  bearer = to.bearer;
}

export async function config(): Promise<ConsoleConfig> {
  const res = await fetch(new URL("config.json", document.baseURI), { cache: "no-store" });
  // A host that answers every path with index.html, as single-page hosts
  // and the dev server do, has no config.json either.
  const json = res.headers.get("content-type")?.includes("json") ?? false;
  if (!res.ok && res.status !== 404) throw new ApiError(res.status, "", res.statusText);
  const cfg: Partial<ConsoleConfig & { look_domain: string }> = res.ok && json ? await res.json() : {};
  shareLook(cfg.look_domain);
  if (!cfg.issuer || !cfg.client_id || !cfg.server) throw new Error(i18n.t("login.unconfigured"));
  settings = { issuer: cfg.issuer, client_id: cfg.client_id, server: serverURL(cfg.server, window.location.href).href };
  return settings;
}

export type Query = Record<string, string | number | undefined>;

// request calls murmur's AdminService as the signed-in operator.
async function request<T>(method: string, path: string, { body, query }: { body?: unknown; query?: Query } = {}): Promise<T> {
  let token: string;
  try {
    token = await bearer();
  } catch (e) {
    throw e instanceof SessionOver ? new ApiError(401, "", e.message) : e;
  }
  const url = new URL(`v1/admin/${path}`, settings.server);
  for (const [k, v] of Object.entries(query ?? {})) if (v !== undefined && v !== "") url.searchParams.set(k, String(v));
  const headers: Record<string, string> = { Authorization: `Bearer ${token}` };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const res = await reach(url, { method, headers, credentials: "omit", body: body === undefined ? undefined : JSON.stringify(body) });
  const text = await res.text();
  if (!res.ok) throw refusal(res.status, text || res.statusText);
  return (text ? JSON.parse(text) : {}) as T;
}

// reach fetches from murmur. Browsers say only that they failed to, each in
// words of its own; the console says it in its language. The error has no
// status, as whether murmur got the request is not known.
async function reach(url: URL, init: RequestInit): Promise<Response> {
  try {
    return await fetch(url, init);
  } catch (e) {
    throw new Error(i18n.t("errors.unreachable"), { cause: e });
  }
}

// refusal words an error in the console's language, by its reason or else by
// its status, and keeps murmur's words, which are in English and may tell more.
function refusal(status: number, text: string): ApiError {
  const { message, reason } = problem(text);
  const detail = message || String(status);
  const entered = reason === "MURMUR_INVALID_ARGUMENT" || reason === "MURMUR_INTERNAL_ADDRESS" ? told(detail) : undefined;
  if (entered?.key) return new ApiError(status, reason, i18n.t(`invalid.${entered.key}`, { line: entered.line, word: entered.word }), detail, entered.field, entered.line, entered.word);
  const known = reason && i18n.exists(`errors.${reason}`) ? `errors.${reason}` : i18n.language?.startsWith("zh") ? (status >= 500 ? "errors.server" : status === 429 ? "errors.busy" : "errors.request") : "";
  return new ApiError(status, reason, known ? i18n.t(known as "errors.MURMUR_NOT_FOUND") : detail, detail);
}

export const api = {
  get: <T>(path: string, query?: Query) => request<T>("GET", path, { query }),
  post: <T>(path: string, body: unknown = {}) => request<T>("POST", path, { body }),
  put: <T>(path: string, body: unknown) => request<T>("PUT", path, { body }),
  del: (path: string) => request<unknown>("DELETE", path),
};

const enc = encodeURIComponent;

// pathOf is a path of an app, each part written for an address; verb is what
// to do with the last of them, such as takeDown.
export const pathOf = (app: string, parts: string[], verb = "") => ["apps", app, ...parts].map(enc).join("/") + (verb && `:${verb}`);

// me is who signed in, what they may do, and the apps that murmur serves,
// which every page needs to name what it shows.
export async function me(): Promise<Me> {
  const [who, { apps, reportedOnly }] = await Promise.all([api.get<Operator>("operator"), api.get<{ apps: App[]; reportedOnly: boolean }>("apps")]);
  return { id: who.userId, name: who.name, admin: who.admin, settings: who.settings, apps, reportedOnly };
}

export interface Me {
  id: string;
  name: string;
  // They may take down and settle, and open what is not for everyone.
  admin: boolean;
  // They may change the settings of apps. Neither includes the other.
  settings: boolean;
  apps: App[];
  // Operators read the text of what was reported alone.
  reportedOnly: boolean;
}

// --- shapes of murmur's AdminService, as api/proto defines them; its JSON
// leaves nothing out, and has 64-bit numbers as strings ---

export interface Operator {
  userId: string;
  name: string;
  admin: boolean;
  settings: boolean;
}

export interface App {
  appId: string;
  name: string;
  reportsEnabled: boolean;
  reportKinds: string[];
  iconUrl: string;
  // One that is turned off refuses its backends and users, and can be read.
  enabled: boolean;
  // problem says in English why the stored settings are not in use, and stopped
  // that the app is not served because of it.
  problem: string;
  stopped: boolean;
}

// AppSettings is how murmur serves an app. A save gives back the revision that
// was read, and all of the rules: what is left out is turned off.
export interface AppSettings {
  app: App;
  revision: string;
  rules: AppRules;
  wardKeyHint: string;
  wardKeyProblem: string;
  createTime: string | null;
  updateTime: string | null;
}

export interface AppRules {
  machines: boolean;
  userSubscriptions: boolean;
  attachmentPrefix: string;
  reactions: ReactionKind[];
  reportsEnabled: boolean;
  reportKinds: string[];
  limits: Limits;
}

export interface ReactionKind {
  name: string;
  private: boolean;
}

export type Limits = Record<"posts" | "comments" | "reactions" | "subscriptions" | "reports", Rate>;

// Rate is how much one user may do in a while; a max of 0 is no limit.
export interface Rate {
  max: number;
  windowSeconds: string;
}

export interface AppKey {
  keyId: string;
  name: string;
  hint: string;
  createTime: string;
  createdBy: string;
}

// WebhookSettings is where the events of an app go. One that is not set up has
// the revision 0. Of its secrets there are only hints.
export interface WebhookSettings {
  enabled: boolean;
  revision: string;
  settings: Record<string, string>;
  secretHints: Record<string, string>;
  problem: string;
  updateTime: string | null;
}

export type WordListMode = "WORD_LIST_MODE_OFF" | "WORD_LIST_MODE_MASK" | "WORD_LIST_MODE_REJECT";

export interface WordList {
  mode: WordListMode;
  words: string;
  revision: string;
  problem: string;
  updateTime: string | null;
}

export type Subject = "SUBJECT_POST" | "SUBJECT_COMMENT";
export type State = "STATE_LIVE" | "STATE_DELETED" | "STATE_TAKEN_DOWN";
export type Withheld = "WITHHELD_UNSPECIFIED" | "WITHHELD_UNTIL_OPENED" | "WITHHELD_NOT_REPORTED" | "WITHHELD_DELETED" | "WITHHELD_NEEDS_ADMIN";
export type Actor = "ACTOR_UNSPECIFIED" | "ACTOR_AUTHOR" | "ACTOR_POST_AUTHOR" | "ACTOR_BACKEND" | "ACTOR_OPERATOR" | "ACTOR_USER_DELETED";
export type Visibility = "VISIBILITY_EVERYONE" | "VISIBILITY_AUDIENCES" | "VISIBILITY_AUTHOR";
export type Resolution = "RESOLUTION_UNSPECIFIED" | "RESOLUTION_DISMISSED" | "RESOLUTION_TAKEN_DOWN";

export interface Deletion {
  time: string;
  actor: Actor;
  reason: string;
}

export interface Overview {
  days: DayCount[];
  openCaseCount: string;
  openReportCount: string;
  takedowns: Takedown[];
}

export interface DayCount {
  date: string;
  postCount: string;
  commentCount: string;
}

export interface Takedown {
  subject: Subject;
  postId: string;
  commentId: string;
  author: string;
  reason: string;
  time: string;
  actor: Actor;
  actorId: string;
}

export interface PostContent {
  text: string;
  attachments: { key: string; contentType: string }[];
  tags: string[];
  place: string;
  refs: { kind: string; id: string; title: string }[];
  attributes: Record<string, string>;
  visibility: Visibility;
  audiences: string[];
}

export interface Post {
  id: string;
  author: string;
  content: PostContent;
  withheld: Withheld;
  textCut: boolean;
  reactions: { reaction: string; count: string; mine: boolean }[];
  commentCount: string;
  createTime: string;
  byBackend: boolean;
  state: State;
  deletion: Deletion | null;
  openCaseId: string;
  openReportCount: string;
}

export interface Comment {
  id: string;
  postId: string;
  postAuthor: string;
  author: string;
  text: string;
  withheld: Withheld;
  textCut: boolean;
  replyTo: string;
  replyToAuthor: string;
  replyCount: string;
  createTime: string;
  byBackend: boolean;
  visibility: Visibility;
  audiences: string[];
  state: State;
  deletion: Deletion | null;
  openCaseId: string;
  openReportCount: string;
}

export interface Case {
  id: string;
  subject: Subject;
  postId: string;
  commentId: string;
  author: string;
  content: PostContent;
  withheld: Withheld;
  textCut: boolean;
  subjectCreateTime: string;
  subjectState: State;
  reportCount: string;
  kinds: { kind: string; count: string }[];
  firstReportTime: string;
  lastReportTime: string;
  settlement: Settlement | null;
}

export interface Settlement {
  resolution: Resolution;
  time: string;
  actor: Actor;
  actorId: string;
  reason: string;
}

export interface Report {
  id: string;
  caseId: string;
  reporter: string;
  kind: string;
  note: string;
  createTime: string;
  subject: Subject;
  postId: string;
  commentId: string;
  author: string;
  resolution: Resolution;
  noteWithheld: Withheld;
}

export interface UserActivity {
  userId: string;
  deleteTime: string | null;
  postCount: string;
  commentCount: string;
  takenDownPostCount: string;
  takenDownCommentCount: string;
  reportCount: string;
  openCaseCount: string;
  settledCaseCount: string;
  subscriberCount: string;
  subscriptionCount: string;
  posts: Post[];
  comments: Comment[];
  reports: Report[];
  cases: Case[];
}

export interface AuditEvent {
  id: string;
  appId: string;
  time: string;
  actorKind: string;
  actorId: string;
  action: string;
  resourceType: string;
  resourceId: string;
  outcome: string;
  reason: string;
  attributes: Record<string, string>;
  clientIp: string;
}
