---
title: One gateway
section: Deploying
order: 234
summary: Docker Compose and Helm for a single gateway on its own volume, and what each environment variable decides.
---

# One gateway

One binary, three ports. **8080 is the application plane** - what your users
reach. **9090 is the control plane** - the admin console. **7070 is the
internal plane** - what your services call: the JWKS, the scheduler's API.
Only the first one belongs on the internet, and they are three Services in the
chart for exactly that reason: an Ingress in front of your applications must
not be able to reach the console by accident, and publishing the console must
not publish what the backends call. The internal plane is published nowhere:
the services on the same network reach it by name.

Everything the gateway knows - routes, accounts, the sealed vault, the
certificates - lives in one directory. Give it a volume and you have made the
gateway restartable; back that volume up and you have backed up the gateway.

## Docker Compose

The community image, in full:

```yaml
services:
  meerkat:
    image: docker.io/softwarity/meerkat-ce:latest
    ports:
      - "8080:8080"   # application plane
      - "9090:9090"   # control plane - keep this one internal
    environment:
      # Read ONCE, on the first start, to create the admin account.
      MEERKAT_ADMIN_PASSWORD: your-first-password
      # The runtime, through the read-only proxy below.
      DOCKER_HOST: tcp://docker-proxy:2375
    networks: [default, runtime]
    volumes:
      - meerkat-data:/data
    restart: unless-stopped

  # The Docker socket behind a filter that refuses every write.
  docker-proxy:
    image: tecnativa/docker-socket-proxy:v0.4.1
    environment:
      { SERVICES: 1, TASKS: 1, CONTAINERS: 1, NETWORKS: 1, IMAGES: 1, NODES: 1, EVENTS: 1, INFO: 1 }
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
    networks: [runtime]
    restart: unless-stopped

networks:
  runtime:
    internal: true

volumes:
  meerkat-data:
```

The proxy is what lets the gateway read the runtime without being able to act on
it: the route editor offers the containers it finds, and the Routes list shows
whether each target runs and on which image, as Docker's events say (see
[Upstream health](/docs/operations/upstream-health)). Mounting the socket in the
gateway itself would hand whoever controls the gateway the whole host. Leave the
proxy out and the gateway runs as before, without either.

> [!NOTE] Keep the client's address
> Deployed on **Swarm** (`docker stack deploy`), a port published the short way
> goes through the routing mesh, which rewrites the connection's source: the
> gateway sees an address of the mesh instead of the caller's, and its
> per-address bounds, access log and sign-in counters read the wrong one.
> Publish the ports in **`mode: host`** instead, in the long syntax
> (`target: 8080`, `published: 8080`, `mode: host`): the client's address
> survives. The price is that a node answers only while a gateway task runs on
> it. With `docker compose up` on one host there is no mesh, and the address
> already reaches the gateway.

## Opening the developer tunnel

The tunnel plugs a developer's machine into your stack: a service they run on
their laptop answers, for them, under its cluster name, and everything else
goes on talking to it as if it were still deployed. It is
[plug](https://github.com/softwarity/plug) compiled into the gateway - the
community image runs plug beside the gateway instead, which is plug's own
default and needs nothing from Meerkat. What the whole thing is for is on the
[Dev mode](/product/dev-mode) page.

Deploying it opens nothing yet. The tunnel also has a switch of its own in the
console, **Infra, Plug**, which ships off; that page
records the address developers use and hands them the commands to install plug
on macOS, Linux and Windows. See [Plug](/docs/operations/plug).

The Enterprise file is the one above plus three things: the image a license
turns into Team or Enterprise, a port, and the socket that lets the agent give
a name to a machine. The image is public; the license is what a commercial
agreement brings - see [the editions](/product/editions).

```yaml
services:
  meerkat:
    image: docker.io/softwarity/meerkat:latest
    ports:
      - "8080:8080"
      - "9090:9090"
      - "22222:22222"   # the developer tunnel
    environment:
      MEERKAT_ADMIN_PASSWORD: your-first-password
    volumes:
      - meerkat-data:/data
      - /var/run/docker.sock:/var/run/docker.sock
```

> [!WARNING]
> The socket is a real grant. Whoever can act as this container can act on this
> Docker daemon. Mount it on the clusters your developers already trust, and
> nowhere else. Without it the gateway runs exactly as before: the tunnel
> writes one line saying which resource it lacks, and serves as usual.

### Before the license

Without a license, the same file is the **evaluation**: everything Enterprise
does, with an evaluation notice on its pages and in its console - not licensed
for production. Nothing to change to try it. A license pasted in the console
(**Meerkat > License**), or mounted with `MEERKAT_LICENSE_FILE`, makes it Team
or Enterprise with no restart.

The published [docker-compose.ee.yml](/deploy/docker-compose.ee.yml) takes its
image from `MEERKAT_IMAGE`, to pin a release:

```bash
MEERKAT_IMAGE=docker.io/softwarity/meerkat:1.23.0 docker compose -f docker-compose.ee.yml up -d
```

## Kubernetes, with Helm

One gateway on its own volume - the shape below. Several instances of the gateway serving
one installation are a different set of objects (no volume, a shared database, three
replicas), and it has its own page:
[Kubernetes cluster](/docs/deploy/kubernetes), with the manifests and with the
part nobody writes down - how not to turn the entry point into a single point
of failure.

```bash
helm repo add meerkat https://meerkat.softwarity.dev/deploy

# Community:
helm install meerkat meerkat/meerkat \
  --set image.repository=docker.io/softwarity/meerkat-ce \
  --set admin.password='your-first-password'

# Team or Enterprise, with the tunnel open (`plug.enabled` is already true),
# from the license in a Secret:
kubectl create secret generic meerkat-license --from-file=license=<the file Softwarity sent>
helm install meerkat meerkat/meerkat \
  --set license.existingSecret=meerkat-license \
  --set admin.password='your-first-password'

# Evaluation: the same, without a license. Everything Enterprise does, not for production.
helm install meerkat meerkat/meerkat \
  -f https://meerkat.softwarity.dev/deploy/values-eval-one-node.yaml \
  --set admin.password='your-first-password'
```

What the chart grants this gateway's ServiceAccount, **in its own namespace
only**, is what the agent needs and nothing more:

| on | for |
|---|---|
| `services`, `endpoints` | point a cluster name at a developer's machine, and put it back |
| `endpointslices` (list, deletecollection) | drop the slice Kubernetes keeps for the deployed pod behind a Service with a named port - without it one request in two still reaches that pod |
| `deployments` (get, patch) | its own restart, and the sweep that restores a parked Service |
| `pods` (get, create, delete) | inherit the replaced service's environment, and run - for the length of a session - the pod that serves its volumes to the developer's machine |
| `pods/exec` | read that environment inside the parked pod, the way mirrord does |
| `persistentvolumeclaims` (get) | refuse a `ReadWriteOncePod` volume with a reason, rather than with a pod that never starts |

`pods/exec` is the widest of the seven: in this namespace it amounts to running
code in the pods, and reading an environment a pod has **already resolved** is
reading the secrets it resolved. It is also why the agent never asks for
`get secrets`. It sees no other namespace, and the list is plug's own
(`deploy/plug-k8s.yaml` in that repository): a right the agent grew since would
be discovered at the moment somebody uses the feature, which is the worst place
to find out.

The grant **follows the tunnel** rather than a switch of its own. The tunnel
can open - it does once it is switched on under **Infra, Plug**, with developer
mode on - so the deployment grants what it may be asked to use,
which is why `plug.enabled` defaults to **true**: the other way round - the
tunnel open, the rights missing - is the one combination that cannot work, with
an agent saying every minute that it cannot do its job. `plug.enabled: false` still refuses the grant outright, for an
installation that wants the developer surface without the tunnel.

On OpenShift or OKD the chart installs as it is, under the default SCC - see [OpenShift and OKD](/docs/deploy/kubernetes#openshift-and-okd) before overriding its security context.

## Behind a proxy or a load balancer

Most gateways are not reached directly: an Ingress controller, nginx, Traefik, a
cloud load balancer or a CDN stands in front. Then the connection the gateway
accepts comes from that proxy, and who the caller really is travels in two
headers the proxy writes: `X-Forwarded-For` (the caller's address) and
`X-Forwarded-Proto` (whether the browser used https).

Those are headers, and anybody can write a header. So the gateway believes them
**only from a proxy it trusts**, and that decides a lot: every per-address
counter (failed sign-ins, password resets, a route's rate limit per IP), the
address the sign-in history and the audit show, whether a session cookie is
`Secure`, and whether the plain port redirects to https.

**Who is trusted is said on the console, plane by plane.** On **Infra > Domains
& TLS**, the Console and Application planes each say who serves their public
names (**HTTPS served by**) and, behind a proxy, its addresses, and that decides
whose forwarded headers the plane believes (see
[Who serves the public names](/docs/console/tls#who-serves-the-public-names)):

| What the plane says | Whose `X-Forwarded-*` it believes |
|---|---|
| nothing yet, or **Meerkat** with no name declared | the default below: loopback and private ranges |
| **Meerkat**, with public names declared | **nobody**: nothing stands in front, so a peer that writes `X-Forwarded-For` is a caller choosing its own address |
| **A proxy in front**, **Proxy addresses (optional)** left empty | the default below |
| **A proxy in front**, with **Proxy addresses** named | those addresses only - CIDR ranges or single addresses |

The internal plane, which no browser reaches, keeps the default. A name a proxy
in front serves is also known to be https without any header: the request for it
reached the browser over HTTPS on the operator's word.

**What it deduces by default.** Where nothing else was said, the gateway looks at
the address of the connection's other end - the TCP peer:

- a **loopback or private** peer (`127.0.0.0/8`, `::1`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7`) is a proxy: its headers are believed. That is the Ingress in a Kubernetes cluster, the Docker bridge, a compose network, nginx on the same host;
- any **other** peer is a stranger: its `X-Forwarded-*` headers are ignored, and its own address is the caller's.

Behind several proxies, `X-Forwarded-For` is read from the right: each trusted
hop is skipped, and the first address that is not one of them is the caller.
Whatever the caller wrote further left is never read. The carrier-grade NAT
range (`100.64.0.0/10`) is not trusted - it is where subscribers' devices live,
a Tailscale network for one, not proxies - nor is link-local.

**What the service behind receives** is what the gateway believes, never more:
`X-Forwarded-Proto` is `https` when the gateway's own door was TLS, the request
named a public name a proxy in front serves, or a trusted proxy said the browser's
was - so a service behind an Ingress that terminates TLS
builds `https://` links; `X-Forwarded-For` is the trusted chain with the proxy's
address added, or, from a stranger, its address alone; `X-Forwarded-Host` is the
host the gateway was reached by; and `Forwarded` (RFC 7239) says the same three
things in one element, `for=<caller>;host=<host>;proto=<scheme>`.

**When to name the proxy's addresses.** When whatever stands in front reaches
the gateway from **public** addresses: a CDN, or a cloud load balancer that does
not come through a private network (Google Cloud's reach the backends from
`130.211.0.0/22` and `35.191.0.0/16`, for example). On the plane it fronts, name
its ranges in **Proxy addresses (optional)**, as published by the provider. The list **replaces** the private ranges
rather than adding to them: name the private proxy too if there is one between
the load balancer and the gateway. A value that is not an address or a range is
refused when saved, with an example of what is.

**A gateway reached directly**, from the internet or from people on a LAN with
private addresses, says so: **Meerkat** with its public names declared. Then
nobody is believed, and every address is the TCP peer - the default would trust
each person on the LAN as a proxy.

`MEERKAT_TRUSTED_PROXIES` and the chart's `trustedProxies` are gone. A gateway
that still finds the variable set ignores it and logs a warning saying where it
went; the chart refuses to render while `trustedProxies` is set, with the same
pointer to the screen.

**What goes wrong when it is wrong.**

- **Too narrow** (the load balancer is not trusted): every caller is counted as the load balancer. One person's failed sign-ins throttle everybody, the history and the audit show the balancer's address for everyone, and behind a TLS-terminating balancer the gateway believes the browser is on plain http - cookies lose `Secure` and the redirect to https loops.
- **Too wide** (a caller's address is trusted): that caller can name any address they like in `X-Forwarded-For`, mint a fresh budget per request and walk through every counter, and write the address the audit records.

The audit never shows only what a header claimed: when the address came from a
proxy, the line keeps both - `203.0.113.5 via 10.42.0.15`.

## The developer surface in production

The tooling, the API docs, the UI test mode and the tunnel follow the `dev`
capability of each account - root always has it - and the tunnel its own switch
in **Infra, Plug**, on a production gateway as anywhere else. To close it on a
production gateway, **Remove developer mode** on **Application, Users** takes the
capability from every account but root's in one act. Nothing in the environment
overrules this. `MEERKAT_PRODUCTION`, which used to, is no longer read: set, it
only logs a warning.

Keep in mind that the accounts are stored: a restored backup or a database copied
from staging carries their capabilities along.

## What each variable does

| Variable | Default | What it decides |
| --- | --- | --- |
| `MEERKAT_ADMIN_PASSWORD` | - | The first admin account, on the FIRST start only. Never read again. |
| `MEERKAT_DATA` | `data` | Where the gateway keeps everything it knows. |
| `MEERKAT_ADDR` / `MEERKAT_ADMIN_ADDR` | `:8080` / `:9090` | The application and control planes. A plain port switched off on **Infra > Domains & TLS**, the internal one included, keeps listening, on `127.0.0.1` only - see [Switching the plain port off](/docs/operations/tls#switching-the-plain-port-off). |
| `MEERKAT_INTERNAL_ADDR` / `MEERKAT_INTERNAL_TLS_ADDR` | `:7070` / `:7443` | The internal plane: the JWKS and the scheduler's API, for the services behind the gateway. Never published; its HTTPS door opens when a certificate is placed on it. |
| `MEERKAT_TLS_ADDR` / `MEERKAT_ADMIN_TLS_ADDR` | `:8443` / `:9443` | The HTTPS doors, opened when a certificate exists for a name. Having one IS the activation - there is no switch that could say "on" while nothing is served. |
| `MEERKAT_DATABASE_URL` | - | An external PostgreSQL instead of the embedded store. Enterprise, and the prerequisite of a [cluster](/docs/deploy/kubernetes). |
| `MEERKAT_VAULT_KEY` | a file under the data directory | The vault master key. It has to be supplied, and identical, on every node of a cluster. |
| `MEERKAT_PLUG_ADDR` | `:22222` | Moves the developer tunnel's port. It does not turn it off: the **Infra, Plug** switch does, and so does closing the developer surface. |
| `MEERKAT_PRODUCTION` | - | No longer read: set, it only logs a warning. The developer surface is switched in the console - see [The developer surface in production](#the-developer-surface-in-production). |
| `MEERKAT_TRUSTED_PROXIES` | - | No longer read: set, it only logs a warning. Whose `X-Forwarded-For` and `X-Forwarded-Proto` are believed is said plane by plane on **Infra > Domains & TLS** - see [Behind a proxy or a load balancer](#behind-a-proxy-or-a-load-balancer). |
| `MEERKAT_TENANCY` | `single` | One implicit tenant, or several (Enterprise). Chosen once, at the first start; the console owns it afterwards. |
