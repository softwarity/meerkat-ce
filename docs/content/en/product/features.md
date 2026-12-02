---
title: What it does
section: The product
order: 3
summary: Every capability of the gateway, domain by domain, with the state read from the code.
---

# What it does

Meerkat takes care of what every application needs and no team should write
twice. Here is the whole product, domain by domain.

**Enterprise** marks what the free Community image does not include. *partly*
marks a capability you can use today, with a named part still to come: what is
missing from each is on the [roadmap](/project/roadmap). What the
same list costs when you assemble it yourself is in
[the case for Meerkat](/product/the-case), and what each capability takes
without Meerkat, line by line, in [What Meerkat does](/docs/capabilities).

## Sign-in and identity

The pages your users see, served by the gateway, in your colours: some forty
pages an API gateway leaves to each application, written once here. See
[the built-in pages](/docs/customise/built-in-pages).

**Why the gateway?** Every request crosses the gateway before it reaches an application, so it is the one place where a person can be stopped, asked who they are, and let through once for all of them. Signed in at the door, a user is signed in everywhere behind it, and no service holds a password, a second factor or a session of its own to get wrong.

Read more: [How someone signs in](/docs/auth/overview), and [single sign-on for your other tools](/product/single-sign-on).

![Application, Built-in pages, Theme: six source colours, the contrast level and the fonts, with the sign-in page previewed in dark and light beside them](img/console/built-in-pages-theme.webp)

- **Getting in**: sign-in by password, passkey, emailed code or an external authority; sign-up with address confirmation; forgotten password; an expired link that says what to do next.
- **Securing the account**: authenticator app enrolment and challenge, recovery codes, passkeys, trusted browsers, sign-in approval on a phone.
- **Managing the account**: profile, password, address, active sessions, sign-in history, API tokens.
- **Being let in, or not, clearly**: the choice of a tenant and a group, a waiting room for an account with no access yet, refusals that say why and whom to contact, a maintenance page that reloads by itself when it ends.
- **On every one of these pages**: 22 languages, any translation corrected or a language added from the console; your theme, light and dark, the contrast of every text measured by the test suite; your logo and background; a preview of each page in the console; emails in the same colours.
- **More page arrangements** - split, drawer, banner, bare - and the Meerkat mark removed from the pages you serve. **Enterprise**
- **Themes made the way Material Theme Builder makes them**: six source colours, three contrast levels, its JSON file in and out, and the fonts served by the gateway itself - nothing fetched from a CDN.
- **Passwords** with a configurable policy and history, brute-force protection shared by every node, and messages that never reveal whether an account exists.
- **TOTP second factor** with QR code and recovery codes, email code fallback, trusted browsers.
- **MFA enforced** globally, per authority or per user. *partly*
- **WebAuthn passkeys**: security key, fingerprint, Windows Hello, as a first factor. Still to come: recovering an account whose only passkey is lost. *partly*
- **OIDC and GitHub federation**: Entra ID, Okta, Google, Keycloak or any compliant IdP, for the first factor.
- **SAML 2.0** for directories that offer nothing else (ADFS, Entra ID, Okta, Shibboleth): signed assertions, a replayed one refused on every node. **Enterprise**
- **LDAP and Active Directory**, and group rules: a directory group, a GitHub team or an OIDC claim becomes a membership and roles. **Enterprise**
- **The OpenID provider of your other tools**: an application that only knows how to sign in against an OpenID provider - a broker's console, a database UI - signs its people in through the gateway. The route decides who and with which roles, a client's secret is drawn, given by the application or none, and a sign-in can be tried for anyone from the console. [More](/docs/auth/oidc-provider) **Enterprise**
- **Sign in by e-mail code**: a one-time code instead of the password, valid ten minutes in the browser that asked for it, with the second factor still applied. Off until you turn it on. *partly*
- **API tokens**, personal and machine-to-machine, with the secret shown only once.
- **Accounts** with a validity window in days, custom fields for your domain passed to applications, and security e-mails to the account's owner: after repeated failed sign-ins, and when the password or the address changes.

## Access and tenants

Who reaches what, decided at the door, never inside each application.

**Why the gateway?** It is the only component that sees every request and already knows who sent it. Deciding there, a rule written once holds for every service, the one written last year in another language included; and a request refused at the door never reaches the code that might have forgotten to check.

Read more: [Authenticating and authorising](/docs/access/overview).

![Endpoint security in the console: each operation of a route's OpenAPI description with the rule that protects it](img/console/endpoint-security.webp)

- **Hierarchical roles** and per-tenant role groups, cumulative or picked at sign-in.
- **Customer tenants** isolated by the gateway, admin or user members, tenant picked at sign-in. One tenant is free; several tenants are **Enterprise**.
- **Per-route access** on tenant, role and account; a refusal lands on a page that explains, never on a line of text.
- **Per-endpoint security** derived from the service's OpenAPI spec, edited in a Swagger-like console.
- **The roles the application declares**, read from its own spec, shown per operation, imported into the catalogue in one click and forwarded under the application's names, only to those who hold them.
- **Delegated administration with clear boundaries**: super-admin, infrastructure admin, application admin, tenant admin, and self-service for each user.
- **Access time windows** for the whole gateway, a tenant, an account, a member or a group, by day, date and time zone; a session ends when its window closes. **Enterprise**
- **Identity passed to your services** as headers, as `REMOTE_USER` (the header that Spring and CGI applications read for the signed-in user) or as a signed JWT (ES256, EdDSA, RS256), with published keys that rotate without downtime; you choose which roles each service receives.

## Scheduled calls

The gateway calls your services at the hour you name, with no broker to install.

**Why the gateway?** A scheduled call is a request like any other: it needs an address, an identity and the rules in front of the service. The gateway has all three already and runs on every node, so it makes the call with no cron container, no service account and no broker beside it, and keeps the history where the rest of the traffic is.

Read more: [Scheduled calls](/product/scheduled-calls), then [the documentation](/docs/operations/scheduler).

![The Scheduler screen: each schedule with its cadence, its next run and how its last run ended](img/console/scheduler.webp)

- **A schedule is a route, a path and a cadence**: an interval, a cron calendar in a time zone, or a single date for a delayed action. The call goes through the front door, so every rule in front of the service applies to it.
- **No service account to create**: the call carries the roles the schedule asks for, and reaches exactly what those roles reach. A service can create and manage its own schedules through the API.
- **Reliable**: every call is made at least once, with an identifier to spot duplicates, even if a gateway stops mid-call. A long job reports its progress instead of holding a request open for hours.
- **Patient with a service that is not ready**: the answers that usually mean "a moment too early" are retried, and a service can say when to call back.
- **Nothing to install**: no broker, no lock; in a cluster the calls spread over the nodes.
- **A live console screen**: pause, run now, remove, and the history of every run - when, how it ended, what answered - with a failed one run again in one click.

## Notifying your users

A service tells its users something, and they see it in whichever application they have open. **Enterprise** *partly*

**Why the gateway?** A service knows what happened, but not who is looking nor where. The gateway knows both: who is signed in, in which tenant, with which roles, and which page is open in front of them, since it served that page. The service says what, the gateway finds who and where.

Read more: [Notifying your users](/product/notifications), then [the documentation](/docs/operations/notifications).

![An application page with the notifications drawer open from the bell of the navigation bar: each message with its source, its time and its action](img/console/notifications-drawer.webp)

- **One request from the service**: a title, a text, a link to the detail and one action, named by the service and the path it already knows; the gateway finds the public address.
- **Seen where people work**: a count on the account button or the portal bar, a snackbar on the page in front of them, a desktop notification when the tab is in the background, a mail if asked, and a page that lists them all.
- **Only to those who may act on it**: the audience is the tenant's members, narrowed to roles or names, and to the people who may open what it leads to.
- **Acknowledged when it matters**: by one reader for everyone, or by each of them; the service is called back at each acknowledgement, and the audit trail keeps who and when.
- **Every tenant at once**: one message, a copy per tenant, and a person in several of them sees it once.
- **Turned on in three places**: root, the application admin and each tenant's admin, each able to turn it off for their part.

## Your applications on the phone

The Meerkat app puts your applications and their notifications on your users' phones and tablets, without publishing an app. **Enterprise**

**Why the gateway?** The gateway already signs your users in, knows what their access opens, serves your pages and routes your notifications. One app that pairs with it, published by Softwarity, then carries all of it to the phone, and you never face a store.

Read more: [Meerkat Companion](/product/companion), then [the documentation](/docs/mobile/overview).

![Application, Mobile in the console: the pages offered on phones, in the order of the menu, and the app's menu previewed beside them](img/console/mobile-phone.webp)

- **Your pages, signed in, nothing published**: a phone menu and a tablet menu declared in the console, previewed there, each person seeing only what their access opens, under the app's header in your application's name and colours.
- **Native notifications**: what your services publish reaches the phone even with the app closed, sealed end to end for each device; acknowledge and actions work from the phone.
- **Sign-in approval**: a second factor, two digits shown by the sign-in page, typed on the phone, signed by its biometrics. In every edition, Community included: the phone goes through Softwarity's push relay and never needs to reach the gateway.
- **Open on my phone**: the page open in the browser opens in the app, from a phone icon in the portal bar or an entry in the account button.
- **Several accounts and tenants on one phone**, unread counts, light or dark and the language in the app's header, a Home Screen shortcut per application.
- **Paired from the profile**: a QR code, then the code the phone shows, after the person confirmed it is them; an administrator sees and removes the paired phones.

## Routing and traffic protection

A complete API gateway, run from the console.

**Why the gateway?** Routing is its first job, and doing it where identity is known is what makes the rules sharp: a limit per user or per tenant, a canary for one role, a maintenance page with a door for administrators all need to know who is asking, which a plain proxy does not.

Read more: [Routes](/docs/concepts/routes), and what a request costs in
[performance](/product/performance).

![The Routes screen: every route in order, what it matches, where it goes and whether it is on](img/console/routes-list.webp)

- **Routes changed live**, with no restart, propagated to every node within a second.
- **11 predicates and 34 filters**: path, host, header, cookie, method, weight for canaries, time window; request and response rewriting.
- **Rate limiting** per route, user, token, tenant or address, several limits at once; **per-endpoint quotas**; standard 429 response. In a cluster, each node counts on its own for now. *partly*
- **Circuit breaker, timeouts** at three levels, and service health in the console: a heart per route, from discovery or a TCP check, and real traffic.
- **WebSocket, gRPC and body streaming** end to end; a gRPC call is counted by its `grpc-status`, not by the 200 it rides on. *partly*
- **Service discovery** for Docker, Swarm and Kubernetes when creating a route: the editor offers the services it finds, with their ports, and on Kubernetes the namespaces it may read.
- **Routing tester**: compose a sample request and see which route takes it, and why.
- **Maintenance page** per route or for the whole platform in one move, translated, with a door for administrators.
- **Answers from a template**: a route can answer by itself with content built from the signed-in user, in the format an application expects - its identity contract configured rather than coded.
- **Files served by a route**: upload a font, a stylesheet, a script or an image and the route answers it under its path, with its type, a validator so browsers re-download it only when it changes (ETag), and the headers that let other origins load it (CORS) - for the UI that needs a resource nothing behind the gateway serves, offline above all.

## Inside your applications, untouched

What the gateway adds to the pages it serves.

**Why the gateway?** It serves every page, so it can add the same thing to all of them on the way out: one user button, one menu, one idea of who is signed in, across applications written by different teams in different frameworks. Done inside each application, it is done in each, and kept in step forever.

Read more: [Inside your applications](/product/inside-your-applications), then [what the gateway injects](/docs/concepts/data-plane-chrome).

![Application, Portal in the console: the Portal mode chosen, the bar's settings, and a live preview of the navigation bar with its modules (Enterprise)](img/console/portal.webp)

- **Injected user button**: profile, sign-out, tenant switch, language, light or dark.
- **Application menu** in the user button, grouped by container, showing only what access rights allow.
- **Navigation portal** across your applications, as a bar or a rail. **Enterprise**
- **Hide UI by role** in pure CSS: the gateway writes the caller's roles into the page it serves, as class names or an attribute, so a stylesheet rule hides a button from whoever lacks a role, from the first paint.
- **Your own CSS and JavaScript per route**, written in the console or uploaded as files, placed at the start or end of the head or at the end of the body, in the order you set.
- **Issue reporting**: screenshot, console, technical context, tracked in the admin console.
- **Real-time channel** over WebSocket to applications, with no prior integration.
- **Nothing personal in caches**: any page carrying an identity is made non-storable, whatever the application says.

## Platform security

The building blocks usually installed alongside.

**Why the gateway?** It holds the edge: the TLS connection ends there, the secrets the routes need are read there, the headers that protect a browser are written there. Built in, these pieces share one key, one console and one audit trail, instead of three products to install, patch and wire together.

Read more: [The vault](/docs/operations/vault).

![The vault in the console: secrets sealed at rest and plain values, each referenced by name](img/console/vault.webp)

- **TLS certificates** plane by plane - generated, imported or signed on request, each with its names, a wildcard or an IP - added on the console, the applications or the internal plane, HTTPS ports opened live.
- **Automatic certificates** through ACME: Let's Encrypt, ZeroSSL, Google or your own step-ca issue and renew them, several authorities side by side. **Enterprise**
- **Built-in vault**: secrets encrypted with AES-256-GCM, referenced by name from the configuration, encrypted export, reminder before expiry. The same key seals TLS keys and TOTP secrets, and rotates with a restart.
- **HTTPS redirect and security headers**: plain HTTP sent to HTTPS, HSTS, CSP, X-Frame-Options, Referrer-Policy, and CSRF protection for the console.
- **Console on a separate port** from application traffic: administration is never exposed alongside the application.
- **Runs without internet**: no resource loaded from outside, suited to air-gapped environments. The [update check](/docs/operations/updates) is off until you turn it on.

## Operations

A console that replaces YAML files and configuration pipelines.

**Why the gateway?** Every request, every refusal and every change passes through it, so it can count, log and trace them without each service doing it on its own. And one half of the audit can only be written there: the calls refused before they reached any service.

Read more: [Operations](/docs/operations/overview).

![The traffic screen: requests per second, latency, refusals told apart from failures, and the routes ranked](img/console/traffic.webp)

- **Versioned configurations**: named versions, two of them side by side and a third composed value by value, down to one field or one role in a list, YAML export and import, automatic restore point on every change. Three at a time in Community, as many as you like in **Enterprise**.
- **No lost update**: two administrators editing the same thing at once are told, instead of one silently erasing the other.
- **Live console**: a change made by one administrator shows on the others' screens without a reload. *partly*
- **Configurations in a git repository**: one directory per platform in a shared repository; a location is read beside what runs and applies nothing until you decide, a push commits the result to the location you have just read, under the name of the operator who clicked. GitHub, GitLab, Bitbucket, Azure DevOps, Gitea or your own server, with a token kept in the vault. **Enterprise**
- **Audit log** of every administrative action, with a field-by-field diff, and of the security of the accounts - every sign-in, every refused one with its real reason and address, every factor, passkey, password or token changed by its owner. Append-only, browsable in the console, kept from three months to five years as you choose. *partly*
- **Audit sent to the collector** over OTLP: the data plane's security events, and the console's changes too. **Enterprise**
- **Endpoint audit**: one switch per operation of a route's OpenAPI spec, and each call becomes an audit event. **Enterprise** *partly*
- **CSV export** of the audit trail. Parquet is still to ship. **Enterprise** *partly*
- **Built-in dashboards**: traffic, latency and failures per route and per endpoint, with nothing to install.
- **Metrics pushed over OTLP** to the collector the traces go to, which writes them into Prometheus - with a ready-made Grafana dashboard. **Enterprise**
- **Structured logs**, JSON or text, and an **access log**: one line per request, refusals included, with the account the gateway authenticated and the API token when a machine called. It is the half of an audit no service can write, since a service never sees the calls refused before it. Both logs are written as OpenTelemetry JSON for your agent, or pushed to the collector (**Enterprise**). The console shows them live and sets the log level on every node.
- **Distributed tracing** (W3C Trace Context): in every edition, each request gets an identifier - returned to the caller, written in the log, shown at the foot of the built-in pages - that **links a gateway log line to your service's own records**. In Enterprise the gateway also appears on the trace, with its own time measured, exports over **OTLP** to any OpenTelemetry collector, and can start the trace in the browser, at the click. **Enterprise** *partly*
- **Active/active cluster** on PostgreSQL, with no session affinity and no primary node. **Enterprise**
- **Transactional emails** in your theme colours, and a daily digest of expiring accounts.
- **Deployment**: one image, embedded storage by default, Docker, Swarm or Kubernetes with a Helm chart, liveness and readiness probes, seeding from a file.
- **Signed images**: each image is signed with cosign at build time, so you can check where it came from. *partly*
- **Database snapshot and move**: download a consistent copy of the database from the console; moving it into a PostgreSQL server, to go to a cluster, is **Enterprise**.

## For your developers

Test against the real cluster without deploying anything.

**Why the gateway?** It already decides which service answers each request, so for one developer it can send that request to their machine instead, with the same identity and the same rules, and send it back when they are done. The cluster does not change; only the gateway's choice does.

Read more: [Dev mode](/product/dev-mode).

![An application page with the developer strip opened at the bottom: which services are served from which developer's machine](img/console/dev-strip.webp)

- **Workstation to cluster** with **softwarity/plug**: the service running on a developer's machine takes the place of the deployed one for the session, then the cluster goes back exactly as it was. Any language, no code change, from Linux, macOS or Windows. `plug`
- **Standalone plug, with Community**: plug is free (FSL license) and runs on its own, as an agent container in your Docker, Swarm or Kubernetes stack, beside the gateway. Meerkat knows nothing of it: no developer keys, no names, no announcement. `plug`
- **plug integrated into Meerkat, with Enterprise**: the tunnel lives inside the gateway, with nothing to deploy alongside; each developer authenticates with their SSH key, and every page flags a service served from a workstation. **Enterprise** *partly*
- **UI test mode**: browse with a simulated identity to see exactly what a role sees.
- **Built-in Swagger UI** for the API of **every** route: calls go through the gateway and its rules, and *Try it out* can act as any user, group or role, to see what the API answers each of them.

## Driven by an AI agent

The operator asks in words, the gateway executes and records.

**Why the gateway?** An agent needs one place to read the whole platform and act on it, with permissions that can be narrowed and actions that are recorded. The gateway is that place: it knows every route, role and API, checks every call the agent makes, and its audit trail keeps what the agent did under the agent's name.

Read more: [Driven by an AI agent](/product/ai-agent), then [the agent endpoint](/docs/agent/overview).

![Infra, MCP in the console: the switch that answers agents, the command that connects one, and the agents connected](img/console/mcp.webp)

- **Built-in MCP server**: Claude Code, Gemini CLI, Kimi CLI and Codex CLI connect to the gateway to read, test or change routes, roles and schedules, and import a whole configuration.
- **Your APIs, driven by the agent**: it reads the OpenAPI of the service behind a route - operations, parameters, bodies, and the roles the application requires - then calls it for real through the gateway, its rules and the identity it forwards, as any user or role. Ask in words for an order to be created, a record fixed, or a refusal proven: the agent finds the operation and makes the call, and the audit trail keeps it.
- **OAuth connection with no copied secret**, scoped token (schedules only, read-only or full, and the network ranges it may come from), revocable in one click.
- **Every agent action is audited** under its name, with an automatic restore point to roll back.

## An app-gateway, and what follows from it

Meerkat serves **one** application made of many services: users who have a
name, roles, a tenant, and a single door in front of all of it. That
decision explains the rest - why identity, roles, tenants and the sign-in
pages are in the product rather than beside it, and why the console is an
operator's tool rather than a YAML editor.

If what you need is to expose APIs to third parties - a developer portal, a key
per partner, billing per call - that is an API gateway's job, and saying so
here saves you time.

> [!NOTE]
> The anti-pattern it exists to break: install the gateway, then Prometheus,
> then Grafana, then write YAML for everything. Here you launch one binary,
> configure it in the console, export, and replay the export anywhere.

## Four editions

Community, the free one, is the whole gateway for one tenant on one
instance. Enterprise is what an installation needs once it grows: several
tenants, your corporate directory, several instances of the gateway
behind one entry point. Team is Enterprise for one tenant on one instance, and the evaluation
edition is Enterprise with a notice on it, free, to try all of it first.

The rule for what falls on each side is one line, and it is the one to check
when you compare: **never a security primitive**. TLS, the vault, two-factor,
passkeys, the audit trail and endpoint security are in the free image and
always will be.

[Compare the editions](/product/editions), or go straight to
[pricing](/pricing/index).
