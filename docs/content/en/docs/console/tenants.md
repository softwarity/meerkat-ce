---
title: Tenants
section: The console
order: 178
summary: One tenant at a time - its name, hours, groups, members, rules, and the destructive acts.
---

# Tenants

The **Tenants** entry exists only when the gateway serves
[several tenants](/docs/console/application). Clicking it lands on the
first tenant you administer; the drawer lists the others and carries the
**New tenant** button. There is no list page: a tenant is a thing you work
inside.

The same screens serve root, the tenant's owner and its administrators - the
API scopes every call.

## Create a tenant

Root, or an account with the *tenant creator* capability.

1. Click **Tenants** in the rail, then **New tenant** at the top of the drawer.
2. Type the **Tenant name**, and pick the **Group mode**: **Cumulative** (every group a person is in counts) or **Exclusive** (one group is picked at sign-in).
3. Click **Create**. The console opens the new tenant on **General**; you own it.
4. Add its groups on **Groups** and its people on **Members**: an account is created on [Users](/docs/console/users) first.

## The sections

![A tenant's General section: its name, whether it is enabled, its description and its working hours](img/console/tenants.webp)

Each is a route of its own, so deep links work.

| Section | What it holds |
|---|---|
| **General** | The name, the description, the enabled switch, and the working hours |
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
- **Working hours** - this tenant's own access window, or the application's
  if it defines none. The form says what it is inheriting.

> [!NOTE]
> Enterprise edition: working hours.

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
- **A member is not an account.** Create the account on
  [Users](/docs/console/users) first; here you place it.
