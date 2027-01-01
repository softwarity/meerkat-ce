# Release Notes

## NEXT RELEASE

---

## 1.43.2

<!-- release: built=2027-01-01T14:50:48Z migrates=false -->

- **plug 3.3.1 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
- **A language redirect stays on the gateway.** On an application served at the root of its name (`/**`) with its language in a query parameter, an address whose path began with two slashes was sent to the site those slashes named once its language was corrected. The redirect now keeps the path on the gateway.
- **The way back from the notifications page stays on the gateway.** A `back` address holding a tab or another control character passed the check and, once the browser dropped the character, led to another site. It is now held to the sign-in's own rule for where a browser may be sent.
- **A picture fetched for the branding comes from the internet only.** The agent's `save_branding` fetches the image a URL names. It now takes `https` only and refuses an address of the gateway's own network (loopback, a private range, link-local, a cloud's metadata service), checked before the request, at each redirect and when the connection is made: an identity administrator, who chooses no route, could otherwise have the gateway call addresses only it reaches. Through a proxy (`HTTPS_PROXY`), the check before the request is what holds.
- **Every cookie set over https says Secure.** The language, the scheme, the halt after a sign-in and the maintenance mark did not, so a browser could send them back over plain http. They now carry `Secure` whenever the request came over https, as the session cookie already did.
- **A portal icon keeps its drawing.** An SVG given for an entry of the portal kept only its paths: a mark drawn as a disc cut by a mask, or with circles and strokes, was saved as the square it was cut from, although the console showed it right before saving. The drawing is now kept as it is (shapes, strokes, masks and clip paths), and only what acts or fetches is left out (scripts, images, text, references outside the drawing). An SVG with a width and a height and no `viewBox` is read too. An icon saved before keeps the shape it was cut to: give it again.
- **A route bound from its OIDC client keeps what it declares.** Ticking a route while declaring or connecting a client turned it to the OIDC mechanism and, when it declared no fact, wrote three for it (`preferred_username`, `name`, `email`): the roles were gone. The binding now changes the mechanism and nothing else. A route keeps its facts, their names, its fixed values and its issuer; one that never declared anything sends every fact, as its **Identity** section shows them ticked, which is also what choosing OIDC in the route does.
- **A route remembers its facts without a mechanism.** Setting **Auth forward** to **None** dropped what the **Identity** section had chosen: the route came back with every fact ticked, and a choice of four was lost the day the route was bound again. The choice is now kept while the route forwards nothing, and found again under any mechanism.
- **The routes of an OIDC client are changed where the client is edited.** Editing a client now ends on the same routes page as declaring it, the routes that sign in through it ticked. A route ticked takes the OIDC mechanism; a route unticked lets it go, forwards nothing and keeps its facts. That is also how a client is freed before it is deleted, without opening each route. `PUT /api/oidc/clients/{id}` takes `signInRoutes` for it: when present it names all the routes that sign in through the client, and the answer lists in `notSwitched` those that could not follow; without it no route moves. The agent's `save_oidc_client` does the same on an existing client.
- **The issuer of a route's tokens shows where it is typed.** In **Auth forward**, the empty **Issuer** field now shows the issuer the tokens carry when none is written, and takes the width of an address. For OIDC, where it depends on the door the token is asked at, the help names both addresses. The empty **Audience** field shows the route's name the same way.
- **A client connected from its document answers to the address its browser knows it by.** An application that builds its client document from the address it is called by is read inside the cluster and called by its address there, while its browser, which comes through a route, signs in under the address the same document has behind that route: the sign-in was refused as an unknown client. The gateway now follows the route back: an address a route serves, and that leads to what the client is called inside the cluster or to the document it was connected from, names that client, under every route of the application. The client keeps one name, nothing is typed or chosen, and the tokens name it as the application named itself. A document may also name addresses in plain `http` on the host it was read at, and the application is told of sign-outs there.
- **An application called by the gateway through its route is told the scheme of the address.** Reading the document a client publishes at a public address, or telling it a session ended there, said `X-Forwarded-Proto: http` although the address was in `https`: an application building its links or its names from it answered in `http`. It is now told `https` for an address in `https`.
- **An OIDC client in HTTPS under a trusted authority is reached.** Reading a client's document (**Connect a client**) and sending it a logout token verified the application's certificate with the system's authorities alone, so an application signed by an authority of the cluster was refused with *certificate signed by unknown authority*, although its route reached it. Both calls now verify as an upstream does: the system's authorities and the ones under **Trusted authorities**.

---

## 1.43.1

<!-- release: built=2026-12-27T18:34:55Z migrates=false -->

- **A route open to any mapped role lets its callers through.** In 1.43.0 a route whose **Who may call it** is *With any mapped role* answered `403` to everybody, saying no role was mapped yet, while its role mapping named some: the gateway lost the list when it loaded the route. It reads it again, so a caller holding one of the mapped roles in the active tenant passes.
- **One button adds a rate limit again.** The three buttons *and block*, *and throttle*, *and log* give way to a single **Add a limit**: a new limit blocks, and **Over the limit** on its line chooses whether it throttles or only logs.
- **The badges of a route stay in their column.** In the list of routes, a longer level (*MAPPED*, *TENANT*) no longer pushes the endpoint badge out of its column: every level takes the same width and the badges line up from one row to the next.

---

## 1.43.0

<!-- release: built=2026-12-27T16:25:12Z migrates=false -->

- **A rate limit can throttle, or only log.** A limit says what happens to a request over it (`policy`). *Block* is what a limit has always done, and what one that says nothing does: `429` with when to come back. *Throttle* holds the request until the window has room, then serves it, so a short burst gets slower answers and no error; the answer says how long it waited (`RateLimit-Waited`), and a request that would wait past the limit's longest wait (`maxWait`, 1 to 30 seconds, 5 by default) is refused at once. *Log only* serves everything and counts what was over: the way to choose a number on a route in service, which protects nothing meanwhile. Under the list, **Add a limit** is now three buttons, *and block*, *and throttle*, *and log*, and the answer can be changed on the line.
- **What a limit did, under the limit.** A route's Rate limits section says, for each limit, how many requests it refused, slowed or served over the limit since the route was last loaded, on the gateway that answered. The figures follow the traffic, and each caller over a limit is written once per window in the journal.
- **Role mapping reads like Identity.** The word *as* stands in front of a lower field, and the field is wide enough for a role name to be read whole.
- **The meerkat's head is the icon.** The small silhouette gives way to the head, in the colours of the standing meerkat: the browser tab of the console, of the documentation site and of the pages the gateway serves when no logo is set, the Meerkat entry of the console, the nodes of the topology, the sign-in page of the console and the headers of the API documentation. Its face is dark on a light page and light on a dark one.

- **A route can be opened to whoever holds one of its mapped roles.** Who may call it has one more answer, *With any mapped role*: the caller must hold, in the active tenant, one of the catalogue roles the route's Role mapping names. The list is not copied into the rule: it is the mapping's, so mapping one more role opens the route to its holders with nothing else to change, and the roles covered are shown under the choice. With no role mapped nobody passes, and the screen says so. The route's own rule only (`level: mapped`).
- **Changing tenant from the tenant's page.** The Tenants entry of the rail no longer opens a drawer: it leads to the first tenant, and the name at the head of the page is a menu listing the others, with their description, and a button beside it creates one. Changing tenant keeps the section one is in. The heads of the section columns are as tall as the rail's first row.
- **Endpoint security: the Tags filter is wider**, and so is its list.
- **Rate limiter left the list of planned gates**: a route's Rate limits section is what it announced.

---

## 1.42.1

<!-- release: built=2026-12-27T12:53:45Z migrates=false -->

- **plug 3.1.1 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
- **A configuration that renames an OIDC client imports.** Since an upstream has one client, a configuration carrying a client under another id on the same upstream was refused when pulled over the one it replaces: the new client was written before the old one was removed. The clients that go are now removed first. A merge, which removes nothing, still refuses it and names the client in the way.
- **Dependencies are up to date.** The console is on Angular 22.3.4 and Angular Material 22.3.5, and two libraries its build pulls in (`domutils`, `css-what`) moved off versions with known advisories, as did `go-jose` (4.1.9) in the gateway. The other libraries of the gateway and of the console moved to their latest version as well.

---

## 1.42.0

<!-- release: built=2026-12-25T23:25:08Z migrates=true -->
- **This version migrates the database** (schema 122 to 123). An older version no longer opens it
  afterwards: take a backup before you update.

- **An OIDC client is the application behind an upstream.** A client is attached to the address its routes forward to, one client an upstream, and a route no longer chooses its client: it is the one of its upstream, shown in the route's Auth forward section and declared from there when there is none. On such an upstream a route with the OIDC mechanism signs its users in through the client, and a route can still be set to something else. An existing client takes the upstream of the route that named it, when the gateway starts and when a configuration written before is imported. Not kept: a route naming a client on another upstream than its own; `identity.client` in a route is now read-only, and a client carries `upstream`.
- **New client and Connect client.** A client id is no longer typed: a client is called by the host of its upstream (`http://billing.apps.svc:8080` gives `billing.apps.svc`), and is read and copied in the list once created. The clients declared before keep theirs. New client is one form, the upstream first (typed, or chosen among those of the routes), then the secret, the audience and the token lifetime, then the routes of that upstream. Connect client has one step before it: it reads the document the application publishes about itself (an OAuth Client ID Metadata Document) at a path on the upstream, and shows what it says instead of asking for it. The last step lists the routes of the upstream: those that forward nothing yet are ticked and turn to OIDC when the client is created, the others keep what they forward. A connected client has a Refresh button, and its document is read again every hour. The redirect addresses of a document are shown and decide nothing: a sign-in still returns only under the routes of the client.
- **Applications are told when a session ends.** OpenID Connect Back-Channel Logout: a client says where it is told (a path on its upstream, or the address its document gives), and the gateway posts it a signed logout token when a person signs out, when their session is revoked, when their account is disabled or removed, and when their roles, groups or tenant change. The ID token now carries `sid`, which the logout token names back, and the discovery document announces `backchannel_logout_supported`. An application that does not answer is tried three times, and the audit trail says whether the token left. A route that forwards a JWT on the upstream of a client names the session in its token as well, and has the client told the same way.

---

## 1.41.0

<!-- release: built=2026-12-25T20:07:14Z migrates=false -->

- **The root leads somewhere.** With no route serving `/`, a browser asking for it got the page that says the address does not exist. It is now taken to the first application, in matching order, that the person may open, in the portal or not. A visitor who is not signed in is taken to the first one open to everyone, or to the sign-in page when there is none. Any other address nobody serves is still a 404, and a route that claims `/` still answers it.

---

## 1.40.0

<!-- release: built=2026-12-24T15:37:57Z migrates=false -->

- **One place says what a route sends: Identity.** An OIDC route had a list of claims of its own beside the Identity section, so a fact was ticked in one and named in the other. The tokens now carry what a JWT of the route would: each fact ticked in Identity under the name its "as" field gives it. The OIDC block of Auth forward only shows the result. A route written the former way is read as before, its claims moved into Identity; a fact that was sent under two names keeps the first. **Look at your OIDC routes after upgrading**: every fact ticked in Identity is now in the tokens, where only the listed claims were, and the tenant's own fields travel too. Untick what the application has no use for.
- **Fixed values, for every mechanism.** A header or a claim every caller gets, the same for all, is written in Identity and sent by headers, JWT and OIDC alike. In a configuration file it is `fixed` under `identity`; the former `claims` is still read.
- **Identity in three tabs.** User, Tenant and Route, each with the count of what it sends. The fields are lower, with "as" written in front of them, and the shape of the roles is set there, at the bottom of the User tab, no longer in Auth forward.
- **Console touches.** A group's column header shows its full name on hover, on Members and on Groups.

---

## 1.39.1

<!-- release: built=2026-12-23T17:32:44Z migrates=false -->

- **plug 3.1.0 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway. Taking the place of a workload whose health checks have long delays is much faster. Beside Argo CD there is now one instruction whatever the chart declares: ignore what `plug` writes (`managedFieldsManagers: [plug]` on Deployments and StatefulSets, with `RespectIgnoreDifferences=true`); a chart with HTTPS health checks no longer fails its sync during a session. The Plug page of the documentation says so.

---

## 1.39.0

<!-- release: built=2026-12-23T10:12:08Z migrates=false -->

- **plug 3.0.0 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway. A major version of plug: during a session on a name already deployed, the workload is really stopped and a stand-in takes its place under its name, so it no longer consumes its queues, and its pods restart at both ends of the session. What the local process prints is also written to the stand-in's logs. The Helm chart's Role now covers `statefulsets` beside `deployments`: upgrade the chart with the image. Beside Argo CD, the rule on the Service (`/spec/selector`, `/spec/ports`) is no longer what holds a session: where a chart declares `command`, set `managedFieldsManagers: [plug]` on the workload with `RespectIgnoreDifferences=true`. The Plug page of the documentation is rewritten accordingly.
- **A vault reference is written `${name}`, and only that way.** The short form `$name` is no longer a reference: it is plain text, like any value that holds a dollar. Two spellings for one thing made a configuration file harder to read, and a password that happened to look like `$word` was taken for a reference and left in an export. A reference written the short way in a stored configuration no longer resolves; write it again with braces. `$${name}` gives the literal text `${name}`, and a doubled dollar anywhere else is now left as it is.

---

## 1.38.0

<!-- release: built=2026-12-18T23:19:57Z migrates=false -->

- **The console in light or in dark.** An icon in the rail, above the account, goes through three states at a click: the system's scheme, light, dark. The choice is kept in the browser; with none made the console opens dark, as it always has. The console's Material theme is now the `@softwarity/ng-m3-theme` package: Catppuccin, Latte in light and Macchiato in dark, so the accents move (teal, sapphire, mauve) and the code editors follow the same two flavours. The colours that are the product's own, the warning orange, the success green and a row under the pointer, have a value for each scheme.

- **A capability clicked twice in a row on the users table is no longer refused.** A list asked for before the first click was saved could come back after it and put the row back at its earlier revision, so the second click was answered as a stale write. A row the screen holds at a later revision is kept.

---

## 1.37.0

<!-- release: built=2026-12-18T10:50:42Z migrates=true -->
- **This version migrates the database** (schema 120 to 122). An older version no longer opens it
  afterwards: take a backup before you update.

- **A person adds their own other addresses, and a confirmed one needs no further proof.** The other addresses of an account, what the person is known by at GitHub or in a directory, are now on the account's form under Email (the + at the end of Email adds one) and in the person's profile (the + beside their address). From the profile the current password is asked, a code or a link goes to the new address, and nothing is held until it comes back: meanwhile the profile shows it awaiting confirmation, where the confirmation is sent again or the address taken back; the account's own address is told of every addition asked for and every removal. An address confirmed this way enters the account on a sign-in through an authority that vouches for it with no code, the account's second factor still asked; one an administrator typed is confirmed by nobody, is mailed a link the person answers signed in, and until then the account proves it is theirs as before. The account's own address is also told each time a sign-in is joined to it, and stays the only one a reset, a sign-in link or a second-factor code is sent to. An account holds five other addresses at most. `GET` and `PUT /api/users/{id}/emails` now answer `{email, confirmed}` objects where they answered strings.

- **The route editor keeps what is being typed.** A reload of the routes list already on its way when the first key was typed reseeded the editor and took the typing with it; the editor now follows the stored route's value, so a reload that brings the same route changes nothing.

---

## 1.36.0

<!-- release: built=2026-12-15T22:48:24Z migrates=false -->

- **The page met at sign-in while services are substituted comes last, and is about the reader.** It was shown right after the password, before the tenant was chosen, and listed everything a developer's machine was serving. It now comes after the tenant and the group, and names only the services behind a route this sign-in may open; with none, it is not shown. The strip on the pages is unchanged and still names everything.
- **What is typed in a group's or a member's drawer stays while others write.** These drawers read their object again whenever anybody changed a group or a membership of the tenant, and started over from the stored text each time: a name or a description being typed went back to what it was. What is typed now holds until it is saved, unless the very same field was saved by somebody else meanwhile. The working hours in the drawers of a group, a member and an account hold the same way. So does the form of an authority, which started over whenever anybody wrote to another one.
- **A request the browser abandons no longer signs its session out.** When the gateway was reading a session from the database and the request was cancelled at that moment (a page moving on, a tab closed), the session was remembered as absent for five seconds: every request carrying its cookie was answered 401 meanwhile, and the console sent its operator back to the sign-in page. A read that did not finish now says nothing about the session.
- **Working hours are set on a track, and save themselves.** Each day is one line from midnight to midnight: click it to add a range, drag an end to set it, its body to move it, drag it away or press Delete to remove it, by the quarter of an hour. Several ranges fit on the same day, and a day with none is closed: the checkbox and the pairs of time fields are gone. The hours are saved when a change is done, with no button, on every screen that has them (the application, a tenant, a group, a member, an account), and on their own: a name being typed beside them is neither saved nor lost. A tenant's hours sit in a frame of their own, like the application's.

---

## 1.35.3

<!-- release: built=2026-12-15T14:19:11Z migrates=false -->

- **A route can always be paused.** The switch of the routes' table sends the whole route back, and the gateway checked all of it again: a route a configuration brought over with an identity field this gateway does not define could no longer be paused, nor edited at all (`422`). Pausing is now refused by nothing the route already is, and a field the route already carried is kept on a save: only adding an unknown field is refused. The table also says why a save was refused, where it said "Request failed".
- **A composed configuration keeps its field definitions.** Composing two configurations read every setting as an object and dropped the others without a word: the account fields and the tenant fields, which are lists, were missing from the result, while its routes went on naming them and its tenants kept their values. Nothing was forwarded for those names until the fields were defined again.

---

## 1.35.2

<!-- release: built=2026-12-14T18:56:27Z migrates=true -->
- **This version migrates the database** (schema 119 to 120). An older version no longer opens it
  afterwards: take a backup before you update.

- **Removing a member from a tenant removes its groups there.** They used to stay behind: the members' table kept them ticked on an account that was out, and they came back the day it joined again. The groups already left behind this way are dropped by the migration.

---

## 1.35.1

<!-- release: built=2026-12-14T17:12:08Z migrates=false -->

- **The admin badge of the members' table works again.** Clicking it to make a member a tenant administrator, or to take that away, was refused with `unknown field "accountHours"`: the table sent back a field the list adds about the account.

---

## 1.35.0

<!-- release: built=2026-12-14T16:41:38Z migrates=true -->
- **This version migrates the database** (schema 118 to 119). An older version no longer opens it
  afterwards: take a backup before you update.

- **An account can be known by several addresses.** A person's address at GitHub or in the company directory is often not the one their mail goes to here, and a first sign-in through such an authority found no account behind it. An account now carries **other addresses**, set by an application administrator on its Security page (`GET` and `PUT /api/users/{id}/emails`). They only recognise: the sign-in names the account, which still proves it is theirs before the two are joined, and no mail is ever sent to them. An address belongs to one account, as its own or as another one. The schema moves to 119 with a new table, nothing to migrate.

---

## 1.34.3

<!-- release: built=2026-12-14T16:13:48Z migrates=false -->

- **The members' table costs one call, whatever the tenant's size.** Opening it read each member's groups in a call of its own, and ticking a whole column wrote once per member. It now reads every member's groups in one call (`GET /api/tenants/{id}/member-groups`) and gives or takes a group for a whole column in one write (`PUT /api/tenants/{id}/groups/{groupId}/members`, with `add` and `remove`). The write is one transaction: a refusal applies nothing, where a column could stay half ticked, and the audit trail keeps one entry for the column.
- **Taking the platform's authorities is one call, and so is moving the routes to https.** The dialog under Domains & TLS sent one request per authority ticked, then two per route confirmed. Both are now a single call (`POST /api/trusted-authorities/platform/batch` with `refs`, `POST /api/trusted-authorities/https-switch` with `switches`): each item is applied or refused on its own, and the answer names the refused ones with their reason.

---

## 1.34.2

<!-- release: built=2026-12-14T15:26:28Z migrates=false -->

- **A mail relay that no longer signs in lets go of its password.** Switching the relay to "no authentication" kept the stored account and password: never sent, but the vault still counted the reference as used and the entry stayed locked. The relay now keeps only the credentials of its own mode (none, password or OAuth2), when saved from the console and when a configuration is imported.

---

## 1.34.1

<!-- release: built=2026-12-11T23:27:19Z migrates=false -->

- **plug 2.35.1 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
---

## 1.34.0

<!-- release: built=2026-12-09T20:02:41Z migrates=true -->
- **This version migrates the database** (schema 117 to 118). An older version no longer opens it
  afterwards: take a backup before you update.

- **An application's role is imported under its own name in one click.** On Endpoint security, each role the spec declares has an arrow between its name and the selector: it takes the name as it is, tied to the catalogue role of that name, which the save creates when there is none. The header button is now `Import roles 4/5`, greyed when the spec declares no role, the API's version sits under the route selector, and the bar holds on one line.
- **plug 2.35.0 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
- **A root account can plug in.** Root reaches the plug page and deposits a key there without holding the developer capability, but the tunnel admitted only the keys of accounts that hold it: the connection was refused. The tunnel now admits the same people the page does, and Infra, Plug lists them.
- **Changing tenant no longer ends on a refusal.** A switch made from the user button kept the page the person was on, which the tenant they chose may not open. They are now taken to the first entry of the portal that tenant opens, or failing that to the first UI route it opens. A page the new tenant does open is kept.
- **A tenant can be kept to its own routes.** A new switch on a tenant's General screen, "Only the routes that name this tenant": signed in under that tenant, a person opens only the routes whose access is "In one of these tenants" and lists it, whatever their roles and capabilities, root included. Even the routes that ask nothing are closed to that session, though anyone signed out still opens them; a user named on a route still passes. Made for a session that must show one thing only, such as a board on a control-room screen. A browser going to a page that is shut, or to an address no route serves, is taken to the first UI route the tenant opens; with none, the page says why, as does the 403 of an API; the portal, the Applications menu, the notifications and the mobile app offer only what still opens. Changing tenant gives the usual rules back. Only root and app admins turn the switch. In the admin API, it is the tenant's `restricted`.
- **The portal bar is drawn only on the routes of the portal.** In Portal mode, every UI route wore the bar, listed or not. A UI route the catalogue does not list, or whose entry is disabled, now wears no bar: it keeps its own user button if the route has one, and nothing otherwise. A route that relied on the bar without being listed must be added to the portal to get it back.
- **The pencil stays beside the address on the profile.** With a long e-mail address, the button that edits it dropped to a line of its own. It now sits before the address and stays on its line.

---

## 1.33.0

<!-- release: built=2026-12-08T16:13:00Z migrates=false -->

- **A mail relay can be used without signing in.** Authentication gains a third mode, "No sign-in", for a relay that accepts the gateway by the address it calls from (Google Workspace's SMTP relay, an in-house relay). The account and the password are not used, and the sender address is required. In a configuration, it is `auth: none`.
- **The gateway gives the mail relay its own name.** It introduced itself as `localhost`, which a relay that checks the name refuses by closing the connection (Google Workspace's SMTP relay does). It now gives the domain of the sender address.
- **Applications send e-mail through the gateway's relay (Enterprise).** A service behind the gateway posts one message to `/api/mail` on the internal plane and reads the relay's verdict in the answer; it never holds the relay's credentials. Plain `text` is dressed in the look of the gateway's own mails, `html` is sent as written with theme tokens such as `$theme.primary` replaced by the active theme's colours, and files ride along as they are: the content type says what is sent, `application/json` for a message alone, `multipart/form-data` for a message (the JSON, as the part `message`) and its files (one part `attachments` each). Recipients are accounts of the gateway (`user:name`) or plain addresses. Turned on under Infra, Mail relay, Application mail, where an infrastructure administrator chooses which services may send, reads the API and tries a message. Off until turned on. A new token perimeter, Application mail only, serves the Meerkat token mode.
- **A logo no longer gets a mail clipped by Gmail.** The logo of the built-in pages was written into every mail's HTML, which Gmail does not display and which made it cut the message ("Message clipped"). It now travels as a part of the message. A PNG, JPEG or WebP logo is shown; with an SVG or an icon, the mail shows the application's name instead.
- **Mail bodies are quoted-printable.** A body with a very long line or accented characters is now carried the way every relay accepts.
- **The developer docs always have a way out.** After a session ended on `/meerkat/apidocs` and the person signed in again, Back led to the sign-in page, which sent them straight back to the docs. Back now remembers the page the docs were opened from, never goes to a sign-in page, and the bar offers the applications the session may open: one button when there is a single application, a menu otherwise.
- **The APIs for services are described in the developer docs.** The developer docs of the data plane (`/meerkat/apidocs`) list, beside the routes, what the gateway offers the services behind it: scheduled calls, notifications, mail, users and tenants. They are tried there too: a browser does not reach the internal plane, so the page hands the call to it under the developer's name, with no token to present: trying is what the developer capability is for. The APIs themselves are still mounted on the internal plane only. The console's API drawers of the Scheduler and Notifications screens and the API tab of Application mail are gone; each screen keeps its switch and its access, with a link to the docs.
- **Services list the users and the tenants.** A service behind the gateway reads `GET /api/users` (every account, or the members of one tenant with `?tenant=<id>`) and `GET /api/tenants` on the internal plane. Read only: names, e-mail addresses and custom fields, never a password state or a capability. Off until an infrastructure administrator turns it on from the Users screen (Identity API), with the same access choices as the scheduler and a new token perimeter, `identity`.
- **A tenant's Save stays in view.** On a tenant's General screen, Save sat at the bottom and left the screen as fields were added. It is now at the top right, next to the name, with a Cancel that drops what was typed since the last save.

---

## 1.32.3

<!-- release: built=2026-12-06T23:53:20Z migrates=false -->

- **plug 2.34.8 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
---

## 1.32.2

<!-- release: built=2026-12-06T00:11:45Z migrates=false -->

- **plug 2.34.3 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
---

## 1.32.1

<!-- release: built=2026-12-05T18:51:36Z migrates=false -->

- **A plugged service is shown as such, and left alone.** While a developer's machine answers for a service, the routes list shows a laptop in place of its heart and the Topology a plugged badge, with whose machine and since when. The gateway no longer connects to it to check it is there: that connect travelled the tunnel to the developer's port, every round.
- **The check of an https target speaks TLS.** On an `https://` route, the gateway's background check goes on to the TLS handshake before it closes the connection. A TLS server no longer logs a failed handshake every 30 seconds, and a target that accepts connections without speaking TLS says so in its tooltip.

---

## 1.32.0

<!-- release: built=2026-12-05T14:12:28Z migrates=false -->

- **plug 2.34.0 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
- **A front end reads the role names its API reads.** A route's role mapping (the names its
  application gives its roles, tied to catalogue roles) now has its own section, **Role
  mapping**, under *Identity*, on every route and not only one with an OpenAPI spec: the
  catalogue's roles with a filter, a box to tick the ones the application knows, and the name
  it gives each one, the spec's undeclared names offered as you type. A UI route that puts the roles on its pages writes the mapped
  names the person holds, the ones its token carries: a front end tests `ROLE_ADMIN` like the
  API behind it, whatever the catalogue calls the role. Only the mapped roles are written, as
  in the token; a route without a mapping writes the catalogue's names, as before.
- **A catalogue role is created under the name you choose.** In *Endpoint security*, the
  declared roles no longer offer a role named `<prefix><declared role>`: the **+** button of a
  row opens a dialog that creates the role, the route's prefix and tag filled in, with a
  description, and ties the row to it; every other row can pick it at once. A declared role
  starts on the catalogue role of the same name when there is one, unmapped otherwise.
- **One list of facts for the page and the server.** The facts a UI route writes on its pages
  are the ones its *Identity* section declares, under the names Identity gives them: the page
  and the service read the same vocabulary, and the page's own list of facts, each with its
  own name, is gone. Unticking a fact in *Identity* on a route that forwards nothing to its
  service is now kept on save; it came back ticked before.
- **The Page section.** *Custom* is now *Page*, and holds what *User info* held: the roles and
  the facts written on the page, then the addresses and the custom code. **Preview the page**
  shows what a page carries for a sample user.
- **Existing routes.** A route saved or exported with its own page list of facts is still
  read: on a route whose *Identity* declared nothing, the list becomes its *Identity*, names
  kept; on one whose *Identity* already declares facts, those are what the page now carries,
  and a page name that differed from *Identity*'s is replaced by it. A UI route that has both
  pages and an API with a role mapping now writes the application's role names on its pages.
- **API.** `ui.userInfo.fields` is gone from a route (still read in a configuration file).
  `POST /api/identity/preview` and the `preview_identity` tool take `page` and `roleMap`, and
  answer what a page would carry; an identity with no mechanism can be previewed for its page.

---

## 1.31.0

<!-- release: built=2026-12-04T00:18:59Z migrates=true -->
- **This version migrates the database** (schema 116 to 117). An older version no longer opens it
  afterwards: take a backup before you update.

- **A tenant defines fields of its own** (Enterprise, several tenants): on its *General*
  screen, its administrators add fields (text, number, date, yes or no, a choice, several
  choices, a list) and fill them, up to 20. Every route that forwards the identity sends
  them, without naming them: `Tenant-<name>` in a header, `tenant:<name>` in a JWT, several
  values as an array. That prefix keeps them apart from the application's tenant fields,
  which root and the app admins still set alone: a service knows which word it reads. What
  a client sends under `Tenant-` (or `Member-`) never reaches the service.
- **A tenant defines fields for its members** (Enterprise, several tenants): a second
  section of *General* lists them, and each member's values are filled in its drawer. They
  belong to the membership, so the same person has a value per tenant, and they travel
  under their own prefix, `Member-<name>` in a header and `member:<name>` in a JWT, so a
  service tells the tenant's word about itself from its word about one person. The 20
  count both lists. Under each field it defines, the screen shows the exact name a service
  reads it under. Schema 117 adds four columns, filled in on its own.
- **A member's row opens its drawer.** On *Members*, a click on the row (not on its badges,
  boxes or buttons) shows the account, its member fields, its working hours and its paired
  phones on one page; the clock button is gone. A member missing a value for one of the
  member fields shows a mark beside its name.
- **The name a service reads, everywhere.** Every field definition, the application's on
  *Infra > Model* included, says how it travels, and every value form (account, tenant,
  member) writes under each value the name a service reads it under, `tenant:` or
  `member:` prefix included.
- **An agent reaches every custom field.** `get_field_model` and `save_field_model` read and
  change the application's fields, `save_tenant_fields` a tenant's own fields, its member
  fields and the values of the application's tenant fields, and `save_user` and
  `save_member` take values. `list_users`, `list_tenants` and `list_members` show them, with
  the exact name a service reads each one under and the member fields a member has no value
  for. A field name no definition holds is refused instead of being dropped.
- **Fixed: a header a client sent under a custom field's name could reach the service.** On
  a route forwarding the identity in headers, a custom field sent under its own name (not
  renamed) was not removed from the incoming request, so when the caller's value was empty
  (no value set, no tenant, or no session) the client's header arrived instead. Every name
  the route writes is now removed first.
- **A route's User button section says when the portal overrides it.** With the portal on,
  its bar carries the user menu and the color-scheme switch on every application page, so
  the section's settings do not apply; the section now says so.
- **A route says whether Meerkat drives its application's light and dark.** The *Color
  scheme* section of a UI route starts with one question. **Driven by Meerkat**: the
  visitor's choice is applied to the page through the mechanism, and the switch is always
  offered, in the user button or the portal bar. **Left to the application** (it handles its
  look itself, or has only one): the page is not touched, no switch is offered, and the
  route says what the user button and the portal bar wear, the visitor's system, light or
  dark. *Offer the color-scheme switch* and *The button wears* leave the *User button*
  section, and *always light* and *always dark* leave the mechanism list.
- **What happens to existing routes.** Nothing to do: the former settings are read and
  translated. A route that drove its application stays driven, and if it hid the switch, it
  now offers it. A route set to *always light* or *always dark* is left to the application
  with its chrome in that look. A route that has no light and dark settings at all (only
  possible through the API or an import) is left to the application, its chrome following
  the visitor's system: the portal bar no longer offers a switch over it.
- **API changes.** A route's `ui.scheme` carries `driven` and `chrome` (empty, `light` or
  `dark`); `select`, `button` and the `none` mechanism are gone. The former form is still
  accepted on every write and import, and translated; it is no longer exported, so a
  configuration kept in a git repository shows the new form after its next push.
- **API changes.** A tenant (`/api/tenants`) carries `ownFields`, `ownValues` and
  `memberFields`, a membership (`/api/tenants/{id}/members`) carries `fields`; a save that
  leaves them out keeps them. An application field (account or tenant) can no longer
  be named `tenant-...` or `member-...`.

---

## 1.30.0

<!-- release: built=2026-12-02T19:12:03Z migrates=true -->
- **This version migrates the database** (schema 115 to 116). An older version no longer opens it
  afterwards: take a backup before you update.

- **Sign-in approval on a phone is in every edition, Community included.** A person adds a
  phone from their profile, *Security*, *Approve sign-ins on a phone*, with the free Meerkat
  Companion app: a QR code, then the code the app shows. The pairing and the answers go
  through the push relay, sealed end to end, so the phone never needs to reach the gateway:
  a gateway on a laptop, inside a company network or with an internal name offers it, as
  long as it can reach push.softwarity.io. Such a phone belongs to the account, not to a
  tenant. The administrator's switch, *Application, Security*, no longer needs the mobile
  app to be offered, and the screen says whether the relay answers. A phone's later
  changes (a new push token, its removal in the app) reach the gateway within minutes.
  Schema 116 adds one column, filled in on its own.
- **Open on my phone** (Enterprise): a phone icon in the portal bar, or an entry of the
  account button without a portal bar, opens the page in front of you in the Meerkat
  Companion app, pairing the phone first when it is not yet.
- **Pairing a phone asks for the proof it needs, and no more.** A first phone that
  approves sign-ins asks nothing more than being signed in, as a first authenticator app
  does; when the account already has a second factor, adding a phone asks for that factor
  (a password or a mailed code no longer stands for it), since the phone is a way around
  it. Pairing the companion app right after a sign-in with a second factor (five minutes)
  asks no further proof.
- **The Mobile app page warns before a phone scans an address known on this network only**
  (a local name, a name that does not resolve, or private addresses only): a phone pairs
  there on that network or through a VPN.
- **API changes.** `GET /api/settings` carries `phoneRelay`, the last check of the push
  relay (read only). Turning `mfaPhoneApproval` on is no longer refused on the community
  image.

---

## 1.29.1

<!-- release: built=2026-12-02T14:29:36Z migrates=true -->
- **This version migrates the database** (schema 114 to 115). An older version no longer opens it
  afterwards: take a backup before you update.

- **A phone paired through a phone test address no longer blocks the sign-in once that
  address has closed.** It could not answer any more, yet the sign-in still waited on it.
  It now offers the code instead, or has an authenticator app set up when the phone was
  the account's only second factor. The device stays listed, marked *Test address closed*.
- **A phone answers a sign-in to approve through the push relay as well as directly**, so
  a gateway the phone cannot reach (inside a company network, or known by a test address
  since closed) can still be approved from it. The answer is sealed for the gateway and
  checked exactly as one received directly; the relay reads nothing. It needs the mobile
  app's next release; schema 115 adds one column, filled in on its own.

---

## 1.29.0

<!-- release: built=2026-12-02T09:56:30Z migrates=true -->
- **This version migrates the database** (schema 113 to 114). An older version no longer opens it
  afterwards: take a backup before you update.

- **Phone test mode** (Enterprise). To try the Meerkat Companion app on a gateway no phone can reach
  (a laptop, an internal name), an application admin opens a temporary public address from Application,
  Mobile, for 15 minutes to 4 hours. While it is open, the profile's pairing code carries that address
  and says until when, and only the app's traffic passes through it; the gateway's own addresses do
  not change. It closes at its time, on Close, or when its tunnel or the gateway stops; the phones
  paired through it stay listed, marked "Test address closed". The Enterprise image carries
  `cloudflared` for it. A deployment forbids it with `MEERKAT_MOBILE_TEST_ADDRESS=off` (Helm:
  `mobile.testAddress: false`).

---

## 1.28.0

<!-- release: built=2026-12-01T19:51:48Z migrates=true -->
- **This version migrates the database** (schema 107 to 113). An older version no longer opens it
  afterwards: take a backup before you update.

- **Security fixes from a full audit.** Upgrading is recommended.
  - **Accounts:**
    - an application admin can no longer edit, reset, disable or delete a root account: that stays root's;
    - a tenant admin can no longer reset the password of, nor read the sign-ins of, a member who holds a
      capability (root, infrastructure or application admin, tenant creator, developer).
  - **Tokens:**
    - an API token is no longer accepted by the pages that act for a person (consent, passkeys, personal
      tokens, profile, MFA);
    - a read-only token can no longer reach a vault secret through the relay or collector tests;
    - the agent's group and member tools stay inside the caller's tenants.
  - **Second factor:**
    - a pending authenticator can only be confirmed by the session that started it;
    - a TOTP code is accepted once;
    - a backup code is spent once even when two requests carry it;
    - the sign-in fails closed when the MFA policy or the phone approval cannot be read.
  - **Data plane:**
    - routes match a path without its `;` parameters, and a path with a `.` or `..` segment is refused
      (400): a Java application behind an open route could be reached on a protected path;
    - a GET endpoint rule covers HEAD;
    - identity simulation and the maintenance door refuse a reduced admin token;
    - the maintenance link can no longer send to another site;
    - REMOTE_USER and X-Remote-User sent by a caller are removed on every route.
  - **Phone app:**
    - removing a phone ends the web session its app opened;
    - a password reset forgets the account's phones;
    - a signed request is accepted once;
    - a phone acts only while its account, membership, tenant and working hours allow it.
  - **Robustness:**
    - kept-alive connections idle for two minutes are closed;
    - request bodies on the control plane are bounded;
    - a compressed upstream body is never inflated past the rewrite ceiling;
    - imports of oversized packages are refused;
    - text is cut on a character boundary, so PostgreSQL no longer refuses a write in French or Japanese.
  - **Several nodes:** schema migrations are serialised across gateways sharing one database, and a
    configuration change is never marked as loaded before it is.
  - **Built with Go 1.27.4.**
- **Behaviour changes to know about.**
  - **Agents (OAuth):** an agent's code exchange must repeat the `redirect_uri` it gave at the
    authorization.
  - **Relay and collector tests:** testing with vault references, or with a stored secret, now needs that
    relay host or collector address saved first.
  - **Identity attributes:** an attribute renamed to a registered claim name (`sub`, `exp`, `iss`, `aud`,
    `iat`, `nbf`, `jti`) is refused when the route is saved.
  - **Imports:** an imported route that would not compile is refused.
  - **Audit list:** a page of the audit trail returns at most 1000 events (the export keeps its own
    ceiling).
  - **Docker discovery:** a Docker daemon that stays silent is read again every ten minutes.
- **The console keeps settings from overwriting each other.** Each change re-reads the settings before it
  is written, and changes on one screen are written one after the other. Branding and the user fields can
  no longer be wiped by a read that failed. Times are shown as times, never "3 days ago". Angular 22.3.
- **Sign-in and accounts, tightened.**
  - **Joining an external sign-in to an account:** a sign-in at an external authority no longer joins an
    existing account because the verified address matches, for every account including root. With a mail
    relay, a code goes to the account's own address, then the account's second factor is asked if it has
    one. Without a relay, the person signs in with the existing account and connects the authority from
    the profile.
  - **Confirm it is you:** connecting an authority from the profile and confirming a phone pairing ask
    for a fresh proof (authenticator code, passkey, mailed code, password or the linked authority), valid
    ten minutes and used once. An account with no way to prove itself cannot pair a phone.
  - **Authorities:** the three-way "Two-factor" setting becomes "Exempt from Meerkat's two-factor"
    (`mfaExempt`). Existing authorities keep their behaviour ("Left to the authority" becomes exempt, the
    others not exempt); a new authority starts exempt. The admin API refuses `mfaRequired`; older
    configuration files still import.
  - **Sign-in by mailed code** is for local accounts only: it closes with the local accounts, and an
    account that exists only through an external authority gets no code.
  - **Passkeys** must verify their user (PIN or biometrics). A security key without a PIN can no longer be
    registered, and a passkey already registered on one fails at sign-in. A passkey whose counter goes
    backwards is refused and written to the security trail.
  - **Profile password change:** five wrong current passwords lock it for fifteen minutes.
  - **Phone approval turned off:** accounts that relied on the phone alone set up an authenticator app at
    their next sign-in, and are told by mail when a relay is configured.
  - **Capabilities:** nobody but root changes their own capabilities, and an administrator grants or
    revokes only a capability they hold.
  - **Password reset:** only root hands out a temporary password. An application admin or a tenant admin
    mails the reset link; without a relay or an address, the reset is refused.
  - **Tenants:** only root and application admins switch a tenant on or off. Deleting a tenant also
    deletes its sessions, tokens, schedules and notifications.
  - **Sign-in history:** a tenant admin sees a member's sign-ins into that tenant only; tenant switches
    are recorded. A tenant admin sees the directory groups of the tenant's own members only.
- **Paired phones in the console** (Enterprise): an account's drawer and a member's drawer list the paired
  phones, with Remove, which also ends the device's web session.
- **LDAP StartTLS** (Enterprise): an ldap:// directory can switch to TLS before the password is sent. The
  console warns under an address that travels in clear (ldap:// without StartTLS, SAML metadata or a git
  location over http).
- **Settings are saved partially:** `PUT /api/settings` keeps every field the body does not name, and a
  failed save saves nothing. Lists are replaced whole.
- **Data plane.**
  - Applications no longer receive any Meerkat cookie (sessions, trusted browser, sign-in flow, passkey,
    maintenance pass, UI test) nor any value shaped like a Meerkat API token. Language and colour-scheme
    cookies still go through.
  - Files added to a route are served on the route's hosts only, under its access rule; HTML, SVG and XML
    files are sandboxed.
  - While Force HTTPS is on, HSTS is never withdrawn; it is withdrawn only once Force HTTPS is off.
  - An application's CSP is opened to the gateway's `/meerkat/` prefix (plus `/logout`, `/select-tenant`,
    `/select-group` for connections) instead of the whole site.
  - Per-address rate limits count an IPv6 client by its /64.
  - Helm chart: `service.externalTrafficPolicy` is `Local` by default on a LoadBalancer or NodePort
    Service, so the gateway sees the client's real address. Upgrading such an installation changes its
    Services in place: only nodes running a gateway pod take traffic. `Cluster` brings the old behaviour
    back.
- **Phone app protocol** (the apps are updated in step).
  - The approval key signs its own hand-over when approval is turned on.
  - Sealed pushes carry their time and expiry; an expired one is not shown as valid.
  - Notification lists page by a cursor (`next`, `cursor=`) that never skips nor repeats a line.
  - The portal is refused when the format the device declared at pairing is no longer offered.
  - `/meerkat/mobile/v1/open` signs in only inside the app; elsewhere it answers a page.
  - In a single-group tenant, the phone acts in the group of the session that paired it.
  - The gateway is an address without a path.
  - The shortcut's profile is signed with the certificate of the gateway's public name when it has one.
- **Live screens:** with two operators of different perimeters, or two scheduler screens with different
  filters, a change now refreshes every screen, not one of them.
- **Console:** a screen whose read failed says so, with Retry, instead of an empty list or a blank form
  that saving would write over the real settings. The maintenance badge and a certificate's expiry show
  dates.

- **The Mobile screen previews the app** (Enterprise). Beside the menu, a phone (or a
  tablet) shows the app's menu as a person who may open every page sees it, with the
  application's logo and colour, in light or in dark. Notifications is always in that menu, listed as a fixed line: a
  phone paired with no page open to the person still gets its notifications, and opens on
  them. The push relay field is gone: the pushes go through Softwarity's relay, the only
  one that can reach the app. **API change**: `relay` is no longer part of
  `/api/mobile/portal`.
- **Light or dark, and the language, in the Meerkat app** (Enterprise). The gateway's bar
  stands down in the app, and with it its two switches: the app's menu now offers them
  when the applications of the menu take them (a route whose user button offers the
  switch, the languages its UI speaks). The choice is kept on the account, as on the
  web, and the app's pages wear it; the app's header follows the theme's dark colour in
  dark.
- **The Security screen saves as you go.** A switch or a choice in a list is saved the moment
  it changes; the password rules and the rate limits, made of numbers to type, each have
  their own Save, enabled once something in them changed. The single Save at the foot of
  the screen is gone.
- **Approve a sign-in on your phone** (Enterprise). A second factor beside the code: the
  sign-in page shows two digits, and the paired Meerkat app asks for them; the phone's
  biometrics sign the answer. Turned on in Security, then by each person in the app, on a
  phone already paired. *Not me* refuses the sign-in and mails the account; three
  refusals in a row pause the approval for a quarter of an hour, the code staying open.
  It counts as the mandatory second factor.
- **Two actions on a notification, or an acknowledgement.** A notification now offers up
  to two actions (a yes and a no), drawn in the drawer, on the page and as the buttons of
  the desktop notification. **API change**: asking for an acknowledgement (`ack`) and
  offering actions exclude each other: a message with both is refused (422 on `ack`).
- **Notifications on the phone** (Enterprise). The Meerkat app gets a notifications screen
  for all its pairings, read through signed calls of the reader's API; an action pressed
  on the phone is made by the gateway, through its route, as the reader; Acknowledge works
  there too. On the phone, Open leads only to a page of the app's menu: a desktop page no
  longer opens in the app. The app also names the account of each pairing, since one phone
  may hold several accounts of a gateway.
- **The plug strip starts folded** to its orange tab, which says a service is plugged
  without covering the bottom of the page; a tap opens it, and it stays open for the
  tab's session.
- **A person no longer leaves a tenant from their profile.** The *Leave this tenant*
  link and its page (`/profile/leave`) are gone: who belongs to a tenant is its
  administrators' decision, or the group rules', which put back at the next sign-in a
  membership someone had left. An administrator removes a member as before. The
  `member.leave` lines already in the audit trail stay readable.
- **Closing is the one way to put a notification away.** Deleting is gone: a
  notification lives as long as its sender said (30 days by default, 90 at most), and
  what a reader closed waits under *Closed* on the notifications page, to reopen, until
  then. The page no longer carries the trash; its *Delete all* is now *Close all*, and
  asks nothing since it can be undone.
- **API changes.** On the data plane, closing is `DELETE`: `DELETE
  /meerkat/notifications/{id}` closes one (it no longer deletes it for good), `DELETE
  /meerkat/notifications` closes them all and answers `closed` and `kept`, and `POST
  /meerkat/notifications/{id}/close` is gone. On the internal plane, `DELETE
  /api/notifications/{id}` withdraws for every reader only: with `?user=` it is now
  refused (400), and the answer names `POST /api/notifications/{id}/close?user=`, which
  puts it away for one reader. The audit trail no longer writes `notification.delete`. A
  notification 1.27.0 deleted for a reader stays out of their lists.
- **The notifications page is the gateway's, and only it.** The Portal screen no longer
  offers a page of your own: the drawer's link, the mails, the snackbar and the desktop
  all lead to `/meerkat/notifications`. A `notifyPage` stored before, or in an imported
  configuration, is ignored and dropped at the next save. An application that wants the
  notifications in its own screens reads them with the reader's API, now documented in
  the console's *Publishing notifications* drawer as well as on the site.
- **The console marks the notification screens as Enterprise**: the page, its drawers
  and a tenant's Notifications section carry the EE badge, as the menu entry did.
- **Notifications reach the paired phones** (Enterprise). A notification published with
  `"channels": ["web", "mobile"]` (or `["mobile"]` alone) is also pushed to the paired
  phones of its readers, sealed for each device: the push relay, Apple and Google only
  see a neutral "New notification" in the reader's language. `mobile.detail` gives the
  phone its own link (the detail's when absent), and decides who receives it on the
  phone by the same rule as the web. The answer adds `devices`, and the sender's listing
  counts the pushes by state in `pushes`. Withdrawn or replaced, it is taken off the
  phones. Without `channels`, a notification is the web one it always was. Refused with
  a 422 that says why: an unknown channel, the mobile channel while the mobile app is
  off, `mobile.detail` without the mobile channel. Sent to the phones
  alone, it stays off the web page.
- **The pushes go through Softwarity's relay**, `https://push.softwarity.io`, unless
  Application, Mobile names another one (for tests, mostly). The gateway needs an HTTPS
  way out to it, nothing coming in. *Test on my phones*, on the same screen, sends a test
  notification to your own paired devices and says what the relay answered for each
  (`POST /api/mobile/test`). The gateway signs its calls to the relay with a key it makes once and
  shares between its nodes; nothing is registered anywhere.
- **A tenant's notification builder sends to the phones too** whenever the mobile app is
  on, and says so under the message; the notification's drawer counts its pushes by
  state.
- **The snackbar of a new notification opens where it leads.** *Open* now goes to the
  notification's link, marking it read on the way, as the drawer does; a notification
  with no link shows no *Open* (the bell lists it). The first news of a page, while
  the browser was never asked, offers *Show on my desktop*: browsers only let a page
  ask from a click, so the offer rides the news. The notifications drawer offers the
  same at its top, and says when the browser blocks it.
- **A notification's detail may lead to the notifications page**: `"detail": {"board":
  true}`, alone, besides `{service, path}` and `{url}`; the console's composer offers it
  as *Notifications page*. Its *Open* then leads there, in the snackbar, the drawer, the
  mail and on the phone. An action cannot.

---

## 1.27.0

<!-- release: built=2026-11-28T01:46:33Z migrates=true -->
- **This version migrates the database** (schema 105 to 107). An older version no longer opens it
  afterwards: take a backup before you update.

- **A route can be kept for those who administer, not for a role.** Who may call it offers
  a new level, *With capabilities*: root, infra admin, app admin, developer, and with
  several tenants, tenant admin (the owner of the active tenant or one of its ADMIN
  members), of any tenant or of the ones named. Root always passes. No role opens such a
  route, `ROLE_ADMIN` included, since a tenant administrator can put any role in a group.
  The level is posed on the whole route; an endpoint override or a rate limit refuses it.
- **A service can learn what its caller is**: Auth forward offers the `capabilities`
  attribute, a list in a JWT and a comma-separated value in a header.
- **The time zone is optional, and a currency joins it.** Infra > Model, Account fields,
  has a switch for each. On, the person chooses it on their profile page (a currency
  shows an amount written in it), and it is ticked on the routes that already forward
  facts about the caller: `timezone`, `currency` (an ISO 4217 code such as `EUR`). Off,
  the profile no longer offers it, it leaves every route and stops deciding anything.
  A person who chose no currency gets the one their browser's language points to
  (`fr-FR` is EUR, `de-CH` is CHF), read on each request; the profile names it on its
  "browser" option. An installation that never chose keeps the time zone, as before,
  and has no currency.
- **An application written for the root can live under a prefix.** A UI route that strips
  a prefix has a switch, *App written for the root* (Custom section): the gateway then puts
  the prefix back in the links of its pages (`href`, `src`, `action`, `srcset`, inline
  styles), in the `url()` and `@import` of its stylesheets, and in the calls its scripts
  make (`fetch`, XHR, WebSocket, EventSource). An address a script sets on an element or
  on `location` stays out of reach: such an application needs a host of its own.
- **A route says when its pages ask for addresses outside it.** Requests coming from a
  page of a UI route that strips a prefix, which leave that prefix and land on a route
  taking every path, on a 404 or on no route, are listed on the route's screen with the
  route that answered instead, until the route is saved again. Also in
  `GET /api/routes/{id}/strays` and in the `get_route` agent tool.
- **Notifications have a bell in the portal bar.** In portal mode, a bell with the unread
  count sits just before the color-scheme switch (at the foot of the rail, at the right of
  the header). A click opens a drawer against the bar, over the page: each notification
  with its level, its title, its text cut at two lines (a chevron unfolds it), who sent it
  and when; a click on the text marks it read, a cross closes it, and under it its
  action, Open and Acknowledge. The drawer links to the notifications page. The bar no
  longer serves the special Notifications entry of the catalogue.
- **The notifications page shows its rows the same way**: the action, Open and Acknowledge
  always visible, Delete and Close at the end of the title.
- **A reader sees the notifications of their session's tenant only.** Those of their
  other tenants wait there and appear when they switch (list, badge, snackbar, desktop).
  A message sent to every tenant is still one item, read, deleted and acknowledged at
  once in all of them.
- **Two levels to put a notification away.** The cross closes it, in the drawer as on the
  notifications page: gone from both, read, and kept until it expires. The page's *Closed*
  chip lists them with Reopen. The trash of the page deletes for good, open or
  closed, and Delete all is for good too. On the data plane API, `POST
  /meerkat/notifications/{id}/close` and `.../reopen` are new, `?closed=1` lists what was
  closed, and `DELETE /meerkat/notifications/{id}` is now for good.
- **A built-in palette can be made live.** Activating one (Crimson, Forest...) used to
  fail with "no such theme": it is now stored under its name and the stored theme made
  live. Activating it again makes live the same copy; a name another palette already
  holds gets a number ("Crimson 2").
- **The portal catalogue no longer has a Notifications entry**: the bell of the bar took
  its place. One a stored catalogue or an older configuration still holds is ignored, and
  dropped at the next save. The Portal screen, the agent tool and the admin API no longer
  offer it: a `special` sent on a portal entry is dropped.
- **The account button opens the notifications drawer** when there is no portal bar: it
  wears the unread count, and its Notifications entry opens the same drawer as the bar's
  bell, along the side of the page opposite the button. The drawer is one component for
  both, carried by the Enterprise image only.
- **The notifications page wears the account button** without the portal bar: the one of
  the application the reader came from, where it sits there, and its back arrow leads to
  the page they left, even when the browser keeps no way back.
- **A service says the work is done.** On the internal plane, `POST
  /api/notifications/{id}/read` and `POST /api/notifications/{id}/close` mark a
  notification read or closed for every reader, or for the one `?user=` names (an id
  or a user name); `DELETE /api/notifications/{id}?user=` deletes it for that reader
  only. An acknowledgement still owed does not hold them back. Close and delete are on
  the audit trail (`notification.close`, `notification.delete`).
- **A withdrawn notification leaves no placeholder.** It now leaves every reader's
  list and count, the way a replaced one does; the row *This notification was
  withdrawn* is gone.
- **A notification carries one action at most.** A second one is refused on the
  `actions` field; put the others in the page Open leads to.

---

## 1.26.1

<!-- release: built=2026-11-19T04:46:06Z migrates=false -->

- **Audit events and traces no longer say Meerkat in their attribute names.** An audit
  event belongs to the service it audits, so the caller is named as OpenTelemetry names a
  user, and the tenant the same way: `meerkat.roles` becomes `user.roles`,
  `meerkat.tenant.id` and `meerkat.tenant.name` become `tenant.id` and `tenant.name`,
  `meerkat.token` becomes `user.token`, and the route a call came through, `meerkat.route`,
  becomes `gateway.route`. `meerkat.group` is gone: no route can forward the chosen group,
  so nothing behind the gateway could read it back, and `user.roles` already says what it
  gave. Queries and dashboards on the old names need the new ones (in Loki, `tenant_id`,
  `user_roles`, `gateway_route`...).
- **An audited call carries the caller's custom fields**: the account's as `user.<name>`,
  its tenant's as `tenant.<name>`, a list for a multiple choice, as a JWT carries them. A
  custom field can no longer be named `id`, `name` or `token`, which those owners already
  carry.

---

## 1.26.0

<!-- release: built=2026-11-17T06:08:59Z migrates=true -->
- **This version migrates the database** (schema 104 to 105). An older version no longer opens it
  afterwards: take a backup before you update.

- **The endpoint screens read like the application's own swagger.** Endpoint security, rate
  limits and audit group the operations under their tags, in the spec's order, each section
  with what its tag is for and a chevron that folds it; operations without a tag sit under
  "default". The column headers are gone: the API version stands beside the route selector, the
  method and tag filters at the right of the bar. An operation's drawer leads with what it does,
  its path below in smaller print.
- **Only the roles an application declares are shown beside an operation.** The "Signed in" and
  "Public" marks read from the spec are gone: a stock spec declares a credential on every
  operation whatever the deployment does, and beside a route Meerkat leaves open it read as a
  contradiction. The declared roles stay, since they are what a route maps.
- **Swedish is a shipped language.** The built-in pages (sign-in, two-factor, profile,
  notifications, the not-found page, the user button) and the mails now speak Swedish too,
  twenty-two languages in all. A route offers it by declaring `sv` among its locales.
- **Dependencies brought up to date.** Angular 22.2.5 and Angular Material 22.2.6 in the console,
  the live channel library 0.6.0 on both sides, Playwright 1.65.0 for the tests, and fast-uri 3.1.9
  in the build tools (four URI parsing advisories; it is not part of what ships).
- **The console's live channel uses livewire 0.6.0's sources that know who is asking.** One
  registry for every reader instead of one per perimeter; nothing changes on screen.
- **An audit event says which service it audits; `meerkat.stream` is gone.** Sent to a collector,
  an audit event carries the resource attribute `audit` set to the service it is about, the first
  label of the route's upstream host (`audit=orders-api`), or `audit=meerkat` for sign-ins and
  console changes. A line without it is a log: the logs carry nothing any more. Attribute and
  value are set under the switches of Infra, OpenTelemetry, Audit, and a route sets its own value
  in its OpenTelemetry section. **A collector or a log backend that selected on `meerkat.stream`
  must select on `audit` instead**: in Loki, index `audit` (`otlp_config`) and keep the audit
  with `{audit=~".+"}`.
- **A route's OpenTelemetry section reads Traces, Metrics, Audit.** Only the traces are set there;
  the audit part counts the audited operations and opens Endpoint audit on that route, or says
  an OpenAPI contract is needed. Where the OpenAPI contract is chosen, the route now says what
  depends on it: endpoint security, endpoint rate limits, endpoint audit, the API reference.
- **The audit configuration file is gone.** Endpoint audit no longer exports a route's rules
  and the route editor no longer uploads them: the rules travel with the configuration export.

---

## 1.25.4

<!-- release: built=2026-11-10T09:28:59Z migrates=false -->

- **plug 2.33.0 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
---

## 1.25.3

<!-- release: built=2026-11-10T04:25:50Z migrates=false -->

- **Tab goes from the username straight to the password on the sign-in page.** "Forgot your
  password?" sat in the password's label, before the field, so the keyboard stopped on it between
  the two and a Tab too many opened the recovery page. It is now under the sign-in button, where
  the page already put it when there is no password form.
- **The Topology screen says each service's state in a badge.** In its corner, how many of its
  replicas answer out of how many - 3/3 in the accent, 1/2 in orange, 0/2 in red, ? before any
  check - with the words, and for one that does not answer the reason and since when, in its
  tooltip. An instance card shows its version in the corner, its start in that tooltip, and wears
  the frame's colour when it is the one answering the screen; Ready and This node are gone, Not
  ready and Past the license stay for when they are true. Every address and host name has a button
  that copies it, the database links run straight down from each instance, and Services is a frame
  like Meerkat.
- **The profile's time zone has a UTC button** beside the field, and the field draws its own
  chevron, clear of its edge.
- **One orange for "partly"** across the console: a service partly up on the
  routes list and the Topology screen, and the refused requests of the traffic chart.

---

## 1.25.2

<!-- release: built=2026-11-09T15:35:40Z migrates=false -->

- **The portal's bar makes room for a page with layout containment instead of a transform.** The
  page still moves below and beside the bar with its fixed elements - an application's own top bar,
  side menu and dialogs land in the room left to it - but the browser no longer composites the
  whole page as a transformed layer, and applications render better behind the bar.

---

## 1.25.1

<!-- release: built=2026-11-09T14:34:11Z migrates=false -->

- **The portal's bar keeps the entry you clicked.** Two entries may open the same application at
  two places - its home, and one of its dashboards - and once inside, the application moves on to
  addresses neither entry names. The bar matched the address and selected the other entry, or none.
  It now holds the entry clicked, for the tab, as long as the pages come from the application it
  opened, a reload included; another entry clicked or another application reached, and the address
  decides again.
- **An agent saving the portal no longer wipes its icons.** The settings an agent reads describe
  each entry's icon in a line rather than carry the drawing, and the portal tool takes the
  catalogue back whole: sending it back as read, to add or move one entry, erased the icon of every
  other entry. An icon that comes back described now keeps the drawing already stored.

---

## 1.25.0

<!-- release: built=2026-11-08T13:00:44Z migrates=false -->

- **The portal's bar now moves the whole application clear of it, fixed elements included.** It
  used to pad the page, which moved what flows but not what an application places itself against
  the window - its own top bar, side menu, dialogs - and an off-the-shelf application came apart
  under the bar. The page is now set below and beside the bar as a whole, so those land in the room
  left to it, with no rule to write. The bar itself sits in the browser's top layer. What still
  counts from the window is what no stylesheet can change: an element sized `100vh` runs past the
  bottom by the bar's height, and a menu placed from the mouse's coordinates opens offset by it;
  such an element takes a rule in the route's custom code. It is set on each module of the portal
  (**Make room for the bar**, on by default; `overlay` on the entry in the API), and a route outside
  the portal is not moved. Turned off, the bar draws over the page and publishes the room it takes as
  `--meerkat-top`, `--meerkat-left` and `--meerkat-right`, for the application's own rule, for
  example `header { top: var(--meerkat-top, 0px); }`.
- **Comparing configurations now shows a route's own code.** A block of CSS or JavaScript rewritten
  between the two sides reads as that block changed, and its **code** button shows both versions side
  by side, line by line; so does any text over several lines, such as a language hook. The files
  uploaded on a route and its OpenAPI spec are compared by their content: a route that differs only
  by a rewritten file is no longer shown as the same, and the file is named.
- **Saving a route no longer sends the routes list back to the top.** The saved route's row is
  replaced in place instead of the whole list being read again behind a spinner; enabling,
  disabling and deleting a route do the same. Other consoles showing the screen follow the change
  live, as before.
- **The upstream of a route can be searched.** With a namespace chosen, the service field filters as
  you type, on the service's names and on what is said beside them, instead of a list to scroll.

---

## 1.24.0

<!-- release: built=2026-11-06T17:36:10Z migrates=true -->
- **This version migrates the database** (schema 103 to 104). An older version no longer opens it
  afterwards: take a backup before you update.

- **Inside the cluster, Meerkat has an issuer of its own: its internal plane's full name.** The
  internal discovery document names it, and so do the tokens of an OIDC sign-in asked on the
  internal plane and **every route's JWT**; the public discovery and the tokens asked on the
  application plane keep the public issuer. An application whose server only reaches the internal
  plane - Argo CD, which reads the discovery at its issuer - is given that name and needs nothing
  from the public DNS. The OIDC / JWT drawer shows it, to copy. **Breaking:** a service that
  verifies a route's JWT against the public issuer written in its own configuration refuses it
  now; a service that reads the issuer in the internal discovery follows by itself. Either give it
  the internal name, or write the issuer it expects on its route: Auth forward has a new **Issuer**
  field (jwt, signed-jwt, oidc) that replaces the `iss` of that route's tokens.
- **An OIDC client can read its secret from the Kubernetes Secret its application's chart
  generates.** Under **Given by the application**, the secret field is now an editable select:
  typed, it is the secret, as before; chosen, it is a key of a Secret (`namespace/name/key`),
  read at each sign-in. The application rotating its secret is then all a rotation takes, and
  nobody copies it from one screen to another. The field offers the keys the applications
  behind the routes read, found in their pods, with those routes; nothing is declared, in the
  gateway's chart or the application's. **The chart now lets the gateway read the Secrets of
  the whole cluster** (`rbac.readSecrets`, a ClusterRole with `get` on secrets, on by default,
  never a list): set it to `false` where the gateway must not, and paste the secret instead.
  An exported configuration carries the reference instead of the secret's hash. **Given by the
  application** now comes before **Generated by Meerkat**.
- **The compose screen says when a block of a route's own CSS or JavaScript is switched off.** Its
  chip showed the block's raw content, cut before the switch: it now reads `CSS code, head-end
  (off)`, and any element of a list switched off says `(off)` the same way.
- **A table row that opens something answers the click with a ripple,** as Material's rows do: the
  console's lists, the vault, the scheduler, the routes, and the routes of Metrics that unfold.
- **An account that administers nothing opens the console on License.** It landed on Tenants, an
  entry its rail does not show, reading "No tenant yet" about the tenant it belongs to.
- **A tenant's screens open only for whoever may read that tenant.** An infrastructure or an
  application administrator, or another tenant's administrator, who typed the address of one
  stayed on a tenant page whose every request was refused; they now go back to their own screens.
  The tenant list likewise opens for root, tenants' administrators and whoever may create one.
- **On the community image, Data plane's Notifications is shown locked,** with what it would bring,
  instead of opening a screen the image cannot serve.
- **A backup code can be typed on a phone.** The two-factor field asked for the numeric keypad,
  and a backup code has letters: whoever had lost their authenticator could not type theirs. A
  code typed in groups or pasted with spaces is accepted too.
- **The page an application's sign-in lands on when it is refused speaks to the person.** It
  said which screen of the console held the fix; it now says what is wrong in plain words, gives a
  reference to pass on to the administrator (`unknown-client`, `return-address`, `no-public-name`,
  `unreadable-request`, the documentation's table says what each one wants) and a way on: the
  applications open to them, the profile or the sign-in.
- **Security no longer offers a password change to an account without a password.** An account
  that signs in through an authority alone landed on a form asking for a current password it never
  had.
- **Removing a passkey asks first.** The cross removed it at once; it now asks in the passkey's own
  row, and only the button there removes it.
- **The page shown while an application is served from a developer's machine speaks the
  reader's language, and says what it changes:** what they open runs that machine's code, not the
  deployed version. Testers meet it, not only developers.
- **The split and drawer page layouts are drawn as described again.** The split's brand half
  had shrunk to a strip in its middle, and the drawer stood in the centre of the screen instead of
  against its edge; the "Powered by" mark sat astride the seam. Each now keeps its half or its
  edge, and the mark sits under the form.
- **The developer's pages speak the reader's language too:** the Developer page, the plug key
  page, the Developer entries of the user menu, the UI test bar and the banner every page shows
  while a service is plugged. They were English everywhere.
- **Every built-in page has a real title.** What a page asks ("Two-factor authentication",
  "Check your inbox") was its smallest text, in spaced capitals; it is now a heading, the largest
  words of the card, in the theme's display face and primary colour. Spaced capitals stay for the
  labels over a group, and go back to normal letter spacing in Arabic, Hindi and Thai, whose
  letters join or stack.
- **The one action of a page that is a link is a filled button:** "Sign in" once a password is
  reset or an account confirmed. A test now measures every text of every built-in page against
  what is behind it, in light and dark, under the default palette and an inverted one.
- **The two-factor page is one card.** The code by e-mail sits under Verify, and the second
  "Sign out" is gone: the one at the foot remains.
- **Error messages are announced** to screen readers as they appear.
- **Leaving a tenant reads as a warning,** not as a title.
- **The pages that wait for a mail say where it went** ("Sent to alice@acme.example": the
  visitor's own words, so nothing about an account is told) and offer to send it again, to use
  another address, or to go back to the sign-in. The forgotten password page says it will send a
  code, and to keep the page open, when the gateway mails a code rather than a link; the
  confirmation page gives the link's real lifetime instead of an always "24 hours".
- **A link that no longer works has a title and one button:** ask for a new link, sign in, or
  back to the profile, with "Already used it? Sign in" under a spent reset link. It was a red line
  in an empty card.
- **The group in use is marked "Current"** in the group chooser, instead of looking refused,
  and why a tenant or a group is closed reads at body size.
- **The issue report no longer attaches the console by default.** It can hold personal data;
  the reporter ticks it when it helps.
- **The sign-in page puts its other ways in together.** Under the form, one column of alike
  buttons: the passkey first, the authorities, then a code by e-mail; "Forgot your password?" sits
  beside the password label, and "New here? Create an account" at the foot. Where the browser can,
  the passkey is offered in the username field's autofill as well.
- **The maintenance page comes back by itself.** When the switch goes off, every open
  maintenance page is told on the live channel and loads what was asked for; one whose gateway
  restarted (an upgrade) does the same when the channel returns. No page re-reads anything on a
  timer.
- **The account's Security page is in two groups:** how one signs in (password, two-factor,
  passkeys, connected accounts, API tokens) and where one is signed in (active sessions, sign-in
  history). "Leave this tenant" moved from the identity to the foot of the profile, where a stray
  click on a fact cannot find it, and cancelling a password change goes back to Security.
- **An administrator contact in the branding.** An e-mail or a web address, offered as "Contact
  your administrator" on the pages that tell somebody to ask one: refused, the waiting room, an
  application's refused sign-in. Also in the configuration export and the `save_branding` tool.
- **The refused and waiting pages no longer say "continue without signing in"** to someone who
  is signed in: the links under them are "open to you meanwhile".

---

## 1.23.0

<!-- release: built=2026-11-04T13:15:02Z migrates=true -->
- **This version migrates the database** (schema 102 to 103). An older version no longer opens it
  afterwards: take a backup before you update.

- **A license turns the evaluation image into Team or Enterprise.** Paste, drop or mount the
  license file: it is checked offline against the key in the binary, and the evaluation notice
  goes from the pages, the mails and the console with no restart, on every instance. Nothing
  calls home.
- **Team covers one tenant and one instance per installation; Enterprise has no ceiling.** A
  second tenant is refused with a sentence, when it is created, when a configuration would bring
  it, or when turning on several tenants. Tenants already there keep being served, but the
  evaluation notice stays while more are served than the license covers: turning off Several
  tenants ends it and deletes nothing. More instances than covered for over 15 minutes bring the
  notice back, and traffic is never touched.
- **A license is a perpetual fallback.** Past its date, updates and support stop, and the versions
  built until then stay yours. A version built after that date runs as an evaluation, the
  notice included and traffic untouched, until a version from the term runs or the license is
  renewed. The license counts to the end of its last day.
- **A version past the license does not migrate the database on its own.** Running it can be
  undone, a migration cannot: an earlier version no longer opens the database. So it stops before
  migrating, writes nothing and says why in its log; the version you ran before starts again as it
  was. Renew the license, or take a backup and set `MEERKAT_MIGRATE_PAST_LICENSE=true` to migrate
  and run as an evaluation, which the audit trail records.
- **Infra > Topology draws what serves the installation.** Every instance with its version and
  whether it is ready, the database they share, and what the license says of their number. More
  instances than the license covers, two versions running at once or an instance not ready are
  said there in words, with a badge on the entry and on Infra in the rail. Beside them, the
  services the routes point at, named by their routes, and whether each answers. It follows the
  gateway live, with no refresh.
- **A block of custom CSS or JavaScript can be switched off.** On a UI route's Custom section, each
  block has a toggle: off, it stays on the route, its code or file kept, and leaves the page; on
  again, it is back where it was.
- **No part of an OIDC client's secret reaches the audit trail any more.** Changing a secret is
  recorded as drawn or given, nothing of it. A secret the application brings is now recognised by
  its hash's fingerprint (`sha256:...`) rather than by its first four characters, on the list and
  in an exported configuration; the update rewrites the ones already kept and the audit lines
  that named them.
- **The vault says which entries want filling.** An import brings the names its routes expect,
  never their values: those entries, secrets included, are marked "no value", and an entry past its
  reminder date "expired on". They come first in the list, marked on their edge; one notice above
  counts each kind and narrows the list to it, and Vault in the rail carries a badge until they
  are filled. Used by gives one chip per kind of user ("git location: platform, billing, storefront +2").
- **The vault's Used by names the git locations.** An entry holding a configuration repository's
  access token read "not used", and looked like a leftover to delete.
- **A trial license ends on its date.** Softwarity can give one for a set time; past its last day the
  gateway is an evaluation again, whatever the version, with no restart and traffic untouched. The
  License screen says when it ends.
- **Remove license goes back to evaluation.** On the License screen, root takes a pasted license
  away: the notice returns on every instance, and traffic and configuration stay as they are. A
  license mounted by the deployment is removed from the deployment.
- **The console can say a newer version is out, and what installing it would do.** Off by default:
  root turns on Check for updates on the Release notes screen, and the gateway then reads a public
  file once a day, sending nothing about itself. A newer version lights the Meerkat entry of the
  rail and Release notes, and its notes open the screen, marked Not installed, saying whether it
  falls outside the license and whether it migrates the database. Nothing is installed from there.
  `MEERKAT_UPDATE_FEED` points the check at your own copy of the file.
- **Release notes say when a version migrates the database.** The line is written by the release
  itself, so it cannot be forgotten: an older version no longer opens the database afterwards.

---
- **The images change names. If you run the community edition from `softwarity/meerkat`, move to
  `softwarity/meerkat-ce`.** `softwarity/meerkat` is now the image a license turns into Team or
  Enterprise, and without one it runs as an evaluation, with a notice on its pages. Every community
  version is on `softwarity/meerkat-ce` under the same numbers, with `latest`, `X.Y` and `X`. The
  `eval` and `X.Y.Z-eval` tags stay as they are and get no new version; nothing is published on
  ghcr.io any more. The Helm chart's default image is `softwarity/meerkat`: the community edition
  is `--set image.repository=docker.io/softwarity/meerkat-ce`, or `values-ce-one-node.yaml`.

## 1.22.0

- **In the portal, the colour scheme switch sits beside the account button.** It leaves the
  profile line of the menu: above the button in a rail, to its left in a top bar, one click
  instead of two. It follows the page shown and is not drawn on a route without a colour
  scheme. Outside the portal, the account button is unchanged.
- **Compose a configuration from two, value by value.** Configuration opens on the Compose
  tab: what runs on the left, anything on the right (what runs, a saved configuration, a git
  location, a YAML file or a package, picked or dropped), the result between them. Every
  difference is a block to decide with a radio on each side: an object whole, one field (down
  to `identity.ttl`), one element of a list (a role, a predicate, a TLS name, in or out, dragged
  into order). A route taken from the right brings the roles it names along; a reference nobody
  declares is said; only a role's parent or a group's tenant left out blocks applying. The
  portal setting is drawn, not only listed: under its fields, a miniature of the bar each side
  describes, a click opening a container on its modules. What the result would lack is said
  above the columns before anything is applied: a vault entry this gateway does not hold, a spec
  or files a plain file never carries, parts not applied on this edition, an OIDC binding in
  suspense. The result is applied as current, saved on the shelf, or pushed; saved on the
  filesystem, a window offers a file or a package and says what the chosen one leaves behind. The
  API is `POST /api/configurations/compose` (preview) and `.../compose/apply|save|export|push`,
  with a recipe an agent replays: `compose_configuration`.
- **A push goes where you have looked.** From the console, a push writes the git location
  loaded on the right, at the revision read, and is refused if it moved since; it saves nothing
  here, and the right side is read again. Nothing has to be bound to a location by hand any
  more: a location is chosen when it is needed, like a file.
- **The Management table is gone**; its bookmarks land on Compose. What one does to a saved
  configuration is in the More button of the column that shows it: read or correct its file,
  rename, delete. The file of what runs reads there too. Saving under a name that exists asks to
  replace it, and the Community cap is said in the Save menu. A saved row no longer says whether
  it is the current one: load it, and the two columns answer.
- **Control-plane API: the endpoints the Compose tab replaces are removed.** Gone:
  `GET /api/configurations/current`, `POST /api/configurations/import`, and on a saved
  configuration `POST .../{id}/activate`, `.../{id}/capture`, `.../{id}/duplicate`,
  `.../{id}/pull`, `.../{id}/push`, `PUT .../{id}/remote`, `GET .../{id}/plan`,
  `GET .../{id}/compare/{other}`; also `POST /api/configurations/pull`,
  `POST /api/config/preview` and `GET /api/config/report`, whose answer is now `leaves` in the
  preview. Use `POST /api/configurations/compose` and its `apply`, `save`,
  `export` and `push`; `GET /api/config/export` and `POST /api/config/import` stay. The agent
  tools do not change, and `compose_configuration` gains `replace`.

---

## 1.21.1

- **The notifications page follows Material 3.** A top app bar with the page's actions as icon
  buttons (Mark all as read, desktop notifications, Delete all; on a phone the last two go to a
  More options menu), a full-width search bar, and filter chips for Unread only and each tenant
  with its unread count. Each day is a card holding its list: unread rows on a tint of the
  theme's primary colour, the open row raised above the others, the level as an icon in full
  colour. The background picture of the sign-in pages is no longer drawn behind it.
- **Only the list scrolls.** The bar, the search and the filters stay at the top and the page's
  foot at the bottom, whatever the portal (top bar, rail or none) and with the evaluation notice:
  nothing is pushed out of sight and no second scroll bar appears.
- **Sender, tenant and time at the end of the row.** The sender and the tenant badge, then the
  time with the unread dot under them, sit on the right: a row is back to its list height. A long
  name is cut and shown whole on hover; on a phone they go on a small line under the text, so the
  title keeps the width.
- **Romanian is a shipped language.** The built-in pages (sign-in, two-factor, profile,
  notifications, the not-found page, the user button) and the mails now speak Romanian too,
  twenty-one languages in all. A route offers it by declaring `ro` among its locales.

- **The portal selects nothing on a page none of its entries covers.** The not-found page, or an
  application left out of the portal, no longer shows the first entry highlighted with its
  sub-menu open, as if the visitor were in it.
---

## 1.21.0

- **plug 2.32.0 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
- **A page where no route answers.** A browser that asks for a path no route serves, or a
  disabled route's path, gets a page in the installation's theme, still with a 404: what was
  asked, and where to go from there. Behind the portal, the page carries the visitor's portal bar
  and user button; without it, the sign-in page's layout with the applications open to the
  visitor, or Sign in. An API client, a POST or an asset keeps the plain 404, and a `/**` route
  still answers first.
- **A route whose service is not running can still be edited.** With a namespace chosen, the
  upstream is picked from the services running there; one that is down, scaled to zero or not
  deployed yet used to empty the field and refuse the save. The route's own upstream now stays,
  marked as not found, with a warning under the field, its port typed, and the route saves.
- **Replace or withdraw a notification from the tenant's list.** Each sent notification has
  Replace, which opens the New notification drawer filled from it with a fresh id and `replaces`
  set, and Withdraw. Both are off, with the reason, on one that has ended. A tenant's
  administrator may replace what any sender sent to that tenant, as they may already withdraw it.
- **The notifications page: filters that stay, unread only, and search.** The search, Unread only
  and the tenants stay at the top while the list scrolls, and the address keeps them. The search
  runs on the gateway over the title, the text, the actions' labels and the metadata, which never
  reach the browser; a word written `key=value` asks for that metadata exactly. Mark all as read
  and Delete all act on what the list shows.
- **Compact notification cards.** Each card shows who sent it and its tenant, as a badge, in its
  top corner, the time it came under them (the day is the group's heading: no age that goes stale,
  no timer refreshing it), and every row lines up whether it unfolds or not. The sender is named
  the way a reader recognises it: a service by its short name, an administrator by the name on
  their account.
- **The metadata rows of the New notification drawer fit the drawer.** The value and the delete
  button no longer run past its edge.
---

## 1.20.0

- **A configuration pulled back from git no longer shows every route as changed.** The
  activation plan, the pull plan and Compare now read both sides the way an export writes them
  and the gateway keeps them: a route saved from the console, captured and read back, shows no
  line to update. "Matches what runs" has one answer for the console, the agent and the restore
  points, so it is true right after a save, logo included.
- **A notification's link opens the screen it names.** Behind a route that keeps its path, a
  path given from inside the application (`/en/registry`) is placed under the route's entry, so
  Open lands on the screen instead of the gateway's root.
- **A notification has one id, the sender's, and it is required.** Every message carries
  `"id"`, a UUID of the service's choice: it lets the service retry without duplicates, replace or
  withdraw the notification, and follow its acknowledgements and mails. A message without one is
  refused; a service that will never come back to a notification sends a fresh UUID and does not
  keep it. The gateway never makes an id up. The id belongs to the service as the internal plane
  recognises it (a token's name, a ServiceAccount, the workload behind the address), so two
  services may use the same one; the source is kept on every notification and shown in the
  console. Published again under the same id before it expires, even after it was withdrawn or
  replaced, the answer is the notification already there, with `"existing": true`: nothing is
  created and nobody is told twice. Sent to every tenant, the id names the whole send. Actions are
  called with `notification=<id>` and `onAck` receives the same id. The `key` field is gone.
- **Replace and withdraw by id.** A message carrying `"replaces": "<id>"` ends the earlier one:
  its readers no longer see it, the replacement stands in its place. `DELETE
  /api/notifications/{id}` withdraws one, every copy of a message sent to every tenant with it,
  and answers `{"withdrawn": [...]}` (or `"already"` when it had ended). A withdrawn
  notification stays in the reader's list as a row saying it was withdrawn, with nothing of
  what it said, out of the count. In both cases the mails not sent yet are cancelled, and the
  console keeps both with their state.
- **Calls that arrive out of order are handled.** A withdrawal or a replacement naming an id not
  received yet is kept (a withdrawal answers `202`, for 30 days or what `?expires=` says, 90 at
  most): when that id arrives, the notification is stored already ended, and nobody is told or
  mailed.
- **Exercises say so.** `"exercise": true` keeps a realistic level and the same audience, and
  labels the notification EXERCISE, in the reader's language, on the list, the snackbar, the
  desktop notification, the mail's subject and first lines, and the console. The New
  notification drawer has the switch.
- **Notification mails survive a restart.** Each reader's mail is queued in the database and
  sent one at a time by one node: a gateway stopped halfway sends the rest when it, or another
  node, runs again. A temporary refusal is tried again for 24 hours, a permanent one fails with
  the relay's code, and a connection lost after the message was sent is marked unknown and never
  sent twice. Every attempt carries the same Message-ID. A service reads the outcomes in its list
  (`mails`: accepted by the relay, failed, unknown, cancelled, no address), and the console shows
  each reader's mail.
- **Someone who joins later still receives what is live.** A notification keeps the audience its
  sender named. When someone joins the tenant, or is granted a role there (through a group of
  roles), the live notifications that now target them are given to them in the background, with
  one message "Notifications you missed: N" leading to their list and one digest mail when at least
  one asks for mail. Opening the list catches up too. Saving a membership or signing in is never
  held up by it.
- **The audit trail follows the internal plane.** A service's publication, a replacement, a
  withdrawal, a notification's mail outcome (one line per notification) and the notifications
  given after their publication are written with the sender, or the gateway, as the actor, next
  to each acknowledgement. Reading stays off the trail. The Data plane Notifications screen
  follows publications from the internal plane live.

---

## 1.19.0

---

## 1.18.0

- **Tenants carry their own fields (Enterprise, several tenants).** Infra > Model now has a
  second list, Tenant fields, with the same kinds as the account fields. Root and app-admins fill
  them on the tenant's General screen; the tenant's own administrators see them read-only. A
  route forwards them with the other identity attributes, marked `tenant` in the editor, taken
  from the session's tenant. A name belongs to one list only: the model refuses a name already
  used on the other list.
- **Fields with several values.** Account and tenant fields get two new kinds: Multiple choice
  (several values from a list, kept in the list's order) and List (values typed freely, kept in
  the order typed, without repeats). A header or a page attribute carries them on one line
  (`FR,ES`), a JWT or an OIDC claim as an array. None of their values may contain a comma.
- **A field added to the model reaches the routes at once.** Saving Infra > Model ticks a new
  account or tenant field on every route that already forwards identity attributes, and removes a
  deleted one from every route, page attributes included. The screen names the routes it
  rewrote, and each change is in the audit trail. Putting a field on a page stays a choice made
  on the route.
- **Creating a tenant asks for its name and group mode only.** The description is filled
  afterwards on the General screen.

---

## 1.17.0

- **plug 2.31.2 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
- **A schedule says what it is for.** The scheduler API takes a `description`, a sentence or two
  under the schedule's name in the console. An operator writes it in the schedule's drawer when
  the service gave none, and a service `PUT` without one keeps it. While a schedule runs, the
  line under its name shows the run instead.
- **A long job can be told to stop, and its report says so.** A report on a run (`PATCH
  /api/schedules/{id}/run`) is answered `204` to carry on, or `410 Gone` to stop, with
  `{"stop": "paused" | "cancelled" | "deleted" | "lost" | "closed"}`. The run is already closed
  on the gateway's side when the service hears it. Pausing a schedule stops its job at the next
  report (a closing report is still taken). **Cancel run** in the drawer, the agent's
  `cancel_schedule_run` or `DELETE /api/schedules/{id}/run` closes the run at once as the new
  `cancelled` state. Before, a pause let the job run on and a deleted schedule showed as a 404.
  `POST /api/schedules/pause` and `/resume` on the internal plane act on every schedule a filter
  matches (`meta.svc=...&meta.job=...`).
- **A lost run can be sent again.** With `retryLost` (an ISO duration, none by default), a run
  the service accepted and then went quiet on is sent again after that delay, as the same run
  (same `Meerkat-Job-Run`, next `Meerkat-Job-Attempt`), three attempts per turn at most. A
  service restarted mid-job no longer loses its turn until the next day.
- **A running job's own words show live.** The `detail` of a progress report ("7 233 / 9 882
  records") shows under the schedule's name and in its drawer, which now follows the live row
  instead of the row that was clicked.
- **The 202 contract is written out end to end** - headers, report, answers, lease - in the
  Scheduler's documentation and in the console's API drawer.
- **For a service that runs long jobs, two answers change.** A progress report on a paused
  schedule is now answered `410 Gone` (it was `204`): stop the work, the run is closed. And
  `overlap: "run"` is refused when a schedule is written.
- **`overlap: "run"` is refused.** It was accepted and never acted on: a schedule holds one run
  in flight, so a turn due during a run waits for it. Recreate a schedule that asked for it
  without the field.
- **A schedule's state is a bar along its row.** The State column is gone: a thin bar across
  the bottom of each row is a quiet track while nothing runs, moves while a call waits for its
  answer, fills with the progress the service reports, and runs backwards in red for a lost run
  waiting to be sent again. What the run is doing (accepted, the attempt, the gateway that
  claimed it, the service's own words) reads under the schedule's name, and Last run reads
  "running" and since when rather than a previous result the bar contradicts. A running row keeps
  its height - in 1.16.0 the claiming pod's name wrapped at every dash and stretched it. The
  roles a schedule calls with leave the row for its drawer, where they already were.
- **A schedule's drawer: the runs, the payload, and the actions at the bottom.** The runs fill
  the drawer and scroll on their own, each as tall as its words; the payload folds against
  them, one open at a time, and Pause, Run now and Delete stay at the bottom. "Last run" is
  gone: it was the first run a second time. So is the button that ran a past turn again: it
  sent the same call as Run now, with today's payload. A service can still name the run it
  replays, through the API.
- **The Scheduler's dates follow the profile's timezone, and nothing else.** The UTC switch in
  its banner is gone: the timezone chosen on the profile already says which hours a person reads,
  and an account without one reads UTC. A disabled switch only asked what it was for.

---

## 1.16.0

- **Who may call the scheduler's API is a setting.** On the internal plane, the scheduled calls
  API asked every service for a token of perimeter `schedules`. It now has three modes, chosen
  from the Scheduler's new **Access** button, beside API: **None** asks nothing, and names the
  caller by its token or its ServiceAccount when it sends one, otherwise by the workload
  (Kubernetes) or the container (Docker, Swarm) at its address; **Meerkat token** is the
  previous behaviour; **Cluster token** takes the pod's own ServiceAccount token, checked by
  Kubernetes. A list of callers can narrow any mode, and a caller nobody could identify is then
  refused. Each new schedule records who created it and how that was known, shown as **Created
  by** in its drawer. An installation that holds a `schedules` token keeps the Meerkat token
  mode on upgrade, so nothing opens; a new installation starts in None. The report on a run a
  service answered 202 to is proven by the run identifier the call carried (`Meerkat-Job-Run`)
  in every mode: the mode decides who writes schedules, not who answers the gateway's calls.
  Under Infra, Access tokens, `schedules` tokens are listed apart under an **Internal** filter,
  where **New internal token** creates one, and existing ones keep working. **Mint a token**
  moves from the API panel to the Access drawer, shown only under Meerkat token since the other
  modes need none, and the example curl is gone: the console mints the token. The Helm chart
  grants `create` on TokenReviews, `list` on ServiceAccounts (`rbac.internalCallers`) and `get`
  on ReplicaSets where it already reads the pods.
- **The Scheduler's table keeps its order, and gives the name its room.** It was sorted by next
  run, so Run now moved the schedule to the top while it ran and the progress showed on the line
  above, as if another schedule had started. It is sorted by name now; the agent tool still
  lists the soonest first. The Calls column is gone - method, path and route side by side read
  as a smear, and the drawer shows them - and When, Next run, State and Last run have fixed
  widths, so a name no longer wraps over two lines while the dates sit half empty. The API and
  Access buttons lose their icons.
- **Deleting a schedule asks for its name.** A schedule belongs to the service that wrote it,
  and that service is never told it is gone: it is simply not called again. Deleting one, from
  its row or its drawer, now asks for the name to be typed, as deleting an organisation does.
- **The upstream picker lists each service once, and stores its full name.** The route editor's
  list showed one entry per port, so a service on three ports read as three services, each with
  a replica count. It now shows each service once, by its short name, with the full one smaller
  on a second line (`reference-data.apps.svc` on Kubernetes, `stack_service` on Swarm, nothing
  more on Compose), and that full name is what the route keeps. Its **Port** sits beside it,
  always shown and filled: a list when the service has several, read-only on a single one, typed
  when the runtime knows none, and a port the list does not carry (a route set up by hand) stays
  shown. A cluster CA constrained to cluster names (`svc`, `cluster.local`) can certify the full
  name, and never the bare `reference-data`, so an https upstream verified against such a CA
  failed. An existing https route still on the short name is flagged in the editor, with a
  button that rewrites it; nothing changes until it is saved.
- **A roles expression can decide, and the console reads it.** The expression a route uses to
  shape the roles it sends is Go's text/template: `if`, `else if` and `else` turn the roles into
  the one value an application wants (Grafana's Admin, Editor or Viewer from three roles), and a
  plain value (`["admin"]`) is sent as it is. The gateway always ran them; the console's preview
  did not, showed them as errors and would not apply them. It reads them now, its "Start from"
  menu offers them under One value, and its legend explains if / else and links the
  documentation of the syntax.
- **A certificate asked of cert-manager follows what the cluster CA may sign.** On Kubernetes
  the gateway asks cert-manager for its doors' certificates with every name of its Service,
  the bare one included (`meerkat-meerkat`). Under a cluster CA with name constraints that
  permit only cluster names (`svc`, `cluster.local`, the namespace), cert-manager's CA issuer
  signs that bare name anyway, and every verifier (Go, OpenSSL) then refuses the whole
  certificate, whatever name was called. The gateway now reads the constraints of the chain the
  Secret carries and brings the Certificate down to the names they permit, and cert-manager
  issues it again; asked again from the console, the refused name does not come back. A name
  the CA permits stays, even bare (`meerkat-meerkat-internal`). When it permits none of them,
  the Certificate is left as it is and its row on Domains & TLS says which names are refused
  and by which constraints. Under a CA without name constraints nothing changes.

---

## 1.15.3

- **An agent connected over OAuth no longer has to sign in again every morning.** Its access
  token lasts twelve hours and its refresh token ninety days, but the periodic upkeep dropped the
  connection as soon as the access token lapsed, and its refresh token with it: an agent left idle
  overnight (Claude Code, for one) was sent back to the sign-in page instead of refreshing. The
  connection now stays while it can be refreshed.

---

## 1.15.2

- **A page whose `<base href>` has no quotes keeps working under a prefix.** With `strip-prefix`,
  the gateway puts the route's prefix back in front of the page's `<base href>`, but only when the
  value was quoted. A minified single-page application writes `<base href=/>` (Hubble UI does), so
  its scripts and stylesheets were asked at the gateway's root and the page stayed blank.

---

## 1.15.1

- **plug 2.31.1 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
---

## 1.15.0

- **The Links mode keeps the catalogue's containers.** A container was flattened into the list;
  it is now a heading over its modules, in the account button's Applications menu and on the
  built-in pages (profile, sign-in). The Portal screen shows, beside the list, the real account
  button with that menu open, drawing the list being edited.
- **Breaking: the navigation bar (Portal mode) is Enterprise.** The Team and Enterprise licences
  carry it, and the Community image no longer contains it. That image refuses to save Portal mode
  and reads a catalogue already in it as Links: the same list, in the user button's menu, nothing
  to retype.

---

## 1.14.0

- **plug 2.31.0 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
- **Ctrl+S / Cmd+S saves in the console's code editors.** The custom CSS and JavaScript of a
  route, its scheme and language scripts, the roles expression, the configuration YAML being
  edited, and anywhere in the route editor: the key does what the Save button does, and the
  browser's "Save page as" no longer opens over the console.
- **A selection shows in the code editors.** Selected text on the line being edited was not
  highlighted: the active line's opaque background covered it.
- **A schedule's health reaches the audit trail.** One line when a schedule starts failing
  (`schedule.failing`: what broke, and the run that tipped it), one when it comes back
  (`schedule.recovered`, with since when it was failing), signed `meerkat` - not one per turn,
  which the run history already keeps. A failure the automatic retry absorbs, or a turn the
  service asked to have later, writes nothing.
- **The portal and the user button agree with the gateway on a session's organisation.** A
  session opened before its account joined an organisation acts in the only one the account
  has; the gateway already let it into a route gated by a role held there, while the portal
  hid that route (and a container holding only such routes) and the user button showed no
  role. All of them now read the session the same way.
- **A route's signed JWT takes an audience.** The `aud` of the jwt and signed-jwt tokens was always
  the route's name; the route editor now has an Audience field (and `identity.audience` in the
  API), the name still being the default. A service that checks for a value of its own gets it,
  and renaming a route no longer changes what its tokens say.
- **One rule for an audience, a route's or an OIDC client's.** Any text up to 255 characters,
  spaces inside included, no control character: an OIDC client's audience refused a space, which
  no standard asks, and a route's default audience is its name, which may hold one.
- **The license has its place.** On the Enterprise image, root changes it on the License screen
  (**Change license**: paste the file, drop it or choose it), and it is verified before it is kept;
  or the deployment mounts it from a secret (`MEERKAT_LICENSE_FILE`, `license.existingSecret` in the
  chart), which the screen then shows and does not replace. The screen names the licensee and how
  far its updates go. It switches nothing yet: the image still decides the edition.
- **An agent creates a git location.** `save_git_location` creates one, or changes the one of
  that name (only the fields given), with the console's rules: https, a branch, and the token as
  a vault reference, never the token itself.
- **The dev capability decides alone; developer mode is gone.** The installation-wide switch on
  Application, General said a second time what the `dev` flag of each account already says. Root
  now always has the developer tooling; any other account when it carries `dev`. To close the
  developer surface of a production gateway, **Remove developer mode** on the Users screen takes
  the flag from every account but root's. **If you had turned developer mode off**, the accounts
  that still carry `dev` get their tools back with this version: use that button once. A saved
  configuration that still holds `dev_mode` imports as before, the key is ignored.
- **A session ends when its working hours close** (Enterprise). They were checked at sign-in and
  never again: a session opened at 17:55 in a window closing at 18:00 lasted its whole lifetime.
  It now ends with the window, the page going back to sign-in, which says the hours are closed.
- **Working hours for an account, and for a member from the console** (Enterprise). The most
  precise hours set win whole: the member's, then the group's, then the account's, then the
  organisation's, then the gateway's. An account's own are set in its drawer (Security); a
  member's own hours and access dates in **the member's drawer**, opened by the clock on its row
  in the members table. A member's dates now hold when it inherits the hours as well.
- **The gateway's working hours hold for an account with no organisation** (Enterprise). They
  were never checked for it at sign-in.
- **The organisation chooser greys out a closed organisation** (Enterprise), marked *Outside
  working hours*, instead of refusing it after the click; a sign-in with every organisation closed
  is refused.
- **Working hours for a group, in exclusive group mode** (Enterprise). Where one group is chosen per
  session, a group can have hours of its own - a day shift, a night shift - between the member's
  and the account's. The group chooser greys out a closed group, and the session ends with the
  chosen group's hours. In cumulative mode a group has no hours of its own.
- **A group and a member are edited in a drawer.** On the Groups screen, a group's name, now a
  tonal button, opens its drawer (name, description, working hours, and its deletion in a danger
  zone, after a confirmation); groups are created and edited there only, the Members screen no
  longer has a group menu nor a + button; the clock and history buttons on a member's row open the
  member's drawer, each on its own page. Both cover the page's whole height.
- **The route editor offers the services of the other Kubernetes namespaces.** A Namespace choice
  above the upstream offers the namespaces that hold a Service, and External. A namespace chosen,
  the upstream is picked from its services, with only the base path typed beside it; External is
  the free entry, for a public site or a machine. An existing route opens on the namespace its upstream points into. The
  chart grants it by default (`rbac.clusterServices`: a ClusterRole that reads services, nothing
  else); set it false and the gateway keeps to its own namespace, with no choice shown. The `list_services` agent tool takes the namespace too.
- **The License screen's legend sits on the title's line**, aligned right.
- **The developer tunnel is marked built on the License screen**: laptop to cluster, cluster to
  laptop, the substitution's lifecycle, several substitutions at once, its security and its audit.
  What they were said to lack was either already there (a substitution ends with its plug session),
  the rule itself (one developer per service name; the laptop's calls go straight to the services;
  a name nobody serves yet is taken as it is, to start new services), or no business of a
  development tool (rights per service, an event for what a plugged process reads of its
  workload's environment).
- **Invite a new account by mail, or reset a password by mail.** Creating an account asks how its
  owner gets in: a temporary password shown once, or an invitation mailed to the account, a link
  valid 48 hours to choose a password. A password reset, on the account or on a member, asks the
  same. Offered when a mail relay is configured, local passwords are allowed and the application
  has a public name the gateway vouches for. Two new mails, in the 20 languages, are in the mail
  relay's sample list.
- **Starting and ending a UI test are in the audit trail**: `uitest.start` and `uitest.stop` on the
  developer's account, naming the route, the simulated user and its roles. A test also ends the
  moment its developer loses the dev capability.
- **The UI test mode works with several replicas.** The running test lived in the memory of the
  node that took the Apply, so the reloaded page, answered by another node, came back unchanged
  and the bar closed. It now rides a cookie signed with the key every node reads from the
  database, bound to the session and to the route.
- **The UI test mode is reachable under the navigation portal.** The portal's account button did
  not know which route the page came from, so its Developer menu lacked the entry. It does now.
- **The plug and DEV tabs read as text**: the word and its chevron in the strip's orange, with no
  filled badge.
- **The route editor's user info fields line up behind the longest fact**: a custom one such as
  employeeNumber ran into its field, and each field's label sat on the one above.
---

## 1.13.0

- **plug 2.30.0 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
- **The roles screen says what uses each role.** A **Used by** column lists the routes and
  scheduled calls whose rules name the role (access rule, endpoint override, declared role tied
  to it), read off the configuration rather than typed, so it never drifts from it; a filter in
  the banner narrows the catalogue to what one route or schedule relies on. Tags stay what an
  operator writes. `GET /api/roles` and `list_roles` carry it as `usedBy`, and a write ignores it.
- **Who is plugged in, and a way to end it.** Application, Plug (Enterprise, while the tunnel is
  open, for the application administrator who grants the developer capability) lists the plug
  runs open now, and who may plug in with their keys, one row
  per run however many replicas its connections landed on: the developer, where
  from, which plug, when it was plugged in, and what it serves - or "client only". **End this session** stops
  the developer's command as a Ctrl-C would, with the reason in their terminal, and puts back at
  once what it had set aside, on every replica. Removing a key, the developer capability, or the
  account ends what that key holds at once, whichever screen did it.
- **A plug run says what it is** (plug 2.30.0 and later): serving or client only, and whether it
  is a `--dockerrun` (the Docker logo beside its version), on the plugged-in list and in the
  trail's opening line. Each name served says whether the run parked the cluster's service or
  added a name the cluster did not have.
- **plug in the audit trail.** Under **plug**: each run's opening and end, once whatever the
  number of replicas, with how it ended and how long it lasted, and each name served and given
  back.
- **An agent stays connected.** An assistant that sent two requests at once after its access token
  expired refreshed twice with the same refresh token, lost the race once, and had to sign in
  again. A refresh token presented a second time within 30 seconds is now served like the first.
- **A role an application's declared role is tied to is in use.** Deleting it is refused and names
  the route, as for an access rule; `list_role_references` lists it (kind `roleMap`).
- **The Helm chart gives each pod its own address to the developer tunnel** (`PLUG_POD_IP`), so
  that with several replicas a parked service always names the one serving it.
- **The agent reaches the whole control plane.** Everything the console does, an assistant can do
  through MCP, under the same guards and audit; the few things closed to agents say why.
- **Try an OIDC sign-in for anyone.** The arrow on a client's row picks a person and their
  organisation and answers what the application would get: the route that lets them in, those
  that turn them away, and the claims of the ID token, the access token and userinfo - built by
  the code that builds the real tokens, nothing issued. The agent has `try_oidc_sign_in`.
- **The issuer and the signing keys are in an agent's reach.** `get_signing_keys` (the public
  keys only), `set_issuer`, `renew_signing_keys` and `preview_identity`: an assistant putting an
  application behind the gateway no longer stops at choosing the issuer.
- **`save_configuration` can refresh a saved configuration** from the running state
  (`replace: true`), as the console's Capture does, before a push.
- **An OIDC client's secret, one choice of three.** No secret (PKCE alone), drawn by Meerkat, or
  given by the application when it imposes its own - its chart generates it, its vendor fixed it.
  One field under the choice: a drawn secret sits in the form, to copy before saving, so the
  window that showed it once is gone; the application's is pasted there. Either way only its
  sha256 is kept. Editing a client keeps its secret until another is drawn or pasted. The API and
  the agent's tools take an optional `secret`.
- **No more "Only listed operations are reachable".** The switch at the foot of Endpoint security
  closed every operation no rule lists, from a place nobody looks when a new endpoint answers 403.
  It did what the route's own rule set to **Nobody** already does: closed by default is now said
  on the route, where its rule is shown, with the operations opened one by one.
- **What an application requires, read from its own spec.** When a route's OpenAPI says which
  roles an operation needs (the scopes of its security requirement, as nestjs-granted or springdoc
  write them), Endpoint security shows it per operation, read-only: the application enforces it,
  not Meerkat. The developers' API docs write it at the head of each operation, since swagger-ui
  never shows those roles.
- **The roles an application declares, mapped onto the catalogue.** Endpoint security lists every
  role the spec names and ties each one to a catalogue role: created under a prefix and a tag (the
  route's name by default), or an existing one. A route that maps its roles forwards, by default,
  only the declared roles the caller holds, under the application's names
  (`{{.Roles | .Declared | join ","}}`): someone holding `orders-ROLE_ADMIN` reaches the service as
  `ROLE_ADMIN`.
- **A route whose service is down no longer holds the API docs.** Endpoint security, the developers'
  API docs and the agent's list of operations used to wait up to twenty seconds on a spec the
  service could not serve. A route the health watch knows is down (its target down, or its circuit
  open) is now answered down at once, and a service that does not take the connection gives up
  after five seconds. Choosing another route or spec while a slow one loads no longer lets the slow
  one paint over it.
- **OIDC clients travel in a configuration.** Export, import, comparison, the startup file, restore
  points and git now carry the applications Meerkat is the OpenID provider of (`oidcClients`), so
  an imported route no longer names a client the gateway does not have. A client's secret travels as
  its sha256 only, never in clear: imported elsewhere it keeps the same secret, and the application
  changes nothing. A confidential client imported without one has no secret yet, and its row says
  so. An import never takes a route's sign-in away: a client a route still uses survives a prune,
  so a configuration exported before clients travelled still activates, and a route naming a
  client nobody declares imports and is said in the plan. The community image leaves the clients
  out and says so in the plan.

---

## 1.12.0

- **plug 2.26.3 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
- **The License screen says how far each feature is built with an icon.** A word on every row
  ("partly built", "planned") gave way to one icon per state, explained once in a legend, and the
  contract's keys (SVC-02, AUTH-03...) no longer show: nobody knows a feature by them.
- **An entry turned off in the portal is crossed out in its preview.** It looked like any other
  in the console, though the people's bar never offers it.
- **The issuer is chosen among the application's public names, no longer typed.** Every token
  Meerkat signs - the identity JWT of a route, the OpenID provider's - and both discovery
  documents carry one issuer: `https://<name>` for a public name declared on the Application tab
  of Domains & TLS (`http://localhost:<port>` for a name on this machine). With several names,
  the OIDC / JWT drawer's **Public address** chooses; adding, removing or reordering them moves
  the issuer on every node. With none, tokens still say `meerkat` and the drawer links to that
  tab. A typed issuer is gone: an installation that had set one now signs with its first public
  name, so the services checking `iss` must expect it. A library that started from an issuer set
  to the internal plane's URL now reads the internal discovery document's address instead.
- **Meerkat is the OpenID provider of the applications behind its routes (Enterprise).** An
  application that only knows how to sign in through an OpenID Connect provider now signs in
  through the gateway: authorization code with PKCE, refresh tokens, userinfo, discovery, tokens
  signed RS256 with the gateway's keys. Who may sign in is the route's access rule, and what the
  tokens say is the route's own list of claims; two levels of access for one application are two
  routes on the same paths and client, and the first that grants the person decides, again at
  every refresh. There is no consent screen: the clients are declared by an administrator. A
  client declares no redirect URI: a code goes back only under the path of a route bound to
  it, on that route's host. The provider lives at the issuer, the application plane's public
  name, and servers inside the cluster may exchange their codes on the internal plane. The
  community image refuses to declare a client and serves none of the provider's paths.
- **The JWT drawer is now "OIDC / JWT", and a route can sign in through a client.** At its top,
  the three well-known addresses to copy: the internal discovery, the provider's public
  discovery while it answers, the JWKS. Beside the issuer and the keys, it lists the OIDC
  clients and the routes using each: id, whether the application keeps a secret (shown once,
  regenerated on demand), a warning mark when one of its routes covers a whole host, audience
  and token lifetime. In a route's Auth forward, the OIDC mechanism picks a client and lists the
  claims sent, each a fact of the Identity section or a fixed value.
- **Applications can sign out through the gateway by a link.** `/logout` on the data plane now
  also answers a GET, which is all a sign-out button inside an application can send: from a page
  of the site it signs out at once, like the POST; from anywhere else, or ahead of a click, it
  asks first. No address to return to is read from the request.
- **Expired sign-in leftovers are now swept.** The agents' OAuth codes and refresh tokens, the
  one-shot challenges of passkeys and of the sign-up check, and trusted browsers past their trust
  were written with an expiry that nothing ever acted on: the ones abandoned halfway stayed in the
  database for good. The periodic upkeep now removes them.
- **A route's OpenAPI spec is read with the route's own trust.** A service whose certificate an
  authority trusted in Domains & TLS served its pages through the route but refused its spec
  ("certificate signed by unknown authority"): the spec was fetched trusting the system's
  authorities only.
- **The shape of the roles says what it does, and shows what it sends.** In a route's Auth
  forward, the roles block explains the expression (keep or drop by name or tag, cut or add a
  prefix, change the case, a separated list or a JSON array) and renders the configured one on
  the real catalogue, for someone holding every role.

---

## 1.11.1

- **The portal's rail lines up and fits its labels.** Collapsed, an application's icon sat a few
  pixels left of its pill and of the menu button, and a label longer than the pill was cut
  ("Refere..."): the icons are centred on one axis and a label takes the rail's width. Opened,
  the rail took a fixed 280px; it is now as wide as its widest label, or its logo and name, with
  the same padding on both sides.
- **A portal entry may point at a route turned off.** The portal was refused as a whole as soon
  as one of its entries pointed at a disabled route ("not an enabled UI route"), so a single such
  entry blocked every save, even one that only added a valid application. A route turned off is
  now accepted: the bar shows its entry in place, greyed out and leading nowhere, until the route
  is back on, and a container whose modules are all off is greyed out too. A route deleted or no
  longer UI after its entry was saved no longer blocks the save either: the bar skips it and the
  console names it so the entry can be removed.
- **A new sub-module no longer takes its container's name.** Added from a container's drawer, it
  came up with the container's label and description already filled in, and so did any entry
  clicked in the preview while another one was open. A new entry now starts empty, and an empty
  label is the route's name.

---

## 1.11.0

- **Duplicating a route works again.** The copy carried the original's revision on a new id, which
  the gateway read as a route deleted since it was opened, and refused. A second copy of the same
  route now takes the next free name (`-copy-2`...), and a refusal shows the gateway's own reason
  instead of "Request failed".

---

## 1.10.2

- **A route with no language gets no language menu under the portal bar.** The bar fell back to
  the gateway's whole offer, so the account menu listed the sign-in page's languages over an
  application that speaks none of them, and picking one changed nothing on the page.

---

## 1.10.1

- **The access log is a console switch.** Infra, OpenTelemetry, Logs tab, **Access log**: on and
  off live, on every node, kept across restarts. It replaces `MEERKAT_ACCESS_LOG`, and the
  trace export set by `MEERKAT_OTLP_ENDPOINT` and `MEERKAT_OTLP_SAMPLE` is set on the same
  screen: the three variables are no longer read, and set they only log a warning. If you
  relied on one of them, switch the matching setting on in the console.
- **Developer mode and plug are switched in the console, in production too.** `production: true`
  in the chart (`MEERKAT_PRODUCTION`) used to close them whatever the console said; it is no
  longer read, and set it only logs a warning. Logs start as text; JSON for an agent is the
  console's switch (Infra, OpenTelemetry).
- **The plug page says how the tunnel is published.** It reads the gateway's own Services: a
  LoadBalancer and its address, a NodePort, or "inside the cluster only" with the chart value to
  change. With no address recorded, the commands on the plug page and on a developer's key page
  use what it finds; an address recorded by hand still wins, for a mapping the runtime cannot see.
- **Every released chart stays installable.** The Helm repository on the site listed only the
  newest chart, so a version pinned with `--version`, or in Argo CD, Flux or Terraform, stopped
  installing the day the next one shipped. It now lists every release, each rebuilt from its tag.

---

## 1.10.0

- **The color scheme switch in the user button reads in both schemes.** Its glyph took a colour
  meant for another background, and some themes drew a dark moon on dark and a white sun on light.
- **An agent can send a route back whole.** `save_route` refused a route read with `get_route`
  on its revision or its telemetry switch; every field a route carries is now declared.
- **The evaluation's line in the user button no longer trips a strict page policy.** On an
  application that only allows styles carrying its nonce, such as GeoServer, the line was
  refused with an error in the browser console on every page; it now renders there too.
- **Trust the cluster's authority without fetching a file.** On Kubernetes and OpenShift,
  Trusted authorities offers **From the cluster**: the authorities the cluster publishes -
  OpenShift's service CA, the cert-manager issuers, the trust-manager bundles - are found
  whatever their name, and the one picked is trusted. Routes to services in HTTPS then verify.
  A cert-manager issuer's key is never read: its certificate is learnt from a throwaway one.
  Under each authority, what it signs here - the routes refused today, the services that
  asked it for a certificate - and the routes still in http that could now go in https are
  offered, tried port and name included, to switch in one click.

---

## 1.9.0

- **plug 2.26.1 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
- **Domains & TLS, plane by plane, and a proxy that re-encrypts.** One tab per plane -
  Console, Application, Internal - and the trusted authorities in a fourth. Each plane has
  its own *Add certificate* and its certificates, and one bin takes a certificate off it
  (deleted when it was on that plane alone); the shared pool and the drag and drop are
  gone (a certificate on no plane is listed apart). Console and Application say who
  serves their **public names**, declared in full (no wildcard): *Meerkat*, each name
  covered by a certificate placed there, or *A proxy in front*. The switch only
  proposes: *Apply*, then a confirmation, saves it, and the gateway refuses a console
  switch that would see your own session as plain http and sign you out. Behind a
  proxy, a certificate on the plane now encrypts the hop from the proxy to the gateway:
  it carries the plane's names inside the cluster, shown as *Internal names* at the top
  of the tab, and *Ask cert-manager* is offered there as on the internal plane.
  Switching mode keeps the certificates: one that does not fit is marked *Inactive in
  this mode* and serves again on the way back. The first application name is the one
  mailed links carry. Where a certificate comes from (cert-manager, OpenShift, your own
  authority, Swarm, compose) is the *Platform certificates* button of the banner.
- **Each plane switches its plain HTTP door off and on.** A switch on the ports line
  of each tab, with a confirmation; HTTPS has none - it opens with a certificate and
  closes with the last one. HTTP switched off listens on 127.0.0.1 only: out of the
  network's reach, still there for a `kubectl port-forward` and for the health check
  the image runs on itself. **The chart's probes now run `meerkat health` inside the
  container** instead of an HTTP GET, so a plane whose plain port is off stays ready.
  On the console, each door shows who calls it, live, and the door in use stays: reach
  the console through HTTPS before switching HTTP off, and through HTTP before
  removing its last certificate.
- **A passkey removed from an account is forgotten by the browser too.** Removing one
  from the profile left it on the device, which kept offering it at sign-in, where it
  was refused with no reason given. The browser is now told: on the passkeys page, the
  list the account holds (`signalAllAcceptedCredentials`), and at a refusal, that this
  one is unknown (`signalUnknownCredential`) - where the browser supports them. And the
  log now says why a passkey was refused.
- **Whose forwarded headers are believed is said on that screen, plane by plane.** A plane
  served by the gateway itself believes no `X-Forwarded-For`; a plane behind a proxy
  believes it from a private network, or from the proxy addresses declared there (a CDN,
  a public load balancer). **`MEERKAT_TRUSTED_PROXIES` and the chart value
  `trustedProxies` are removed**: the gateway warns if the variable is still set, and the
  chart refuses to render while `trustedProxies` is set - declare the proxy on the
  screen, then remove it. A plane nobody configured keeps the old behaviour. The API
  `PUT /api/settings/tls/proxied/{plane}` becomes `PUT /api/settings/tls/doors/{plane}`.
- **A service behind a TLS-terminating proxy is told https.** Behind an Ingress or a
  load balancer that ends TLS, the gateway passed `X-Forwarded-Proto: http` on to the
  service - the scheme of its own connection - and the service built `http://` links
  under an `https://` page (GeoServer's login posted to http:// and its own policy
  refused it). The service is now told what the gateway believes: `https` when its own
  door was TLS or a trusted proxy said so. From a caller that is not a trusted proxy,
  `X-Forwarded-For` is now its address alone, never the chain it wrote. And
  `Forwarded` (RFC 7239) is written too, saying the same things.
- **The user button and the portal keep their look behind a strict style policy.** An
  application whose Content-Security-Policy restricts styles by nonce (GeoServer's does)
  refused the `<style>` they draw with, and the portal's bar spread unstyled over the
  whole page. The gateway now tells every policy its nonce for styles as it did for
  scripts - each policy of a header, the `<meta>` one and the report-only one - its
  scripts set that nonce on the styles they create, and a CSS block a route injects
  carries it. A policy that already lets inline styles run is left as written.
- **The collector files deploy two tiers, so traces can be sorted once complete.** *No
  collector yet?* on the OpenTelemetry page now gives an **agent on every node** (the
  address every service sends to, and the reader of the containers' stdout), which
  writes metrics to Prometheus and logs and audit to Loki, and a **gateway** that
  receives the traces alone, every span of a trace on the same replica, and keeps them
  or not by tail sampling before writing them into Tempo. One collector per node could
  not sort traces whose spans are made on several nodes. The files are new:
  `agent.yaml` and `gateway.yaml` (Swarm), `agent-values.yaml` and
  `gateway-values.yaml` (Kubernetes); the old collector, logs agent and Service files
  are gone.
- **The MCP screen connects an assistant to all your projects.** The command for
  Claude Code and Gemini CLI now carries their user scope (`-s user`, `--scope user`),
  so the gateway is there in every folder rather than only where the command ran. And
  while the agent endpoint is off, the screen shows the switch alone.
- **The MCP screen says how an agent trusts a private authority.** Over HTTPS, a
  console whose certificate comes from your own authority is refused by the agent until
  it trusts that authority. A new panel gives the command per agent and per system:
  `NODE_EXTRA_CA_CERTS` for Claude Code and Gemini CLI, the system store for Codex and
  Kimi, on macOS, Linux or Windows.
- **A service that does not answer in time is now a 504, not a 502.** When an upstream
  is reached but gives no answer within the route's first-answer timeout, the gateway
  answers `504 Gateway Timeout` (the portal's unavailable page too). `502 Bad Gateway`
  stays for a service that cannot be reached: connection refused, no route, or no
  connection within the connect timeout. **If you alert on 502 to catch slow services,
  add 504.** The circuit breaker counts both, as before, and the access log still reads
  `upstream-down` for either.
- **The identity signing keys are sealed at rest.** The private keys that sign the JWT
  forwarded to your services, and the key that signs the routing simulator's test tokens,
  were stored in clear in the database: a copy of it was enough to forge an identity every
  service believes. They are now sealed under the master key like the vault's secrets,
  taken along by a master key rotation, and sealed at the first start of this version.
  The keys do not change: tokens signed before keep verifying, and the JWKS is the same.
- **The console cannot be shown in another site's frame.** Its pages now carry
  `X-Frame-Options: DENY` and `Content-Security-Policy: frame-ancestors 'none'`: a page
  that framed the console under a decoy could have turned an operator's click into one on
  the console (clickjacking). The previews and the API reference the console frames
  itself are other pages, and they are unchanged.

---

## 1.8.0

- **Apply a configuration line by line.** Making a saved configuration current,
  importing a file onto the gateway or saving the running document now shows the plan
  with a tick on every line: untick one and the gateway keeps what it holds for it - a
  route the configuration would remove stays, an object it would change keeps its
  version, an object it would add is not created. The trail records what was kept.
  A pull from git offers it too, and serves the configuration from the same window.
- **Compare a saved configuration with what runs.** *Compare* is on every saved row and
  opens on what serving it would change here, without applying anything: the running
  state needed a name, and a second saved configuration, before it could be compared.
- **The Snapshot tab is now Database, and its procedures follow your platform.** It
  backs up, restores and moves the database, and the old address still leads to it.
  The switch to PostgreSQL is written for what the gateway runs on, with its names: a
  Secret and `helm upgrade` on the real release, `docker service update` on the real
  Swarm service and the line for the stack file, the `environment:` lines for the
  compose file, `-e` on `docker run`. *Written for* picks another.
- **A migration is one numbered procedure, from the start, and survives a reload.** The
  SQL that creates the role and the database with the rights the test checks, the
  test, the pause, the copy, the switch, the checks and the way back, each ticked when
  done. The gateway remembers the last copy (where it went and how much it carried,
  never the password), so a reload or another node comes back to the same step;
  *Dismiss* forgets it, and it goes by itself once the gateway runs on that database.
- **A stored secret can be changed again.** Its value box is closed, since the value
  never comes back, and a pencil opens it: hiding the tools of a disabled field had
  taken the pencil too, so no stored secret could be retyped from the console.
- **The vault says which secrets the master key cannot open.** After a migration under
  another key every name is listed and no value resolves, which nothing said until a
  route, a relay or an authority failed. Each such secret now reads *cannot be decrypted
  with this master key*, and the vault counts them; the value is never sent.
- **A forge's repository is typed between its fixed parts.** In a git location, the
  repository field shows `https://github.com/` before what is typed and `.git` after it
  (each forge with its own host), so it reads at once that only `owner/repo` is asked.
- **The console opens routes, and names callbacks, by the gateway's public name.** The
  address of *Open this route* and of the callback an authority is given came from the
  console's own address, which behind an ingress is one nobody outside reaches. It is
  now the first name of the Application door declared behind a proxy, else a name a
  certificate placed on that door carries, on its published HTTPS port.
- **A door is served over HTTPS by the gateway or by a proxy, one or the other.** Each of
  the Console and Application doors now says who presents its names: *This gateway*,
  with the certificates placed on it, or *A proxy in front*, with the names declared.
  A door holding one refuses the other. The names a proxy presents are one full name
  each, no wildcard: a wildcard would vouch for every name under it, including one left
  pointing at a service nobody runs any more, and a reset asked under that name would
  mail its token there.
- **The sign-in pages, the profile and the agent consent refuse another site's page.**
  The console's API already checked that a write came from the console; these pages,
  on the same cookie, did not. A page on the data plane of the same host could submit
  the agent consent and obtain a root token, or turn the second factor off. Every
  write they take now refuses a request another origin's page sent, and they can only
  be framed by their own origin (the consent by nobody). The consent names the host
  the code is sent to. Replacing the authenticator, new backup codes or turning the
  second factor off now ask for a current code (or a backup code), and changing the
  address asks for the current password.

---

## 1.7.0

- **plug 2.25.1 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
- **The OpenTelemetry export can be turned on from the console again.** The collector
  address only appeared once the export was on, and an export with no address is
  refused: the switch sprang back and the field never showed. The address is now
  always there on the Enterprise and evaluation images, and the switch turns on once
  it is filled in.
- **A mailed link only points at a name the gateway can vouch for.** A reset, a
  sign-up's confirmation and an address change used to mail a link built from the
  request's `Host` - which the caller writes: a reset asked for someone else's address
  with `Host: attacker.example` mailed them a genuine token to that host. A link is now
  mailed only when the request reached Meerkat's own TLS door and a placed certificate
  covers the name. Anywhere else - plain HTTP, TLS terminated by a proxy in front - the
  mail carries a six-digit code and the page waits for it, in the browser that asked.
- **Behind a proxy that terminates TLS, links again.** The TLS screen is now
  **Domains & TLS**, and on its Console and Application doors you can declare the
  names a proxy in front - nginx, an ingress, a load balancer - serves over HTTPS
  (`shop.example.com`, `*.example.com`). A reset or a confirmation asked under one of
  them mails an `https://` link back to it, though the request reached Meerkat in
  plain HTTP. They are only that: no certificate, no Force HTTPS redirect, no HSTS.
- **Released versions are signed.** Until now only `latest` and `eval` carried a
  signature: a release stamps the tested image with its version, which makes a new
  manifest, and nothing signed that one. Every tag a release pushes is now signed and
  verified before the version is cut; versions up to 1.6.0 stay unsigned. The identity
  to check is narrower too - two workflow files on `main` of `softwarity/meerkat-ce`,
  given on the install page with its Kyverno policy.
- **The community release is the image the mirror tested.** A release was meant to
  stamp it with its version and, through a misread label, rebuilt it every time.
  It now stamps it when the mirror's build of the same commit is there.
- **A caller can no longer choose its own address.** `X-Forwarded-For` was believed
  from anybody, so a caller reaching the gateway directly wrote a new address per
  request and walked through every counter keyed on it: fifty wrong passwords against
  a budget of three gave fifty refusals and not one `429`. It is now believed only from
  a trusted proxy - by default the loopback and the private ranges, which is where an
  Ingress, the Docker bridge or a local nginx lives - and `X-Forwarded-Proto` follows
  the same rule. **If a CDN or a cloud load balancer reaches your gateway from public
  addresses**, name its ranges in `MEERKAT_TRUSTED_PROXIES` (`trustedProxies` in the
  chart), or every caller is counted as that balancer and, behind TLS it terminates,
  the redirect to https loops. `none` trusts nobody. The history and the audit keep the
  proxy beside the address: `203.0.113.5 via 10.42.0.15`.
- **Failed sign-ins are counted per account too, from any address.** Past five in the
  window (Application, Security, Rate limiting: "Failed sign-ins on one account"), the
  sign-in for that name also asks for the picture code - never a lockout, an unknown
  name is treated exactly the same, and the owner gets one mail per window saying how
  many failures came from how many addresses.

---

## 1.6.0

- **plug 2.25.0 in the Enterprise image.** The client developers install with `ssh get@<gateway> install`, and the agent built into the gateway.
- **The image has no shell any more.** It is distroless, like plug's: no shell, no package
  manager, smaller, and nothing for a command to reach but the gateway itself. plug's
  download account, the last reason for a shell, is answered by the gateway's own binary.
  A healthcheck that ran `wget` inside the container now runs
  `["CMD", "/meerkat", "health", "http://127.0.0.1:8080/readyz"]`, as the Swarm stack does;
  `docker exec ... sh` has nothing to open - debug from a sidecar or `kubectl debug`.

---

## 1.5.0

- **A third port for what your services call.** The internal plane (`:7070`,
  `MEERKAT_INTERNAL_ADDR`) serves the JWKS your services verify the identity JWT
  with, and the scheduler's API, inside the cluster only: the chart gives it its own
  ClusterIP Service that nothing publishes. Publishing the console no longer
  publishes the API services write their schedules with, and a NetworkPolicy can now
  keep the console away from the backends.
- **The console reads schedules and writes none.** It pauses, resumes, runs, replays
  and deletes them; creating or changing one is the service's, with its token, on
  the internal plane. A service token still writing on the console's port keeps
  working while its backend moves, and the log says once which token it is.
- **Breaking: the JWKS left the application port.** It is served on the internal
  plane only, `http://<gateway>:7070/.well-known/jwks.json`, and the JWT drawer gives
  the address. A service still reading it on 8080 can no longer verify its tokens:
  point it at the new address before or with the upgrade. Same keys, same tokens.
- **The issuer is yours to set, and the internal plane says it.** The `iss` of the
  identity JWT is `meerkat` until you change it, in the JWT drawer. Beside the JWKS,
  the internal plane now serves `/.well-known/openid-configuration` with the issuer
  and the keys' address, and it is the recommended way to verify the tokens: one
  address, from which a library learns both. Set the issuer to
  `http://<gateway>:7070`, and a library that starts from the issuer, such as
  Spring's `issuer-uri`, needs one line.
- **Upstreams in HTTPS signed by your own authority.** Infra, TLS, has a new section,
  Trusted authorities: what the gateway accepts when it calls, apart from the
  certificates it presents. Add authority opens one dialog: a name, and the
  authority's certificate chosen, dropped or pasted. Added to the public authorities,
  never instead of them.
- **Certificates from the file system, and HTTPS inside the cluster.** Add certificate,
  From the file system lists what the runtime mounted in the container - a Kubernetes
  Secret, a Swarm secret, a compose volume - with the key beside each certificate.
  Only the paths are kept, the key never enters the database, and a renewal by
  cert-manager or OpenShift is served without a restart. A third door, Internal, takes
  such a certificate and opens HTTPS on port 7443 for the services behind the gateway;
  the chart mounts the Secret with `internalTls.secretName` or
  `internalTls.openshiftServingCert`.
  The Internal door lists the names the runtime resolves to it and refuses a
  certificate that carries none of them; the import dialog says so as soon as a PEM
  is pasted.
- **The internal certificate, asked of cert-manager.** A spare way on Kubernetes, the usual
  one staying a Certificate declared with the deployment: with
  `internalTls.certManager=true`, Add certificate, Ask cert-manager has the gateway create
  its own Certificate for its internal names, signed by the issuer picked there. Its
  Secret is read through the API and watched, so there is no mount and no restart, and a
  renewal is served on every node when cert-manager writes it.

---

## 1.4.0

- **The portal's rail works on a phone.** A container's modules no longer run off the
  edge of a narrow screen: they fold into one button naming the module you are on,
  which opens them as a menu - on a phone, or whenever they do not fit.
- **A portal icon can come from an SVG file.** Beside pasting it, the SVG mode takes a
  file dropped on the box or chosen from the disk; a file that is not an SVG is named
  and refused.
- **The portal preview comes back after a mode change.** Going from Portal to Links
  or None and back left the preview's bar empty until the screen was opened again.

---

## 1.3.0

- **A route can serve files.** A new mode under Target, **Files**: upload a font, a
  stylesheet, a script or an image on the route and it answers them under its path -
  for the UI that needs a resource nothing behind the gateway serves, offline above
  all. Each file is served under a name you choose - not the one it had on disk - with
  a type you can correct; ETags and CORS are handled, and the files travel in a
  configuration export.
- **A route's own CSS and JavaScript is an ordered list.** Each block is written in the
  console or uploaded as a file, placed at the start or the end of the head or at the
  end of the body, and a script runs where it stands, deferred, async or as a module.
  A stylesheet now lands at the end of the head by default, after the application's
  own, so its rules win. The two free blocks a route had became its first two
  entries, where they were - no page changes.
- **The console updates live over HTTPS too.** Its live channel never connected on the
  console's HTTPS port: screens waited for a reload to show what had moved.
- **A theme is made the way Material Theme Builder makes one.** Six source colours -
  the primary, and a secondary, tertiary, error, neutral and neutral variant that are
  derived from it until you set them - one of the builder's three contrast levels, and
  its "Color match". Both schemes, every Material 3 role, light and dark, are generated
  from them, and they are the builder's own: a theme exported from the builder imports
  role for role, and one made here exports in the builder's JSON format. Every theme is
  converted on upgrade: one typed token by token becomes the six colours that come
  closest to it, so its primary stays and its surfaces and outlines take the Material 3
  tones.
- **The built-in pages and the mails wear the whole theme, not only its primary.** As
  Material 3 assigns them: the primary for the brand and the action, the secondary for
  what is chosen or browsed (a selected choice, the current language, the portal's
  current module), the tertiary for state and information (connected and current
  badges, a code to copy, a met password rule, an explanation).
- **A theme chooses its fonts**: a display face for the titles, a body face for the
  text and a monospace for codes and labels, among fourteen families the gateway ships
  and serves itself - no font CDN, nothing to fetch offline. Behind any choice, Noto
  draws Arabic, Hebrew, Devanagari and Thai, and Chinese, Japanese and Korean use the
  system's fonts, so all twenty languages render.
- **The theme preview follows as you pick.** Every page of the catalogue repaints as a
  colour moves, not only the specimen, and so do the mails and the portal bar.
- **SAML 2.0 sign-in** (Enterprise). A SAML identity provider - ADFS, Entra ID,
  Okta, Shibboleth - is an authority like an OIDC one: a button on the sign-in
  page, its signed answer verified against the certificate in its metadata, and
  refused for another audience, outside its validity window, unsolicited, or
  posted a second time. The screen hands over the entity ID, the reply URL and
  the gateway's own metadata for the provider's admin to import.
- **What an authority says, before writing a rule.** An authority's editor shows
  who came in through it, with the groups each reported at their last sign-in -
  GitHub, OIDC and SAML included - and asks a directory about anyone, without a
  password: the names a group rule is written against.
- **A group rule opens in a right drawer**, like every other editor, at its own
  address: a refresh or a pasted link comes back to it.
- **A portal module changes place without being recreated.** Its editor moves it
  along its surface - arrows that point the way the bar runs there, across or down -
  and "Move under" puts it in a container or back at the top level, with its label,
  icon and state.
- **plug 2.22.0, installed under the application's name.** The install command on
  the plug page and on a developer's key page creates the profile named after the
  application - shown in the command, so a second gateway with the same branding
  is renamed right there - and the key commands use that same name: a developer
  with several gateways tells them apart by name rather than by host. The install
  now hands the terminal back as soon as it is done, and ends by saying where the
  key goes: the developer's profile on this gateway. A plug installed from the
  gateway no longer looks for agent updates, announces them or asks: its version is
  the gateway's to decide.
- **The routes screen shows each service's replicas, live.** A route's heart is
  green when every replica of its service is ready, orange when only some are, and
  red when none is, with the count under the heart (`2/3`) and the image they run
  under the route's name - two images during a rollout; the UI and traced marks sit
  at the end of that second line, faint when off. It follows the runtime's own
  events (Kubernetes, Docker, every node of a Swarm), so a replica that dies shows
  at once, and nothing is asked on a timer. The Helm chart grants the read it needs
  (`rbac.watch`, on by default), and in the other namespaces the routes point at when
  they are listed (`rbac.watchNamespaces`); the Compose file and the Swarm stack now run a
  read-only proxy of the Docker socket, which also brings the route editor's
  service list to Swarm.
- **An administrator's agent can test the services behind the routes.** Two new
  MCP tools: `list_operations` reads what a route's service offers from its
  OpenAPI spec, and `call_route` makes a real call through the gateway - as an
  identity holding every role by default, or as somebody chosen to see a rule
  refuse - and returns what came back. A refusal says why: the gateway now names
  the role an endpoint asks for even when the caller has no organisation, where it
  used to name only the missing organisation.
- **The portal bar shows the right sub-modules on a sub-module's page.** A
  sub-module whose address is not under its parent's - `/plug` under a module at
  `/docs`, say - showed the first module's sub-modules instead of its own.
- **Portal containers.** A portal entry is now a module - an application - or a
  container: a label, an icon and the modules grouped in it, with no route of its
  own. Clicking a container opens the first of its modules the visitor may open,
  and a visitor who may open none of them does not see it. There is no "home
  label" any more. An entry that was an application holding sub-modules is to be
  redefined as a container.

---

## 1.2.1

- **Who is signed in, live, on Users and Members.** A person icon heads each row,
  coloured while the account has a session open, with its sessions in the tooltip -
  browser, address, since when. On an organisation's Members screen it means signed
  in to that organisation. The green dot is gone from Users: it read as "online",
  and a greyed row already says disabled.
- **The Compose and Swarm files take their image from `MEERKAT_IMAGE`.** The same
  published file runs the community image, the evaluation one or the image built for
  a licence, without being edited; unset, nothing changes.
- **The API reference, the release notes and the licence moved under Meerkat**, at
  the foot of its sections. The release notes are a full page now, titled with the
  running version and edition, and the user menu keeps your profile and sign out.
- **Certificate requests and endpoint traffic arrive live.** The TLS screen no longer
  asks every few seconds while an ACME request is out, and Metrics reads the
  per-endpoint ranking when traffic comes in rather than on a timer.
- **Two rail entries instead of seven.** **Data plane** gathers what the applications
  are doing - their sign-ins, their sessions, the scheduled calls, the traffic, the
  issue reports - and **Meerkat** the gateway itself - the changes and the console's
  sign-ins, its log, who holds the console. Each opens on sections, like Infra, and
  lists only those you may open. The old addresses redirect.
- **The Sessions screen** shows one plane at a time, updates live, and draws its rows
  like every other list.
- **A menu entry granted by a role** keeps its layout: the role mechanism now only
  hides what no role grants, and no longer guesses an element's display to show it.
- **The audited operations are kept in Meerkat.** A call of an operation ticked in
  Endpoint audit used to leave for the collector and nowhere else, so without the
  export it was audited nowhere. It is now kept in the trail and shown under Data
  plane, Audit, Operations - who, the status, the path, the fields, the masked
  body - and still sent to the collector when the export is on. Written off the
  request, in batches, on a lifetime of its own: a month by default, set by root.
- **Move the database, in both directions.** Meerkat, Configuration, Snapshot now
  copies the whole database to the other kind as well: from the embedded one to
  PostgreSQL to scale, or back. Into a file - a `.db`, or a `.sql` dump for `psql` -
  or straight into an empty PostgreSQL server, every table counted on both sides.
  A **Pause** switch puts the applications on the maintenance page and stops every
  write first, and the screen prints what to change in the Helm chart or Compose
  file, the vault key included. `meerkat db dump` and `meerkat db copy` do the same
  from a script.
- **Configuration moved under Meerkat**: it is the whole installation, not the
  routing plane's. The old addresses redirect.
- **The Helm chart keeps the embedded database's volume** when a release is
  pointed at PostgreSQL. It used to stop rendering the claim on that upgrade, and
  Helm deleted it - the volume with it under a Delete reclaim policy - which took
  away the way back from a migration. Delete it yourself once the new database
  has proven itself; before upgrading an existing release, download a snapshot.
- **plug 2.21.9 for the developer tunnel.** On macOS, a plug launcher up to 2.21.0
  wrote the profiles of `~/.plug` as root, and `plug rm`, `plug rn`, `plug config` or
  redefining a profile then failed with "owned by root". A root profile is now
  managed like any other and handed back to its user, and `~/.plug` is created as
  the user's.

---

## 1.2.0

- **An application published under a prefix it does not know about works.** Three
  things sent the browser out of the route, each without an error:
  the page's `<base href="/">`, which made its scripts resolve at the gateway's root -
  the prefix is now put in front of it; a redirect to the application's own address
  or to a path from its root - it now comes back under the route; and the trailing
  slash `strip-prefix` dropped, which made a static host answer every page with a
  redirect to itself. `X-Forwarded-Prefix` was wrong on such paths too.
- **Pages served by a CDN get their portal.** Browsers offer zstd and CDNs answer in
  it; the gateway cannot read it, so nothing was injected into those pages. It no
  longer asks upstreams for an encoding it cannot read back.
- **A third image, to evaluate the Enterprise edition without a time limit.**
  Every feature, no counter, no date, nothing that switches the data plane off:
  a trial that bridles what it is meant to sell stops selling it, and a counter
  kept in a database the evaluator administers resets with one statement. What
  the image carries instead is a notice on each surface somebody reads - a
  banner on the pages the gateway serves, a line in the user button's menu, a
  foot on transactional mail, a watermark across the console, and the Licence
  screen saying what this build is licensed for. That is what makes it
  unusable in front of a production without taking anything away from an
  evaluation. The notice answers to the build alone: no setting removes it, and
  hiding the Meerkat mark - which the Enterprise licence does buy - does not
  touch it. `docker pull softwarity/meerkat:eval`, and `X.Y.Z-eval` for a
  release.
- **The portal and the user button show on pages that carry a Content-Security-Policy.**
  A page that lists the scripts it accepts - an Angular build does, in a `<meta>` -
  had the browser refuse the gateway's own, and came out without its portal, with
  nothing but a line in the browser's console. The gateway now signs the scripts it
  injects with a nonce and tells the page's policy about it; nothing else is opened.
- **A new route to an internal application keeps the caller's Host.** Typing an
  upstream that is a service of the cluster, a container or a private address adds
  `preserve-host` to the route's filters - where it shows and can be removed. It is
  what an application reached directly needs to accept a WebSocket (Grafana's live
  channel refuses one whose origin is not the Host it received) and to write its
  links. A public name gets nothing, and existing routes are not touched.
- **The developer tunnel's volume mount no longer needs root** (plug 2.21.8), which is
  what kept it out of OpenShift and OKD. The helper that serves the volume over SMB
  runs as the workload's own user, without any privilege: the developer reaches
  exactly what the workload does. It runs the Meerkat image itself, with the SMB
  server compiled in: a disconnected cluster mirrors one image, and that image
  carries no Samba.
- **Runs on OpenShift and OKD** under the default `restricted-v2` SCC, and on any
  namespace enforcing Pod Security `restricted`: the image's user is numeric, `/data`
  is writable by the root group, and the chart sets a security context (non-root, no
  capability, no privilege escalation, default seccomp) without pinning a uid.
- **All three images are signed**, with cosign and no key: the signature carries the
  identity of the workflow that built the image, so there is no public key to go
  and fetch. Install has the `cosign verify` command and a Kyverno policy that
  refuses an unsigned image cluster-wide. What is signed is the digest, and
  recursively, so a release keeps the signature of the digest it re-tags.

---

## 1.1.0

- **Endpoint audit rules travel as a file.** Export them from Endpoint audit,
  upload them onto any route from its OpenTelemetry section.
- **Saving a route in the editor no longer drops its endpoint audit.**
- **Configuration sits at the bottom of the Infra menu**, apart from the daily
  screens.
- **OpenTelemetry and Plug are laid out like Mail relay**, one framed card per
  section.
- **Logs in the console.** A new Logs screen, under Audit, shows the gateway's
  own lines live, with level filters and search. The level is set there, on
  every node, and goes back on its own after 30 minutes. One node at a time:
  the screen says which.
- **The access log names the API token** a machine called with, beside its
  account.
- **Helm chart: a startup probe.** A gateway migrating its database after an
  upgrade gets up to two minutes before liveness counts, instead of being
  restarted halfway.
- **Configurations can live in a git repository** (Enterprise). You name a
  location - a repository, a branch and a directory - and the same repository
  holds one directory per platform, the configuration written there as
  `meerkat.yaml` with its images beside it.
- **Importing from git applies nothing.** The configuration lands beside the one
  running, with the list of what serving it would change and the vault entries
  it expects; the gateway switches when you say so, not when the repository
  moves. Whoever can write to that branch cannot reconfigure a gateway.
- **Exporting to git commits under your own name**, so the repository's history
  answers who changed what. A branch somebody else has moved is refused, with
  what to do about it - there is no force push. The running configuration can go
  too: it is named on the way, because a repository holds named configurations.
- **The access token is a vault reference**, never a token typed into a field,
  and the form says what each forge wants - including the username it insists on
  beside the token, which every forge decided differently and all of them report
  a wrong one as the same authentication failure.
- **The startup line says which product it is**: "Meerkat Enterprise edition",
  where it used to say the word edition three times.
- **A role is its name.** The generated id beside it is gone: it identified
  nothing the name did not - names were already unique - and it made a
  configuration file unreadable (`parent: d040c48d...`) and incomparable
  between two installations that both have ROLE_ADMIN.
- **A role can no longer be renamed**, and that follows from the same thing.
  The name leaves this gateway - services read it out of a token, a customer's
  configuration holds it in a repository - so renaming it here would have
  rewritten our own rules and nothing they hold: an operation that looks
  complete and never is. Changing a name means adding the new role, pointing
  the rules at it, and deleting the old one, through the refusal that names
  every rule still pointing at it.
- **A value the gateway refuses is answered as such.** A rate limit keyed on
  something that does not exist, saved on a route, came back as "internal
  error"; it is a 422 now, with the sentence that says what is allowed.
- **A failing gRPC call counts as a failure.** It answers 200 with its verdict
  in `grpc-status`; the traffic screen, the metrics and the access log now read
  that verdict, so a gRPC route in trouble no longer looks healthy.
- **A temporary password runs out.** The one an administrator issues works for
  72 hours by default (Application, Security, *Temporary password*), then
  signing in with it is refused with a sentence that says whom to ask. Only
  passwords issued from now on are concerned.
- **TOTP secrets are sealed at rest** with the vault's master key, like the
  vault's own secrets; those stored before are sealed at the first start.
- **The master key can rotate.** Restart with the new key in
  `MEERKAT_VAULT_KEY` and the old one in `MEERKAT_VAULT_KEY_PREVIOUS`
  (`vault.previousKey` in the Helm chart): everything is sealed again under the
  new key, then the old one goes.
- **The License screen lists every Enterprise feature**, from the product's own
  contract: what each does, how far it is built, and the screen it lives on -
  or that it has none, like the active/active cluster. It opens from the
  account menu, under the version, which now says EE or CE.
- **The console's sign-in page says the edition** - an EE or CE badge beside
  the wordmark. Your applications' sign-in pages are unchanged.
- **Endpoint audit is locked on the community image**, as an Enterprise
  feature should be: its events only leave through the collector export. The
  screen and the upload are locked, the API refuses new rules, and rules
  carried over from an Enterprise configuration are kept but not applied.
- **Working hours are not enforced on the community image** any more, as an
  Enterprise feature should not be: windows a configuration brought over are
  kept and ignored. On Application, General, their Save button sits in their
  card and locks with it.
- **OpenTelemetry on the community image shows that nothing leaves**, rather
  than the export an imported configuration had switched on.
- **Plug's steps for a developer's machine open in a drawer**: help, not
  configuration.
- **Sessions moved to the rail**, out of Application: it is not configuration.
  Each administrator reads their own perimeter - root every session, an
  application administrator the applications', and now an organisation's
  administrator the sessions open in their organisations.
- **TLS: a pool of certificates, placed on the console and the application.**
  A certificate is generated or imported once - its names are the ones it
  carries, several names, a wildcard or an IP address included - then dragged
  onto the console, the application, or both (or placed from its menu). No
  more names to declare first, and no more material imported twice. A
  certificate already answering for one of the same names on that door is
  named, and replaced only when you say so. On upgrade, every certificate keeps
  the plane it was on, and two copies of the same one become a single entry
  placed on both.
- **Each TLS door shows its ports in its title** (`HTTP:19090 HTTPS:19443`, as
  the world reaches them) and lists only HTTPS links. The console warns when
  none of its certificates carries the name it is reached by.
- **The daily digest no longer names a renewed certificate** left in reserve:
  a longer-lived certificate carries its names.
- **Force HTTPS only redirects the names a certificate carries.** A service
  inside the cluster calling the gateway by its service name - a JWKS fetch,
  an internal API call - stays in plain HTTP instead of being sent to a
  handshake it cannot complete.
- **Taking the console's own certificate away no longer hangs.** Closing an
  HTTPS door from a request that came through it waited on itself; the
  console now asks first, then continues on its plain HTTP address.
- **Importing a configuration file now works on the Community edition**:
  "Import a file" previews the plan and applies it (or keeps it as a saved
  configuration). Enterprise-only parts of the file - ACME included - are left
  out and listed in the plan. Git import and export stay Enterprise.
- **Saving under a name, setting as current, duplicating and restoring a
  configuration are no longer locked on the Community edition** - the gateway
  always allowed them; the console had them greyed. The Community edition keeps
  three saved configurations at a time.
- **A git location starts with its forge**: GitHub, GitLab, Bitbucket Cloud,
  Azure DevOps, Gitea / Forgejo or another server. A known forge fills in its
  host (editable for a self-hosted GitLab or Forgejo) and only the repository
  is typed; the steps to make the token are written for that forge, with a link
  to this repository's own token page, and the username is asked only where
  the forge leaves it open. The forge is kept, so a self-hosted GitLab still
  sends oauth2.
- **Pushing to and pulling from git shows what is happening**, on the row
  itself: a turning icon and *pushing to acme...* while it runs, and the
  configuration and location named when a push is done.
- **A saved configuration says where it stands against git in words**:
  *synced* with the date of the last push or pull, *changed here since*, or
  *never pushed*; the repository, branch and directory are on hover.
- **Push and pull are plain**: a pull replaces the saved configuration with the
  repository's version, a push replaces the location's directory with the saved
  configuration - and only that directory, so another platform in the same
  repository is left alone. A push is no longer refused because the branch
  moved; what it replaces stays in the git history.
- **ACME is now Enterprise.** On the community image the TLS screen still
  generates, imports and signs certificates on request; asking an authority
  is part of the Enterprise edition.
- **Several ACME authorities, set up in a drawer** (Enterprise). The ACME
  button, beside Add certificate - its tooltip says what ACME is: pick Let's Encrypt (staging or not), ZeroSSL, Google Trust
  Services or another authority, and the form asks only what that one needs -
  saying where to find it. Each authority saved is an *Ask* entry of Add
  certificate, so one domain can come from Let's Encrypt and another from
  ZeroSSL. The ACME card at the bottom of the TLS screen is gone. The account
  set up before becomes the first authority, its certificates kept.
- **A certificate is asked of its authority as soon as it is placed**, not at
  the first visit. The line says *Asking the authority...*, then shows the
  certificate - or the authority's refusal, explained (name not pointing here,
  port 443 not reaching the gateway, a CAA record, the rate limit), with a
  Retry button.
- **Saving an authority checks that it answers**: a wrong URL is said at once.
- **Five ways in, each its own dialog:** generate a self-signed certificate for
  the names you type, import a PEM pair (pasted, chosen or dropped - each file
  lands where it belongs), import a keystore, create a signing request, ask an
  ACME authority.
- **TLS explains HTTPS on a local machine**, in a drawer: the hosts file, a
  local authority the browsers trust (mkcert), one certificate for every name
  and its import, per system, with the names you type in the commands.
- **Members has its membership column in single-organisation mode too**:
  join, leave and the admin badge work as in an organisation, and the
  whole-column box has members to act on.
- **A configuration import no longer brings Enterprise settings onto the
  community image.** Working hours, layouts, a hidden mark, the OpenTelemetry
  export and directories are left out, and the plan lists them - the rest of
  an Enterprise configuration still imports.
- **Helm chart: the HTTPS doors are published** beside the plain ones
  (`service.appTlsPort`, `service.adminTlsPort`), with a read-only role
  (`rbac.read`) that lets the gateway see its own Service and pod.
- **The TLS screen links to the port the world reaches** - 19443 rather than
  the container's 9443 - read from Kubernetes, Docker or Swarm, and says when
  an HTTPS door is not published at all.
- **Two gateways on one host name keep their own sessions.** Session cookies
  now end with an identifier generated at install, so an Enterprise and a
  community gateway side by side on `localhost` no longer sign each other out.
  Everyone signs in once after the upgrade.
- **HSTS only on port 443.** A browser keeps the port when HSTS switches it to
  HTTPS, so a promise made on 8443 broke every plain address of the name. Off
  443 the redirect alone does the work, and HTTPS answers tell browsers to
  forget an earlier promise - as they now do when Force HTTPS is switched off.
- **The redirect to HTTPS uses the published port** (8444 for a Service
  publishing 8443 as 8444), not the container's.
- **Signing in over plain HTTP works after a session over HTTPS.** A browser
  refused to let the plain page replace the Secure cookie, so the console's
  plain door - the one for a broken certificate - silently did nothing. Cookies
  set over HTTPS now carry the `__Host-` prefix. The console's HTTPS also tells
  browsers to forget an earlier HSTS promise.
- **A redirect route's audit upload is greyed**, with the reason: a redirect
  has no operations to audit.
- **Field info icons no longer look like buttons**, still reachable with Tab
  (the tooltip opens on focus), and a screen reader reads their explanation
  once instead of twice.

---

## 1.0.2

- **The console says which version it runs.** The account menu shows it, and a
  click opens the release notes.
- **A heart per route says whether its target is up.** Green or broken, with the
  reason, and it changes on screen as soon as the target does.

---

## 1.0.1

### Operations

- **Images for arm64 as well as amd64.** Both images, on both registries, now carry
  the two architectures from one build: `docker pull` on an Apple-silicon laptop or an
  ARM node gets a native binary. 1.0.0 was amd64 only.
- **Every release lands on the public repository too**: a tag and a GitHub Release on
  [softwarity/meerkat-ce](https://github.com/softwarity/meerkat-ce/releases), carrying
  these notes.

---

## 1.0.0

First public release.

Meerkat is an app-gateway that also holds the identity of the applications behind it.
One Go binary, one image, an embedded database: routes, accounts, roles and the pages
people sign in on come out of the box, and the services behind it receive a caller who
is already established.

### Routing

- **Declarative routes.** Predicates on path, host, header, cookie, method, query,
  client address, weight and time window; filters that add, remove, rename or rewrite
  what travels in the request and in the response. All of it edited in the console, and
  testable there against a composed request without sending any traffic.
- **One target per route**, chosen and not accumulated: proxy an upstream, redirect,
  answer from a template built on the caller's identity, or serve the built-in
  maintenance page.
- **A route carries everything** - there is no service entity to declare beside it.
- **End-to-end WebSocket**, HTTP/2 wherever TLS negotiates it, and **gRPC**: an upstream
  declares its transport in its own address (`h2c://checkout:50051`), and the trailers
  travel - which is the half that counts, since a gRPC call always answers 200 and puts
  its verdict in `grpc-status`. The metrics do not read that status yet, so a gRPC
  route's failure rate reads zero, and gRPC-Web is not translated.
- **What happens when an upstream misbehaves is configured, not suffered**: a deadline
  per route, a circuit breaker that opens on a failure rate and closes itself, and the
  state of every upstream visible in the console rather than deduced from a log.
- **Rate limits** written per route and per consumer - the rule says over what it counts
  (an account, a token, an organisation, an address), and a refusal says when to come
  back. It blocks rather than slows down, and it counts a window rather than a monthly
  envelope.
- **Its OpenAPI contract** is either published by the service or deposited on the route,
  and the gateway then serves it on the route's own prefix, as JSON whichever of the two
  forms it was written in.
- **The gateway knows what runs beside it**: creating a route, it offers the services its
  own runtime reports - Docker and Swarm through the socket, Kubernetes from inside the
  cluster - instead of asking for a hostname somebody has to go and read elsewhere. A
  kubeconfig from outside the cluster is not read, and there is no DNS discovery.

### Identity

- **Local accounts** and sign-in pages served by the gateway itself, in twenty languages
  (right-to-left included), wearing the application's own theme, brand and background,
  under one of five layouts. The catalogue is closed for now: an integrator chooses a
  layout, they do not yet supply their own HTML.
- **The language and the light/dark choice are preferences of the person**, not of the
  browser: both are kept on the account and re-applied at sign-in, on a machine that
  never saw them.
- **Second factor**: TOTP with offline enrolment and scratch codes, trusted browsers, and
  passkeys (WebAuthn) as a credential of their own.
- **External authentication** against OIDC providers, GitHub, and LDAP/Active Directory
  (Enterprise) - authentication only: the roles are Meerkat's, never the provider's.
- **A password policy that acts**: length and composition, history so an old one cannot
  come back, expiry, a forced change at the next sign-in for one account or for all of
  them, and a lockout that slows an attack down without locking the owner out for good.
- **Self-registration** with email confirmation, password policy, and the waiting room
  for an account that belongs to no organisation yet.
- **The account model is yours.** What this installation knows about a person beyond what
  this product invented - an employee number, a cost centre, a contract reference - is
  declared once under Infra, filled per account, and from then on travels like any other
  fact about the caller: a header or a claim for a service, an attribute on the page for
  a front-end. Defining a field and filling it are two different acts by two different
  people, which is what makes the value safe to forward.
- **An account can carry the dates it is valid between**, in days rather than instants:
  "until the 31st" works all of the 31st. Outside its window it is refused at sign-in,
  with the date, and never signed out mid-work by a clock. Once a day the gateway tells
  the administrators which accounts are about to lose access and which just did - and
  says nothing on a day with nothing to say.
- **The established identity travels upstream** as headers or as a signed JWT, under the
  names applications already read (`REMOTE_USER`, `X-Remote-User`), with the roles shaped
  by an expression the route carries.

### Authorization

- **Hierarchical roles** held gateway-wide, and **role groups per organisation**, so what
  someone may do is granted where they belong.
- **Access rules on a route**, taking part in choosing it: a caller a rule turns away
  falls through to the next route that matches, which is what makes one path per
  organisation possible.
- **A refusal on a UI route lands on a page**, never on a line of text: it names the rule
  that turned the caller away - organisation, role, named account - and offers what this
  session can open instead. A service route keeps its 403; nobody reads that in a
  browser.
- **Per-endpoint rules** posed on the route's OpenAPI operations, in a swagger-like
  editor, for an upstream that enforces nothing itself.
- **Administration is split**: the routing plane and the application's identity are two
  capabilities, and organisations have their own administrators.

### Front-ends

- **The gateway dresses the pages it proxies**: the signed-in user's roles and fields
  stamped server-side onto the HTML, a user button injected with its menus (language,
  light/dark, organisation, profile, sign out), per-route CSS and JS, and a live channel
  that tells open pages when their session ends.
- **The light/dark switch speaks the application's own dialect**: the route declares
  which tag carries the scheme and how - an attribute with two values, a bare attribute,
  or a class - because no two front-ends read it the same way.
- **A page carrying somebody's name is never cached.** The moment the gateway stamps an
  identity into a response it marks it non-storable, whatever the application said about
  caching it: a CDN, a company proxy or a shared browser would otherwise hand one
  visitor's page to the next. An anonymous request is untouched and stays as cacheable as
  its author meant.
- **A developer mode**: an API documentation page over the routes' contracts, identities
  simulated to see what a role sees, and a strip naming what a developer's machine is
  serving.

### Operations

- **An admin console on its own port**, with an audit trail that records who changed
  what, field by field - not "object modified" but the value before and the value after.
  The same trail holds the security of the accounts: every sign-in, every refused one with
  its real reason and address, the lock-out, and every password, second factor, passkey or
  token changed by its owner. Hammering an account does not fill it: the attempt that trips
  the throttle is a line, the ones after it are not.
- **Automatic TLS certificates** (ACME), certificates that belong to a name, and an HTTPS
  door per plane opened and closed without a restart.
- **A portable configuration**: the whole infrastructure as one YAML file, public by
  construction, alongside an encrypted vault it only ever references - secrets that never
  come back out, and plain values that do. A field holding a secret refuses to be saved
  until the secret is put away. Media - the brand's pictures, a deposited OpenAPI spec -
  travel in a package beside it.
- **Restore points** taken before anything that rewrites the configuration.
- **Counters and a dashboard built in**: traffic, failures, latency by route and by
  endpoint, over a window the table itself draws - no exporter to install, nothing to
  stand up beside the gateway.
- **A maintenance switch**, global or per route, that serves a page wearing the
  installation's clothes and lets an administrator through to check.
- **Issue reports** filed by users from the injected button, with their context and an
  optional screenshot, followed in the console.
- **An agent can read the gateway.** Meerkat answers the Model Context Protocol on the admin
  port - one endpoint, no port to open - so an administrator's assistant can list the routes,
  ask where a given request lands, read the audit trail or take the whole configuration in a
  single call. It ships off. A control-plane token carries a perimeter on three axes - how far
  (read only or full), over what (the routing plane, the application's identity, or everything),
  and from where (address ranges, judged on the connecting address) - and it can only ever take
  away, so a token is at most the person who minted it. Whatever it does is recorded under the
  token's own name, beside the account it was minted on. It writes, too - a route it saves is
  live at once - and the net is the one already there: every change on this plane records a
  restore point by itself, so going back is a click.
- **Measured against the others, in the open.** Every commit is benchmarked by the CI next to
  Kong, APISIX and Traefik in their free editions, and next to Go's bare standard proxy as a
  reference - each on one CPU, in front of the same upstream, under the same load, on two
  machines - and the documentation's Performance page reads the latest run. It says how the
  others are configured, what is like for like (proxying, a checked credential, a rate limit)
  and what is shown as deployed (authentication delegated to an outside service, with the
  network round trip it costs), and why the runners' figures are a floor.
- **More throughput on one core.** Upstream connections are kept rather than dialled again,
  the proxy borrows its copy buffers, and who a caller is - token, account, organisation,
  roles - is read from memory between changes: revoking a token or editing a role still
  takes effect on the next request.

### The Enterprise edition

Two images out of one commit, told apart by the linker: the image IS the licence, there
is no key to validate and nothing calls home. What the Enterprise one adds:

- **Several gateways serving one installation**, active/active on a shared PostgreSQL: a
  change made on one node is reloaded by the others in milliseconds, sessions and
  counters are shared, and certificate issuance is taken by one node at a time.
- **LDAP and Active Directory** as authentication sources.
- **Roles granted by a rule** rather than one by one, on what an authority reported about
  the person.
- **Business hours** per organisation - days, hours and timezone, checked when somebody
  signs in rather than during a session - and the single/multi-organisation mode.
- **The developer tunnel**: a service on a developer's machine serving the cluster's
  traffic under its own name, announced to whoever browses it. Opened under Infra, Plug - its
  own switch, off until someone turns it on - which records the address developers use and
  hands them the commands for macOS, Linux and Windows: install, generate the key pair,
  plug a service in.
- **Metrics pushed over OTLP**: the counters behind the built-in dashboards, sent to the
  collector your traces go to, which writes them into Prometheus under names like
  `meerkat_requests_total` - with a ready-made Grafana dashboard to draw them. The OpenTelemetry
  page says what is sent - traces, metrics, or both.
- **Traces, with the gateway on them**: its own spans exported in OTLP to the collector you
  already run. **Each route answers for itself**, in its OpenTelemetry section: whether the
  gateway reports what it answers - off, and that route produces nothing at all, which is how
  an installation follows its own applications and leaves out the admin interfaces it proxies
  beside them - and, for an application with pages, whether the journey **starts in the
  browser**. That second answer injects an OpenTelemetry bundle Meerkat serves itself, never a
  CDN, so the trace begins at the click and shows the network, the queueing, the rendering and
  the calls that never reach the gateway at all.

### Known limits

This is a **0.x** release of a product still being designed, and the version says so:

- **The database schema moves with the model, and carries no data migrations.** An
  upgrade may need a fresh database, and upgrading a database seeded by an older version
  is not yet proved in CI. Do not put anything here you would be sad to recreate.
- **The first start prints the generated administrator password in the log**, and forces
  a change at the first sign-in. The proper setup page is not written yet.
- **Writes are protected by `SameSite=Lax` alone**: there is no CSRF token and no `Origin`
  check on the control plane.
- **TOTP secrets are stored in clear** in the accounts table, where everything else
  sensitive goes through the encrypted vault. The vault's own master key cannot be
  rotated yet.
- **Sessions are not listed one by one**, and disabling an account does not end the
  sessions it already holds.
- **Backups are exports.** A snapshot and a file copy restore an embedded install by
  hand; there is no restore button.
- **No quotas** (rate limits exist, monthly envelopes do not), **nothing written into
  `tracestate` or `baggage`** (both cross through untouched, but the gateway does not
  declare itself in them), **no HTTP/3**, **no SAML and no Kerberos**, and the log level
  is chosen at startup rather than turned up while the gateway runs.
- **No operations guide yet**: what exists is this file, the README, and
  [`FEATURES.md`](FEATURES.md).

The full inventory - every feature, how far it is built, what is missing from the partial
ones, and the edition that carries it - is in [`FEATURES.md`](FEATURES.md).
