/*
 * Builds the console and opens it on the made-up data of look/, under the
 * policy it is served with: every page in both languages and schemes, at three
 * widths, through axe; its other states; what is opened, and that it is asked for
 * once; what is taken down and settled; and a walk by the keyboard.
 *
 *   pnpm exec playwright install chromium && pnpm test:browser
 */
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import path from "node:path";
import { after, before, describe, test } from "node:test";
import { type Browser, type BrowserContextOptions, chromium, type Page } from "playwright";
import { build, preview, type PreviewServer } from "vite";

const axe = await readFile(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8");
const shop = "01a2a202-8d43-7a49-bd6d-8588e016ad4d";
const notes = "01a2a202-8d51-76f5-a2d8-edf9261bb394";
const buyer = "01a2a202-8db2-72e1-b280-002527dc3780";
const app = `apps/${shop}`;
// The IDs that look/mock.ts gives to some of its things.
const id = (prefix: string, name: string) => `${prefix}_${name.padEnd(26, "2")}`;
const pages = ["", app, `${app}/reports`, `${app}/reports?state=settled`, `${app}/reports/${id("cas", "advert")}`, `${app}/posts`, `${app}/posts?state=down`, `${app}/posts/${id("pst", "window")}`, `${app}/comments`, `${app}/comments/${id("cmt", "rude")}`, `${app}/users/${buyer}`, `${app}/users/nobody-1`, "audit", `apps/${notes}/reports`, "nowhere"];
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
    return violations.flatMap((v: { id: string; nodes: { target: string[]; failureSummary: string }[] }) => v.nodes.map((n) => `${v.id} ${n.target}: ${n.failureSummary.split("\n")[1]}`));
  });
}

async function sound({ page, problems }: { page: Page; problems: string[] }) {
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
    for (const state of ["empty", "error", "slow", "denied", "viewer", "reported"]) {
      test(`when the API is ${state}`, async () => {
        for (const address of state === "denied" ? [""] : [app, `${app}/reports`, `${app}/posts/${id("pst", "club")}`, `${app}/users/${buyer}`, "audit"]) {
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
    await page.getByRole("navigation").getByRole("link", { name: "Posts" }).first().click();
    await page.getByRole("heading", { name: "Posts", level: 1 }).waitFor();
    await page.goBack();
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
    const dialog = page.getByRole("dialog");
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
    assert.equal(await page.getByRole("navigation").getByLabel("5 cases are waiting").count(), 1);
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
