---
title: Routes
section: Concepts
order: 21
summary: A route answers two questions - is this request for me, and what do I do with it - and the order they are tried in decides everything.
---

# Routes

A route is the unit of configuration in Meerkat. It carries everything: which
requests it wants, what to do to them, where they go, who may pass, how long
the upstream may take, how much it may carry. There is no separate service
object to create first - a route with an upstream URL is a complete route.

Routes live in the database and are edited from the console. Saving one applies
it at once.

![The routes screen](img/console/routes-list.webp)

## The four parts

**Predicates** answer *is this request for me*. They are the matching half, and
they are combined with **AND**: a route with a path and a host predicate wants
both.

**Filters** transform. A request filter rewrites what goes upstream, a response
filter rewrites what comes back, a gate refuses a request outright, and a
terminal filter answers instead of proxying.

**The upstream** is where the request goes - `http://`, `https://` or `h2c://`
for HTTP/2 over cleartext, which is what a gRPC service inside a cluster
speaks.

**Access** is the route's rule: who may pass. Empty means the route asks
nothing and the upstream decides for itself.

## What a route can match on

| Predicate | Matches on |
|---|---|
| `path` | the request path, with `*` and `**` patterns |
| `host` | the Host header |
| `method` | the HTTP verb |
| `header`, `cookie`, `query` | a named value, present or equal to something |
| `remote-addr` | the peer address, by CIDR |
| `x-forwarded-remote-addr` | the same, read from the forwarding header |
| `time-window` | a period, for a route that only exists at certain hours |
| `version` | an API version range, read from a header, a query parameter or the path |
| `weight` | a share of the traffic, drawn per request, for a canary release |

> [!NOTE]
> A language predicate, regex exclusion and a trailing-slash option are
> described but not built. The list above is what exists.

## What a route can do to a request

Filters come in phases, and the console groups them the way they run:

- **Gates** refuse before anything else: `max-request-body`, `max-request-headers`.
- **Incoming** rewrites the request: `strip-prefix`, `prefix-path`, `rewrite-path`, `set-path`, `set-host`, `preserve-host`, and the whole family of header, query-parameter and cookie operations - set, add, remove, rename, copy, rewrite.
- **Outgoing** rewrites the response: the same header family, plus `set-status`, `cache-control`, `security-headers`, `cookie-attributes`, `dedupe-response-header`, `rewrite-location`, `remove-json-fields`.
- **Terminal** filters mean the route answers by itself: `redirect`, `maintenance`, `respond`, `files`. They have no section of their own: they are the **Mode** of the Target section, every mode but Proxy.

A route carrying a terminal filter proxies nothing, so its incoming filters and
its identity forwarding are dropped - the console disables those sections rather
than letting you write settings that are thrown away.

## The order, and why it is the whole story

Routes are tried in **ascending order**, and the **first one that matches
answers**. Ties are broken by name, so the same configuration always compiles
to the same table.

Two things about that order surprise people, and both are deliberate.

**Security is part of matching.** Two routes may cover the same paths and
differ only by who they are for. A caller whose rule turns them away **falls
through to the next matching route**. This is what lets a `/reports/**` route
for the finance roles sit above a `/reports/**` route for everyone else.

**A `deny` rule never falls through.** The one rule written to shut a path shuts
it. Anything else would turn it into a redirect.

If every matching route turned the caller away, the **first** one that did
produces the refusal - with the reason it knows, and the tenant switch it
can offer. A bare 404 there would be the one answer nobody can act on.

If nothing matched at all, the gateway answers 404 and counts it
gateway-wide - a rising number of unmatched requests is a misconfiguration
somebody should see.

What that 404 carries depends on who asked. A **browser asking for a page**
(`GET` or `HEAD`, with `text/html` accepted) gets one of the gateway's own
pages, in the installation's theme and the visitor's language: it names the
path asked for and says where to go from there. With the
[portal](/docs/customise/portal) on, it carries the navigation bar a proxied page
carries for this visitor and points to its menu. Without it, it lists the
applications the visitor may open, with their profile when they are signed in
and the sign-in when they are not. Anything else - an API client, a script
fetching an asset, a form posted - gets the plain `404 page not found`. Either
way the status is 404, never a redirect. Both shapes of the page are shown on
[The built-in pages](/docs/customise/built-in-pages#the-not-found-page).

**The root is the one exception.** `/` is what somebody types who knows the
site's name and nothing else, so when no route serves it a browser is not told
that it does not exist. It is redirected to the first UI route, in matching
order, that the caller may open, whether the portal lists it or not. A visitor
who is not signed in is taken to the first UI route open to everyone, and to
the sign-in page when there is none: it brings them back to `/` once they are
signed in. Somebody signed in whom no route admits gets the page above, which
says so. An API client asking for `/` still gets the plain 404, and a route
that claims `/` answers it as before.

## The catch-all

A catch-all is not a setting: it is an ordinary route whose path predicate is
`/**`, ordered last. It has no privilege - it just happens to be tried after
everything else, so it catches whatever was not matched, `/` included.

A fresh installation has none: an unmatched path answers 404 - the page above,
for a browser. Add one when you want those paths to land somewhere - your own
landing page, say. It wins over that page: the page only answers what no route
serves.

> [!TIP]
> A new route is created with order `0`, which puts it at the **top** of the
> table - it is tried before everything already there. Drag the rows on the
> Routes screen to change that.

## Two kinds of route

Every route is a service route. **UI** is a flag on top - the **UI** checkbox
in the left list of the route editor - and it unlocks the options that only make sense for something a browser renders: the injected user
button, the colour scheme, the identity stamped on the page. A refusal on a UI
route lands on a page; on a service route it stays a 403, because nobody reads
a 403 in a browser.

See [What the gateway injects](/docs/concepts/data-plane-chrome).

## What else a route carries

| | What, and where it falls back to | Where it is edited |
|---|---|---|
| Timeouts | connect and first answer, per route, else the installation, else 5 s / 15 s. The body is never bounded: a download or a websocket that has started runs as long as it needs | **Target**, *When the service is slow or down*; the installation's value under **Global**, in the banner of Infra > Routes |
| Circuit breaker | off by default. After N consecutive failures the route stops calling and serves the unavailable page, letting one request through after the cooldown. A 500 does not count - a service answering 500 is up and has a bug | **Target**, *Stop calling this service when it stops answering* |
| Rate limits | several at once, each keyed on something different - the route, a user, a token, a tenant, an address. The first one exceeded answers | **Rate limits** |
| Identity forwarding | what the upstream is told about the caller - headers, or a signed JWT; or, the other way round, the application signs its users in through Meerkat as an [OpenID provider](/docs/auth/oidc-provider) | **Identity** (what is passed on), **Auth forward** (how) |
| Locales | the route's language offer, and how the language travels to the upstream | **Locales**, on a UI route only |
| OpenAPI spec | published by the service or deposited here; it is what per-endpoint rules are posed on | **Target**, *The API contract* |

## Testing before traffic

The **Routing test** button, in the banner of **Infra > Routes**, composes a
request that is never sent - method, path, host, headers, cookies, client
address, clock, and an identity to be judged as (**As tenant**, **With
roles**) - and, after **Play**, reports route by route which one takes it. Each
route gets one line, with one of the four answers that matter:

| Line | Means |
|---|---|
| **takes this request** | this route answers |
| **refused by** a predicate | its predicates do not match; the tooltip gives the detail |
| **matched, but its security refuses this caller** | the predicates match, the access rule turns this identity away, and the next route is tried |
| **not evaluated: a route above already matched** | a route higher in the table answered first |

![The Routing test after Play, for GET /billing/invoices as a member of Acme Logistics: one line per route, with the four answers - matched but refused by its security, takes this request, refused by Path, not evaluated](img/console/routing-test.webp)

When no route takes the request, the dialog says the gateway would answer 404.
[Your first route](/docs/start/first-route#check-it-before-your-users-do) walks
through one test.
