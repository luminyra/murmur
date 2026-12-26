import type { IncomingMessage, ServerResponse } from "node:http";
import type { Connect, Plugin } from "vite";

import type { Actor, App, AppKey, AppRules, AppSettings, AuditEvent, Case, Comment, DayCount, Deletion, Operator, Overview, Post, PostContent, Report, Resolution, State, Subject, Takedown, UserActivity, Visibility, WebhookSettings, Withheld, WordList } from "../src/lib/api.ts";

// mock answers as murmur's AdminService does, with made-up data, for looking at
// the console without a murmur or a ward. What is opened, taken down, settled
// and set counts until it stops. The cookie "look" shows the console's other
// states: empty, error, slow, denied, viewer, who may only read, moderator, who
// may not change settings, setter, who may change nothing else, reported, a
// murmur that shows the text of reported things alone, flaky, one that refuses
// every change, off, one where the first app is turned off and the settings
// of the second cannot be used, broken, one that goes on with the settings from
// before, or none, one without an app. Each state has settings of its own, and
// so has any other word: it is the usual state, for a test that changes them.

const day = 24;
const start = Date.now();
const at = (hours: number) => new Date(start - hours * 3_600_000).toISOString();

// ward's word on its apps: the first has an icon, and that of the second
// cannot be had.
const shop = "01a2a202-8d43-7a49-bd6d-8588e016ad4d";
const notes = "01a2a202-8d51-76f5-a2d8-edf9261bb394";
const wardApps = (url: URL) => ({ apps: [{ app_id: shop, name: "山隅书店" }, { app_id: notes, name: "Fieldnotes" }].filter((a) => url.searchParams.getAll("app_id").includes(a.app_id)).map((a) => ({ ...a, icon_url: `${url.origin}/oauth2/apps/${a.app_id}/icon/look/128.png` })) });
const wardIcon = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" fill="#0f766e"/><path d="M12 20l18 5v24l-18-5zM52 20l-18 5v24l18-5z" fill="#fff"/></svg>';

const apps: App[] = [
  { appId: shop, name: "山隅书店", iconUrl: "", reportsEnabled: true, reportKinds: ["spam", "abuse", "spoiler", "privacy", "other"], enabled: true, problem: "", stopped: false },
  { appId: notes, name: "Fieldnotes", iconUrl: "", reportsEnabled: false, reportKinds: [], enabled: true, problem: "", stopped: false },
];

// The people of bridge's made-up ward come first, and all are the same at every
// start.
const uid = (n: number) => `01a2a202-8db2-72e1-b280-${(0x2527dc3780 + n * 7919).toString(16).padStart(12, "0")}`;
const [yan, marguerite, , night, seller, sharp, tea, moss, atlas, rain, lamp, fern] = Array.from({ length: 12 }, (_, i) => uid(i));
const crowd = Array.from({ length: 24 }, (_, i) => uid(20 + i));
const me: Operator = { userId: uid(90), name: "林夏", admin: true, settings: true };
const colleague = uid(91);

let seed = 11;
const random = () => ((seed = (seed * 16807) % 2147483647) - 1) / 2147483646;
const pick = <T>(xs: readonly T[]): T => xs[Math.floor(random() * xs.length)];
const letters = "abcdefghijklmnopqrstuvwxyz234567";
const newID = (prefix: string) => `${prefix}_${Array.from({ length: 26 }, () => pick([...letters])).join("")}`;
// fixed is the ID of what the tests and links look for.
const fixed = (prefix: string, name: string) => `${prefix}_${name.padEnd(26, "2")}`;

interface Thing {
  app: string;
  // reported says that there is a case about it, open or settled.
  reported?: boolean;
}
interface StoredPost extends Thing {
  id: string;
  author: string;
  content: PostContent;
  time: string;
  backend?: boolean;
  likes: number;
  wants: number;
  deletion?: Deletion;
}
interface StoredComment extends Thing {
  id: string;
  post: StoredPost;
  author: string;
  text: string;
  time: string;
  replyTo?: StoredComment;
  deletion?: Deletion;
}
interface StoredReport {
  id: string;
  reporter: string;
  kind: string;
  note: string;
  time: string;
}
interface StoredCase {
  id: string;
  app: string;
  post: StoredPost;
  comment?: StoredComment;
  // content is the copy of the first report.
  content: PostContent;
  reports: StoredReport[];
  settlement?: Case["settlement"];
}

const posts: StoredPost[] = [];
const comments: StoredComment[] = [];
const cases: StoredCase[] = [];
const audit: AuditEvent[] = [];

const content = (text: string, more: Partial<PostContent> = {}): PostContent => ({ text, attachments: [], tags: [], place: "", refs: [], attributes: {}, visibility: "VISIBILITY_EVERYONE", audiences: [], ...more });
const some = (...audiences: string[]) => ({ visibility: "VISIBILITY_AUDIENCES" as Visibility, audiences });
const own = { visibility: "VISIBILITY_AUTHOR" as Visibility };
const photo = (author: string, name: string) => ({ key: `${author}/${name}.webp`, contentType: "image/webp" });
const post = (author: string, hours: number, c: PostContent, more: Partial<StoredPost> = {}): StoredPost => {
  const p = { id: newID("pst"), app: shop, author, content: c, time: at(hours), likes: Math.floor(random() * 40), wants: Math.floor(random() * 12), ...more };
  posts.push(p);
  return p;
};
const comment = (p: StoredPost, author: string, hours: number, text: string, more: Partial<StoredComment> = {}): StoredComment => {
  const c = { id: newID("cmt"), app: p.app, post: p, author, text, time: at(hours), ...more };
  comments.push(c);
  return c;
};
const report = (subject: { post: StoredPost; comment?: StoredComment }, reports: [reporter: string, kind: string, hours: number, note?: string][], more: Partial<StoredCase> = {}): StoredCase => {
  const { post: p, comment: c } = subject;
  (c ?? p).reported = true;
  const x: StoredCase = { id: newID("cas"), app: p.app, post: p, comment: c, content: c ? content(c.text, { visibility: p.content.visibility, audiences: p.content.audiences }) : p.content, reports: reports.map(([reporter, kind, hours, note = ""]) => ({ id: newID("rpt"), reporter, kind, note, time: at(hours) })), ...more };
  cases.push(x);
  return x;
};
const by = (actor: Actor, hours: number, reason = ""): Deletion => ({ actor, time: at(hours), reason });

// --- the bookshop's community ---

const lakes = post(marguerite, 5, content("今天在店里二楼靠窗的位置坐了一下午，读完了《长日将尽》最后三章。合上书的时候外面正好开始下雪，有点舍不得走。\n\n店员还帮我续了两次茶，谢谢你们。", { attachments: [photo(marguerite, "window-seat"), photo(marguerite, "snow")], tags: ["读书笔记", "长日将尽"], place: "山隅书店 · 二楼", refs: [{ kind: "book", id: "9787532776771", title: "长日将尽" }], attributes: { edition: "2018 年版", progress: "读完" } }), { id: fixed("pst", "window"), likes: 86, wants: 31 });
const first = comment(lakes, tea, 4.6, "那个位置要很早去才抢得到！");
comment(lakes, marguerite, 4.4, "我十点就到了，哈哈。", { replyTo: first });
comment(lakes, night, 3.8, "最后码头那一段，我读了三遍。");
const rude = comment(lakes, sharp, 3.1, "看个书还要拍照发出来，真能装。你们这种人根本没读懂吧，别丢人了。", { id: fixed("cmt", "rude") });
comment(lakes, lamp, 2.7, "楼上没必要这样说话。", { replyTo: rude });
comment(lakes, yan, 1.2, "下雪天读石黑一雄，太合适了。");

const advert = post(seller, 9, content("【内部渠道】全套考研资料、名校笔记、电子书打包 9.9 元，十万册随便挑！加微信 zl-88213 秒发，先到先得，三天后涨价！！！", { attachments: [photo(seller, "ad-1"), photo(seller, "ad-2"), photo(seller, "ad-3")], tags: ["考研", "电子书", "福利"] }), { id: fixed("pst", "advert"), likes: 1, wants: 0 });
comment(advert, crowd[3], 8.2, "又来了，昨天不是刚发过？");

const farewell = post(yan, 20, content("这周的共读到此结束啦。下个月读《秋园》，想参加的朋友在下面留言，我来拉名单。", { tags: ["共读", "秋园"], refs: [{ kind: "book", id: "9787559641588", title: "秋园" }, { kind: "event", id: "club-2027-01", title: "一月共读会" }] }), { likes: 42, wants: 27 });
for (const [i, text] of ["报名！", "算我一个，上次就没赶上。", "可以只旁听吗？", "一月我在外地，能线上参加吗？"].entries()) comment(farewell, crowd[i], 19 - i * 1.7, text);

const clubPost = post(atlas, 31, content("群里的各位，周六聚会改到下午三点，地址还是我家：梧桐路 18 号 402，电话 138 0013 8009。别外传哈。", some("club:winter-reading")), { id: fixed("pst", "club"), likes: 6 });
const leak = comment(clubPost, sharp, 29, "行，那我把地址发给老陈他们，人多热闹。", { id: fixed("cmt", "leak") });
comment(clubPost, atlas, 28.5, "先别发，我家坐不下。", { replyTo: leak });
comment(clubPost, tea, 27, "我带点心过去。");
post(yan, 44, content("最近状态不太好，先不更新了。给自己记一笔：书桌左边那摞，一月前要读完。", own), { likes: 0, wants: 0 });
post(yan, 70, content("给老朋友们看看新买的书架，终于装得下了。", { ...some("friends:zhouyanqiu"), attachments: [photo(yan, "shelf")] }), { likes: 9 });
const spoiler = post(rain, 52, content("《无人生还》看完了！！我直接说结局：凶手其实就是那位已经死了的法官，前面那场是装死。", { tags: ["推理"], refs: [{ kind: "book", id: "9787513322332", title: "无人生还" }] }), { likes: 3 });
comment(spoiler, fern, 51, "……我刚看到第八章。");
const rant = post(sharp, 97, content("今天的分享会就是浪费时间，主讲人连书都没读完就敢上台。建议店里下次先考考他。", { place: "山隅书店 · 一楼" }), { likes: 11 });
const removed = post(seller, 60, content("加微信领取 30G 听书资源，免费送，转发三个群即可。"), { deletion: by("ACTOR_AUTHOR", 47) });
post("official", 26, content("【店员推荐】十二月的五本书：《秋园》《鱼翅与花椒》《云游》《夜航西飞》《一个人的朝圣》。到店出示这条动态，可享九折。", { attachments: [photo("official", "december")], tags: ["店员推荐"] }), { backend: true, likes: 133, wants: 58 });
post(moss, 14, content("", { attachments: [photo(moss, "cat-1"), photo(moss, "cat-2")] }), { likes: 77 });
post(night, 33, content(`整理了今年读过的四十本书，挑几本说说。\n\n一月读《云游》，在飞机上读的，和书名很配。书里那些关于身体和旅行的片段，单看有点散，连起来却像一张地图。\n\n三月读《鱼翅与花椒》，读得一直饿。作者写她在成都学厨，写第一次吃兔头，写菜市场里的吆喝，全是热气。\n\n六月读《夜航西飞》，句子干净得像刚下过雨。我抄了十几页笔记，最喜欢她写离开非洲那天早上的一段。\n\n九月读《一个人的朝圣》，本来以为是鸡汤，结果在地铁上哭了。\n\n十一月重读《长日将尽》，比二十岁时读懂了更多。年轻时只看到压抑，现在看到的是一个人怎样骗自己骗了一辈子。\n\n明年想读慢一点，二十本就好。`, { tags: ["年度总结", "书单"] }), { likes: 210, wants: 96 });

const books = ["秋园", "云游", "夜航西飞", "鱼翅与花椒", "一个人的朝圣", "长日将尽", "看不见的城市", "雪国", "边城", "呼兰河传", "瓦尔登湖", "人间草木"];
const phrases: ((b: string) => string)[] = [
  (b) => `刚读完《${b}》，合上书愣了好一会儿。有没有人想一起聊聊？`,
  (b) => `《${b}》我读到一半有点读不下去，要坚持吗？`,
  (b) => `在旧书区淘到一本《${b}》，扉页上还有前主人写的日期。`,
  (b) => `求推荐和《${b}》差不多气质的书。`,
  (b) => `《${b}》里有一段写得真好，抄在本子上了。`,
  (b) => `地铁上读《${b}》，坐过了两站。`,
  (b) => `送朋友生日礼物，《${b}》合适吗？`,
  (b) => `想出一本九成新的《${b}》，可以换别的书。`,
  (b) => `重读《${b}》，和第一次读的感受完全不一样。`,
  (b) => `《${b}》的新版封面好看，就是字有点小。`,
  (b) => `今晚的阅读打卡：《${b}》，四十页。`,
];
const answers = ["同感。", "谢谢推荐，加进书单了。", "这本我也喜欢！", "店里还有货吗？", "写得真好。", "可以的，翻过中间就顺了。", "我读的是旧版，翻译不太一样。", "哈哈哈我也是。", "求借！", "记下了，周末去找。"];
const mixed = phrases.flatMap((f) => books.map((b) => f(b))).sort(() => random() - 0.5);
mixed.forEach((text, i) => {
  // More is written at the weekend, and by some more than by others.
  const hours = 24 + (i / mixed.length) * 28.5 * day + random() * 6;
  const weekend = [0, 6].includes(new Date(start - hours * 3_600_000).getUTCDay());
  if (!weekend && random() < 0.35) return;
  const author = random() < 0.35 ? pick([yan, marguerite, night, tea, moss, fern]) : pick(crowd);
  const p = post(author, hours, content(text, { ...(random() < 0.2 ? some(pick(["club:winter-reading", "friends:tea", "club:poetry"])) : {}), ...(random() < 0.25 ? { attachments: [photo(author, `p${i}`)] } : {}) }));
  for (let n = Math.floor(random() * (weekend ? 5 : 3)); n > 0; n--) comment(p, random() < 0.3 ? pick([yan, tea, lamp, night]) : pick(crowd), Math.max(0.5, hours - random() * 20), pick(answers));
  if (random() < 0.05) p.deletion = by("ACTOR_AUTHOR", hours - 2);
});

const spamNotes = ["每天都发，烦死了", "", "加了是骗子，已经被骗 9.9", "", "广告", "和前几天那个是同一个人", "", "", "刷屏", "麻烦处理一下", ""];
report({ post: advert }, spamNotes.map((note, i) => [crowd[i], i === 2 ? "other" : "spam", 8.8 - i * 0.7, note]), { id: fixed("cas", "advert") });
report({ post: lakes, comment: rude }, [[lamp, "abuse", 2.6, "上来就骂人，之前也这样说过别人。"], [tea, "abuse", 2.2], [marguerite, "abuse", 1.9, "我只是分享读书，没有惹他。"], [crowd[7], "other", 0.8, "看着很不舒服"]], { id: fixed("cas", "rude") });
report({ post: clubPost, comment: leak }, [[atlas, "privacy", 28, "他要把我家地址发给不认识的人，请尽快处理。"]], { id: fixed("cas", "leak") });
report({ post: clubPost }, [[tea, "privacy", 27, "里面有住址和电话"], ["", "privacy", 25]], { id: fixed("cas", "club") });
report({ post: spoiler }, [[fern, "spoiler", 50.5, "没有任何提示就剧透"], [crowd[9], "spoiler", 40]], { id: fixed("cas", "spoiler") });
report({ post: removed }, [[crowd[1], "spam", 59, "拉人头的"], [crowd[4], "spam", 57], [yan, "spam", 55]], { id: fixed("cas", "removed") });
const settle = (resolution: Resolution, hours: number, reason: string, actor: Actor = "ACTOR_OPERATOR", actorId = colleague): Case["settlement"] => ({ resolution, time: at(hours), actor, actorId, reason });
report({ post: rant }, [[crowd[11], "abuse", 90, "在骂主讲老师"]], { settlement: settle("RESOLUTION_DISMISSED", 80, "语气冲了些，但属于对活动的意见，没有违规。") });

// What was taken down before, each with its case or by the app's own rules.
const wasDown = (author: string, text: string, hours: number, reason: string, reporters: number, actor: Actor = "ACTOR_OPERATOR", actorId = me.userId) => {
  const p = post(author, hours + 6, content(text), { deletion: by(actor, hours, reason), likes: 0, wants: 0 });
  if (reporters) report({ post: p }, Array.from({ length: reporters }, (_, i) => [crowd[(i * 5 + reporters) % crowd.length], "spam", hours + 5 - i * 0.3]), { settlement: settle("RESOLUTION_TAKEN_DOWN", hours, reason, actor, actorId) });
  record(hours, actor === "ACTOR_BACKEND" ? shop : actorId, "post.delete", "post", p.id, { reason, attributes: { author }, actorKind: actor === "ACTOR_BACKEND" ? "service" : "user" });
};
function record(hours: number, actorId: string, action: string, resourceType: string, resourceId: string, more: Partial<AuditEvent> = {}) {
  audit.push({ id: newID("evt"), appId: shop, time: at(hours), actorKind: "user", actorId, action, resourceType, resourceId, outcome: "success", reason: "", attributes: {}, clientIp: "203.0.113.8", ...more });
}
wasDown(seller, "考研英语押题卷，内部流出，私信领取。", 30, "发布广告，违反社区规则第 3 条", 4);
wasDown(seller, "十万册电子书 9.9 打包，加微信。", 54, "重复发布广告", 7);
wasDown(crowd[13], "代写读后感，一篇 50，保证原创。", 101, "代写广告", 2, "ACTOR_OPERATOR", colleague);
wasDown(crowd[17], "出售会员账号，永久有效。", 160, "命中关键词规则，由应用自动下架", 0, "ACTOR_BACKEND", shop);
const insult = comment(farewell, sharp, 18, "一群闲人，天天共读有什么用。", { deletion: by("ACTOR_OPERATOR", 15, "人身攻击，第二次提醒"), reported: true });
report({ post: farewell, comment: insult }, [[yan, "abuse", 17, "每次共读都来捣乱"]], { settlement: settle("RESOLUTION_TAKEN_DOWN", 15, "人身攻击，第二次提醒", "ACTOR_OPERATOR", me.userId) });
record(15, me.userId, "comment.delete", "comment", insult.id, { reason: "人身攻击，第二次提醒", attributes: { author: sharp, post: farewell.id } });
for (const c of cases) if (c.settlement) record((start - Date.parse(c.settlement.time)) / 3_600_000, c.settlement.actorId, "case.settle", "case", c.id, { reason: c.settlement.reason, attributes: { resolution: c.settlement.resolution === "RESOLUTION_DISMISSED" ? "dismissed" : "taken_down", reports: String(c.reports.length), author: (c.comment ?? c.post).author, post: c.post.id } });
record(24, colleague, "case.read", "case", fixed("cas", "leak"), { attributes: { author: sharp, shown: "true" } });
record(24, colleague, "case.read_reports", "case", fixed("cas", "leak"), { attributes: { notes: "1" } });
record(23.8, colleague, "post.read", "post", clubPost.id, { attributes: { author: atlas, shown: "true" } });
record(23.7, colleague, "post.read_comments", "post", clubPost.id, { attributes: { author: atlas, shown: "true" } });

record(200, colleague, "app.update", "app", shop, { attributes: { fields: "reports_enabled, report_kinds", enabled: "true" } });
record(201, colleague, "filter.save", "filter", shop, { attributes: { fields: "mode, words", mode: "mask" } });
record(330, "import", "key.create", "key", newID("key"), { actorKind: "system", attributes: { name: "backend" }, clientIp: "" });
record(330.1, "import", "app.create", "app", shop, { actorKind: "system", clientIp: "" });

// --- Fieldnotes ---

const field: [string, string][] = [
  ["Three kingfishers on the canal before eight. The pair from last spring is back.", "canal"],
  ["First frost. The marsh marigolds that flowered twice this year have finally given up.", "marsh"],
  ["Does anybody know this moss? North wall, always in shade, about 4 cm high.", "moss"],
  ["Heard a tawny owl at noon, which I had never noted before.", ""],
];
field.forEach(([text, tag], i) => {
  const p = post(pick([marguerite, moss, crowd[2]]), 7 + i * 41, content(text, { tags: tag ? [tag] : [] }), { app: notes });
  comment(p, atlas, 5 + i * 41, "Lovely. Could you add where exactly?");
});

// --- how the apps are set up ---

interface Stored {
  settings: AppSettings;
  keys: AppKey[];
  webhook: WebhookSettings;
  words: WordList;
}
interface Setup {
  revision: number;
  apps: Map<string, Stored>;
}

const rate = (max: number, seconds: number) => ({ max, windowSeconds: String(seconds) });
const usualLimits = () => ({ posts: rate(30, 3600), comments: rate(60, 600), reactions: rate(300, 600), subscriptions: rate(200, 3600), reports: rate(20, 3600) });
const noRules = (): AppRules => ({ machines: false, userSubscriptions: false, attachmentPrefix: "", reactions: [], reportsEnabled: false, reportKinds: [], limits: usualLimits() });
const noWebhook = (): WebhookSettings => ({ enabled: false, revision: "0", settings: {}, secretHints: {}, problem: "", updateTime: null });
const noWords = (): WordList => ({ mode: "WORD_LIST_MODE_OFF", words: "", revision: "0", problem: "", updateTime: null });
const stored = (app: App, rules: Partial<AppRules> = {}, more: Partial<Stored> = {}): Stored => ({
  settings: { app: { ...app }, revision: "4", rules: { ...noRules(), reportsEnabled: app.reportsEnabled, reportKinds: app.reportKinds, ...rules }, wardKeyHint: "", wardKeyProblem: "", createTime: at(330), updateTime: at(200) },
  keys: [], webhook: noWebhook(), words: noWords(), ...more,
});

const unusable = "The stored settings are not valid for this version of murmur. Save them again.";
const sealed = "The secrets cannot be opened with the keys of [secrets] in murmur's configuration. Enter them again.";
const wordList = "# 广告\n[ads]\n代写\n刷单\n加微信\n内部渠道\n\n# 辱骂\n[abuse]\n废物\n滚出去\n\n[allow]\n废物利用\n";

function setupOf(state: string): Setup {
  const first = stored(
    { ...apps[0], enabled: state !== "off", problem: state === "broken" ? unusable : "" },
    { userSubscriptions: true, attachmentPrefix: "{author}/", reactions: [{ name: "like", private: false }, { name: "want", private: false }, { name: "save", private: true }], limits: { ...usualLimits(), reactions: rate(0, 600) } },
    {
      keys: [
        { keyId: "01a2a202-9a10-7c11-8d02-1f2e3d4c5b6a", name: "backend", hint: "••••K7QX", createTime: at(330), createdBy: "import" },
        { keyId: "01a2a202-9a10-7c11-8d02-1f2e3d4c5b6b", name: "社区后台", hint: "••••M2PD", createTime: at(52), createdBy: colleague },
      ],
      webhook: { enabled: state !== "off", revision: "3", settings: { events: "post.*, comment.*, report.created" }, secretHints: { previous_secret: "••••9aQ=", secret: "••••Zk4=", url: "https://api.example.com/••••" }, problem: state === "broken" ? sealed : "", updateTime: at(120) },
      words: { mode: "WORD_LIST_MODE_MASK", words: wordList, revision: "2", problem: state === "broken" ? "The stored settings are not valid for this version of murmur. Save them again." : "", updateTime: at(201) },
    },
  );
  Object.assign(first.settings, { wardKeyHint: "••••7f3a", wardKeyProblem: state === "broken" ? sealed : "" });
  const second = stored(apps[1], { reactions: [{ name: "like", private: false }] });
  if (state === "off") {
    Object.assign(second.settings.app, { problem: unusable, stopped: true });
    second.settings.rules = { ...noRules(), limits: { posts: rate(0, 0), comments: rate(0, 0), reactions: rate(0, 0), subscriptions: rate(0, 0), reports: rate(0, 0) } };
  }
  return { revision: 10, apps: new Map(state === "none" ? [] : [[shop, first], [notes, second]]) };
}
const setups = new Map<string, Setup>();
const setup = (state: string) => setups.get(state) ?? setups.set(state, setupOf(state)).get(state)!;

const invalid = (detail: string) => new Refusal(400, "MURMUR_INVALID_ARGUMENT", detail);
const changedSince = () => new Refusal(409, "MURMUR_SETTINGS_CHANGED", "The settings were changed meanwhile. Read them again.");
const hint = (secret: string) => (secret.includes("://") ? `${new URL(secret).origin}/••••` : `••••${secret.slice(-4)}`);
const id128 = () => crypto.randomUUID();

// wrongWord is the first thing that is wrong with a word list, as murmur says
// it.
function wrongWord(text: string): string {
  let allow = false;
  for (const [i, raw] of text.split("\n").entries()) {
    const line = raw.trim();
    const at = `words: syntax error: line ${i + 1}: `;
    if (!line || line[0] === "#") continue;
    if (line[0] === "[") {
      if (!line.endsWith("]")) return `${at}section header without ]`;
      allow = line.slice(1, -1).trim() === "allow";
    } else if (line.split("\t").length > 2) return `${at}more than two columns`;
    else if (allow && line.includes("\t")) return `${at}allowed word with a category`;
    else if (!/[\p{L}\p{N}]/u.test(line)) return `words: word is empty after normalization: ${JSON.stringify(line.split("\t")[0])}`;
  }
  return "";
}

type Body = Record<string, unknown> & { appId?: string; revision?: string; enabled?: boolean; rules?: Partial<AppRules>; key?: string; name?: string; settings?: Record<string, string>; secrets?: Record<string, string>; keepSecrets?: string[]; mode?: WordList["mode"]; words?: string };

// settingsAnswer is what murmur answers about the apps, their keys, webhooks and
// word lists; undefined for anything else.
function settingsAnswer(r: Reader, state: string, method: string, path: string, body: Body): unknown {
  const all = setup(state);
  const now = () => new Date().toISOString();
  const by = (app: string, action: string, type: string, id: string, attributes: Record<string, string> = {}) => record((start - Date.now()) / 3_600_000, me.userId, action, type, id, { appId: app, attributes });
  const next = () => String(++all.revision);
  if (method !== "GET" && !r.settings) throw new Refusal(403, "MURMUR_FORBIDDEN", "Changing settings needs one of the console's settings roles, which you do not have.");
  if (path === "/apps") {
    const app = body.appId ?? "";
    if (app === "look") throw invalid("app_id: is the app that operators sign in to, which murmur cannot serve: its backend could make its users operators");
    if (all.apps.has(app)) throw new Refusal(409, "MURMUR_APP_EXISTS", "murmur serves the app already.");
    if (!/^[0-9a-f-]{36}$/.test(app)) throw invalid("app_id: is of no app that ward has");
    const made = stored({ appId: app, name: app, iconUrl: "", reportsEnabled: false, reportKinds: [], enabled: true, problem: "", stopped: false });
    Object.assign(made.settings, { revision: next(), createTime: now(), updateTime: now() });
    all.apps.set(app, made);
    by(app, "app.create", "app", app);
    return made.settings;
  }
  const [, app, verb, part, key] = /^\/apps\/([^/:]+)(?::(setWardKey))?(?:\/(keys|webhook|wordList))?(?:\/([^/]+))?$/.exec(path) ?? [];
  const x = all.apps.get(app);
  if (!x) return undefined;
  const { settings: s } = x;
  if (verb) {
    const given = (body.key ?? "").trim();
    if (s.app.problem) throw invalid("app_id: is of an app whose settings cannot be read; save them anew first");
    if (given && !/^[rs]k_/.test(given)) throw invalid("key: must be one of the app's secret keys at ward, which start with rk_ or sk_");
    if (given.includes("other")) throw invalid("key: is not one that ward takes as a secret key of the app");
    by(app, "app.ward_key", "app", app, { set: String(!!given) });
    return Object.assign(s, { wardKeyHint: given && hint(given), wardKeyProblem: "", revision: next(), updateTime: now() });
  }
  if (!part) {
    if (method === "GET") return s;
    if (method === "DELETE") {
      if (posts.some((p) => p.app === app)) throw new Refusal(400, "MURMUR_APP_IN_USE", "The app has posts, audiences or users here. Turn it off instead.");
      all.apps.delete(app);
      by(app, "app.delete", "app", app);
      return {};
    }
    if (body.revision !== s.revision) throw changedSince();
    if (!body.rules) throw invalid("rules: must be given, all of them: those that are left out are turned off");
    // What is left out is turned off, or as by default.
    const rules = { ...noRules(), ...body.rules };
    const names = { machines: "machines", userSubscriptions: "user_subscriptions", attachmentPrefix: "attachment_prefix", reactions: "reactions", reportsEnabled: "reports_enabled", reportKinds: "report_kinds" } as const;
    const fields = [...Object.entries(names).filter(([k]) => JSON.stringify(rules[k as keyof AppRules]) !== JSON.stringify(s.rules[k as keyof AppRules])).map(([, n]) => n), ...Object.entries(rules.limits).filter(([k, v]) => JSON.stringify(v) !== JSON.stringify(s.rules.limits[k as "posts"])).map(([k]) => `limits.${k}`), ...(!!body.enabled !== s.app.enabled ? ["enabled"] : [])];
    by(app, "app.update", "app", app, { fields: fields.join(", "), enabled: String(!!body.enabled) });
    Object.assign(s.app, { enabled: !!body.enabled, reportsEnabled: rules.reportsEnabled, reportKinds: rules.reportKinds, problem: "", stopped: false });
    return Object.assign(s, { rules, revision: next(), updateTime: now() });
  }
  if (part === "keys") {
    if (method === "GET") return { keys: x.keys };
    if (method === "DELETE") {
      const gone = x.keys.find((k) => k.keyId === key);
      if (!gone) return undefined;
      x.keys = x.keys.filter((k) => k !== gone);
      by(app, "key.revoke", "key", gone.keyId, { name: gone.name });
      return {};
    }
    if (x.keys.length >= 20) throw invalid("name: is of one too many: the app has 20 keys, so revoke one that is no longer used");
    const secret = `murmur_sk_LOOK${id128().replaceAll("-", "").toUpperCase()}`;
    const made: AppKey = { keyId: id128(), name: body.name ?? "", hint: hint(secret), createTime: now(), createdBy: me.userId };
    x.keys = [...x.keys, made];
    by(app, "key.create", "key", made.keyId, { name: made.name });
    return { key: made, secret };
  }
  if (part === "webhook") {
    const w = x.webhook;
    if (method === "GET") return w;
    if (method === "DELETE") {
      if (w.revision === "0") return undefined;
      x.webhook = noWebhook();
      by(app, "webhook.delete", "webhook", app);
      return {};
    }
    if (body.revision !== w.revision) throw changedSince();
    const { settings = {}, secrets = {}, keepSecrets = [] } = body;
    if (keepSecrets.length && w.problem) throw invalid(`${keepSecrets[0]}: The stored secrets cannot be opened any more. Enter them again.`);
    if (/^https?:\/\/(localhost|10\.|127\.|192\.168\.)/.test(secrets.url ?? "")) throw new Refusal(400, "MURMUR_INTERNAL_ADDRESS", "url: is an address in an internal network, which murmur does not call unless webhooks.allow_networks in its configuration lists it");
    x.webhook = { enabled: !!body.enabled, revision: next(), settings, secretHints: Object.fromEntries([...keepSecrets.map((n) => [n, w.secretHints[n]]), ...Object.entries(secrets).map(([n, v]) => [n, hint(v)])]), problem: "", updateTime: now() };
    by(app, "webhook.save", "webhook", app, { fields: [...Object.keys(settings), ...Object.keys(secrets)].join(", "), enabled: String(x.webhook.enabled) });
    return x.webhook;
  }
  const { words } = x;
  if (method === "GET") return words;
  if (body.revision !== words.revision) throw changedSince();
  const text = body.words ?? "";
  if (Buffer.byteLength(text) > 1 << 20) throw invalid("words: must be text of at most 1 MiB");
  if (wrongWord(text)) throw invalid(wrongWord(text));
  if (body.mode !== "WORD_LIST_MODE_OFF" && !/^\s*[^#[\s]/m.test(text)) throw invalid("words: must have a word when the filter is on");
  x.words = { mode: body.mode!, words: text, revision: next(), problem: "", updateTime: now() };
  by(app, "filter.save", "filter", app, { fields: "mode, words", mode: body.mode!.slice(15).toLowerCase() });
  return x.words;
}

// --- answers, as murmur words them ---

interface Reader {
  admin: boolean;
  settings: boolean;
  reportedOnly: boolean;
  known: App[];
}

const stateOf = (x: { deletion?: Deletion }): State => (!x.deletion ? "STATE_LIVE" : ["ACTOR_OPERATOR", "ACTOR_BACKEND"].includes(x.deletion.actor) ? "STATE_TAKEN_DOWN" : "STATE_DELETED");
const hidden = (r: Reader, v: Visibility, opened: boolean): Withheld => (v === "VISIBILITY_EVERYONE" ? "WITHHELD_UNSPECIFIED" : !r.admin ? "WITHHELD_NEEDS_ADMIN" : opened ? "WITHHELD_UNSPECIFIED" : "WITHHELD_UNTIL_OPENED");
const why = (r: Reader, x: Thing & { deletion?: Deletion }, v: Visibility, opened: boolean): Withheld => (x.deletion ? "WITHHELD_DELETED" : r.reportedOnly && !x.reported ? "WITHHELD_NOT_REPORTED" : hidden(r, v, opened));
const bare = (c: PostContent): PostContent => ({ ...c, text: "", tags: [], place: "", attributes: {}, attachments: c.attachments.map((a) => ({ key: "", contentType: a.contentType })), refs: c.refs.map((x) => ({ ...x, title: "" })) });
const shown = (c: PostContent, w: Withheld, opened: boolean) => (w !== "WITHHELD_UNSPECIFIED" ? { content: bare(c), textCut: false } : opened || [...c.text].length <= 280 ? { content: c, textCut: false } : { content: { ...c, text: [...c.text].slice(0, 280).join("") }, textCut: true });
const openCase = (id: string) => {
  const c = cases.find((c) => !c.settlement && (c.comment ?? c.post).id === id);
  return { openCaseId: c?.id ?? "", openReportCount: String(c?.reports.length ?? 0) };
};
const goneWith = (c: StoredComment) => c.deletion ?? c.post.deletion;
const live = (c: StoredComment) => !goneWith(c);

function postView(r: Reader, p: StoredPost, opened = false): Post {
  const withheld = why(r, p, p.content.visibility, opened);
  return { id: p.id, author: p.author, ...shown(p.content, withheld, opened), withheld, reactions: [{ reaction: "like", count: String(p.likes), mine: false }, { reaction: "want", count: String(p.wants), mine: false }], commentCount: String(comments.filter((c) => c.post === p && live(c)).length), createTime: p.time, byBackend: !!p.backend, state: stateOf(p), deletion: p.deletion ?? null, ...openCase(p.id) };
}
function commentView(r: Reader, c: StoredComment, opened = false): Comment {
  const { visibility, audiences } = c.post.content;
  // Of a deleted post the comments are gone too.
  const deletion = goneWith(c);
  const withheld = why(r, { ...c, deletion }, visibility, opened);
  return { id: c.id, postId: c.post.id, postAuthor: c.post.author, author: c.author, text: withheld === "WITHHELD_UNSPECIFIED" ? c.text : "", withheld, textCut: false, replyTo: c.replyTo?.id ?? "", replyToAuthor: c.replyTo?.author ?? "", replyCount: String(comments.filter((x) => x.replyTo === c && live(x)).length), createTime: c.time, byBackend: false, visibility, audiences, state: stateOf({ deletion }), deletion: deletion ?? null, ...openCase(c.id) };
}
const subjectOf = (c: StoredCase): Subject => (c.comment ? "SUBJECT_COMMENT" : "SUBJECT_POST");
const times = (c: StoredCase) => c.reports.map((r) => r.time).sort();
function caseView(r: Reader, c: StoredCase, opened = false): Case {
  const withheld = hidden(r, c.content.visibility, opened);
  const by = new Map<string, number>();
  for (const x of c.reports) by.set(x.kind, (by.get(x.kind) ?? 0) + 1);
  const about = c.comment ?? c.post;
  return { id: c.id, subject: subjectOf(c), postId: c.post.id, commentId: c.comment?.id ?? "", author: about.author, ...shown(c.content, withheld, opened), withheld, subjectCreateTime: about.time, subjectState: stateOf(c.comment ? { deletion: goneWith(c.comment) } : c.post), reportCount: String(c.reports.length), kinds: [...by].sort((a, b) => b[1] - a[1]).map(([kind, n]) => ({ kind, count: String(n) })), firstReportTime: times(c)[0], lastReportTime: times(c).at(-1)!, settlement: c.settlement ?? null };
}
function reportView(r: Reader, c: StoredCase, x: StoredReport, opened: boolean): Report {
  const noteWithheld = x.note ? hidden(r, c.content.visibility, opened) : "WITHHELD_UNSPECIFIED";
  return { id: x.id, caseId: c.id, reporter: x.reporter, kind: x.kind, note: noteWithheld === "WITHHELD_UNSPECIFIED" ? x.note : "", createTime: x.time, subject: subjectOf(c), postId: c.post.id, commentId: c.comment?.id ?? "", author: (c.comment ?? c.post).author, resolution: c.settlement?.resolution ?? "RESOLUTION_UNSPECIFIED", noteWithheld };
}

const newest = <T extends { time: string }>(xs: T[]) => [...xs].sort((a, b) => b.time.localeCompare(a.time));
const reportsOf = (r: Reader, app: string, user: string, opened: boolean) => newest(cases.filter((c) => c.app === app).flatMap((c) => c.reports.filter((x) => x.reporter === user).map((x) => ({ time: x.time, c, x })))).map(({ c, x }) => reportView(r, c, x, opened));

// page is a page of a list. A list with several filters answers its first page
// empty, as murmur does when it has looked at enough rows.
function page<T>(name: string, items: T[], q: URLSearchParams, sparse = false) {
  const token = q.get("page_token") ?? "";
  if (sparse && !token) return { [name]: [], nextPageToken: "0" };
  const [from, size] = [Number(token), Number(q.get("page_size") ?? 20)];
  return { [name]: items.slice(from, from + size), nextPageToken: items.length > from + size ? String(from + size) : "" };
}

function filtered<T extends { app: string; author: string; time: string; deletion?: Deletion }>(xs: T[], app: string, q: URLSearchParams, audiences: (x: T) => string[]) {
  const [author, audience, state = "STATE_LIVE", since, until] = ["author", "audience", "state", "since", "until"].map((k) => q.get(k) ?? undefined);
  return newest(xs.filter((x) => x.app === app && stateOf(x) === state && (!author || x.author === author) && (!audience || audiences(x).includes(audience)) && (!since || x.time >= since) && (!until || x.time < until)));
}

function overview(app: string): Overview {
  const date = (time: string) => time.slice(0, 10);
  const days = Array.from({ length: 30 }, (_, i): DayCount => {
    const on = date(at((29 - i) * day));
    return { date: on, postCount: String(posts.filter((p) => p.app === app && date(p.time) === on).length), commentCount: String(comments.filter((c) => c.app === app && date(c.time) === on).length) };
  });
  const open = cases.filter((c) => c.app === app && !c.settlement);
  const actorOf = (id: string) => audit.find((e) => e.action.endsWith(".delete") && e.resourceId === id)?.actorId ?? me.userId;
  const down = (x: StoredPost | StoredComment): Takedown => ({ subject: "post" in x ? "SUBJECT_COMMENT" : "SUBJECT_POST", postId: "post" in x ? x.post.id : x.id, commentId: "post" in x ? x.id : "", author: x.author, reason: x.deletion!.reason, time: x.deletion!.time, actor: x.deletion!.actor, actorId: actorOf(x.id) });
  return { days, openCaseCount: String(open.length), openReportCount: String(open.reduce((n, c) => n + c.reports.length, 0)), takedowns: [...posts, ...comments].filter((x) => x.app === app && stateOf(x) === "STATE_TAKEN_DOWN").map(down).sort((a, b) => b.time.localeCompare(a.time)).slice(0, 10) };
}

const casesOf = (app: string, settled: boolean, author?: string) => cases.filter((c) => c.app === app && !!c.settlement === settled && (!author || (c.comment ?? c.post).author === author)).sort((a, b) => (settled ? b.settlement!.time.localeCompare(a.settlement!.time) : times(b).at(-1)!.localeCompare(times(a).at(-1)!)));

function activity(r: Reader, app: string, user: string): UserActivity {
  const theirs = (xs: { app: string; author: string; deletion?: Deletion }[], s: State) => String(xs.filter((x) => x.app === app && x.author === user && stateOf(x) === s).length);
  const q = new URLSearchParams({ author: user });
  const made = reportsOf(r, app, user, false);
  return {
    userId: user, deleteTime: null,
    postCount: theirs(posts, "STATE_LIVE"), commentCount: theirs(comments, "STATE_LIVE"), takenDownPostCount: theirs(posts, "STATE_TAKEN_DOWN"), takenDownCommentCount: theirs(comments, "STATE_TAKEN_DOWN"),
    reportCount: String(made.length), openCaseCount: String(casesOf(app, false, user).length), settledCaseCount: String(casesOf(app, true, user).length),
    subscriberCount: user === yan ? "318" : user === marguerite ? "96" : "4", subscriptionCount: user === yan ? "57" : "12",
    posts: filtered(posts, app, q, () => []).slice(0, 5).map((p) => postView(r, p)), comments: filtered(comments, app, q, () => []).slice(0, 5).map((c) => commentView(r, c)), reports: made.slice(0, 5), cases: casesOf(app, false, user).slice(0, 5).map((c) => caseView(r, c)),
  };
}

const opens = (r: Reader, app: string, v: Visibility, action: string, type: string, id: string, attributes: Record<string, string>) => {
  if (r.admin && v !== "VISIBILITY_EVERYONE") record((start - Date.now()) / 3_600_000, me.userId, action, type, id, { appId: app, attributes });
};

function down(app: string, x: StoredPost | StoredComment, reason: string) {
  const now = (start - Date.now()) / 3_600_000;
  if (!x.deletion) {
    x.deletion = by("ACTOR_OPERATOR", now, reason);
    const kind = "post" in x ? "comment" : "post";
    record(now, me.userId, `${kind}.delete`, kind, x.id, { appId: app, reason, attributes: { author: x.author } });
  }
  const c = cases.find((c) => !c.settlement && (c.comment ?? c.post) === x);
  if (c) end(app, c, "RESOLUTION_TAKEN_DOWN", reason);
}

function end(app: string, c: StoredCase, resolution: Resolution, reason: string) {
  const now = (start - Date.now()) / 3_600_000;
  c.settlement = settle(resolution, now, reason, "ACTOR_OPERATOR", me.userId);
  record(now, me.userId, "case.settle", "case", c.id, { appId: app, reason, attributes: { resolution: resolution === "RESOLUTION_DISMISSED" ? "dismissed" : "taken_down", reports: String(c.reports.length), author: (c.comment ?? c.post).author, post: c.post.id } });
}

class Refusal extends Error {
  constructor(readonly status: number, readonly reason: string, detail: string) {
    super(detail);
  }
}

function answer(r: Reader, path: string, q: URLSearchParams, body?: { reason?: string; resolution?: Resolution }): unknown {
  if (path === "/operator") return { ...me, admin: r.admin, settings: r.settings };
  if (path === "/apps") return { apps: r.known, reportedOnly: r.reportedOnly };
  if (path === "/audit") {
    const same = { app_id: "appId", actor_id: "actorId", action: "action", resource_id: "resourceId" } as const;
    const found = newest(audit).filter((e) => Object.entries(same).every(([k, of]) => !q.get(k) || e[of] === q.get(k)) && (!q.get("since") || e.time >= q.get("since")!) && (!q.get("until") || e.time < q.get("until")!));
    return page("events", found, q);
  }
  const [, app, list, id, verb, inner] = /^\/apps\/([^/]+)\/([a-z]+)(?:\/([^/:]+)(?::([a-zA-Z]+)|\/([a-z]+))?)?$/.exec(path) ?? [];
  if (!r.known.some((a) => a.appId === app)) return undefined;
  if (body && !r.admin) throw new Refusal(403, "MURMUR_FORBIDDEN", "the caller may not do this");
  if (verb && !body?.reason?.trim() && body?.resolution !== "RESOLUTION_DISMISSED") throw new Refusal(400, "MURMUR_INVALID_ARGUMENT", "reason: is required");
  if (list === "overview") return overview(app);
  if (list === "posts") {
    const p = posts.find((p) => p.app === app && p.id === id);
    if (!id) return page("posts", filtered(posts, app, q, (p) => p.content.audiences).map((p) => postView(r, p)), q, q.has("author") && q.has("audience"));
    if (!p) return undefined;
    if (verb) return down(app, p, body!.reason!), postView(r, p);
    if (inner) {
      opens(r, app, p.content.visibility, "post.read_comments", "post", p.id, { author: p.author, shown: "true" });
      return page("comments", newest(comments.filter((c) => c.post === p && live(c))).reverse().map((c) => commentView(r, c, true)), q);
    }
    opens(r, app, p.content.visibility, "post.read", "post", p.id, { author: p.author, shown: String(!p.deletion) });
    return postView(r, p, true);
  }
  if (list === "comments") {
    if (!id) return page("comments", filtered(comments, app, q, (c) => c.post.content.audiences).filter((c) => !c.post.deletion).map((c) => commentView(r, c)), q, q.has("author") && q.has("audience"));
    const c = comments.find((c) => c.app === app && c.id === id);
    if (!c) return undefined;
    if (verb) return down(app, c, body!.reason!), commentView(r, c);
    opens(r, app, c.post.content.visibility, "comment.read", "comment", c.id, { author: c.author, shown: String(!c.deletion) });
    return commentView(r, c, true);
  }
  if (list === "cases") {
    if (!id) return page("cases", casesOf(app, q.get("settled") === "true", q.get("author") ?? undefined).map((c) => caseView(r, c)), q);
    const c = cases.find((c) => c.app === app && c.id === id);
    if (!c) return undefined;
    if (verb) {
      if (c.settlement && c.settlement.resolution !== body!.resolution) throw new Refusal(409, "MURMUR_CASE_SETTLED", "the case was settled in another way");
      if (!c.settlement && body!.resolution === "RESOLUTION_TAKEN_DOWN") down(app, c.comment ?? c.post, body!.reason!);
      if (!c.settlement) end(app, c, body!.resolution!, body!.reason ?? "");
      return caseView(r, c);
    }
    if (inner) {
      const noted = c.reports.filter((x) => x.note).length;
      if (noted) opens(r, app, c.content.visibility, "case.read_reports", "case", c.id, { notes: String(noted) });
      return page("reports", newest(c.reports).map((x) => reportView(r, c, x, true)), q);
    }
    opens(r, app, c.content.visibility, "case.read", "case", c.id, { author: (c.comment ?? c.post).author, shown: "true" });
    return caseView(r, c, true);
  }
  if (list === "users" && inner === "activity") return activity(r, app, id);
  if (list === "users" && inner === "reports") {
    const noted = cases.filter((c) => c.app === app).flatMap((c) => c.reports.filter((x) => x.reporter === id && x.note && c.content.visibility !== "VISIBILITY_EVERYONE")).length;
    if (noted) opens(r, app, "VISIBILITY_AUDIENCES", "user.read_reports", "user", id, { notes: String(noted) });
    return page("reports", reportsOf(r, app, id, true), q);
  }
  return undefined;
}

// empty is what a murmur that has just started answers.
const empty = (v: object): object => Object.fromEntries(Object.entries(v).map(([k, x]) => [k, k === "days" ? (x as DayCount[]).map((d) => ({ ...d, postCount: "0", commentCount: "0" })) : k === "apps" ? x : Array.isArray(x) ? [] : k.endsWith("Count") ? "0" : k === "nextPageToken" ? "" : x]));

const b64 = (v: object) => Buffer.from(JSON.stringify(v)).toString("base64url");

const json = (res: ServerResponse, v: unknown, status = 200) => {
  res.statusCode = status;
  res.setHeader("Content-Type", "application/json");
  res.end(JSON.stringify(v));
};
const refuse = (res: ServerResponse, status: number, reason: string, detail: string) => json(res, { type: `https://murmur.luminyra.dev/problems/${reason.toLowerCase().replaceAll("_", "-")}`, status, detail, details: [{ "@type": "type.googleapis.com/google.rpc.ErrorInfo", domain: "murmur.luminyra.dev", reason }] }, status);

async function read(req: IncomingMessage) {
  let text = "";
  for await (const chunk of req) text += chunk;
  return JSON.parse(text || "{}");
}

// api is murmur's AdminService alone. A state other than the usual is in the
// address, as /look-error/v1/admin/apps. bridge's preview has it too.
export const api: Connect.NextHandleFunction = async (req, res, next) => {
  const url = new URL(req.url ?? "/", "http://look");
  const [, state, path] = /^(?:\/look-(\w+))?\/v1\/admin(\/.*)$/.exec(url.pathname) ?? [];
  if (!path) return next();
  if (state === "denied") return refuse(res, 403, "MURMUR_FORBIDDEN", "the caller has no role in the console");
  const method = req.method ?? "GET";
  const who = path === "/operator" || (path === "/apps" && method === "GET");
  if (state === "slow" && !who) return;
  if (state === "error" && !who) return refuse(res, 500, "MURMUR_INTERNAL", "internal error");
  try {
    const body = method === "POST" || method === "PUT" ? await read(req) : undefined;
    if (method !== "GET" && state === "flaky") return refuse(res, 503, "MURMUR_UNAVAILABLE", "try again");
    const reader: Reader = { admin: !["viewer", "setter"].includes(state), settings: !["viewer", "moderator"].includes(state), reportedOnly: state === "reported", known: [...setup(state ?? "").apps.values()].map((x) => x.settings.app) };
    const asked = decodeURIComponent(path);
    const found = !who && /^\/apps(\/[^/]+(\/(keys|webhook|wordList)(\/.*)?)?)?$/.test(asked) ? settingsAnswer(reader, state ?? "", method, asked, body ?? {}) : answer(reader, asked, url.searchParams, body);
    if (found === undefined) return refuse(res, 404, "MURMUR_NOT_FOUND", "Not found.");
    json(res, state === "empty" && !who ? empty(found as object) : found);
  } catch (e) {
    if (e instanceof Refusal) return refuse(res, e.status, e.reason, e.message);
    throw e;
  }
};

export function mock(): Plugin {
  const handle: Connect.NextHandleFunction = async (req, res, next) => {
    const url = new URL(req.url ?? "/", `http://${req.headers.host}`);
    // The API's requests carry no cookies: the state goes in their address.
    const picked = /(?:^|; )look=(\w+)/.exec(req.headers.cookie ?? "")?.[1];
    if (url.pathname === "/oauth2/apps") return json(res, wardApps(url));
    if (url.pathname.startsWith(`/oauth2/apps/${shop}/icon/`)) return void res.writeHead(200, { "Content-Type": "image/svg+xml" }).end(wardIcon);
    if (url.pathname.startsWith("/oauth2/apps/")) return void res.writeHead(404).end();
    if (url.pathname === "/config.json") return json(res, { issuer: url.origin, client_id: "look", server: picked ? `/look-${picked}/` : "/" });
    // A ward that lets everyone in at once: the nonce comes back in the code.
    const there = (p: string) => `${url.origin}/oauth2/${p}`;
    if (url.pathname === "/.well-known/openid-configuration") return json(res, { issuer: url.origin, authorization_endpoint: there("authorize"), token_endpoint: there("token"), end_session_endpoint: there("logout") });
    if (url.pathname === "/oauth2/token") {
      let form = "";
      for await (const chunk of req) form += chunk;
      const nonce = Buffer.from(new URLSearchParams(form).get("code") ?? "", "base64url").toString();
      return json(res, { access_token: "look", token_type: "Bearer", expires_in: 86_400, id_token: `${b64({ alg: "none" })}.${b64({ iss: url.origin, aud: "look", nonce, sub: "look", exp: Math.floor(Date.now() / 1000) + 86_400 })}.` });
    }
    if (url.pathname.startsWith("/oauth2/")) {
      const to = new URL(url.searchParams.get("redirect_uri") ?? "/", url.origin);
      if (url.searchParams.has("nonce")) to.searchParams.set("code", Buffer.from(url.searchParams.get("nonce")!).toString("base64url"));
      to.searchParams.set("state", url.searchParams.get("state") ?? "");
      return void res.writeHead(302, { Location: to.href }).end();
    }
    await api(req, res, next);
  };
  return {
    name: "murmur-mock",
    configureServer: (server) => void server.middlewares.use(handle),
    configurePreviewServer: (server) => void server.middlewares.use(handle),
  };
}
