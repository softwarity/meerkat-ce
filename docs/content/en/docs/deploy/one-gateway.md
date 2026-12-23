---
title: One gateway
section: Deploying
order: 234
summary: Docker Compose and Helm for a single gateway on its own volume, and what each environment variable decides.
---

# One gateway

One binary, three ports, and each port is a **plane**: a separate door, with its own audience.
Only the first one belongs on the internet.

| Port | Plane | Who reaches it | Publish it? |
|---|---|---|---|
| `8080` | **data plane**, shown as **Application** on Infra, Domains & TLS | your users: the applications, the sign-in pages | yes, behind your public name |
| `9090` | **control plane**, shown as **Console** | the operators: the admin console, the admin API, the MCP endpoint | no: keep it internal |
| `7070` | **internal plane**, shown as **Internal** | your services: the JWKS, the scheduler's API | never: services on the same network reach it by name |
| `22222` | the developer tunnel (Enterprise) | your developers' machines, over SSH | only where your developers reach it |

They are three Services in the chart for exactly that reason: an Ingress in front of your
applications must not be able to reach the console by accident, and publishing the console must
not publish what the backends call.

Everything the gateway knows - routes, accounts, the sealed vault, the
certificates - lives in one directory. Give it a volume and you have made the
gateway restartable; back that volume up and you have backed up the gateway.

## Docker Compose

::: steps
### Download the file

```bash
curl -fsSLO https://meerkat.softwarity.dev/deploy/docker-compose.yml
```

### Start it with a first password

The password is read once, on the first start, to create the account called `admin`. The file
refuses to start without it.

```bash
MEERKAT_ADMIN_PASSWORD='choose-one' docker compose up -d
```

### Check the gateway answers

```bash
curl -s http://localhost:8080/readyz
```

The answer is `{"status":"UP","version":"..."}`. A `503` names what is not ready yet.

### Sign in to the console

Open **http://localhost:9090** and sign in as `admin` with the password you chose.

### Change that password

The variable stays in your shell history and in the container's environment. Open
**http://localhost:8080/profile/password**, signed in as `admin`, and set a new one.

### Put your first route behind it

Follow [Your first route](/docs/start/first-route).
:::

The community file, in full:

```yaml
services:
  meerkat:
    image: docker.io/softwarity/meerkat-ce:latest
    ports:
      - "8080:8080"   # data plane
      - "9090:9090"   # control plane - keep this one internal
    environment:
      # Read ONCE, on the first start, to create the admin account.
      MEERKAT_ADMIN_PASSWORD: ${MEERKAT_ADMIN_PASSWORD:?set a password for the first admin}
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

> [!NOTE] **Keep the client's address.**
> With `docker compose up` on one host there is nothing to do: the caller's address reaches the
> gateway. On **Swarm** (`docker stack deploy`), a port published the short way goes through
> the routing mesh, which rewrites the connection's source, and the per-address limits, the
> access log and the sign-in counters read the wrong address. The fix is on
> [Which shape to deploy](/docs/deploy/shapes#on-docker-swarm).

## Opening the developer tunnel

The tunnel plugs a developer's machine into your stack: a service they run on
their laptop answers, for them, under its cluster name, and everything else
goes on talking to it as if it were still deployed. It is
[plug](https://github.com/softwarity/plug) compiled into the gateway - the
community image runs plug beside the gateway instead, which is plug's own
default and needs nothing from Meerkat. What the whole thing is for is on the
[Dev mode](/product/dev-mode) page.

Deploying it opens nothing yet. Five steps, in this order:

1. Run the **Enterprise image** with port **22222** published. The file below does it.
2. Give the gateway the runtime: the Docker socket mounted (Docker), or `plug.enabled: true`
   (Helm, the default).
3. In the console, open **Infra, Plug**, turn on **Open the developer tunnel**, and fill in
   **The address developers use**: the host and port their machines reach.
4. Give the `dev` capability to each developer: **Application, Users**, the `dev` badge in the
   **Capabilities** column. Root always has it.
5. Each developer deposits their SSH public key on their own profile, at `/profile/dev/key` on
   the data plane.

The tunnel's switch ships off. Once it is on, the screen says what the tunnel is doing:
**Listening on port 22222 in the container** when it works, or which condition is missing.
See [Plug](/docs/operations/plug) for the commands developers run.

![Infra, Plug: the tunnel switch, the address developers use, and who holds the developer capability](img/console/plug.webp)

The Enterprise file differs from the community one in more than its image. It publishes port
`22222`, mounts the Docker socket **directly into the gateway and writable**, and has **no
`docker-proxy` service and no `runtime` network**: the tunnel needs to act on the runtime, not
only read it, so the gateway talks to the socket itself. The image is public; the license is
what a commercial agreement brings - see [the editions](/product/editions).

```yaml
services:
  meerkat:
    image: ${MEERKAT_IMAGE:-docker.io/softwarity/meerkat:latest}
    ports:
      - "8080:8080"
      - "9090:9090"
      - "22222:22222"   # the developer tunnel
    environment:
      MEERKAT_ADMIN_PASSWORD: ${MEERKAT_ADMIN_PASSWORD:?set a password for the first admin}
    volumes:
      - meerkat-data:/data
      - /var/run/docker.sock:/var/run/docker.sock
    restart: unless-stopped

volumes:
  meerkat-data:
```

> [!WARNING]
> The socket is a real grant. Whoever can act as this container can act on this
> Docker daemon. Mount it on the hosts your developers already trust, and
> nowhere else. Without it the gateway runs exactly as before: the tunnel
> writes one line saying which resource it lacks, and serves as usual.

The published [docker-compose.ee.yml](/deploy/docker-compose.ee.yml) takes its
image from `MEERKAT_IMAGE`, to pin a release:

```bash
MEERKAT_IMAGE=docker.io/softwarity/meerkat:1.23.0 docker compose -f docker-compose.ee.yml up -d
```

### Before the license

Without a license, the same file is the **evaluation**: everything Enterprise
does, with an evaluation notice on its pages and in its console - not licensed
for production. Nothing to change to try it.

To install the license Softwarity sent, either:

- **in the console**: open **Meerkat, License**, click **Change license**, paste the file, drop
  it or **Choose a file**, then **Save**. It is checked before it is saved;
- **from a file**: mount it and point `MEERKAT_LICENSE_FILE` at it (example below). With Helm,
  create a Secret and pass `license.existingSecret`, as on
  [Which shape to deploy](/docs/deploy/shapes#one-gateway-enterprise). A mounted license is the
  only one the console shows, and it takes no other.

Either way the gateway becomes Team or Enterprise with no restart, and the License screen shows
the edition, who the license was issued to and what it covers.

```yaml
services:
  meerkat:
    environment:
      MEERKAT_LICENSE_FILE: /run/secrets/meerkat-license
    volumes:
      - ./meerkat-license.txt:/run/secrets/meerkat-license:ro
```

![Meerkat, License: the edition, the licensee and what the license covers](img/console/license.webp)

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

The chart names its objects after the release: with the release `meerkat`, the Services are
`meerkat-meerkat` (data plane), `meerkat-meerkat-admin` (console) and `meerkat-meerkat-internal`.
The console is not published, so reach it through a tunnel, then open **http://localhost:9090**
and sign in as `admin`:

```bash
kubectl port-forward svc/meerkat-meerkat-admin 9090:9090
```

`helm install` prints the same command with your release and namespace. A tunnel binds to one
pod, so a rollout ends it: run it again.

What the chart grants this gateway's ServiceAccount for the developer tunnel, **in its own
namespace only**, is what the agent needs and nothing more:

| On | Verbs | For |
|---|---|---|
| `services` | get, list, create, update, patch, delete | point a cluster name at a developer's machine, and put it back |
| `endpoints` | get, create, update, delete | the address behind that name |
| `endpointslices` | list, deletecollection | drop the slice Kubernetes keeps for the deployed pod behind a Service with a named port - without it one request in two still reaches that pod |
| `deployments`, `statefulsets` | get, list, patch | replace a workload's pods with the stand-in for a session and put them back, its own restart, and the sweep that restores a parked workload |
| `pods` | get, list, create, delete | inherit the replaced service's environment, and run - for the length of a session - the pod that serves its volumes to the developer's machine |
| `pods/exec` | get, create | read that environment inside the parked pod, the way mirrord does |
| `persistentvolumeclaims` | get | refuse a `ReadWriteOncePod` volume with a reason, rather than with a pod that never starts |

`pods/exec` is the widest of the seven: in this namespace it amounts to running
code in the pods, and reading an environment a pod has **already resolved** is
reading the secrets it resolved. It is also why the agent never asks for
`get secrets`. It sees no other namespace, and the list is plug's own
(`deploy/plug-k8s.yaml` in that repository): a right the agent grew since would
be discovered at the moment somebody uses the feature, which is the worst place
to find out.

The grant **follows the tunnel** rather than a switch of its own. The tunnel can open - it
does once **Open the developer tunnel** is on under **Infra, Plug** and an account holds the
`dev` capability - so the deployment grants what it may be asked to use, which is why
`plug.enabled` defaults to **true**: the other way round - the tunnel open, the rights
missing - is the one combination that cannot work, with an agent saying every minute that it
cannot do its job. `plug.enabled: false` still refuses the grant outright, for an installation
that wants the developer surface without the tunnel.

On OpenShift or OKD the chart installs as it is, under the default SCC - see [OpenShift and OKD](/docs/deploy/kubernetes#openshift-and-okd) before overriding its security context.

## Behind a proxy or a load balancer

Most gateways are not reached directly: an Ingress controller, nginx, Traefik, a
cloud load balancer or a CDN stands in front. The gateway then learns who the caller is from
two headers that proxy writes, `X-Forwarded-For` (the caller's address) and
`X-Forwarded-Proto` (whether the browser used https). Anybody can write a header, so the
gateway believes them **only from a proxy it trusts**. That decides every per-address counter
(failed sign-ins, password resets, a route's rate limit per address), the address the sign-in
history and the audit show, whether a session cookie is `Secure`, and whether the plain port
redirects to https.

Find your situation, then set it on **Infra, Domains & TLS**, on the tab of the plane concerned
(**Application** for your users, **Console** for the operators):

| Your situation | What to choose on Infra, Domains & TLS |
|---|---|
| Reached directly, from the internet or from people on a LAN | **HTTPS served by**: **Meerkat**, and declare the plane's **Public names**. No forwarded header is believed: every address is the connection's own |
| Behind an Ingress, nginx or a proxy that reaches the gateway from a private address | **A proxy in front**, declare the **Public names**, leave **Proxy addresses (optional)** empty |
| Behind a CDN or a cloud load balancer that reaches the gateway from public addresses | **A proxy in front**, declare the **Public names**, and enter the provider's published ranges in **Proxy addresses (optional)**, plus any private proxy between it and the gateway |

![Infra, Domains & TLS, Application tab: HTTPS served by A proxy in front, two public names, and Proxy addresses left empty](img/console/tls-proxied.webp)

What each setting makes the plane believe (see
[Who serves the public names](/docs/console/tls#who-serves-the-public-names)):

| What the plane says | Whose `X-Forwarded-*` it believes |
|---|---|
| nothing yet, or **Meerkat** with no name declared | the default: loopback and private ranges |
| **Meerkat**, with public names declared | **nobody**: nothing stands in front, so a peer that writes `X-Forwarded-For` is a caller choosing its own address |
| **A proxy in front**, **Proxy addresses (optional)** left empty | the default: loopback and private ranges |
| **A proxy in front**, with **Proxy addresses** named | those addresses only - CIDR ranges or single addresses |

The internal plane, which no browser reaches, keeps the default. A name a proxy
in front serves is also known to be https without any header: the request for it
reached the browser over HTTPS on the operator's word.

::: details How the gateway decides, what the service behind receives, and what goes wrong
**The default.** Where nothing else was said, the gateway looks at the address of the
connection's other end - the TCP peer:

- a **loopback or private** peer (`127.0.0.0/8`, `::1`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7`) is a proxy: its headers are believed. That is the Ingress in a Kubernetes cluster, the Docker bridge, a compose network, nginx on the same host;
- any **other** peer is a stranger: its `X-Forwarded-*` headers are ignored, and its own address is the caller's.

The carrier-grade NAT range (`100.64.0.0/10`) is not trusted - it is where subscribers' devices
live, a Tailscale network for one, not proxies - nor is link-local.

**Several proxies.** `X-Forwarded-For` is read from the right: each trusted hop is skipped, and
the first address that is not one of them is the caller. Whatever the caller wrote further left
is never read.

**Naming the proxy's addresses.** A cloud load balancer that does not come through a private
network reaches the backends from public ranges (Google Cloud's from `130.211.0.0/22` and
`35.191.0.0/16`, for example). The list **replaces** the private ranges rather than adding to
them: name the private proxy too if there is one between the load balancer and the gateway. A
value that is not an address or a range is refused when saved, with an example of what is.

**What the service behind receives** is what the gateway believes, never more:

- `X-Forwarded-Proto` is `https` when the gateway's own HTTPS port took the request, the request
  named a public name a proxy in front serves, or a trusted proxy said the browser's was - so a
  service behind an Ingress that terminates TLS builds `https://` links;
- `X-Forwarded-For` is the trusted chain with the proxy's address added, or, from a stranger,
  its address alone;
- `X-Forwarded-Host` is the host the gateway was reached by;
- `Forwarded` (RFC 7239) says the same three things in one element,
  `for=<caller>;host=<host>;proto=<scheme>`.

**What goes wrong when it is wrong.**

- **Too narrow** (the load balancer is not trusted): every caller is counted as the load balancer. One person's failed sign-ins throttle everybody, the history and the audit show the balancer's address for everyone, and behind a TLS-terminating balancer the gateway believes the browser is on plain http - cookies lose `Secure` and the redirect to https loops.
- **Too wide** (a caller's address is trusted): that caller can name any address they like in `X-Forwarded-For`, mint a fresh budget per request and walk through every counter, and write the address the audit records.

The audit never shows only what a header claimed: when the address came from a proxy, the line
keeps both - `203.0.113.5 via 10.42.0.15`.
:::

## The developer surface in production

The tooling, the API docs, the UI test mode and the tunnel follow the `dev`
capability of each account - root always has it - and the tunnel its own switch
in **Infra, Plug**, on a production gateway as anywhere else. To close it on a
production gateway, **Remove developer mode** on **Application, Users** takes the
capability from every account but root's in one act. Nothing in the environment
overrules this.

Keep in mind that the accounts are stored: a restored backup or a database copied
from staging carries their capabilities along.

## What each variable does

The variables a deployment usually sets. The full list, with each command-line flag, is on
[Install](/docs/start/install#what-it-reads-at-startup).

| Variable | Default | What it decides |
| --- | --- | --- |
| `MEERKAT_ADMIN_PASSWORD` | - | The password of the first account, `admin`, on the FIRST start only. Never read again. |
| `MEERKAT_DATA` | `data` (`/data` in the image) | Where the gateway keeps everything it knows. |
| `MEERKAT_ADDR` / `MEERKAT_ADMIN_ADDR` | `:8080` / `:9090` | The data and control planes. A plain port switched off on **Infra, Domains & TLS**, the internal one included, keeps listening, on `127.0.0.1` only - see [Switching the plain port off](/docs/operations/tls#switching-the-plain-port-off). |
| `MEERKAT_INTERNAL_ADDR` / `MEERKAT_INTERNAL_TLS_ADDR` | `:7070` / `:7443` | The internal plane: the JWKS and the scheduler's API, for the services behind the gateway. Never published; its HTTPS port opens when a certificate is placed on it. |
| `MEERKAT_TLS_ADDR` / `MEERKAT_ADMIN_TLS_ADDR` | `:8443` / `:9443` | The HTTPS ports, opened when a certificate exists for a name. Having one IS the activation - there is no switch that could say "on" while nothing is served. |
| `MEERKAT_DATABASE_URL` | - | An external PostgreSQL instead of the embedded store. Enterprise, and the prerequisite of a [cluster](/docs/deploy/kubernetes). |
| `MEERKAT_VAULT_KEY` | a file under the data directory | The vault master key. It has to be supplied, and identical, on every node of a cluster. |
| `MEERKAT_VAULT_KEY_PREVIOUS` | - | The key a rotation replaces, so secrets sealed with it are still read. See [Rotating it](/docs/operations/vault#rotating-it). |
| `MEERKAT_LICENSE_FILE` | - | The license file Softwarity sent, mounted. Read again on every look, so a file updated in place needs no restart. Enterprise image only. |
| `MEERKAT_TENANCY` | `single` | `single` (one implicit tenant) or `multi` (several tenants, Enterprise). Chosen once, at the first start; the console owns it afterwards. |
| `MEERKAT_CONFIG_FILE` | - | A YAML or JSON configuration that seeds an **empty** gateway on its first start. |
| `MEERKAT_VAULT_FILE`, `MEERKAT_VAULT_PASSPHRASE` or `MEERKAT_VAULT_PASSPHRASE_FILE` | - | An encrypted vault file ingested once, and its passphrase. |
| `MEERKAT_PLUG_ADDR` | `:22222` | Moves the developer tunnel's port. It does not turn it off: the **Infra, Plug** switch does, and so does closing the developer surface. |
| `MEERKAT_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. The console's **Logs** screen changes it live, for a while. |
| `MEERKAT_LOG_FORMAT` | text | `json` or `text`, for what is written before the gateway has read its settings. |
| `MEERKAT_UPDATE_FEED` | Softwarity's public file | Where the update check reads the list of releases. The check stays off until root turns it on. |

> [!NOTE] **Removed.**
> `MEERKAT_PRODUCTION` and `MEERKAT_TRUSTED_PROXIES` are no longer read: set, each only logs a
> warning. The developer surface is switched in the console (see
> [The developer surface in production](#the-developer-surface-in-production)), and whose
> forwarded headers are believed is said plane by plane on **Infra, Domains & TLS** (see
> [Behind a proxy or a load balancer](#behind-a-proxy-or-a-load-balancer)). The chart's
> `trustedProxies` value is gone too: the chart refuses to render while it is set.
