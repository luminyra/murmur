/*
 * Builds the console and opens it on the made-up data of look/, under the
 * policy it is served with: every page in both languages and schemes, at three
 * widths, through axe; its other states; what is opened, and that it is asked for
 * once; what is taken down and settled; how apps are set up; and a walk by the
 * keyboard.
 *
 *   pnpm exec playwright install chromium && pnpm test:browser
 */
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import path from "node:path";
import { after, before, describe, test } from "node:test";
import { type Browser, type BrowserContextOptions, chromium, type Locator, type Page } from "playwright";
import { build, preview, type PreviewServer } from "vite";

const axe = await readFile(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8");
const shop = "01a2a202-8d43-7a49-bd6d-8588e016ad4d";
const notes = "01a2a202-8d51-76f5-a2d8-edf9261bb394";
const buyer = "01a2a202-8db2-72e1-b280-002527dc3780";
const app = `apps/${shop}`;
// The IDs that look/mock.ts gives to some of its things.
const id = (prefix: string, name: string) => `${prefix}_${name.padEnd(26, "2")}`;
const pages = ["", app, `${app}/reports`, `${app}/reports?state=settled`, `${app}/reports/${id("cas", "advert")}`, `${app}/posts`, `${app}/posts?state=down`, `${app}/posts/${id("pst", "window")}`, `${app}/comments`, `${app}/comments/${id("cmt", "rude")}`, `${app}/users/${buyer}`, `${app}/users/nobody-1`, `${app}/settings`, `${app}/settings/words`, "audit", `apps/${notes}/reports`, `apps/${notes}/settings`, "nowhere"];
const looks = [
  { locale: "en-US", colorScheme: "light", viewport: { width: 1440, height: 900 } },
  { locale: "zh-CN", colorScheme: "light", viewport: { width: 1024, height: 768 } },
  { locale: "zh-CN", colorScheme: "dark", viewport: { width: 390, height: 844 } },
  { locale: "en-US", colorScheme: "dark", viewport: { width: 1440, height: 900 } },
] satisfies BrowserContextOptions[];

let browser: Browser;
let server: PreviewServer;
let base: string;
let dist: string;
before(async () => {
  const configFile = path.join(import.meta.dirname, "../look/vite.config.ts");
  dist = await mkdtemp(path.join(tmpdir(), "murmur-look-"));
  const options = { configFile, logLevel: "error", build: { outDir: dist, emptyOutDir: true, reportCompressedSize: false } } as const;
  await build(options);
  [browser, server] = await Promise.all([chromium.launch(), preview({ ...options, preview: { port: 0 } })]);
  base = `http://127.0.0.1:${(server.httpServer.address() as { port: number }).port}`;
});
after(async () => {
  await browser.close();
  await server.close();
  await rm(dist, { recursive: true });
});

// open is a new browser at a page of the console, signed in, with what went wrong.
async function open(address: string, look: BrowserContextOptions = {}, state = "") {
  const context = await browser.newContext({ locale: "en-US", reducedMotion: "reduce", ...look });
  if (state) await context.addCookies([{ name: "look", value: state, url: base }]);
  const page = await context.newPage();
  const problems: string[] = [];
  page.on("console", (m) => m.type() === "error" && !/status of [45]/.test(m.text()) && problems.push(m.text()));
  page.on("pageerror", (e) => problems.push(e.message));
  await page.addInitScript(() => sessionStorage.setItem("murmur.session", JSON.stringify({ access_token: "look", id_token: "a.b.c", expires_at: Date.now() + 8e7, issuer: location.origin, client_id: "look" })));
  await page.goto(`${base}/#/${address}`);
  // The heading of the page itself: what stands in for it while it loads is a status.
  await page.locator(state === "slow" ? "[data-slot=sidebar-wrapper] h1" : "h1:not([role=status] *)").first().waitFor({ state: "attached" });
  return { page, problems, close: () => context.close() };
}

async function audit(page: Page): Promise<string[]> {
  await page.waitForFunction(() => document.getAnimations().every((a) => a.playState !== "running" || a.effect?.getTiming().iterations === Infinity));
  // Through the debugger, as the page's policy lets no other script in.
  await page.evaluate(axe);
  return page.evaluate(async () => {
    // @ts-expect-error axe is a global of the script above.
    const { violations } = await axe.run(document, {
      runOnly: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa", "best-practice"],
      rules: { "target-size": { enabled: false }, region: { enabled: !document.querySelector("[role=menu],[role=listbox],[data-sonner-toast]") } },
    });
    // Scrolled out of sight in a dialog, a link to a page, whose address begins
    // with a hash, is taken for a skip link.
    const route = (v: { id: string }, n: { html: string }) => v.id === "skip-link" && /href="[^"]*#\//.test(n.html);
    return violations.flatMap((v: { id: string; nodes: { target: string[]; html: string; failureSummary: string }[] }) => v.nodes.filter((n) => !route(v, n)).map((n) => `${v.id} ${n.target}: ${n.failureSummary.split("\n")[1]}`));
  });
}

async function sound({ page, problems }: { page: Page; problems: string[] }) {
  // An address of a record opens it over its list.
  if (/#\/(?:apps\/[^/]+\/)?(users|reports|posts|comments|settings)\/[^/?]/.test(page.url())) await page.locator("[data-slot=record]").waitFor();
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "nothing runs off the side");
  assert.equal(await page.locator("h1").count(), 1, "one h1");
  assert.deepEqual(await audit(page), []);
  assert.deepEqual(problems, []);
}

for (const look of looks) {
  describe(`${look.locale} ${look.colorScheme} ${look.viewport.width}`, { concurrency: 3 }, () => {
    for (const address of pages) {
      test(`/${address}`, async () => {
        const opened = await open(address, look);
        await opened.page.waitForLoadState("networkidle");
        await sound(opened);
        // A page that waits to be opened is looked at again once it is.
        const first = opened.page.getByRole("button", { name: /^(Open it|打开查看)$/ });
        if (await first.count()) {
          await first.click();
          await first.waitFor({ state: "detached" });
          await opened.page.waitForLoadState("networkidle");
          await sound(opened);
        }
        await opened.close();
      });
    }
    for (const state of ["empty", "error", "slow", "denied", "viewer", "reported", "off", "broken", "none"]) {
      test(`when the API is ${state}`, async () => {
        for (const address of state === "denied" || state === "none" ? [""] : [app, `${app}/reports`, `${app}/posts/${id("pst", "club")}`, `${app}/users/${buyer}`, `${app}/settings`, `${app}/settings/words`, ...(state === "off" ? [`apps/${notes}/settings`] : []), "audit"]) {
          const opened = await open(address, look, state);
          if (state !== "slow") await opened.page.waitForLoadState("networkidle");
          await sound(opened);
          await opened.close();
        }
      });
    }
  });
}

// asked notes the requests to murmur of a page, without the app.
function asked(page: Page): string[] {
  const calls: string[] = [];
  page.on("request", (r) => {
    const [, path] = r.url().split(/\/v1\/admin\//);
    if (path) calls.push(`${r.method()} ${path.replace(`${app}/`, "").replace(/[?].*/, "")}`);
  });
  return calls;
}

describe("what is not for everyone", { concurrency: 3 }, () => {
  test("is opened once, after the operator was told that it is recorded", async () => {
    const { page, problems, close } = await open(`${app}/reports`);
    const calls = asked(page);
    await page.getByRole("row", { name: /Not for everyone.*Private information.* 1 / }).getByRole("link").first().click();
    const copy = page.getByRole("region", { name: "As it was when reported" });
    await copy.getByText("The audit log keeps that you opened it").waitFor();
    await page.waitForLoadState("networkidle");
    const own = `cases/${id("cas", "leak")}`;
    assert.deepEqual(calls.filter((c) => c.includes(own)), [], "nothing is asked for before");
    await copy.getByRole("button", { name: "Open it" }).click();
    await copy.getByText("行，那我把地址发给老陈他们").waitFor();
    await page.getByText("他要把我家地址发给不认识的人").waitFor();
    const history = page.getByRole("region", { name: "What operators did" });
    await history.getByText("Read reporters' notes").first().waitFor();
    // Neither coming back to the window nor going away and back reads it again.
    await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
    await page.keyboard.press("Escape");
    await copy.waitFor({ state: "detached" });
    await page.goForward();
    await copy.getByText("行，那我把地址发给老陈他们").waitFor();
    await page.waitForLoadState("networkidle");
    assert.deepEqual(calls.filter((c) => c.includes(own)).sort(), [`GET ${own}`, `GET ${own}/reports`]);
    assert.deepEqual(problems, []);
    await close();
  });

  test("has comments that are opened apart", async () => {
    const { page, close } = await open(`${app}/posts?audience=club:winter-reading`);
    const calls = asked(page);
    await page.getByRole("row", { name: /2 reports/ }).getByRole("link").first().click();
    await page.getByRole("button", { name: "Open it" }).click();
    await page.getByText("周六聚会改到下午三点").waitFor();
    await page.waitForLoadState("networkidle");
    assert.equal(calls.filter((c) => c.endsWith("/comments")).length, 0);
    await page.getByRole("button", { name: "Open 3 comments" }).click();
    await page.getByText("我带点心过去。").waitFor();
    assert.equal(calls.filter((c) => c.endsWith("/comments")).length, 1);
    await close();
  });

  test("is not a viewer's to open, who is offered no change either", async () => {
    const { page, close } = await open(`${app}/reports/${id("cas", "leak")}`, {}, "viewer");
    await page.getByRole("region", { name: "As it was when reported" }).getByText("only an administrator can read it").waitFor();
    await page.getByRole("region", { name: "Who reported it" }).getByText("only an administrator can read it").waitFor();
    for (const name of ["Open it", "Dismiss", "Take down"]) assert.equal(await page.getByRole("button", { name }).count(), 0, name);
    await close();
  });

  test("and what was never reported, where murmur is set so, is said plainly", async () => {
    const { page, close } = await open(`${app}/posts`, { locale: "zh-CN" }, "reported");
    await page.getByText("运营人员只能看到被举报内容的文字。").waitFor();
    await page.getByRole("table").getByText("没有被举报过，所以不显示内容").first().waitFor();
    await page.getByRole("table").getByText("【内部渠道】").waitFor();
    await close();
  });
});

describe("the lists", { concurrency: 3 }, () => {
  test("the overview begins with what has waited longest", async () => {
    const { page, close } = await open(app);
    const todo = page.getByRole("region", { name: "Waiting longest" });
    await todo.getByRole("link").first().waitFor();
    assert.match((await todo.locator("li").allInnerTexts())[0], /30G/);
    assert.equal(await page.getByRole("navigation").getByLabel("6 cases are waiting").count(), 1);
    await close();
  });

  test("an empty page that goes on is passed over", async () => {
    const { page, close } = await open(`${app}/posts?author=${buyer}&audience=friends:zhouyanqiu`);
    await page.getByRole("table").getByText("friends:zhouyanqiu").first().waitFor();
    await close();
  });

  test("another app keeps the list, and says when its users cannot report", async () => {
    const { page, close } = await open(`${app}/reports`);
    await page.getByRole("button", { name: "App: 山隅书店. Switch" }).click();
    await page.getByRole("menuitem", { name: "Fieldnotes" }).click();
    await page.waitForURL(new RegExp(`${notes}/reports$`));
    await page.getByText("Users of this app cannot report anything.").waitFor();
    await close();
  });

  test("an app that murmur does not serve now says so, and can be read", async () => {
    const { page, problems, close } = await open(app, {}, "off");
    await page.getByRole("complementary", { name: "This app is turned off." }).waitFor();
    await page.getByRole("region", { name: "Waiting longest" }).getByRole("link").first().waitFor();
    assert.deepEqual(await audit(page), []);
    await page.goto(`${base}/#/apps/${notes}`);
    await page.getByRole("complementary", { name: "murmur is not serving this app." }).getByText("Exact message").click();
    await page.getByText("not valid for this version of murmur").waitFor();
    assert.deepEqual(await audit(page), []);
    assert.deepEqual(problems, []);
    await close();
  });

  test("the search opens a user by their ID", async () => {
    const { page, close } = await open(app);
    await page.keyboard.press("ControlOrMeta+k");
    await page.getByRole("dialog").getByRole("combobox").fill(buyer);
    await page.getByRole("option", { name: /What this user did/ }).waitFor();
    assert.deepEqual(await audit(page), []);
    await page.keyboard.press("Enter");
    await page.waitForURL(new RegExp(`users/${buyer}$`));
    await close();
  });
});

describe("what an administrator does", () => {
  test("a refusal stays in the dialog, and nothing is lost of what was typed", async () => {
    const { page, close } = await open(`${app}/reports/${id("cas", "advert")}`, {}, "flaky");
    await page.getByRole("button", { name: "Open it" }).click();
    await page.getByRole("button", { name: "Take down" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Reason").fill("rule 3");
    await dialog.getByRole("button", { name: "Take down" }).click();
    await dialog.getByRole("alert").waitFor();
    assert.equal(await dialog.getByLabel("Reason").inputValue(), "rule 3");
    await close();
  });

  test("a post is taken down by the keyboard: what will happen is said, and a reason asked for", async () => {
    const { page, problems, close } = await open(`${app}/reports/${id("cas", "advert")}`);
    await page.getByRole("button", { name: "Open it" }).click();
    await page.getByRole("button", { name: "Take down" }).focus();
    await page.keyboard.press("Enter");
    const dialog = page.locator("[role=dialog][data-nested]");
    await dialog.getByText("The post disappears for everyone. This cannot be undone.").waitFor();
    await dialog.getByText("All 11 reports are closed.").waitFor();
    assert.deepEqual(await audit(page), []);
    await dialog.getByRole("button", { name: "Take down" }).press("Enter");
    await dialog.getByText("Say why: the audit log and the app get it.").waitFor();
    assert.deepEqual(await audit(page), []);
    await dialog.getByLabel("Reason").fill("advertising, rule 3");
    await dialog.getByRole("button", { name: "Take down" }).press("Enter");
    await dialog.waitFor({ state: "hidden" });
    await page.getByRole("complementary", { name: "Outcome" }).getByText("Reason: advertising, rule 3").waitFor();
    assert.equal(await page.getByRole("button", { name: "Take down" }).count(), 0);
    assert.equal(await page.locator("nav, [role=navigation]").getByLabel("5 cases are waiting").count(), 1);
    // The copy stays, and the post is gone.
    await page.getByText("【内部渠道】").waitFor();
    await page.getByRole("link", { name: "Go to the post" }).click();
    await page.getByText("Deleted: nothing is kept of the text").waitFor();
    assert.deepEqual(problems, []);
    await close();
  });

  test("reports are dismissed without a reason, and the comment stays", async () => {
    const { page, close } = await open(`${app}/comments/${id("cmt", "rude")}`);
    await page.getByRole("button", { name: "Open it" }).click();
    await page.getByRole("link", { name: "Look at it" }).click();
    await page.getByRole("button", { name: "Open it" }).or(page.getByRole("button", { name: "Dismiss" })).first().waitFor();
    if (await page.getByRole("button", { name: "Open it" }).count()) await page.getByRole("button", { name: "Open it" }).click();
    await page.getByRole("button", { name: "Dismiss" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByText("The comment stays as it is.").waitFor();
    assert.deepEqual(await audit(page), []);
    await dialog.getByRole("button", { name: "Dismiss" }).click();
    await page.getByText("No reason was given.").waitFor();
    await page.getByRole("link", { name: "Go to the comment" }).click();
    await page.getByRole("button", { name: "Take down" }).waitFor();
    assert.equal(await page.getByRole("region", { name: "Reported, and waiting" }).count(), 0);
    await close();
  });
});

// sent waits for the next change of settings that a page makes, and is what it
// sends.
const sent = (page: Page, method = "PUT") => page.waitForRequest((r) => r.method() === method && r.url().includes("/v1/admin/apps")).then((r) => ({ path: r.url().split("/v1/admin/")[1].replace(app, "app"), body: r.postDataJSON() }));
// elsewhere changes the settings as another operator does. The settings of a
// state are its own, so each test that changes some has a state of its own.
async function elsewhere(state: string, path: string, change: (now: any) => object) {
  const at = `${base}/look-${state}/v1/admin/${app}${path}`;
  const now = await (await fetch(at)).json();
  const res = await fetch(at, { method: "PUT", body: JSON.stringify({ revision: now.revision, ...change(now) }) });
  assert.equal(res.status, 200);
}
const saved = (page: Page) => page.locator("[data-sonner-toast]").getByText("Saved", { exact: true }).first().waitFor();
const part = (page: Page, name: string) => page.getByRole("region", { name, exact: true });

describe("the settings of an app", { concurrency: 3 }, () => {
  test("are read without the role for them, and nothing offers a change", async () => {
    for (const state of ["viewer", "moderator"]) {
      const { page, problems, close } = await open(`${app}/settings`, {}, state);
      await page.getByText("Changing them needs the role murmur.settings.").waitFor();
      await part(page, "Limits").getByText("At most 30 within 1 hour").waitFor();
      await part(page, "Webhook").getByText("https://api.example.com/••••").waitFor();
      await part(page, "Keys for backends").getByText("社区后台").waitFor();
      const main = page.getByRole("main");
      assert.equal(await main.getByRole("switch").count(), 0);
      assert.equal(await main.getByRole("textbox").count(), 0);
      assert.equal(await main.getByRole("button", { name: /save|turn|add|new|replace|remove|revoke|delete/i }).count(), 0);
      await main.getByRole("link", { name: "Look at the word list" }).click();
      const words = page.getByRole("textbox", { name: "Words" });
      await words.waitFor();
      assert.ok(await words.evaluate((e: HTMLTextAreaElement) => e.readOnly));
      assert.deepEqual(problems, []);
      await close();
    }
  });

  test("are changed with the role for them alone, which takes nothing down", async () => {
    const { page, close } = await open(`${app}/reports/${id("cas", "advert")}`, {}, "setter");
    await page.locator("[data-slot=record] h2").first().waitFor();
    await page.waitForLoadState("networkidle");
    assert.equal(await page.getByRole("button", { name: "Take down" }).count(), 0);
    await page.keyboard.press("Escape");
    await page.getByRole("navigation").getByRole("link", { name: "App settings" }).click();
    await part(page, "Reactions").getByRole("button", { name: "Add" }).waitFor();
    await close();
  });

  test("reactions are added, moved and removed after what that does is said, and every rule is sent", async () => {
    const { page, problems, close } = await open(`${app}/settings`, {}, "reactions");
    const group = part(page, "Reactions");
    await group.getByLabel("New reaction").fill("Laugh");
    await group.getByRole("button", { name: "Add" }).click();
    await group.getByText("Use lower-case letters").waitFor();
    await group.getByLabel("New reaction").fill("laugh");
    await group.getByLabel("New reaction").press("Enter");
    await group.getByRole("button", { name: "Move Laughs up" }).press("Enter");
    await group.getByRole("button", { name: "Remove Likes" }).click();
    await group.getByRole("switch", { name: "Saved: only the user who set it sees it" }).click();
    await group.getByRole("button", { name: "Save", exact: true }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByText("No longer shown on any post: Likes.").waitFor();
    await dialog.getByText("What they set before stays visible to themselves alone").waitFor();
    assert.deepEqual(await audit(page), []);
    const [{ path, body }] = await Promise.all([sent(page), dialog.getByRole("button", { name: "Save" }).click()]);
    await saved(page);
    assert.equal(path, "app");
    const limits = { posts: { max: 30, windowSeconds: "3600" }, comments: { max: 60, windowSeconds: "600" }, reactions: { max: 0, windowSeconds: "600" }, subscriptions: { max: 200, windowSeconds: "3600" }, reports: { max: 20, windowSeconds: "3600" } };
    assert.deepEqual(body, { revision: "4", enabled: true, rules: { machines: false, userSubscriptions: true, attachmentPrefix: "{author}/", reactions: [{ name: "want", private: false }, { name: "laugh", private: false }, { name: "save", private: false }], reportsEnabled: true, reportKinds: ["spam", "abuse", "spoiler", "privacy", "other"], limits } });
    await group.getByRole("button", { name: "Save", exact: true }).waitFor({ state: "detached" });
    assert.deepEqual(problems, []);
    await close();
  });

  test("each other group is saved for itself, and one leaves what is typed in the next alone", async () => {
    const { page, problems, close } = await open(`${app}/settings`, {}, "groups");
    const save = async (group: string) => (await Promise.all([sent(page), part(page, group).getByRole("button", { name: "Save", exact: true }).click()]))[0].body;
    const files = part(page, "Files of posts");
    await files.getByRole("textbox").fill("{user}/");
    await files.getByText("no braces but those of {author}").waitFor();
    await files.getByRole("textbox").fill("users/{author}/");
    const reporting = part(page, "Reporting");
    await reporting.getByRole("button", { name: "+ Fraud" }).click();
    let body = await save("Reporting");
    assert.deepEqual([body.rules.reportKinds.at(-1), body.rules.attachmentPrefix], ["fraud", "{author}/"]);
    body = await save("Files of posts");
    assert.deepEqual([body.revision !== "4", body.rules.reportKinds.at(-1), body.rules.attachmentPrefix], [true, "fraud", "users/{author}/"]);
    await part(page, "Who takes part").getByRole("switch", { name: "Agents may post and read" }).click();
    body = await save("Who takes part");
    assert.deepEqual([body.rules.machines, body.rules.userSubscriptions], [true, true]);
    const limits = part(page, "Limits");
    await limits.getByLabel("Posts: At most").fill("0");
    await limits.getByRole("button", { name: "Save", exact: true }).click();
    await limits.getByText("Give a whole number from 1 on, or turn the limit off.").waitFor();
    assert.equal(await limits.getByLabel("Posts: At most").evaluate((e) => e === document.activeElement), true);
    await limits.getByLabel("Posts: At most").fill("12");
    await limits.getByRole("combobox", { name: "Posts: unit of time" }).click();
    await page.getByRole("option", { name: "days" }).click();
    await limits.getByRole("switch", { name: "Limit: Comments" }).click();
    await limits.getByText("At most 12 within 1 day").waitFor();
    body = await save("Limits");
    assert.deepEqual([body.rules.limits.posts, body.rules.limits.comments, body.rules.limits.reports], [{ max: 12, windowSeconds: "86400" }, { max: 0, windowSeconds: "600" }, { max: 20, windowSeconds: "3600" }]);
    // Without a reason nobody can report.
    const kinds = reporting.getByRole("button", { name: /^×/ });
    for (let n = await kinds.count(); n > 0; n--) await kinds.first().click();
    await reporting.getByRole("button", { name: "Save", exact: true }).click();
    await reporting.getByText("Add at least one reason").waitFor();
    assert.deepEqual(await audit(page), []);
    assert.deepEqual(problems, []);
    await close();
  });

  test("somebody else's change is not written over, and what was typed stays", async () => {
    const { page, problems, close } = await open(`${app}/settings`, {}, "conflict");
    const files = part(page, "Files of posts");
    const path = files.getByRole("textbox");
    await path.fill("mine/");
    await elsewhere("conflict", "", (now) => ({ enabled: true, rules: { ...now.rules, attachmentPrefix: "theirs/", machines: true } }));
    await files.getByRole("button", { name: "Save", exact: true }).click();
    await files.getByText("Somebody else changed this meanwhile.").waitFor();
    assert.equal(await path.inputValue(), "mine/");
    assert.deepEqual(await audit(page), []);
    await files.getByRole("button", { name: "Load the newest" }).click();
    await page.waitForFunction(() => [...document.querySelectorAll("input")].some((e) => e.value === "theirs/"));
    // Or mine is saved over it, with the rest as it is now.
    await path.fill("mine/");
    await elsewhere("conflict", "", (now) => ({ enabled: true, rules: { ...now.rules, attachmentPrefix: "again/" } }));
    await files.getByRole("button", { name: "Save", exact: true }).click();
    await files.getByRole("button", { name: "Keep mine and go on" }).click();
    const [{ body }] = await Promise.all([sent(page), files.getByRole("button", { name: "Save", exact: true }).click()]);
    await saved(page);
    assert.deepEqual([body.rules.attachmentPrefix, body.rules.machines], ["mine/", true]);
    assert.deepEqual(problems, []);
    await close();
  });

  test("a page with something unsaved asks before it is left", async () => {
    const { page, close } = await open(`${app}/settings`);
    await part(page, "Files of posts").getByRole("textbox").fill("x/");
    await page.getByRole("navigation").getByRole("link", { name: "Posts" }).first().click();
    const dialog = page.getByRole("alertdialog", { name: "Leave without saving?" });
    await dialog.getByRole("button", { name: "Cancel" }).click();
    assert.equal(await part(page, "Files of posts").getByRole("textbox").inputValue(), "x/");
    await page.getByRole("navigation").getByRole("link", { name: "Posts" }).first().click();
    await dialog.getByRole("button", { name: "Leave" }).click();
    await page.getByRole("heading", { name: "Posts", level: 1 }).waitFor();
    await close();
  });

  test("an app is turned off once it is said what that does, and on again", async () => {
    const { page, close } = await open(`${app}/settings`, {}, "turning");
    const status = part(page, "Posts and comments");
    await status.getByRole("button", { name: "Turn off" }).click();
    const dialog = page.getByRole("alertdialog", { name: "Turn off 山隅书店?" });
    await dialog.getByText("its users can neither read nor post").waitFor();
    const [off] = await Promise.all([sent(page), dialog.getByRole("button", { name: "Turn off" }).click()]);
    assert.deepEqual([off.body.enabled, off.body.rules.reactions.length], [false, 3]);
    await status.getByText("Turned off", { exact: true }).waitFor();
    // The other pages know at once.
    await page.getByRole("navigation").getByRole("link", { name: "Overview" }).click();
    await page.getByRole("complementary", { name: "This app is turned off." }).getByRole("link", { name: "Go to the settings" }).click();
    const [on] = await Promise.all([sent(page), status.getByRole("button", { name: "Turn on" }).click()]);
    assert.equal(on.body.enabled, true);
    await close();
  });

  test("an app that somebody else changed is turned off at the second try", async () => {
    const { page, close } = await open(`${app}/settings`, {}, "turning2");
    const status = part(page, "Posts and comments");
    await status.getByRole("button", { name: "Turn off" }).click();
    await elsewhere("turning2", "", (now) => ({ enabled: true, rules: { ...now.rules, machines: true } }));
    const dialog = page.getByRole("alertdialog");
    const again = page.waitForResponse((r) => r.request().method() === "GET" && r.url().endsWith(app));
    await dialog.getByRole("button", { name: "Turn off" }).click();
    await dialog.getByText("Somebody else changed this meanwhile, so nothing was saved.").waitFor();
    await again;
    const [{ body }] = await Promise.all([sent(page), dialog.getByRole("button", { name: "Turn off" }).click()]);
    assert.deepEqual([body.enabled, body.rules.machines], [false, true]);
    await status.getByText("Turned off", { exact: true }).waitFor();
    await close();
  });

  test("settings that cannot be read are saved again, with the usual limits where there are none", async () => {
    const { page, close } = await open(`apps/${notes}/settings`, {}, "off");
    await page.getByRole("complementary", { name: "The settings of this app cannot be read." }).getByText("murmur does not serve the app").waitFor();
    assert.equal(await part(page, "Limits").count(), 0);
    await page.getByRole("button", { name: "Save the settings again" }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByText("without reactions and reporting, and with the usual limits").waitFor();
    // As another run of this page looks at the state as it is, nothing is saved.
    await page.route("**/v1/admin/apps/**", (r) => (r.request().method() === "PUT" ? r.fulfill({ status: 503, body: "{}" }) : r.continue()));
    const [{ body }] = await Promise.all([sent(page), dialog.getByRole("button", { name: "Save" }).click()]);
    assert.equal("limits" in body.rules, false);
    await close();
  });

  test("an app is added by its ID, and deleted by typing it", async () => {
    const { page, problems, close } = await open(app, {}, "adding");
    await page.getByRole("button", { name: "App: 山隅书店. Switch" }).click();
    await page.getByRole("menuitem", { name: "Set up app" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("App ID").fill("nothing");
    await dialog.getByRole("button", { name: "Set up app" }).click();
    await dialog.getByText("ward has no app with this ID.").waitFor();
    assert.deepEqual(await audit(page), []);
    const made = "01a2a202-1111-7222-8333-444455556666";
    await dialog.getByLabel("App ID").fill(made);
    await dialog.getByRole("button", { name: "Set up app" }).click();
    await page.waitForURL(new RegExp(`${made}/settings$`));
    await part(page, "Reactions").getByText("None: users cannot react to posts.").waitFor();
    await page.getByRole("button", { name: "Delete app" }).click();
    await dialog.getByLabel("Type the app ID to confirm").fill("yes");
    await dialog.getByRole("button", { name: "Delete" }).click();
    await dialog.getByText("This is not the ID of this app.").waitFor();
    assert.deepEqual(await audit(page), []);
    await dialog.getByLabel("Type the app ID to confirm").fill(made);
    await dialog.getByRole("button", { name: "Delete" }).click();
    await page.waitForURL((u) => /^#\/apps\/[^/]+$/.test(u.hash) && !u.hash.includes(made));
    await page.getByRole("button", { name: /^App: / }).click();
    assert.equal(await page.getByRole("menuitem", { name: made }).count(), 0);
    assert.deepEqual(problems, []);
    await close();
  });

  test("an app that was used cannot be deleted, which is said", async () => {
    const { page, close } = await open(`${app}/settings`);
    await page.getByRole("button", { name: "Delete app" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Type the app ID to confirm").fill(shop);
    await dialog.getByRole("button", { name: "Delete" }).click();
    await dialog.getByRole("alert").getByText("This app has been used").waitFor();
    await close();
  });

  test("a murmur without an app offers to add the first", async () => {
    const { page, close } = await open("", {}, "none");
    await page.getByRole("main").getByRole("button", { name: "Set up app" }).click();
    await page.getByRole("dialog").getByLabel("App ID").waitFor();
    await close();
  });
});

describe("keys and secrets", { concurrency: 3 }, () => {
  test("a new key is shown once and kept nowhere, and one is revoked", async () => {
    const { page, problems, close } = await open(`${app}/settings`, {}, "keys");
    const keys = part(page, "Keys for backends");
    await keys.getByRole("button", { name: "New key" }).click();
    await page.getByRole("dialog").getByLabel("Name").fill("shop-api");
    await page.getByRole("dialog").getByRole("button", { name: "Create" }).click();
    const shown = page.getByRole("dialog", { name: "The key shop-api is ready" });
    const secret = await shown.locator("code").innerText();
    assert.match(secret, /^murmur_sk_/);
    assert.deepEqual(await audit(page), []);
    await shown.getByRole("button", { name: "I've saved it" }).click();
    await keys.getByText("shop-api").waitFor();
    assert.equal(await page.getByText(secret).count(), 0);
    assert.ok(!(await page.evaluate(() => location.href + JSON.stringify({ ...localStorage, ...sessionStorage }))).includes(secret));
    await keys.getByRole("button", { name: "Revoke shop-api" }).click();
    const dialog = page.getByRole("alertdialog", { name: "Revoke shop-api?" });
    await dialog.getByText("can no longer call murmur").waitFor();
    await dialog.getByRole("button", { name: "Revoke" }).click();
    await keys.getByText("shop-api").waitFor({ state: "detached" });
    assert.deepEqual(problems, []);
    await close();
  });

  test("the ward key is checked, replaced and removed", async () => {
    const { page, close } = await open(`${app}/settings`, {}, "ward");
    const row = part(page, "ward key");
    await row.getByRole("button", { name: "Replace" }).click();
    const dialog = page.getByRole("dialog");
    const field = dialog.getByLabel("Secret key");
    assert.deepEqual([await field.getAttribute("type"), await field.getAttribute("autocomplete")], ["password", "new-password"]);
    await field.fill("rk_other");
    await dialog.getByRole("button", { name: "Save" }).click();
    await dialog.getByText("ward does not know this as a key of this app.").waitFor();
    await field.fill("rk_0123456789abcdef");
    await dialog.getByRole("button", { name: "Save" }).click();
    await row.getByText("Saved, ••••cdef").waitFor();
    await row.getByRole("button", { name: "Remove" }).click();
    const [{ path, body }] = await Promise.all([sent(page, "POST"), page.getByRole("alertdialog").getByRole("button", { name: "Remove" }).click()]);
    assert.deepEqual([path, body], ["app:setWardKey", { key: "" }]);
    await row.getByText("Not set").waitFor();
    await close();
  });

  test("a webhook keeps the secrets that are not replaced, and says what a new one does", async () => {
    const { page, problems, close } = await open(`${app}/settings`, {}, "hooks");
    const hook = part(page, "Webhook");
    await hook.getByRole("checkbox", { name: /A new public reaction/ }).click();
    const save = hook.getByRole("button", { name: "Save", exact: true });
    const [kept] = await Promise.all([sent(page), save.click()]);
    assert.deepEqual(kept, { path: "app/webhook", body: { revision: "3", enabled: true, settings: { events: "post.created, post.deleted, comment.created, comment.deleted, reaction.added, report.created" }, secrets: {}, keepSecrets: ["previous_secret", "secret", "url"] } });
    await save.waitFor({ state: "detached" });
    await hook.getByRole("button", { name: "Replace: Address" }).click();
    await hook.getByLabel("Address", { exact: true }).fill("http://10.0.0.4/hook");
    await save.click();
    await hook.getByText("This address is in an internal network").waitFor();
    assert.equal(await hook.getByLabel("Address", { exact: true }).getAttribute("aria-invalid"), "true");
    await hook.getByLabel("Address", { exact: true }).fill("https://new.example.com/hook");
    await hook.getByRole("button", { name: "Replace: Signing secret" }).click();
    await hook.getByRole("button", { name: "Generate" }).click();
    const secret = await hook.getByLabel("Signing secret", { exact: true }).inputValue();
    await hook.getByRole("button", { name: "Copy" }).waitFor();
    await hook.getByRole("button", { name: "Remove: Previous signing secret" }).click();
    await save.click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByText("a backend that still has the old one refuses them").waitFor();
    await dialog.getByText("no longer signed with the previous secret").waitFor();
    assert.deepEqual(await audit(page), []);
    const [next] = await Promise.all([sent(page), dialog.getByRole("button", { name: "Save" }).click()]);
    assert.deepEqual([next.body.secrets, next.body.keepSecrets], [{ url: "https://new.example.com/hook", secret }, []]);
    await hook.getByText("Saved, https://new.example.com/••••").waitFor();
    assert.equal(await page.locator("input").evaluateAll((all, s) => all.some((e) => (e as HTMLInputElement).value === s), secret), false);
    assert.deepEqual(problems, []);
    await close();
  });

  test("a webhook is turned off, deleted and set up anew", async () => {
    const { page, close } = await open(`${app}/settings`, {}, "hooks2");
    const hook = part(page, "Webhook");
    await hook.getByRole("button", { name: "Turn off" }).click();
    let dialog = page.getByRole("alertdialog", { name: "Turn off the webhook?" });
    const [off] = await Promise.all([sent(page), dialog.getByRole("button", { name: "Turn off" }).click()]);
    assert.deepEqual([off.body.enabled, off.body.settings, off.body.keepSecrets.length], [false, { events: "post.*, comment.*, report.created" }, 3]);
    await hook.getByText("Turned off").waitFor();
    await hook.getByRole("button", { name: "Delete" }).click();
    dialog = page.getByRole("alertdialog", { name: "Delete the webhook?" });
    await dialog.getByRole("button", { name: "Delete" }).click();
    await hook.getByText("Not set up").waitFor();
    await hook.getByRole("button", { name: "Set up and turn on" }).click();
    assert.equal(await hook.getByText("Fill this in.").count(), 2);
    assert.deepEqual(await audit(page), []);
    await hook.getByLabel("Address", { exact: true }).fill("https://api.example.com/hook");
    await hook.getByRole("button", { name: "Generate" }).click();
    const [first] = await Promise.all([sent(page), hook.getByRole("button", { name: "Set up and turn on" }).click()]);
    assert.deepEqual([first.body.revision, first.body.enabled, first.body.settings], ["0", true, {}]);
    await hook.getByText("On", { exact: true }).waitFor();
    await close();
  });
});

// paste puts a long text in the place of what a field has, as somebody does who
// has it in a file. Playwright's fill takes minutes for so many lines.
async function paste(page: Page, field: Locator, text: string) {
  await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.evaluate((t) => navigator.clipboard.writeText(t), text);
  await field.focus();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.press("ControlOrMeta+v");
}

describe("the word list", { concurrency: 3 }, () => {
  test("leads to the line that murmur finds wrong", async () => {
    const { page, problems, close } = await open(`${app}/settings/words`, {}, "words");
    const words = page.getByRole("textbox", { name: "Words" });
    const save = page.getByRole("button", { name: "Save", exact: true });
    const selected = () => words.evaluate((e: HTMLTextAreaElement) => e.value.slice(e.selectionStart, e.selectionEnd));
    await page.getByText("6 words · 1 exception").waitFor();
    await words.fill("one\n[ads\ntwo\n");
    await save.click();
    await page.getByText("Line 2: a heading that starts with [ has to end with ].").waitFor();
    assert.deepEqual(await audit(page), []);
    await page.getByRole("button", { name: "Go to line 2" }).click();
    assert.equal(await selected(), "[ads");
    await words.fill("one\n---\ntwo\n");
    await save.click();
    await page.getByRole("button", { name: "Go to line 2" }).click();
    assert.equal(await selected(), "---");
    await page.getByRole("button", { name: "Is refused" }).click();
    await words.fill("one\ntwo\n");
    const [{ path, body }] = await Promise.all([sent(page), save.click()]);
    assert.deepEqual([path, body], ["app/wordList", { revision: "2", mode: "WORD_LIST_MODE_REJECT", words: "one\ntwo\n" }]);
    await saved(page);
    await save.waitFor({ state: "detached" });
    // Without a word there is nothing to refuse, and the words are gone for good.
    await words.fill("# none");
    await save.click();
    await page.getByText("Add a word, or have texts left alone.").waitFor();
    await page.getByRole("button", { name: "Is left alone" }).click();
    await save.click();
    await page.getByRole("alertdialog").getByText("murmur keeps no copy").waitFor();
    await page.getByRole("alertdialog").getByRole("button", { name: "Save" }).click();
    await page.getByText("0 words").waitFor();
    assert.deepEqual(problems, []);
    await close();
  });

  test("somebody else's words are not written over", async () => {
    const { page, close } = await open(`${app}/settings/words`, {}, "words2");
    const words = page.getByRole("textbox", { name: "Words" });
    await words.fill("mine");
    await elsewhere("words2", "/wordList", () => ({ mode: "WORD_LIST_MODE_MASK", words: "theirs" }));
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await page.getByText("Somebody else changed this meanwhile.").waitFor();
    assert.equal(await words.inputValue(), "mine");
    await page.getByRole("button", { name: "Load the newest" }).click();
    await page.waitForFunction(() => document.querySelector("textarea")?.value === "theirs");
    await close();
  });

  test("of 1 MB is typed in, searched and saved without a wait", async () => {
    const { page, problems, close } = await open(`${app}/settings/words`, {}, "words3");
    const words = page.getByRole("textbox", { name: "Words" });
    const lines = Array.from({ length: 125_000 }, (_, i) => `w${i.toString(36).padStart(6, "0")}`);
    await paste(page, words, lines.join("\n"));
    await page.getByText("125,000 words").waitFor();
    const slowest = await words.evaluate((e: HTMLTextAreaElement) => {
      e.focus();
      e.setSelectionRange(80, 80);
      let most = 0;
      for (let i = 0; i < 10; i++) {
        const from = performance.now();
        document.execCommand("insertText", false, "x");
        void e.scrollHeight;
        most = Math.max(most, performance.now() - from);
      }
      return most;
    });
    assert.ok(slowest < 400, `a key took ${slowest} ms`);
    const find = page.getByRole("searchbox", { name: "Find in the list" });
    await find.fill(lines[99_999].toUpperCase());
    await find.press("Enter");
    await page.getByText("Line 100,000").waitFor();
    assert.ok(await words.evaluate((e) => e.scrollTop > 1_000_000));
    assert.ok(await find.evaluate((e) => e === document.activeElement));
    const [{ body }] = await Promise.all([sent(page), page.getByRole("button", { name: "Save", exact: true }).click()]);
    assert.equal(body.words.split("\n").length, 125_000);
    await saved(page);
    await paste(page, words, `${lines.join("\n")}${"x".repeat(100_000)}`);
    await page.getByText("The list is too long: at most 1 MB.").waitFor();
    assert.deepEqual(problems, []);
    await close();
  });
});

test("every control of the queue is reached by the keyboard, and shows that it has the focus", async () => {
  const { page, close } = await open(`${app}/reports`);
  await page.getByRole("table").getByRole("link").first().waitFor();
  const reached: string[] = [];
  for (let i = 0; i < 60; i++) {
    await page.keyboard.press("Tab");
    const at = await page.evaluate(() => {
      const e = document.activeElement as HTMLElement;
      if (!e || e === document.body) return null;
      const s = getComputedStyle(e);
      const seen = (s.outlineStyle !== "none" && s.outlineWidth !== "0px") || s.boxShadow.replace(/rgba\(0, 0, 0, 0\)[^,]*,?/g, "").trim() !== "" || !!e.closest("[class*=focus-within],[class*=has-]");
      return { name: (e.getAttribute("aria-label") ?? e.textContent ?? "").trim() || e.getAttribute("placeholder") || e.tagName, seen };
    });
    if (!at) break;
    assert.ok(at.seen, `${at.name} shows the focus`);
    reached.push(at.name);
  }
  for (const name of ["Reports", "Waiting", "Author's user ID", "01a2a202…dcd22b"]) assert.ok(reached.includes(name), `${name} is reached, of ${reached}`);
  await close();
});
