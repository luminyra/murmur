# murmur console

The web console of [murmur](../README.md#operators): a single-page application that calls murmur's `AdminService` as an operator who signed in at [ward](https://github.com/luminyra/ward). It is a static site, built and deployed apart from murmur.

It is for whoever looks after a community. For one app at a time it shows which reports wait, what was posted and by whom, what one user did, and what operators did. An administrator dismisses reports and takes posts and comments down; an operator with the role for settings adds apps and sets them up; everyone else reads.

## Build

Node 24 and pnpm, which `package.json` pins:

```sh
pnpm install --frozen-lockfile
pnpm build          # dist/
pnpm lint && pnpm types:check && pnpm test
```

For live reloading against a running murmur, `MURMUR_SERVER=http://127.0.0.1:8080 pnpm dev` serves the console and proxies `/v1/` to murmur. It needs a `public/config.json`, which git ignores, with `"server": "/"`, and the dev server's address registered as [below](#configure).

## Code

The console has the [console look](https://github.com/luminyra/theme#console-look), which is `console.css` of [@luminyra/theme](https://github.com/luminyra/theme). Its shell, tables, forms, dialogs and overview parts, and signing in at ward, are [@luminyra/console](https://github.com/luminyra/theme/tree/main/console), which Luminyra's consoles share. Those parts are not in this repository: a change to one is made there, and `package.json` names the commit it comes from. `src/components` holds what only this console has. They are [shadcn/ui](https://ui.shadcn.com) on [Base UI](https://base-ui.com) in a [TailAdmin](https://tailadmin.com)-like layout, plum as the brand color (others can be picked), [TanStack](https://tanstack.com) Router, Query and Table, [react-hook-form](https://react-hook-form.com) with [zod](https://zod.dev), [Recharts](https://recharts.org), [i18next](https://www.i18next.com) and [Motion](https://motion.dev). Text is in `src/locales/en.json` and `zh.json`, set in IBM Plex Sans, bundled from [Fontsource](https://fontsource.org).

`pnpm look` serves the console over made-up data, and lets everyone in; no murmur or ward has to run. What is opened, taken down, settled and set there counts until it stops. The cookie `look` shows other states, such as `viewer`, `reported`, `off` or `broken` (`look/mock.ts`). `pnpm test:browser` builds that and opens every page and its states, in both languages and schemes and at three widths, under the policy of `deploy/nginx.conf.template`, and checks them with axe and by the keyboard; run `pnpm exec playwright install chromium` once before.

`src/features` holds a folder per page, `src/components` the parts pages share, and `src/lib` the API client, signing in, the queries and the logic that `pnpm test` covers. Four rules are worth knowing:

- **Opened once.** murmur records each time an admin reads something that is not for everyone. So the console says so and asks first (`src/hooks/use-opened.ts`), asks murmur once, and never again by itself: not when the window is looked at again, nor after a change, which it works into what is open (`src/hooks/use-changes.ts`, `src/lib/after.ts`). A reload forgets what was opened. For whom a thing is, the lists say; after a reload, or by a link from elsewhere, nothing does, and the console asks also before what turns out to be for everyone.
- **Why there is no text.** murmur's `withheld` is worded in one place, `withheld` in the locales, and shown wherever a text would be.
- **All of it, at a revision.** A save of settings sends everything that murmur sent, with what was changed, as murmur turns off what is left out (`src/lib/rules.ts`, `src/lib/webhook.ts`). What is typed is kept apart from what is saved, with the revision that it was typed on (`src/hooks/use-draft.ts`): when somebody else was faster, nothing is lost and the operator chooses. A new secret stays in its form or dialog, and never gets into the address, the storage or a toast.
- **Words of the app.** An app names its reactions, its kinds of report and its audiences. The console words the usual reactions and kinds, `kinds` and `reactions` in the locales, and shows any other as the app writes it. Users are IDs: murmur knows no names.

The oldest open cases on the overview are the oldest of the 100 that were reported last, which the page says when there are more.

## In bridge

[bridge](https://github.com/luminyra/bridge), the console of all services, shows these pages too. It installs this directory from git as `murmur-console` and imports `murmur-console/embed` (`src/embed.tsx`): the whole console without its frame, a card for its first page, and what murmur knows of one user (`src/features/embed`). bridge signs the operator in and picks the app, by its ID at ward, under which it was [added](../README.md#apps) to murmur. [Embedding a console](https://github.com/luminyra/theme/blob/main/console/README.md#embedding-a-console) says how the two fit together. `src/app.tsx` and `src/main.tsx` are of the console that stands alone.

## Configure

`config.json`, beside `index.html`, names ward, the console's app there and murmur:

```json
{ "issuer": "https://auth.example.com", "client_id": "<the console's app>", "server": "https://murmur.example.com" }
```

- `issuer` is ward's `issuer`, where operators sign in, the same as murmur's `auth.issuer`.
- `client_id` is the ID of the console's app in ward, the same as murmur's `console.app`.
- `server` is where murmur's API (`http.addr`) is reached: an address, whose murmur lists the console's origin in `console.cors_origins`, or `/` for the console's own origin behind one reverse proxy that passes `/v1/admin/` on.
- `look_domain`, optional, is the domain above ward and the consoles of a deployment, such as `example.com`, and the same in all of them and in ward's configuration. What is picked in one console, the language, the theme color and the light or dark scheme, and the language or the scheme picked on ward's login page, are then [those of all](https://github.com/luminyra/theme/tree/main/console#one-look-in-all-of-a-deployments-consoles). Without it each console keeps its own.

The app in ward is one of its own, with nobody but operators, and needs:

- the console's address, such as `https://murmur-console.example.com/`, as a redirect URI and a post-logout redirect URI;
- the console's origin among its allowed origins, for the token endpoint;
- no sign-up, so that nobody makes themselves an account;
- users with the role `murmur.admin`, who may open what is not for everyone, take down and settle, or `murmur.viewer`, who may only read. `murmur.settings` may [add, change and delete apps](../README.md#apps), and reads the rest as a viewer does. Neither it nor `murmur.admin` includes the other.

The console has no sign-in form: without a session it goes straight to ward's login page, and comes back to the page that was asked for. A page of its own shows only when that failed, or when the operator has no role. It is an OpenID Connect public client: the authorization code flow with PKCE (`S256`), `state` and `nonce` (`src/lib/ward.ts` sets it up; the flow is `lib/ward` and `lib/oidc` of `@luminyra/console`). The tokens stay in the tab's sessionStorage, the access token is renewed a minute before it expires, and signing out goes through ward's logout. No secret of ward's or murmur's is in the console. What an operator may do is decided by murmur at every call; the console only leaves out the buttons.

## Deploy

Upload `dist/` and a `config.json` to any static host or CDN, or run the nginx image:

```sh
docker build -t murmur-console .
docker run -p 8080:80 -e WARD_ISSUER=https://auth.example.com -e MURMUR_CONSOLE_APP=<the console's app> \
  -e MURMUR_SERVER=https://murmur.example.com murmur-console
```

The image writes `config.json` from the three variables, all required, and the optional `LOOK_DOMAIN` at start and serves the console with the headers below. On another host, set them yourself:

- `Content-Security-Policy: default-src 'self'; img-src 'self' data: https://images.luminyra.dev https://auth.example.com; style-src 'self'; script-src 'self'; connect-src 'self' https://auth.example.com https://murmur.example.com; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`, with ward's and murmur's origins in `connect-src`, and ward's in `img-src`, for the icons of apps;
- `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff` and `X-Frame-Options: DENY`;
- `Cache-Control: no-cache` for `index.html`, `no-store` for `config.json`, and a long immutable lifetime for `assets/`, whose names carry their content hash.

Serve it over HTTPS: the access token travels in every request's `Authorization` header, and browsers offer the cryptography that signing in needs to secure origins alone.
