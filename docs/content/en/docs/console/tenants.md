---
title: Tenants
section: The console
order: 178
summary: One tenant at a time - its name, hours, groups, members, rules, and the destructive acts.
---

# Tenants

The **Tenants** entry exists only when the gateway serves
[several tenants](/docs/console/application). Clicking it lands on the
first tenant you administer. There is no list page: a tenant is a thing you
work inside.

## Change tenant

The name at the head of the page is a menu: it lists the tenants you
administer, each with its description, and a tick marks the one you are in.
Picking another keeps you in the section you were in, so comparing the members
or the groups of two tenants takes one click. From **General** or the
**Danger zone** you arrive on General.

![The tenant menu open at the head of the page: the tenants with their description, a tick on the current one, and the button that creates one beside the name](img/console/tenant-switch.webp)

The same screens serve root, the tenant's owner and its administrators - the
API scopes every call.

## Create a tenant

Root, or an account with the *tenant creator* capability.

1. Click **Tenants** in the rail, then the **+** button beside the tenant's name. With no tenant yet, the page says so and carries a **New tenant** button.
2. Type the **Tenant name**, and pick the **Group mode**: **Cumulative** (every group a person is in counts) or **Exclusive** (one group is picked at sign-in).
3. Click **Create**. The console opens the new tenant on **General**; you own it.
4. Add its groups on **Groups** and its people on **Members**: an account is created on [Users](/docs/console/users) first.

## The sections

![A tenant's General section: its name, whether it is enabled, its description, the switch that keeps it to the routes that name it, the plan the application gives it, and the fields it defines for itself](img/console/tenants.webp)

Each is a route of its own, so deep links work.

| Section | What it holds |
|---|---|
| **General** | The name, the description, the enabled switch, whether the tenant is kept to its own routes, the tenant's fields, and the working hours |
| **Groups** | The roles-to-groups matrix, and the group mode |
| **Members** | Who is in this tenant and in which groups |
| **Group rules** | What an authority says, turned into membership here |
| **Notifications** | Whether this tenant receives notifications, what was sent to it and who read it, and a drawer to send one. Enterprise: see [Notifications](/docs/console/notifications#a-tenants-notifications-section) |
| **Danger zone** | Transfer of ownership, and deletion |

**Groups**, **Members** and **Group rules** are the same screens documented under
[Groups, Members and Group rules](/docs/console/organisation) - in
single-tenant mode they sit under Application instead, because there is one
tenant and nobody names it.

## General

- **Name** and **Description** - the name is what the drawer, the access rules and
  the sign-in tenant picker show.
- **Enabled** - part of this section's Save, not a switch in the header. Only
  root and app admins switch a tenant on or off: for its own administrators the
  switch is greyed out, since they would be the ones to switch it back on.
- Under the name, the line says when it was created and by whom, and who owns it.
- **Only the routes that name this tenant** - closes the tenant on itself: signed
  in under it, a person opens only the routes whose access is *In one of these
  tenants* and lists it, whatever their roles and capabilities. Even the routes
  open to everyone are closed to them. Only root and app admins change it. See
  [A tenant kept to its own routes](/docs/access/tenants#a-tenant-kept-to-its-own-routes).
- **Extra fields** - the tenant fields the application defines under
  **Infra > Model**, such as a plan or a region. Root and app admins fill them;
  the tenant's own administrators see them greyed out, because the services
  behind the gateway trust them.
- **Tenant's own fields** - fields the tenant defines for itself, with the same
  types (several values included), defined and filled by its administrators. Every
  route that forwards the identity sends them, without naming them one by one:
  `Tenant-<name>` in a header, `tenant:<name>` in a JWT, a list of values as an
  array. A service tells them apart from the application's by that prefix: they
  are the tenant's word about itself.
- **Member fields** - fields the tenant defines for each of its members, filled
  in each member's drawer on the Members screen: the same person has a value per
  tenant. Every route that forwards the identity sends them, under their own
  prefix: `Member-<name>` in a header, `member:<name>` in a JWT, so a service
  tells the tenant's word about itself from its word about one person. 20 fields
  at most, both lists together.
- Under each definition, the screen shows the exact name a service reads it
  under, and under each value the same name, prefix included.

![The tenant's own fields and its member fields: tenant:territory and its value, member:warehouse and member:badgeNumber, each with the header and JWT names a service reads](img/console/tenant-fields.webp)

- **Working hours** - this tenant's own access window, or the application's
  if it defines none. The form says what it is inheriting.

> [!NOTE]
> Enterprise edition: working hours, the tenant fields, the tenant's own fields and the member fields.

## Danger zone

- **Transfer ownership** - a tenant has a single owner, and ownership is
  independent of membership: the previous owner keeps their membership unchanged,
  and the new owner need not be an administrator.
- **Delete this tenant** - removes the tenant, its memberships and its
  groups, with a type-to-confirm, and with them the sessions working in it, the
  tokens and schedules bound to it, and its notifications. There is no undo.

## Traps

- **Disabling a tenant stops new sign-ins into it, not the sessions already
  working there.** They keep the tenant and its roles until they expire. To take
  access away at once, take people out of the groups: their roles are recomputed
  on the next request. Disabling deletes nothing.
- **Switching the gateway back to a single tenant serves the oldest one
  only.** The others are not deleted, and the **License** screen says how many
  are not being served.
- **A tenant's own field, or a member field, is not a field of the application.** A route cannot
  rename it or leave it out, and a service should not grant access on it: the
  tenant's administrators set it themselves. What a client sends under
  `Tenant-` or `Member-` is removed before it reaches the service.
- **A tenant kept to its own routes closes the console's routes too**, and every
  other application, for whoever is signed in under it: root included. Changing
  tenant from the user button gives the rest back.
- **A member is not an account.** Create the account on
  [Users](/docs/console/users) first; here you place it.
