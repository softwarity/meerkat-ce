---
title: Administration capabilities
section: Administration
order: 140
summary: The five flags on an account that open the console and the admin API, and exactly what each one unlocks.
---

# Administration capabilities

Roles decide what someone reaches **through** the gateway. Capabilities decide
what they may administer **of** the gateway. They are separate mechanisms: a
capability opens the console and the admin API, and grants nothing on the data
plane - unless a route asks for it by name, with the level
[With capabilities](/docs/access/route-access#with-capabilities).

They are flags on the account, toggled from the row in **Application > Users**.

| Capability | What it administers |
|---|---|
| **root** | the whole gateway. Implies the two below |
| **infra admin** | the routing plane: routes, upstreams, authorities, TLS, the mail relay |
| **app admin** | the application's identity: users, roles, settings, the served pages |
| **dev** | the developer tooling: dev keys, and running a service from a developer's machine in place of the one deployed (see [Plug](/docs/operations/plug)) |
| **tenant creator** | may create tenants, and owns the ones they create |

*Tenant creator* only appears on installations with more than one tenant:
where there is one and a second cannot be created, the badge would grant nothing.

Each capability is described from its own side - what its holder sees, does,
and leaves to others - in [Infrastructure administrator](/docs/access/infra-admin),
[Application administrator](/docs/access/app-admin) and
[Tenant administrator](/docs/access/tenant-admin).

## What each one opens in the console

**infra admin**, the *Infra* plane, and opens on **Infra > Routes**:

- Topology, Routes (with the route editor, the routing test and upstream health)
- Endpoint security, Endpoint rate limits, Endpoint audit
- Authentication, Mail relay, Domains & TLS
- Access tokens and MCP
- Model (the extra fields an account carries), OpenTelemetry, Plug
- Under Data plane, Metrics and Issues; under Meerkat, Audit, Logs and API reference

**app admin**, the *Application* plane, and opens on **Application > General**:

- General, Roles, Users, Built-in pages, Portal, Mobile (Enterprise), Security,
  Access tokens, and Plug while the developer tunnel is open
- On a single-tenant installation, that tenant's Groups, Members and Group rules
- Under Data plane, Audit, Sessions, Scheduler, Notifications and Issues; under
  Meerkat, Audit and API reference
- The switch between one tenant and several, and switching a tenant on or off

**root**, on top of both:

- Meerkat > Configuration: export, import, restore points, history, backup
- Meerkat > Sessions: who is signed in to the console
- Granting or revoking **root**, and editing a root account at all
- Resetting a password to a temporary one, shown once: anybody else's reset
  mails the person a link to choose a new one, and needs a mail relay
- **Force a change for everyone**, on Application > Security. The button is
  shown to root only; the admin API also accepts the call from an app admin

The lists above are the navigation; the pages
[Infrastructure administrator](/docs/access/infra-admin),
[Application administrator](/docs/access/app-admin) and
[Tenant administrator](/docs/access/tenant-admin) say what each screen is for.

The last enabled root cannot be demoted or disabled. The gateway keeps one door
open for itself.

## Who grants a capability

Root grants and revokes any of them. Anybody else grants or revokes a
capability **they hold themselves** - an app admin makes another app admin, not
an infra admin - and never changes their **own**: another administrator does
it, or root.

![An account and the capabilities it carries, on the Users screen](img/console/users.webp)

## Screens that belong to no plane

Some sections are open to several capabilities, with the **content** scoped
server-side rather than the page being hidden:

| Section | Who may open it | What they see |
|---|---|---|
| Vault | root, infra admin, app admin | the entries of the plane they administer |
| Audit trail | root, infra admin, app admin, a tenant's admin | the events of their own domain |
| Issues | the same | the reports of their own domain |
| API docs | root, infra admin, app admin | the specs they may read |
| Metrics | root, infra admin | everything that passed through |
| Tenants | root, a tenant's admin, a tenant creator | the tenants they administer |
| License | everybody - and all an account that administers nothing sees | the edition, and what it unlocks |

## Administering one tenant is not a capability

There is no *tenant admin* flag. Somebody administers a tenant when they
**own** it, or hold an enabled **ADMIN** membership in it - see
[Tenants](/docs/access/tenants). The console computes that server-side and
shows them the sections of the tenants concerned, and nothing else - see
[Tenant administrator](/docs/access/tenant-admin).

A route can still ask for one: the level
[With capabilities](/docs/access/route-access#with-capabilities) offers
**Tenant admin**, worked out the same way, in the active tenant.

## Navigation is comfort, the API is the contract

The console hides what you may not use - the left navigation is built from the
capabilities the gateway stamps on the page, and a bookmark into a section you
may not open bounces to the first one you may. That is ergonomics.

The rule is enforced again on every call to the admin API, which answers `403`
with the sentence naming what is required - *infrastructure administration
requires root or the infra-admin capability*. A caller who bypasses the console
gains nothing.

## Tokens narrow, they never widen

A console token acts with its owner's capabilities, narrowed by its
**perimeter**, chosen when it is minted on **Access tokens**:

| Perimeter | What the token may do |
|---|---|
| **Scheduled calls only** | call `/api/schedules` on the internal plane, nothing else |
| **Notifications only** | publish on `/api/notifications` on the internal plane, nothing else |
| **Read only** | read what its owner may read, and run the testers; change nothing |
| **Full access** | everything its owner may do in the console |

A perimeter only takes away. A read-only token minted by root reads everything
root sees and changes nothing; a full-access token minted by an infra admin
still cannot open Users. See
[Access tokens, MCP and API](/docs/console/access-and-agents#access-tokens).
