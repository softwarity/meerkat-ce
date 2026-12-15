---
title: Dev mode
section: The product
order: 7
summary: A developer's workstation joins the cluster and stands in for a deployed service, and everyone looking at the application is told which one, and by whom.
---

# Dev mode

Every team knows the problem: the cluster holds all the services **and all the
data**, and rebuilding that on a laptop is hard, sometimes forbidden. Meerkat
does not copy the environment. It lets a developer run **one service on their
own machine, in place of the deployed one**, for as long as they work on it -
everything else stays as it is. The tunnel behind it is
[plug](https://github.com/softwarity/plug).

> [!NOTE] **Enterprise edition.**
> plug itself is free, and runs beside any stack. What this page describes -
> plug integrated into Meerkat, with a key per developer, the substitution
> named and announced to everyone - is Enterprise. The developers' Swagger,
> further down, is in every edition.

## How it works

Five steps: the first by the administrators, the others once per developer
machine, the last to check it works.

### 1. Turn it on

Two switches, held by two administrators:

1. An infrastructure admin opens **Infra, Plug** (`/infra/plug`), turns on
   **Open the developer tunnel**, and under **The address developers use**
   types the published **Host** and **Port** the developers' machines reach,
   then **Save**. The page says what the tunnel is doing: listening, or closed
   and why.
2. An application admin opens **Application, Users** (`/application/users`)
   and clicks the **dev** badge on each developer's row. The badge lights up:
   the account now has the developer tools.

![Infra, Plug: the developer tunnel switch, the published host and port, and who holds the developer capability](img/console/plug.webp)

![Application, Users: each account with its capability badges, the dev badge lit for the developer](img/console/users.webp)

### 2. Install plug on the developer's machine

It installs from the gateway itself, in one command (macOS and Linux; Windows,
from Git Bash, has its own):

```sh
ssh -p 22222 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null get@<gateway-host> install | sh
```

The **On a developer's machine** button of Infra, Plug gives these steps with
this gateway's address already in them:

![Infra, Plug, On a developer's machine: the profile name, then the commands to install plug, make the key pair and plug a service in, all carrying the address recorded for the tunnel](img/console/dev-plug-machine.webp)

### 3. Register the machine's key

plug makes a key pair for this gateway, and the developer deposits its public
half on their profile (user menu, Developer, plug key):

```sh
plug keygen -p <gateway-host>
plug pubkey -p <gateway-host>
```

![A developer's plug key page: one workstation key deposited, shown by its fingerprint and its comment, beside the commands that install plug from this gateway and make the key pair](img/console/dev-key.webp)

### 4. Plug a process in

The developer starts their service through plug, in place of the deployed one:

```bash
plug -p <gateway-host> -s user-mng-service:8080:3000 npm run start
```

- `-p <gateway-host>` names the **profile**: the installer created one named
  after the gateway's host, and `plug rn <gateway-host> my-cluster` renames it.
- `-s user-mng-service:8080:3000` reads **service name : port the cluster
  calls : port on your machine**. The cluster calls `user-mng-service:8080`,
  and plug forwards it to your local `3000`.
- What follows is the command that runs your service, unchanged.

What happens then:

- **The workstation reaches the cluster**: the local service calls the other
  services by their names, as if it ran inside the cluster.
- **The cluster reaches the workstation**: `-s` declares a **substitution**.
  Traffic meant for `user-mng-service` now goes to the developer's machine,
  and every route that uses that service follows on its own.
- **It lasts as long as the session**: stop the process and the deployed
  service is back. A gateway restart ends it too.

### 5. Check that it works

Open the application in a browser and sign in. Before the application, a page
names what is substituted and by whom: your name, with `user-mng-service`. Click
**Continue**: the strip at the bottom of every page says it again. A call that
reaches your machine shows in your local service's own log.

![The page met at sign-in while services are substituted: each developer by name, with the services their machine is serving, then Continue](img/console/dev-plugged.webp)

![An application page with the strip opened at the bottom: served from a developer's machine, alice for orders-api and orders-ui, bruno for billing-ui](img/console/dev-strip.webp)

Every system, the Windows installer and the details of each step:
[Plug](/docs/operations/plug).

## Taking an access back

The key lives on the developer's account, and the gateway checks it at every
connection. Remove the key, or the developer capability, and the tunnel closes within
seconds: no certificate or token was issued that could outlive it, so there is
nothing to expire and nothing to revoke elsewhere. The profile page shows the
key's fingerprint exactly as OpenSSH prints it.

## Everybody sees who is serving what

A substitution changes what the application in front of you *is*. So everyone
using it is told, by name: "checkout, by Alice" rather than "checkout, by
somebody".

- **At sign-in**, a page names what is substituted and by whom, before handing
  the application over. It comes last, once the tenant is chosen, and names
  only the services behind a route that sign-in may open: somebody the
  substitution cannot reach is not stopped for it.
- **While you work**, a small strip says it again on every page, and updates
  live as substitutions start and stop.

Both are shown above, under [Check that it works](#5-check-that-it-works).

> [!NOTE]
> That naming is what the integration brings: each developer has their own key,
> so each connection says who. With Community, plug runs on its own beside the
> gateway, with one shared key: a connection then proves the caller *has* plug,
> not who they are, and Meerkat knows nothing of the substitution. See
> [One gateway](/docs/deploy/one-gateway) for the compose file and the Helm
> values that open the integrated tunnel.

## The developers' Swagger, served by the gateway

The gateway sees every API of the installation, and knows the OpenAPI
description each route declares. So Meerkat turns them into one page, at
`/meerkat/apidocs`, open to developers and to nobody else - in every edition.

It is not just one more Swagger UI next to a service:

- **Every API in one place**, disabled routes included: a developer sees what
  exists and what is being built.
- **Nothing to install, nothing from a CDN.** Swagger UI is inside the gateway,
  so an installation without internet has the same page, and no request leaves
  for a third party.
- **The calls go through the gateway**, with its authentication, access rules
  and rewrites. What the page shows is what the service answers in production,
  not what it would answer if called directly.
- **And above all, you choose who is calling.** *Try it out* can act as a given
  **user**, as **groups** or as **roles**, and shows the identity that results.
  That is the question a developer really asks of a protected API: "what does
  it answer someone who only has this role?". Without it, you need one test
  account per case, and people end up testing with their own.

![The developers' Swagger at /meerkat/apidocs: the Orders API, an operation open in Try it out, and the bar above it calling as alice with one role, BILLING_ADMIN, ticked in By roles](img/console/dev-apidocs.webp)

### The gateway's own APIs

Beside the routes, the same page lists what the gateway itself offers the
services behind it: **scheduled calls**, **users and tenants**, and in the
Enterprise edition **notifications** and **mail**. They are the APIs a service
calls from inside the cluster, on the internal plane, and they are not routes:
nothing of them shows in endpoint security, rate limits or the endpoint audit.

A browser does not reach the internal plane, so *Try it out* goes through the
page, which hands the call to the internal plane under your name. It needs no
token: trying is what the developer capability is for. It is a real call: a
mail is sent, a schedule is created. An API an administrator has switched off
answers that it is off. Your service presents the credential the administrator
chose for that API; the page does not.

A message with files is sent as `multipart/form-data`, and the page then shows
a file picker.

![The developer docs on the Notifications API: its lead, the two addresses, and the operations a service calls to publish, find, replace and withdraw](img/console/notifications-api.webp)

The bar's **Back** returns to the page the docs were opened from, and
**Applications** lists the applications your session may open.

The console has its own reference for Meerkat's administration API, the one
the console and the [AI agent](/docs/agent/overview) use: **Meerkat, API
reference** (`/system/api`).

![Meerkat, API reference in the console: the administration API, operation by operation](img/console/api-reference.webp)

## Who is plugged in, and the trail

Application, Plug lists who is plugged into the cluster now, run by run, with what
each serves, and ends a session in one click: the developer's command stops,
and the service set aside comes back at once. The
[audit trail](/docs/operations/audit) keeps each run's opening and end and each
name served. What the plugged process reads from the workload it stands in for
(its variables, secrets and volumes) is not an event of its own: it is that
service's normal environment. See [Plug](/docs/operations/plug).
