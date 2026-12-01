---
title: Showcase
section: Showcase
order: 1
layout: wide
summary: What the gateway looks like, from the sign-in page your users meet to every screen an operator works in.
---

::: hero
# See it

Two surfaces, and both of them ship with the product. On one side, the pages
your users meet - sign-in, the account menu, and in Enterprise the navigation bar - already
wearing your colours. On the other, the console an operator lives in.

- [Get started](/docs/start/quick-start)
- [What it does](/product/features)

::: figure meerkat
:::
:::

## What your users meet

These pages are served by the gateway itself. Nothing in the application
behind them ships a line of code for this: the colours, the logo and the
navigation come from the console.

::: gallery
![The sign-in page](img/showcase/signin-light.webp) The sign-in page, with your name, your logo and your palette. Passkeys sit beside the password, not behind an option.
![The sign-in page in dark](img/showcase/signin-dark.webp) The same page in dark, with its own background picture if you want one.
![The navigation portal](img/showcase/portal-light.webp) One bar across every application the gateway serves, filtered by what the visitor may open (Enterprise).
![The navigation portal in dark](img/showcase/portal-dark.webp) The visitor's colour scheme is carried into the proxied application, even when the application has its own.
![The account menu](img/showcase/user-button.webp) The account button: who you are, the language, the light and dark switch, and the way out.
![A route under maintenance](img/showcase/maintenance.webp) A route closed on purpose answers a page, with a reason, rather than a 503 nobody can read.
:::

Read more: [the built-in pages](/docs/customise/built-in-pages) and
[what the gateway injects](/docs/concepts/data-plane-chrome).

## Routing

::: gallery
![The routes screen](img/showcase/routes-list.webp) Every route in order, what it matches, where it goes, and whether it is on.
![A route's target](img/showcase/route-editor-target.webp) The upstream, and what the gateway offers to fill it in with.
![Predicates](img/showcase/route-editor-predicates.webp) The conditions a request must meet for this route to take it.
![Filters](img/showcase/route-editor-filters.webp) What happens to the request, and to the answer, on the way through.
![Per-endpoint security](img/showcase/route-editor-security.webp) A rule per operation, read from the service's own OpenAPI description.
:::

Read more: [Routes](/docs/concepts/routes).

## Identity and access

::: gallery
![Users](img/showcase/users.webp) The accounts, what they can administer, and the fields you decided to ask for.
![Roles](img/showcase/roles.webp) A hierarchical catalogue: a role that inherits another gets everything it opens.
![Groups](img/showcase/groups.webp) Role groups per tenant: a member gets the roles of their groups rather than roles one by one.
![Members](img/showcase/members.webp) Who belongs to a tenant, and as what.
![Authorities](img/showcase/auth-providers.webp) OpenID Connect, LDAP, Active Directory, GitHub. They authenticate; roles come from Meerkat, or in Enterprise from group rules.
![API tokens](img/showcase/access-tokens.webp) Tokens for the console or for the applications, read-only or full, and a secret shown exactly once.
:::

Read more: [Authenticating and authorising](/docs/access/overview).

## Each administrator, their own console

The same console, cut to what each one administers: the routing plane for the
infrastructure administrator, the people and their roles for the application
administrator, one tenant for its administrator, and nothing for everyone else.
What each one may do is on [Infrastructure administrator](/docs/access/infra-admin),
[Application administrator](/docs/access/app-admin) and
[Tenant administrator](/docs/access/tenant-admin).

::: gallery
![The infrastructure administrator's console](img/showcase/admin-infra.webp) The infrastructure administrator: routes, certificates, authorities and the mail relay. No account, no role, no tenant.
![The application administrator's console](img/showcase/admin-app.webp) The application administrator: the accounts, the roles, the settings and the pages the gateway serves. Not one route.
![A tenant administrator's console](img/showcase/admin-tenant.webp) A tenant's administrator: its members, its groups and its settings, and no other tenant.
![The console of an account that administers nothing](img/showcase/admin-none.webp) Everyone else: the license screen and their own account, nothing to administer.
:::

## On phones and tablets

The Meerkat Companion app, from Softwarity, opens your applications on a phone
or a tablet, with their notifications, for a gateway in the Enterprise edition.
Nothing to publish on your side: the gateway gives each paired device its menu.

::: gallery
![The mobile app's phone menu](img/showcase/mobile-phone.webp) The phone menu: the pages the app offers, each one a page of an application, beside a preview of the app as it shows them.
![The tablet menu, previewed in dark](img/showcase/mobile-tablet-dark.webp) Tablets get a richer menu of their own, or the phone's when theirs is off. The preview shows it in light and in dark.
![Pairing a phone from the profile](img/showcase/profile-mobile.webp) Each person pairs their own phone from their profile: install the app, scan the code, type the code the phone shows. A fresh proof that it is them comes first.
![The paired phones of an account](img/showcase/paired-phones.webp) An administrator sees the phones and tablets paired with an account, and removes one to sign it out.
:::

Read more: [Meerkat Companion](/product/companion).

## Looking after it

::: gallery
![Traffic](img/showcase/traffic.webp) Live traffic with nothing to install: requests per second, mean and p95 latency, refusals told apart from failures, and the routes ranked by slowest, failing or costliest.
![The audit trail](img/showcase/audit.webp) Every administrative change, with its author and a field-level diff.
![The vault](img/showcase/vault.webp) Secrets sealed at rest and plain values, both referenced by name.
![Domains & TLS](img/showcase/tls.webp) Certificates, their names and their expiry, issued or uploaded.
![Configuration](img/showcase/configuration.webp) The whole installation as one document: two of them side by side, composed value by value, exported and replayed elsewhere.
:::

Read more: [Operations](/docs/operations/overview).

## Making it yours

::: gallery
![The theme](img/showcase/built-in-pages-theme.webp) A palette built from six source colours and a contrast level, in light and in dark, applied to every page the gateway serves.
![Branding](img/showcase/built-in-pages-branding.webp) The name, the logo, the tagline and the background picture.
![The portal editor](img/showcase/portal.webp) The navigation bar, arranged: modules, submodules, icons, and a live preview (Enterprise).
![General settings](img/showcase/general.webp) What this installation is, and the policies every account lives under.
![The agent endpoint](img/showcase/mcp.webp) MCP on the control plane, so an assistant can work under the same rules.
:::

What these screens produce: [six invented brands](/docs/customise/overview), the same sign-in page dressed six ways.
