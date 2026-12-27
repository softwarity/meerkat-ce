---
title: Tenants
section: Access control
order: 138
summary: Membership, the choice at sign-in, the owner, and which settings a tenant can override.
---

# Tenants

A tenant is an organisation the gateway serves: a customer, a subsidiary, a
department. It is who somebody is working as, and the scope roles live in:
groups belong to a tenant, and a session with no active tenant holds no roles.

Every installation owns one from its first start, and one is often all it will
ever need.

> [!NOTE] **Enterprise edition.**
> More than one tenant is part of the Enterprise edition. The community
> image serves a **single** tenant, which no screen ever names: its groups,
> members and rules are administered from **Application**, and the notion does not
> appear anywhere else. Switching to the multi-tenant shape is a root
> decision on an Enterprise image.

Switching back to single deletes nothing: the other tenants simply stop
being served, and the one that is served is the oldest.

**Creating a tenant** (Enterprise, several tenants): root or an account with the
*tenant creator* capability clicks **Tenants** in the rail, then the **+** button
beside the tenant's name, types the **Tenant name** and picks the **Group mode**, then
**Create**. The creator owns it. See [Tenants](/docs/console/tenants).

## Members

A membership is one person in one tenant, typed **ADMIN** or **USER**, and
enabled or not. That is the whole enumeration - there is no OWNER membership.

**Ownership is a property of the tenant**, not a membership: a
tenant always has an owner, the owner can be transferred, and the owner does
not have to be a member. Someone who creates a tenant owns it.

An **ADMIN** membership, or being the owner, is what lets a person administer that
tenant from the console: the tenant itself, its members, its groups,
its group rules, resetting a member's password by a mailed link, reading a
member's sign-in history into that tenant. A member who holds a capability of the
gateway is out of that reach: their password and their sign-ins are not the
tenant's. It grants nothing outside that tenant, and in particular not the
global role catalogue.

![The members of a tenant, and what each one is in it](img/console/members.webp)

## The choice at sign-in

Once the first factor and the second factor are done:

| Memberships | What happens |
|---|---|
| none | the session is issued with no tenant. Someone who administers nothing lands in `/account-pending`, the waiting room |
| one | it is stamped on the session, silently |
| several | they choose, on `/select-tenant` |

Only enabled memberships of enabled tenants count.

A session that has no tenant and whose owner later gains exactly one
membership adopts it on the next request - being added to a tenant takes
effect without signing out.

Changing tenant afterwards is done from the user button. The page you were on
is kept when the tenant you chose opens it; otherwise you are taken to the
first entry of the portal it opens, or to the first UI route it opens. It also
re-runs the group step: a new tenant may have a different group mode and different
groups.

## Working hours

A tenant can restrict when its people may come in: weekdays, time ranges,
a start and end date, in a named timezone.

> [!NOTE] **Enterprise edition.**
> Business hours are part of the Enterprise edition.

The hours that apply come from the **most precise level that sets some**, and
they apply **whole**. From the most precise to the least:

1. the **membership**, set by the tenant's administrator in the member's drawer;
2. the **group**, only in a tenant in **exclusive** group mode, where one group is chosen per session (a day shift, a night shift). In cumulative mode a person holds several groups at once, so a group has no hours there;
3. the **account**, set by the application administrator in the account's drawer, Security page;
4. the **tenant**, on its General section;
5. the **installation**, on **Application > General**.

Hours set at a level are a different rule for whoever it covers, not a narrower
one: a member given evenings gets in at 20:00 even when the tenant closes at
18:00. The membership's start and end dates hold whichever level the hours come
from. Without a tenant, the account's hours apply, else the installation's. The
default opens every day, around the clock. Root is never held to hours: the
person who repairs the gateway is never locked out of it.

With several tenants, the chooser shows the ones whose hours are closed for this
person greyed out, marked *Outside working hours*; a sign-in when all of them are
closed is refused. The group chooser does the same with closed groups, and the
session is then bound by the hours of the group chosen.

The hours are checked at sign-in and when entering or switching tenant, and the
session **ends when they close**, however long its lifetime. The page goes back
to sign-in, which then says the hours are closed. Hours changed during the day
apply from the next sign-in. Refusing on hours says so plainly: it never looks
like a wrong password.

**Example.** A tenant open on weekdays from 08:00 to 18:00. A session opened at
17:55 ends at 18:01: the minute 18:00 is part of the window. The next morning,
signing in at 07:50 is refused, and the page says the hours are closed; at 08:00
it works.

## What a tenant can override

| Setting | Levels, narrowest first | Editable where |
|---|---|---|
| Session lifetime | membership, tenant, installation | installation in the console; the two others through the admin API |
| Working hours | membership, group (exclusive mode), account, tenant, installation | all of them in the console: the member's drawer, the group's drawer, the account's drawer (Security), the tenant, Application > General |
| Group mode | tenant only | the tenant's screen |
| Two-factor | **account, then installation** | both in the console |

Two-factor deliberately has **no tenant level**: the second factor is asked
before the tenant is known, so a rule per tenant could not be read in
time.

Everything else - the password policy, the throttle, passkeys, the theme, the
languages, the relay - is installation-wide.

## A tenant kept to its own routes

A tenant can be closed on itself: on its **General** screen, **Only the routes
that name this tenant**. Signed in under such a tenant, a person opens only the
routes whose access is *In one of these tenants* and lists it. Roles and
capabilities no longer open anything else, for root as for anyone.

It is made for a session that must show one thing and nothing more: a board on
a control-room screen, a kiosk, a partner's single page.

| Route | Under a tenant kept to its own routes |
|---|---|
| access *In one of these tenants*, this tenant listed | open, if the route's roles are held too |
| any other level that asks something (signed in, in a tenant, capabilities, nobody) | refused |
| the person is one of the route's named users | open |
| no condition at all (anyone) | refused too. Signed out, the same person opens it like any visitor |

A browser going to a page that is shut, or to an address no route serves, is
taken to the first UI route the tenant opens, in the order of the routes: the
session shows its page whatever address was typed. With no such route, it is
shown a page that says why. An API call gets a `403` whose message names the
reason. The portal, the Applications menu and the notifications only
offer what still opens.

**Example.** A tenant *Control room*, kept to its own routes, and a route
`/board` whose access is *In one of these tenants*: Control room. The account of
the screen is a member of Control room alone: it opens `/board` and nothing else,
whatever roles it is given later. An operator who is also a member of another
tenant changes tenant from the user button and finds the usual rules again.

This decides what such a session is offered, it does not protect a route: one
that asks nothing is still open to whoever is not signed in. A route that must
be protected carries its own condition.

The built-in pages (profile, notifications) are not routes and stay reachable.
Only root and app admins turn the switch: a tenant's own administrators see it
greyed out.

## Isolation

Every request carries the tenant it is being made in, and that is what
route rules, endpoint rules and the identity forwarded upstream are all answered
against. Your service receives the tenant as a fact about the caller rather
than as something the caller asked for.

One thing to know: **disabling a tenant, or a membership, does not end the
sessions already working there.** It stops new sign-ins from adopting it, but a
session that already carries that tenant keeps it, and keeps its roles in
it, until the session expires.

What does take effect at once is removing somebody from a **group**: their roles
are recomputed on the next request. So the quickest way to take access away
immediately is to empty the groups, not to disable the membership.
