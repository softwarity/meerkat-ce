---
title: Groups, Members and Group rules
section: The console
order: 172
summary: Binding people to roles - the groups of a tenant, who is in them, and the rules that fill them from a directory.
---

# Groups, Members and Group rules

Three screens that administer **the tenant being served**. In
single-tenant mode they live under **Application**, because there is one
tenant and nobody names it. With several, the same screens are reached per
tenant from [Tenants](/docs/console/tenants), where the question *which
one* is asked.

The chain is short: a **role** is global, a **group** is a bag of roles inside one
tenant, and a **membership** puts a person in groups.

## Give alice the BILLING role, in order

The role `BILLING` exists in [Roles](/docs/console/roles); alice has an account.

1. On **Groups**, tick `BILLING` in the *Finance* column. It saves on the click.
2. On **Members**, tick *Finance* on alice's row. If she was not a member yet, she becomes one.
3. Check: on **Infra > Routes**, **Routing test**, **As tenant** this tenant and **With roles** `BILLING`, a route asking for `BILLING` *takes this request*; or alice opens it in her browser. The role takes effect within seconds, without signing her out.

The whole example, from creating the role to the route's rule, is on
[Authenticating and authorising](/docs/access/overview#a-worked-example-only-finance-opens-billing).

## Groups

![The Groups screen: the role catalogue down the side, three group columns, a tick where a role belongs to a group](img/console/groups.webp)

Three groups - Finance, Support, Warehouse - against the catalogue. Each row
shows the role's description over its technical name, and the *Whole column* row
sits just under the headers.

A matrix: the **role catalogue** down the side, this tenant's **groups**
across the top, a tick where a role belongs to a group.

- **Ticking a parent role ticks what hangs under it.** The catalogue's hierarchy
  is doing the work.
- **A group's name**, at the head of its column, opens its drawer (below); the
  round + button adds one. Groups are created and edited here only: on Members
  they head their columns and nothing more.
- **The Whole column row** under the headers ticks or clears a whole group over
  the rows currently on screen: what you see is what you tick.
- **The search and the tag picker** narrow the rows. On a large catalogue, tags
  are what make this screen usable.
- Everything saves on the click.

Above the matrix, **Group mode** decides how a person's groups combine:

| Mode | Effect |
|---|---|
| **Cumulative** | The roles of every group the person is in are merged |
| **Exclusive** | One group is picked at sign-in |

On the Groups screen, a group's name (its column header, a tonal button) opens
**its drawer**: name, description and,
in exclusive mode only, its **working hours** (Enterprise), which replace the
account's and the tenant's for whoever signs in with that group. Save
applies; deleting it is in the drawer's danger zone, after a confirmation.

## Members

![The Members screen: the accounts down the side, the same three group columns, and the last connection](img/console/members.webp)

The same installation in single-tenant mode: the same matrix as a
tenant's, membership and admin badge included - one tenant is still
a tenant.

A matrix again: the accounts down the side, this tenant's groups across the
top.

- The **first column** is membership itself, in both modes: the tick joins or
  leaves, and the **admin** badge beside it promotes a member to administrator of
  the tenant. The owner shows a read-only **owner** badge instead, and
  ownership is transferred in the tenant's Danger zone.
- Ticking a group for somebody who is not a member yet makes them one; the
  whole-column box acts on the members on screen.
- The last column shows the last connection and carries the password reset, scoped
  to this tenant: a link mailed to the member to choose a new one (root alone may
  show a temporary password instead). Without a mail relay, or an address on
  the account, the reset is refused: the button is greyed out and says why.
- A click on a member's row, anywhere but on its badges, boxes and buttons, opens
  **its drawer**: the account (username, name, email, membership, since when, last
  connection), its **member fields** when the tenant defines some (Enterprise,
  several tenants), its **working hours** in this tenant (Enterprise), its own or
  inherited, and the dates its access runs between, which hold either way. The
  history button opens it on its **sign-in history** into this tenant and no
  other: switching into it from another tenant shows there too.
- A member with no value for some of the tenant's member fields shows a mark
  beside its name, naming them.

![A member's drawer: the account, then its member fields, Warehouse and Badge number, each with the name a service reads it under](img/console/member-fields.webp)

- On the drawer's first page, **Paired phones** (Enterprise) lists the phones the
  member paired with this tenant through the Meerkat app, with **Remove**, which
  unpairs one and ends the web session its app had opened. A tenant administrator
  sees that tenant's pairings only. See
  [Offering the app](/docs/mobile/offering#paired-phones).
- A tenant administrator cannot reset the password of, nor read the sign-ins of,
  a member who holds a capability of the gateway (root, infra admin, app admin,
  tenant creator, dev): what a tenant hands out stops at the tenant's own people.

Members and [Users](/docs/console/users) answer two different questions and stay
apart: Users is the account, this is the assignment.

## Group rules

![A group rule open in its drawer: the authority, the upstream group, and the group of the tenant it grants](img/console/group-rules.webp)

What an **authority** says, turned into membership and groups here. A GitHub
organisation or team, an LDAP group, a claim from an identity provider: a rule
says *anyone from this authority*, or *anyone whose group is X*, and grants the
groups on the right.

The rule in the picture: **Authority** *Corporate directory*, **Upstream group**
`finance`, **Group** *Finance*. Whoever signs in through the corporate directory
with the group `finance` becomes a member of the tenant, in the *Finance* group.
**New rule** writes one: the authority (or *Any authority*), the upstream group
exactly as the authority spells it (empty for anyone from that authority), then
the group it grants, or *Membership only*.

The screen refuses to show an empty table with a button that leads nowhere: with
no enabled authority it says to go and add one, and with no group it says to create
one first.

> [!NOTE]
> Enterprise edition: group rules come with the directories feature.

Two things about rules that surprise people:

- **Nothing changes until people sign in again.** A rule is applied on arrival, so
  deleting one takes back what it granted at each person's next sign-in.
- **What an administrator placed by hand stays.** A rule fills groups; it does not
  own them.

When writing a rule, the upstream group field suggests the groups the authorities
have already reported. A tenant administrator is offered only those of the
tenant's own members: the directory groups of other people are not theirs to read.

## Traps

- **In several-tenants mode these entries disappear from Application.** They
  are per tenant, under Tenants.
- **Exclusive mode changes what people see at sign-in**: they are asked which
  group. Do not switch it on a live installation without telling anyone.
- **A group with no roles grants nothing**, and a role in no group reaches nobody.
- **Deleting a group loses its assignments.** The people stay, their roles from
  that group do not.
