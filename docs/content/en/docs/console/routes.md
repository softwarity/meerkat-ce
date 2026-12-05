---
title: Routes
section: The console
order: 152
summary: The routing table in the order it is read, and how the route editor works.
---

# Routes

**Infra > Routes.** The whole routing table, in the order the gateway reads it,
and the editor every route is opened in. This is the screen you spend the most
time on.

![The Routes screen: five routes in order, with their access badges, what they match and their upstream](img/console/routes-list.webp)

Five routes in the order they are read. *Billing*, *Docs portal* and *Inventory*
carry the UI mark, *Billing* and *Orders API* require a session (`AUTH`),
*Inventory* answers by itself in maintenance, and *Catch-all* on `path: /**`
sits last - a catch-all anywhere else would answer for everything under it.

## The list

One row per route: its name, what it decides about access, and one **Matching
and target** column on two lines: what it matches, then where it sends. Order is
significant - **the first route that matches wins** - so the table is ordered,
not sorted.

- **The drag handle** moves a route up or down and saves at once. It only works
  on the whole list: with a search or a kind filter active the handle goes quiet
  and says why, because dragging row three above row one of a filtered view
  would move it above whatever really sits first.
- **The heart** before the name says whether the route's target is there: green
  when it is up, broken and red when it is down, with the reason in its tooltip.
  No heart while nothing is known yet, for a route that answers by itself, or for
  a disabled one. A second mark appears for a **UI route** (one that serves pages
  in a browser).
- **The access badges** say what Meerkat itself requires: `AUTH` signed in,
  `TENANT` in a tenant, `TENANT` with a number in one of that many named tenants,
  `CAP` with capabilities, `DENY` nobody, a dash for delegated (*Anyone*). A badge counting endpoints appears when the route
  refines access per operation, and clicking it opens
  [Endpoint security](/docs/console/endpoints).
- **Row actions**: open the route in the data plane (UI routes only), enable or
  disable, duplicate, delete.
- **The search** matches a route's name, its upstream and its path patterns -
  which is what you usually remember about it. The picker beside it narrows to
  UI routes or to service routes.

**Duplicate** makes a copy with a fresh identity, **disabled**, placed right
after the original. That is the intended way to try a variant: another upstream,
another tenant's access, compared side by side without retyping.

### Is the target up?

The heart answers it for every route that sends to a service.

| Heart | When |
|---|---|
| green | the service is found in the cluster with at least one replica ready, or an external target accepts a connection |
| broken, red | no replica ready, the target refuses or does not resolve, or the circuit breaker is open |
| none | not known yet, a route that answers by itself, or a disabled route |

The gateway checks every 30 seconds, in the background: it reads the replica
count Docker or Swarm declares, and opens a bare TCP connection to anything
else (a Kubernetes service, an external host). No HTTP request is sent, so the upstream sees no call, no sign-in and no
line in its logs. Each node checks from where it stands. When a heart changes,
the list follows without a reload.

## Create your first route

A route that sends `/myapp/**` to a service, and asks for a session. You need the
infra admin capability.

1. On **Infra > Routes**, click the round **+** button at the bottom right (*New route*). The editor opens on **Target**.
2. Type the route's **Name** in the header, `My app`.
3. In **Target**, leave **Mode** on *Proxy - fetch from a service*. Pick the service the gateway offers in **Upstream**, or choose the scheme and type the host, then the **Port**.
4. In **Predicates**, **Add predicate**, **Path**, and type the pattern `/myapp/**`. See [Path](/docs/predicates/path).
5. In **Security**, choose the level **Signed in**. Left on *Anyone*, the service alone decides who passes. See [A route's access rule](/docs/access/route-access).
6. Click **Save**. While it is greyed out, the red **N to fix** button beside it lists what is missing, each line leading to its section.
7. Check: **Routing test** in the banner, path `/myapp/`, **Play**: your route reads *takes this request*. Then open `https://<your public name>/myapp/` in a browser: you are sent to sign in, then reach the service.

If the service does not expect the `/myapp` prefix, add a
[strip-prefix](/docs/filters/strip-prefix) filter in **Incoming**. A route lands
last in the list: drag it above a route that would answer first, a catch-all on
`/**` for instance.

## Three buttons in the banner

- **Routing test** composes a fictional request (a method, a path, and criteria
  added with **+**: a host, a header, a tenant, roles...) and tells you which route
  takes it, and why each route above it did not. Nothing is sent to the services.
  Use it before moving anything: it answers the only question the order is
  about.
- **Global** holds what is true of every route at once: the **Unavailable**
  switch that closes all of them (sign-in pages keep working, and anyone who
  administers or develops here still gets through), how long any route waits for
  a service before answering 504, and the ceiling on what a body-rewriting
  filter may hold in memory. The button itself turns amber and reads
  *Unavailable* while the switch is on, so nobody has to open it to find out.
- **OIDC / JWT** holds the keys that sign the identity JWT your services verify,
  and the OIDC clients: see [OIDC / JWT](#oidc-jwt) below.

![The Routing test after Play: the request described at the top, the tenant it is asked as, and one line per route saying whether it takes the request, and why not](img/console/routing-test.webp)

### OIDC / JWT

![The OIDC / JWT drawer: the well-known addresses, the Public address, the signing keys, and the OIDC clients with the routes bound to each](img/console/oidc-clients.webp)

The drawer holds, from top to bottom:

- **The well-known addresses**: the internal discovery document to hand a backend
  (the recommended one), the OpenID provider's public discovery while it answers,
  and the JWKS. Both addresses are on the internal plane, port 7070, and only
  there. Point a service at the discovery document and it needs nothing else: it
  learns the issuer and the keys from it.
- **The Public address**: the issuer every token carries, chosen among the
  application plane's public names (`meerkat` while none is declared, with a link
  to declare one).
- **The keys**: each algorithm's public half, the rotation, and which routes sign
  with what. The token's `kid` names the key, and the key carries its algorithm,
  so the algorithm is chosen once, in Auth forward; the service takes it from the
  key, never from the token's header. See [The identity JWT](/docs/auth/service-jwt).
- **OIDC clients** (Enterprise): the applications that sign their users in
  through Meerkat, and the routes bound to each. See
  [Meerkat as an OpenID provider](/docs/auth/oidc-provider).

## The editor

Clicking a row opens the route in the right drawer. The drawer is in the URL -
`/infra/routes/:id/:section` - so a section can be bookmarked and a refresh
comes back to it.

![The route editor open on Target, with the section list on the left, and the upstream picked from a namespace with its port beside it](img/console/route-editor-target.webp)

The editor on *Orders API*: the section list on the left with its stars and its
counts, and the Target panel on the right - mode, the namespace `acme` and its
service `orders` picked as the upstream, on port 9000 of the two it listens on,
then the two waits, the circuit breaker and the API contract.

The name sits in the header. The left column lists the sections, grouped:

| Group | Sections |
|---|---|
| - | **Target**, **Identity**, **Role mapping**, **OpenTelemetry** |
| Filters | Security, Predicates, Gates, Rate limits |
| Modifiers | Incoming, Outgoing, Auth forward |
| UI | Locales, Color scheme, User button, Page |

**Identity** is what the route knows about the caller, under the names the
application reads it by. Two sections spend it: **Auth forward** sends it to the
service, **Page** puts it on the page. **Role mapping** gives the application's
names to its roles, the way Identity does for the facts: the service's token and
the route's pages carry the same `ROLE_ADMIN` (see
[the roles the application declares](/docs/access/endpoint-security#the-roles-the-application-declares)).
**OpenTelemetry** reads Traces, Metrics, Audit. The traces are chosen there (see
[traces](/docs/operations/tracing#choosing-which-routes-are-traced)); metrics
follow them, and the audit counts the operations chosen in **Endpoint audit**,
with the value its events carry when the route has an OpenAPI contract (see
[audit](/docs/operations/audit#what-an-event-says-it-audits)).

![The OpenTelemetry section of Orders API: the traces chosen here, where metrics and audit are decided, two audited operations, and the value its calls carry, audit=orders](img/console/route-editor-telemetry.webp)

### Reading the marks

- **A star** marks a section that is always required: Target and Predicates. It
  is a fact about routes, so it never goes away.
- **Red** marks a section with something missing right now. It goes away when
  the gap is filled.
- **A number in brackets** is how many items a section holds (three predicates,
  two gates).
- **The Security section** carries the level it poses (`AUTH`, `TENANT`, `CAP`, `DENY`, or
  a dot when nothing is posed but users are excepted), so an open route and a
  closed one do not read alike in the list.

### What is missing, and Save

Save stays disabled until the route is valid **and** something has changed.
Beside it, a red **N to fix** button lists every gap: each line names the
section and jumps to it. There is no hunting through fifteen sections for the
field that is wanted.

Saving keeps the drawer open and applies the route at once. Closing with unsaved
changes asks first, and while there are unsaved changes a click outside does not
close the drawer.

### Sections that go quiet

- The **UI** sections stay visible but disabled until the UI checkbox on their
  group is ticked. A route is always a service; UI comes on top.

![The Color scheme section of a UI route, with its mechanism, tag name and stored-theme override](img/console/route-editor-color-scheme.webp)

A UI section once the box is ticked: here Color scheme, which says how the served
application takes a light or dark choice.

- **Incoming**, **Identity**, **Role mapping** and **Auth forward** are disabled when the route
  answers by itself (redirect, maintenance, respond, files). This is not tidiness: the
  gateway drops every request filter on such a route, so editing them would
  write settings it throws away.

## The Target section

The mode decides everything else on the panel.

| Mode | What the route does |
|---|---|
| **Proxy** | Fetches from a service and hands back what it says |
| **Redirect** | Sends the browser elsewhere |
| **Maintenance** | Serves the built-in unavailable page |
| **Respond** | Builds an answer from a template, calling nothing |
| **Files** | Serves files uploaded on the route - a font, a stylesheet, a script - calling nothing |

On a proxy route you also set:

- **Upstream** - the scheme is chosen, never typed: `http` first because inside
  a cluster TLS ends at the gateway, `https` for a third party, `h2c` for a gRPC
  service. Services the gateway discovered are offered in the field, once
  each: the short name to read, and under it, smaller, the full name the route
  stores - `name.ns.svc` on Kubernetes, `stack_service` on Swarm, nothing more
  on Compose, where the short name is all there is.
- **Port** - beside a picked service, always shown and filled: a list when the
  service listens on several ports, read-only on a single one, typed when the
  runtime knows none. A port the list does not carry (a route set up by hand)
  stays shown. In the free field it appears once the typed host names a known
  service.
- **The short-name warning** - an `https` upstream still spelled with a bare
  short name that a discovered service qualifies is flagged under the field: a
  cluster authority constrained to cluster names (`svc`, `cluster.local`)
  certifies `orders.acme.svc` and never `orders`, so verification fails.
  **Use** followed by the full name rewrites the host in the form; nothing
  changes until it is saved.
- **Namespace** - on Kubernetes, when the gateway may read more than its own
  namespace, a choice above the upstream: the namespaces that hold a Service,
  and **External**. A namespace chosen, the upstream is *picked* from its
  services - the host is never typed, only the base path beside it
  (`/geoserver`). External is the free field, for a public site, a machine of
  the network or a StatefulSet's pod. A route opens on the namespace its
  upstream points into: a `name.ns.svc` address is that namespace even when its
  service is not running, and a short name such as `archi` or `softwarity.dev`
  stays on a namespace only if that namespace lists it, External otherwise. See
  [the other namespaces](/docs/deploy/kubernetes) for the right it takes.
- **A service that is not running** - down, scaled to zero, renamed or not
  deployed yet - does not stop anyone from editing the route. The route's own
  upstream stays in the picker, greyed and marked *not found in this
  namespace*, a warning under the field says it is not running right now, the
  port is typed, and the route saves. A new pick still comes from the services
  running there.
- **When the service is slow or down** - connect and first-answer timeouts,
  which inherit the Global values unless set here. Past the connect timeout the
  caller gets a 502 (the service cannot be reached), past the first-answer one a
  504 (it was reached and did not answer in time). What follows the first line is never bounded, so a download or a
  websocket runs as long as it needs.
- **Stop calling this service when it stops answering** - the circuit breaker:
  after N failures in a row, callers get the unavailable page at once, and after
  the delay the service is met by one request rather than by everything that
  piled up. A 500 does not count towards it.
- **The API contract** - no spec, one published by the service (a URL relative
  to the upstream), or one deposited here as a file. A spec is what unlocks the
  [endpoint screens](/docs/console/endpoints) and the developer swagger.

![The Target section of Orders API while its service is not running: the upstream orders.acme.svc kept in the field, port 9000 typed beside it, and the warning under the field](img/console/route-editor-target-missing.webp)

The same route while `orders` is not running in `acme`: the upstream is kept,
the port is typed, and the warning says the route can still be saved.

![The Predicates section: a path predicate, a method predicate and a header predicate with two accepted values](img/console/route-editor-predicates.webp)

The bricks stack in a panel, each with its own explanation and its own remove
button. Here: two path patterns, four methods, and a header that accepts a short
list of values.

## Predicates, gates, filters

The sections that hold bricks are the vocabulary of routing, and they have their
own reference:

- **[Predicates](/docs/predicates/overview)** - the ways a route decides a request is for it.
- **[Filters](/docs/filters/overview)** - the ways it transforms one, and the gates that refuse it.

![The Incoming section: a strip-prefix filter and two set-request-header filters, one of them reading a vault entry, each with arrows to reorder it](img/console/route-editor-filters.webp)

Filters apply in the order they are listed, and the arrows on each card move it
up or down.

## Common mistakes

- **Reordering with a search active.** The handle refuses and says so; clear the
  search first.
- **Expecting a new route to be reachable.** A duplicate is created disabled, on
  purpose.
- **Two routes matching the same paths.** Perfectly legal, and the reason order
  exists. Use the Routing test rather than reasoning about it.
- **Editing Incoming, Identity or Auth forward on a redirect.** The sections are
  disabled; what you want is probably Outgoing, which applies to every mode.
- **Looking for endpoint rules with no spec.** Declare the OpenAPI spec on the
  route's Target section first.
