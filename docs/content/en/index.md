---
title: Authentication proxy and API gateway for internal applications
summary: Meerkat puts sign-in, access control, tenants, routing, quotas and audit in front of your internal applications, in place of an authentication proxy, an identity server and an API gateway. One binary, no dependency.
layout: wide
---

::: hero
# The sentinel at your application's door

Meerkat is an **authentication proxy and API gateway** that puts access
control in front of the internal applications your teams build. It replaces
the oauth2-proxy, Keycloak and Kong usually assembled around them: sign-in,
access rules, tenants, routing, quotas, audit. One image, zero
dependency.

- [Get started](/docs/start/quick-start)
- [See it](/showcase/index)
- [What it does](/product/features)

::: figure meerkat
:::
:::

::: stats
### 1 image
to deploy
### 70 MB
on disk
### {{memory.idle}} MB
in memory, at rest
### 0
dependencies
:::

And it is fast: measured next to Kong, APISIX and Traefik, each on the same
CPU, with [the figures](/product/performance) kept current by the CI.

::: lead
Your services receive requests that are already authenticated, carrying a
signed token with an identity, roles and a tenant. They stop shipping a
login page, a role model and a user table, and go back to being the thing you
actually sell.

Weighing it against what you would otherwise assemble?
[The case for Meerkat](/product/the-case) does the arithmetic: eight products
or one, thirty-eight pods or one, and what the same foundation costs in
licences and in engineering days.
:::

![Users reach the services through Meerkat, which signs them in, routes their requests and records what happened](img/readme/app-gateway.gif)

::: cards
### Every page of the account journey

Sign-in, sign-up, forgotten password, two-factor, passkeys, the account's own
pages, the choice of a tenant, refusals that say why: some forty pages an API
gateway does not serve, served here in 22 languages and in your colours. An
application behind Meerkat writes [none of them](/docs/customise/built-in-pages).

### One door, not a stack

Install the gateway, then Prometheus, then Grafana, then write YAML for
everything: that is the pattern Meerkat exists to break. Traffic figures, audit
trail, quota rules and service health are screens in the console, and the whole
gateway is one binary with embedded storage.

### Identity is part of the product

Accounts, roles, groups, tenants and the sign-in pages are in the
gateway, not beside it. Your corporate directory - OpenID Connect, GitHub, and
with Enterprise SAML, LDAP or Active Directory - signs people in, and in
Enterprise its groups can grant roles.

### The single sign-on of your other tools

A broker's console, a database UI, a dashboard: any application that speaks
OpenID Connect signs its people in through the gateway, which becomes their
OpenID provider - no Keycloak beside it. The route decides who gets in and the
roles the tokens carry, and a sign-in can be tried for anyone before they try it.
[How it works (Enterprise)](/docs/auth/oidc-provider).

### Strong sign-in, built in

Passkeys as a first factor, an authenticator app that remembers a browser you
trust, a sign-in approved on the phone, and a password policy that is a setting
rather than a rewrite.
[How someone signs in](/docs/auth/overview).

### It completes your pages

The account button and its application menu, light and dark mode and the per-role
CSS are added to the pages the gateway serves - and with Enterprise, a
navigation bar across your applications. Your application
gets them whatever it is written in, and it ships no library for it.

### Edited hot, never restarted

Eleven predicates decide that a request is for a route, thirty-four filters
transform it, and a change applies on the next request. There is no
configuration file to redeploy. [Routes](/docs/concepts/routes).

### Your applications, on their phones

Your users find your applications in Meerkat Companion, the app Softwarity
publishes on the App Store and Google Play, signed in, with the notifications
your services send. Nothing to publish on your side.
[Meerkat Companion](/product/companion) (Enterprise; approving a sign-in on the
phone is in every edition).

### Driven by an agent

The control plane exposes an MCP endpoint. An assistant reads the installation
and changes it under exactly the rules a human gets - read-only stays
read-only. And it drives your own APIs: it reads a route's OpenAPI, then calls
the service through the gateway, as any role, to do the job or prove a rule.
[The agent endpoint](/docs/agent/overview).
:::

## What it looks like

::: gallery
![The routes screen](img/console/routes-list.webp) Every route, what it matches and where it goes.
![The theme editor](img/console/built-in-pages-theme.webp) The sign-in pages wear your colours, in light and in dark.
![Traffic](img/console/traffic.webp) What went through, without a metrics stack.
![Endpoint security](img/console/endpoint-security.webp) A rule per API operation, read from the service's own OpenAPI description.
:::

[Open the gallery](/showcase/index)

## Try it

The community edition, free and fit for production:

```bash
docker run --name meerkat -p 8080:8080 -p 9090:9090 -v meerkat-data:/data \
  -e MEERKAT_ADMIN_PASSWORD=choose-one softwarity/meerkat-ce
```

Everything Meerkat does, as an evaluation until a license is added:

```bash
docker run --name meerkat -p 8080:8080 -p 9090:9090 -v meerkat-data:/data \
  -e MEERKAT_ADMIN_PASSWORD=choose-one softwarity/meerkat
```

8080 is what your users reach, 9090 is the admin console. The `meerkat-data`
volume holds everything the gateway knows - routes, accounts, the vault, the
certificates - so it survives the container. Then open
**http://localhost:9090** and sign in as `admin` with the password you chose.

The evaluation carries a notice on its pages; a Team or Enterprise license
removes it, with no restart. From there,
[Quick start](/docs/start/quick-start) puts one of your own services behind it
in about five minutes.

::: cta
### Free, and not a trial

The community edition is the whole gateway for one tenant on one
instance - in production, in a company, commercially, at no cost. It is
source-available under the Functional Source License: read the code, change it, ship it inside your own product; two years after each release,
that version becomes plain Apache 2.0.

Enterprise is what you need once the installation grows: several
tenants, SAML, LDAP and Active Directory, the OpenID provider of your
other tools, several instances of the gateway behind one entry point. Never
a security primitive - TLS, two-factor, passkeys, the vault and the audit trail
are free and stay free. Team is Enterprise for one tenant on one instance, and
the evaluation edition is Enterprise with a notice on it, free, to try all of
it first.

[plug](https://softwarity.github.io/plug/), Softwarity's developer tunnel, is
published on its own and runs beside any edition; the Enterprise image carries
its agent, so the gateway knows who is plugged in.

[Compare the editions](/product/editions) . [Pricing](/pricing/index)
:::
