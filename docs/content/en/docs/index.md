---
title: Documentation
section: Getting started
order: 0
summary: Everything Meerkat does, how to set it up, and what each screen, predicate and filter is for.
---

# Documentation

Meerkat is an authentication proxy and API gateway: one door in front of your
internal applications, which takes care of authentication, access rules,
routing and observation, so your services do not have to.

## Where to start

- **[What Meerkat does](/docs/capabilities)** - every capability, what it takes without Meerkat, and what comes next.
- **[What Meerkat is](/product/what-is-meerkat)** - what the product does, in two minutes.
- **[Quick start](/docs/start/quick-start)** - a gateway running and a first application behind it.
- **[Your first route](/docs/start/first-route)** - one of your own services behind the gateway, with an access rule, checked before your users see it.
- **[Install](/docs/start/install)** - the images, building it yourself, and every setting it reads at startup.
- **[Concepts](/docs/concepts/architecture)** - the three planes, routes, identity, access.

## Who administers what

Three administrators share the console, each on a part of it, and each sees only that part:

- **[Infrastructure administrator](/docs/access/infra-admin)** - the routing plane: routes, certificates, authorities, the mail relay.
- **[Application administrator](/docs/access/app-admin)** - the people: accounts, roles, settings, the pages the gateway serves.
- **[Tenant administrator](/docs/access/tenant-admin)** - one tenant: its members, its groups, its settings.

[Administration capabilities](/docs/access/capabilities) says how they are given, and the
[gallery](/showcase/index) shows each one's console.

## Reference

- **[Predicates](/docs/predicates/overview)** - the eleven ways a route decides a request is for it.
- **[Filters](/docs/filters/overview)** - the thirty-four ways it transforms one.
- **[The console](/docs/console/overview)** - every screen, and what it is for.

## Looking after it

- **[Operations](/docs/operations/overview)** - traffic, audit, backups, upgrades.
- **[Deploying](/docs/deploy/one-gateway)** - Docker, Helm, and what each variable decides.
- **[Kubernetes cluster](/docs/deploy/kubernetes)** - several instances of the gateway behind one entry point.

> [!TIP]
> The search in the top bar looks through every page, in the language you are
> reading. Press / to open it.
