---
title: Kubernetes cluster
section: Deploying
order: 235
summary: Several instances of the gateway serving one installation: the Helm install, the Deployment, the three Services, the Ingress, and how not to turn the entry point into a single point of failure.
---

# Kubernetes cluster

Several instances of the gateway serving one installation, in front of the same applications. The whole shape follows from one property of the product: the nodes never talk to each other. All the coordination goes through the database they share, which is what lets a Kubernetes deployment be an ordinary one.

What you deploy is a Deployment of three replicas, three ClusterIP Services (one per plane: data, control, internal), an Ingress in front of the data plane, and one external PostgreSQL. No StatefulSet, no headless Service, no PersistentVolumeClaim, no sidecar, no Redis.

This is an Enterprise capability: the community image links no PostgreSQL driver at all, so a database URL there gets a sentence naming what is available instead of a driver error. Without a license the Enterprise image runs as an evaluation.

## Install the cluster with Helm

::: steps
### Have a PostgreSQL every node reaches

An empty database and a user that owns it. Point at a name that follows the primary rather than
at one host: see [The fragile part is the database](#the-fragile-part-is-the-database).

### Create the state Secret

The chart's cluster values read the database URL and the vault master key from a Secret named
`meerkat-state`. The vault key must be the same on every pod: generate it once, and keep a copy
wherever you keep keys - losing it loses every secret in the vault.

```bash
kubectl create secret generic meerkat-state \
  --from-literal=database-url='postgres://meerkat:PASSWORD@postgres.data.svc:5432/meerkat?sslmode=require' \
  --from-literal=vault-key="$(openssl rand -hex 32)"
```

### Create the license Secret

Skip this step for an evaluation, and use `values-eval-cluster.yaml` below instead.

```bash
kubectl create secret generic meerkat-license --from-file=license=<the file Softwarity sent>
```

### Install the chart

The first admin password is a value of the chart (`admin.password`), or a Secret of yours named
by `admin.existingSecret`.

```bash
helm repo add meerkat https://meerkat.softwarity.dev/deploy
helm install meerkat meerkat/meerkat \
  -f https://meerkat.softwarity.dev/deploy/values-ee-cluster.yaml \
  --set admin.password='choose-one' \
  --set license.existingSecret=meerkat-license
```

### Check it worked

```bash
kubectl get pods -l app.kubernetes.io/instance=meerkat
kubectl port-forward svc/meerkat-meerkat-admin 9090:9090
```

The first command lists three pods, each `1/1 Running`. With the tunnel open, go to
**http://localhost:9090**, sign in as `admin`, and open **Infra, Topology**: three instances on
one PostgreSQL, in sync.
:::

![Infra, Topology: three ready instances of one gateway on a shared PostgreSQL, all in sync](img/console/topology.webp)

The chart names its objects after the release: with the release `meerkat`, the Services are
`meerkat-meerkat` (data plane), `meerkat-meerkat-admin` (console) and
`meerkat-meerkat-internal` (internal plane), in the form `<release>-meerkat-...`. The manifests
written by hand below are named `meerkat`, `meerkat-admin` and `meerkat-internal`.

Then put an Ingress in front of the data plane ([The Ingress](#the-ingress)), and make sure more
than one machine can answer your public address ([What sits in front](#what-sits-in-front)).

## Why it is built this way

**A Deployment, not a StatefulSet.** A StatefulSet gives pods a stable name, a stable order and
a volume of their own, so that they can find each other and keep their own state. Meerkat needs
none of the three. A node never addresses another: when one writes a route, it bumps a version
in the database and sends a NOTIFY, and the others hear it on the connection they already hold.
That is PostgreSQL LISTEN/NOTIFY, and it is why PostgreSQL is the one external option. There is
no peer-to-peer, no quorum, no seed list: scaling is one number, and a pod is interchangeable
with any other.

**No session affinity to ask for.** Sessions live in the database. Each node keeps a
five-second cache, invalidated through the same notifications, so a revocation on node A is not
served stale by node B. A request can land on any replica, and a rolling update takes no session
with it. The brute-force counter is in the database too: five attempts are five for the
installation wherever they land, not five per pod.

**What stays per node.** Rate limits count in memory, per node, so N nodes allow up to N times
the limit - the console says so where the number is typed. A live message published on one node
reaches the pages held open by the others.

**One PostgreSQL they share.** The embedded store is a file one process owns. Point three pods
at it and you have three independent gateways: three sets of routes, three sets of accounts, and
a console showing whichever one your request reached. Nothing looks broken from the binary side.
So a cluster starts with `MEERKAT_DATABASE_URL` pointing at a PostgreSQL every node reaches, and
nothing else to run: the notifications are the bus, and an advisory lock is the exclusion the
product needs.

**The data directory, and the one thing that is not in the database.** The directory named by
`MEERKAT_DATA` is still created, but routes, accounts, sessions, audit trail and certificates are
rows: an emptyDir is enough. The exception is the vault master key. It seals what is IN the
database, so it is not kept there. Left to itself, each pod would generate its own key in its
own emptyDir, and a secret sealed by one node could not be read by the others - an upstream
password that works on one replica in three. Hence `MEERKAT_VAULT_KEY`, identical on every pod,
from the same Secret.

## By hand: the same objects

The manifests below are the same thing written by hand, for a cluster that does not use Helm.
They are a separate route: their Secret is named `meerkat` and carries the admin password too,
which is **not** what the chart reads (the chart reads `meerkat-state`, and takes the admin
password from `admin.password` or `admin.existingSecret`).

### The Secret

Three values, created rather than committed. A manifest with a base64 field is a secret in git, and base64 is not encryption.

```bash
# Three values, and none of them belongs in git.
kubectl create secret generic meerkat \
  --from-literal=database-url='postgres://meerkat:PASSWORD@postgres.data.svc:5432/meerkat?sslmode=require' \
  --from-literal=admin-password='the-first-admin-password' \
  --from-literal=vault-key="$(openssl rand -hex 32)"
```

`MEERKAT_ADMIN_PASSWORD` is read on the FIRST start only, to create the account `admin`:
whichever pod gets there first creates it, the others find it already there. Once you have
signed in and made your own account, it can come out of the Secret.

### The Deployment

Both probes exist on both ports, and they are not interchangeable:

- **`/healthz` is liveness** and answers UP unconditionally. This probe decides whether to kill
  the process: one that failed because the database was unreachable would turn a database blip
  into a restart of every node at once.
- **`/readyz` is readiness**. It pings the store and checks that the routing table has been
  compiled, and answers 503 naming which of the two is missing. A node that accepts connections
  but has not compiled its table yet answers 404 to everything.

The rule that follows: whatever sends traffic probes `/readyz`, never `/healthz`.

The probes are a command run inside the container, `/meerkat health http://127.0.0.1:8080/healthz`
(`/readyz` for readiness), which exits 0 on a 2xx. The plain port of a plane can be switched off
on **Infra, Domains & TLS**, and it then listens on the loopback only: the kubelet would no
longer reach it, the gateway's own command still does. The chart does the same - see
[Switching the plain port off](/docs/operations/tls#switching-the-plain-port-off).

::: details The full Deployment
```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: meerkat
  labels:
    app.kubernetes.io/name: meerkat
spec:
  replicas: 3
  strategy:
    type: RollingUpdate
    rollingUpdate:
      # Nothing local to hand over, so the new pod can be serving before the
      # old one leaves: no session is lost and no configuration is missed.
      maxUnavailable: 0
      maxSurge: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: meerkat
  template:
    metadata:
      labels:
        app.kubernetes.io/name: meerkat
    spec:
      # The ServiceAccount the RBAC below grants (see "Optional: let the
      # gateway see the namespace"). Without any grant it reads nothing.
      serviceAccountName: meerkat
      # Three pods on one machine are one machine away from no gateway at all.
      topologySpreadConstraints:
        - maxSkew: 1
          topologyKey: kubernetes.io/hostname
          whenUnsatisfiable: ScheduleAnyway
          labelSelector:
            matchLabels:
              app.kubernetes.io/name: meerkat
      containers:
        - name: meerkat
          # The external database is an Enterprise capability: the community
          # image links no PostgreSQL driver at all. Pin a release rather than
          # riding "latest" on something that answers your front door.
          # Without a license it runs as an evaluation, with a notice - not
          # for production; a license pasted in the console, or mounted with
          # MEERKAT_LICENSE_FILE, makes it Team or Enterprise.
          image: docker.io/softwarity/meerkat:latest
          ports:
            - name: app
              containerPort: 8080
            - name: admin
              containerPort: 9090
            - name: internal
              containerPort: 7070
            - name: internal-tls
              containerPort: 7443
          env:
            # The shared database. This one line is what makes three pods one
            # gateway instead of three gateways.
            - name: MEERKAT_DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: meerkat
                  key: database-url
            # The vault master key, THE SAME on every pod. It seals what is in
            # the database, so it is not kept there. Leave it out and each pod
            # generates its own, then reads none of the others' secrets.
            - name: MEERKAT_VAULT_KEY
              valueFrom:
                secretKeyRef:
                  name: meerkat
                  key: vault-key
            # Read ONCE, on the first start, to create the admin account.
            - name: MEERKAT_ADMIN_PASSWORD
              valueFrom:
                secretKeyRef:
                  name: meerkat
                  key: admin-password
          # The three probes run INSIDE the container, on the loopback: the
          # image has no shell, so the gateway's own binary asks. A plain
          # port switched off on Domains & TLS listens on 127.0.0.1 only -
          # out of the kubelet's reach, never of this command.
          #
          # STARTUP: the store is opened and migrated before the ports
          # open. Up to two minutes for that, before liveness counts.
          startupProbe:
            exec: { command: ["/meerkat", "health", "http://127.0.0.1:8080/healthz"] }
            periodSeconds: 2
            failureThreshold: 60
          # LIVENESS: is this process still serving? It answers UP without
          # looking at anything, and that is the right answer - this probe
          # decides whether to KILL the process.
          livenessProbe:
            exec: { command: ["/meerkat", "health", "http://127.0.0.1:8080/healthz"] }
            periodSeconds: 10
          # READINESS: can this node take a request right now? It checks the
          # store and the compiled routing table, and answers 503 naming which
          # of the two failed. This is the one a load balancer must probe.
          readinessProbe:
            exec: { command: ["/meerkat", "health", "http://127.0.0.1:8080/readyz"] }
            periodSeconds: 5
            timeoutSeconds: 5
          volumeMounts:
            - name: data
              mountPath: /data
          resources:
            requests:
              cpu: 200m
              memory: 128Mi
            limits:
              memory: 512Mi
          securityContext:
            runAsNonRoot: true
            seccompProfile:
              type: RuntimeDefault
            allowPrivilegeEscalation: false
            capabilities:
              drop: ["ALL"]
      volumes:
        # With a shared database this directory holds nothing that has to
        # outlive the pod: no PersistentVolumeClaim, and therefore no
        # ReadWriteOnce volume to hand from one machine to another.
        - name: data
          emptyDir: {}
```
:::

## Three Services, because there are three planes

Port 8080 is the data plane - your applications, the sign-in pages, the live channel. Port 9090 is the control plane - the admin console, the admin API and the MCP endpoint an agent talks to. Port 7070 is the internal plane - what the services behind the gateway call. Only the first belongs on the internet, and they are three Services for exactly that reason: an Ingress in front of your applications must not be able to reach the console by accident, publishing the console must not publish what the backends call, and a single Service with several ports is one annotation away from doing so.

::: details The three Services
```yaml
# The data plane: what your users reach.
apiVersion: v1
kind: Service
metadata:
  name: meerkat
spec:
  type: ClusterIP
  selector:
    app.kubernetes.io/name: meerkat
  ports:
    - name: app
      port: 8080
      targetPort: app
---
# The control plane: console, admin API and the MCP endpoint. A SECOND
# Service, on purpose: an Ingress put in front of the applications has then no
# way of reaching the console by accident.
apiVersion: v1
kind: Service
metadata:
  name: meerkat-admin
spec:
  type: ClusterIP
  selector:
    app.kubernetes.io/name: meerkat
  ports:
    - name: admin
      port: 9090
      targetPort: admin
---
# The internal plane: the JWKS and the scheduler's API, for the services of
# this cluster. A THIRD Service, never behind an Ingress: publishing the
# console must not publish what the backends call.
apiVersion: v1
kind: Service
metadata:
  name: meerkat-internal
spec:
  type: ClusterIP
  selector:
    app.kubernetes.io/name: meerkat
  ports:
    - name: internal
      port: 7070
      targetPort: internal
    - name: internal-tls
      port: 7443
      targetPort: internal-tls
```
:::

**Reaching the console.** For occasional work, a tunnel: it lands on the pod's loopback, so it
still answers once the console's plain port is switched off on Domains & TLS. When a team needs
it daily, a second Ingress on an internal-only controller, or on the same one restricted by
source address and client certificate. Never on the same public host as the applications.

```bash
kubectl port-forward service/meerkat-meerkat-admin 9090:9090   # Helm, release "meerkat"
kubectl port-forward service/meerkat-admin 9090:9090           # the manifests above
```

**The internal plane** is what your services call. With the Helm release `meerkat` the host is
`meerkat-meerkat-internal`; with the manifests above, `meerkat-internal`:

- `http://meerkat-meerkat-internal:7070/.well-known/jwks.json` to verify the [identity JWT](/docs/auth/service-jwt);
- `http://meerkat-meerkat-internal:7070/api/schedules` for the [scheduled calls](/docs/operations/scheduler);
- `http://meerkat-meerkat-internal:7070/api/notifications` to [notify users](/docs/operations/notifications) (Enterprise).

What a service presents there is the scheduler's [access](/docs/operations/scheduler#who-may-call-it) setting: nothing, a Meerkat token, or its pod's ServiceAccount token, which the gateway checks with a TokenReview (the chart's `rbac.internalCallers`, below) - the JWKS stays open in every mode, since it gives no power. "Inside the cluster" is not a credential: without a NetworkPolicy, every pod of every namespace reaches a ClusterIP, and a new installation starts in None.

In HTTPS too, on `:7443`, once a certificate is placed on it: the chart mounts a TLS Secret at `/etc/meerkat/tls/internal` (`internalTls.secretName`, or `internalTls.openshiftServingCert` on OpenShift), and the console takes it from the file system - see [A certificate from the file system](/docs/operations/tls#a-certificate-from-the-file-system). Without anybody to write that Certificate, `internalTls.certManager: true` lets the gateway ask cert-manager itself - see [Asked of cert-manager](/docs/operations/tls#asked-of-cert-manager).

That is also what a NetworkPolicy can separate: the console kept to the operators while the
backends keep what they need.

::: details A NetworkPolicy for the three planes
```yaml
# Once a policy selects the gateway's pods, every port it does not list is
# closed to them: list the HTTPS ports once TLS is on, and the plug port if
# the developer tunnel is used.
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: meerkat
spec:
  podSelector:
    matchLabels:
      app.kubernetes.io/name: meerkat
  policyTypes: [Ingress]
  ingress:
    # The data plane, from wherever your ingress controller runs.
    - ports: [{ port: 8080 }]
    # The internal plane, from the backends that call it - here, the pods
    # labelled meerkat-client in any namespace.
    - ports: [{ port: 7070 }]
      from:
        - namespaceSelector: {}
          podSelector:
            matchLabels:
              meerkat-client: "true"
    # The console, from the operators' namespace only.
    - ports: [{ port: 9090 }]
      from:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: ops
```
:::

## The Ingress

The gateway proxies WebSockets and holds a live channel open on `/meerkat/events`. Both are
long-lived responses, and a default Ingress breaks them intermittently, only for some users. On
the Ingress:

- **timeouts**: raise the read and send timeouts well past the controller's default sixty
  seconds (`3600` below);
- **buffering**: turn response buffering off;
- **`X-Forwarded-Proto`**: whatever terminates TLS in front must send it. Without it session
  cookies lose `Secure`, the console announces `http://` URLs, and the redirect to HTTPS loops.
  nginx and Traefik set it by default; anything hand-rolled has to be checked.

Then, in the console, on **Infra, Domains & TLS**, **Application** tab:

- set **HTTPS served by** to **A proxy in front**;
- declare the **Public names** the Ingress serves: a request for one is then known to be https
  without any header;
- leave **Proxy addresses (optional)** empty: an Ingress controller in the cluster reaches the
  pods from a private address, which the plane trusts by default. A load balancer or a CDN that
  reaches the pods from public addresses is named there instead - see
  [Behind a proxy or a load balancer](/docs/deploy/one-gateway#behind-a-proxy-or-a-load-balancer).
  There is no chart value for it.

Meerkat can also terminate TLS itself (`MEERKAT_TLS_ADDR`, `MEERKAT_ADMIN_TLS_ADDR`), with ACME
issuance serialised by an advisory lock so N nodes ask for one certificate rather than N. In
Kubernetes you usually terminate at the Ingress instead, and both work.

To encrypt the hop from the Ingress to the gateway as well (a backend in HTTPS - `nginx.ingress.kubernetes.io/backend-protocol: "HTTPS"` on ingress-nginx - pointed at the `app-tls` or `admin-tls` port of the Service), the plane needs a certificate carrying the Service's own names, `<release>-meerkat` for the application and `<release>-meerkat-admin` for the console, in their four forms. With `internalTls.certManager: true`, **Add certificate, Ask cert-manager** on that plane asks for it (`<release>-meerkat-app-issued`, `<release>-meerkat-console-issued`); a Secret you mount yourself, picked **From the file system**, does as well - see [Behind a proxy that terminates TLS](/docs/operations/tls#behind-a-proxy-that-terminates-tls).

::: details The full Ingress
```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: meerkat
  annotations:
    # The gateway proxies WebSockets and holds a live channel open
    # (/meerkat/events). Both are long-lived responses: an Ingress that
    # buffers them, or closes at its default 60 s, breaks pages that worked.
    nginx.ingress.kubernetes.io/proxy-read-timeout: "3600"
    nginx.ingress.kubernetes.io/proxy-send-timeout: "3600"
    nginx.ingress.kubernetes.io/proxy-buffering: "off"
spec:
  ingressClassName: nginx
  tls:
    - hosts: ["apps.example.com"]
      secretName: meerkat-tls
  rules:
    - host: apps.example.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                # meerkat-meerkat with the Helm release "meerkat"
                name: meerkat
                port:
                  name: app
# Nothing here points at the console's Service, and that is the point.
```
:::

## What sits in front

A ClusterIP Service is only reachable from inside the cluster: something in
front has to carry the address your users type. That address then becomes what
can take the installation down - three replicas behind a name that resolves to
one machine is a one-machine cluster with extra steps.

On a managed cluster (EKS, GKE, AKS): `type: LoadBalancer` on the data-plane
Service, and the provider hands back a stable, load-balanced address.

On bare metal that provider does not exist and `type: LoadBalancer` stays
pending. MetalLB (in L2 or BGP mode) or a keepalived VIP in front of an Ingress
controller answer that need. It is an infrastructure decision, not a Meerkat
setting: the gateway is reached the same way whichever answer you pick.

**Keep the client's address.** With the default `externalTrafficPolicy:
Cluster`, a node that receives a connection may hand it to a pod on another
node, and rewrites its source on the way: the gateway then sees a node's
address instead of the caller's, and every per-address limit, the access log,
the address ranges of an API token and the sign-in counters read the wrong one.
`externalTrafficPolicy: Local` keeps it, and the chart sets it by default on
any of its Services published as `LoadBalancer` or `NodePort`
(`service.externalTrafficPolicy`). The price: only the nodes running a gateway
pod take traffic, the balancing is per node rather than per pod, and when a pod
moves the load balancer takes a few seconds to notice. `--set
service.externalTrafficPolicy=Cluster` puts the old behaviour back. Behind an
Ingress controller, the same question is the controller's own Service's.

> [!NOTE] **Traefik only replaces half of it.**
> Traefik - like nginx, HAProxy or Envoy - **is** an Ingress controller: it
> replaces the Ingress object above, and you would write an IngressRoute
> instead. But its pods are pods: on bare metal it needs exactly the same
> highly available entry address. Two Traefik replicas do not give you two
> entry addresses.

## The fragile part is the database

Replicas make the gateway survive a machine. They do nothing for the thing all of them read: there is one database, and no number of pods makes it two. Once the entry address can move, the database is the single point of failure of the installation, and that is where the remaining work belongs.

What happens when it goes is at least honest. `/readyz` answers 503 with the reason - the store is not answering - so Kubernetes takes those pods out of the Service endpoints while `/healthz` keeps saying UP and nothing gets restarted. The gateway stops serving rather than serving wrong answers, and it comes back by itself when the database does: no restart, no manual step.

So point `MEERKAT_DATABASE_URL` at a name that follows the primary rather than
at a host, and measure your database's failover window: that window is the one
in which no node is ready.

## Optional: let the gateway see the namespace

The gateway reads the cluster for a few things: the route editor offers Services, so an upstream
becomes a pick rather than a typed URL; the Routes list shows, for each service, how many of its
replicas are ready and which image they run (green when all are, orange when some are, red when
none is - see [Upstream health](/docs/operations/upstream-health)); and the internal plane can
recognise a pod by its ServiceAccount token. There is no switch for any of them: what opens them
is what the deployment grants. The chart grants them with these values, all on by default:

| Value | Default | What it grants | Without it |
|---|---|---|---|
| `rbac.read` | `true` | `get`, `list`, `watch` on services, and `get` on pods, in the gateway's namespace | the route editor offers no Service; free typing stays as it was, and the console says which right it lacks |
| `rbac.watch` | `true` | `list` and `watch` on pods, and `get` on replicasets, in the gateway's namespace | targets are checked by a connection, with no replica count or image. Set it false where pod manifests carry a secret in clear: reading pods reads their environment |
| `rbac.clusterServices` | `true` | a ClusterRole reading the Services of the whole cluster, nothing else | the gateway keeps to its own namespace: the route editor shows no **Namespace** choice |
| `rbac.watchNamespaces` | `[]` | a Role per namespace listed, reading its services and pods (and replicasets) | replicas and image of a service in another namespace are not shown; it is checked by a connection |
| `rbac.internalCallers` | `true` | a ClusterRole to create TokenReviews and list ServiceAccounts | the internal plane's cluster token mode is refused: a ServiceAccount token is not checked |
| `rbac.readSecrets` | `true` | a ClusterRole with `get` on secrets, never `list` | an OIDC client's secret cannot be read from a Kubernetes Secret: paste it instead |
| `trustDiscovery.certManager` | `true` | list the cert-manager issuers, and create a throwaway Certificate to learn an issuer's certificate | **Trusted authorities, From the cluster** says cert-manager is missing |
| `trustDiscovery.trustManager` | `true` | list the trust-manager Bundles and read their ConfigMap in the namespace | the same, for trust-manager |

**The other namespaces.** A route very often points outside the gateway's namespace - Grafana in
`monitoring`, an application in its own. With `rbac.clusterServices` the route editor offers a
**Namespace** choice above the upstream: the namespaces that hold a Service, and **External**. A
namespace chosen, the upstream is picked from its services under their qualified name
(`grafana.monitoring.svc`), and only the base path is typed. External is where a public site or
a machine of the network is typed freely, and so is a StatefulSet's pod (`pg-0.pg.data.svc`),
which no Service lists.

![The route editor's Target section: a Namespace choice, and the upstream picked from the services found in it](img/console/route-editor-target.webp)

**The Secrets.** An OIDC client's secret may be read where the application's own chart writes it, a key of a Kubernetes Secret ([Meerkat as an OpenID provider](/docs/auth/oidc-provider#a-secret-read-from-a-kubernetes-secret)). The console offers the keys the pods behind the routes read, found in the pods' own manifests, so no Secret is ever listed. It is still a read of any Secret whose name the gateway knows: set `rbac.readSecrets: false` where it must not.

For the trusted authorities, see [Found in the cluster](/docs/operations/tls#found-in-the-cluster).
The developer tunnel asks for more than this, and what it grants is set out on
[One gateway](/docs/deploy/one-gateway#kubernetes-with-helm).

By hand, the ServiceAccount needs `list` and `watch` on services and pods in its own namespace
for the first two rows; the rest is optional.

::: details The ServiceAccount, the Role, the ClusterRole and their bindings
```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: meerkat
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: meerkat-services
rules:
  # Read the Services and pods of THIS namespace, and nothing else: no
  # secret, no other namespace. watch is what keeps the routes screen current
  # without asking on a timer.
  - apiGroups: [""]
    resources: ["services", "pods"]
    verbs: ["get", "list", "watch"]
  - apiGroups: ["apps"]
    resources: ["replicasets"]
    verbs: ["get"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: meerkat-services
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: meerkat-services
subjects:
  - kind: ServiceAccount
    name: meerkat
---
# Optional: the other namespaces, for the route editor's Namespace choice.
# The Services of the cluster, read; nothing else.
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: meerkat-cluster-services
rules:
  - apiGroups: [""]
    resources: ["services"]
    verbs: ["get", "list"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: meerkat-cluster-services
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: meerkat-cluster-services
subjects:
  - kind: ServiceAccount
    name: meerkat
    namespace: meerkat   # the namespace the gateway runs in
# The Deployment above already names it: serviceAccountName: meerkat
```
:::

## OpenShift and OKD

The same image and the same chart install on OpenShift and OKD under the default
`restricted-v2` SCC: no extra SCC to grant, no value to change, nothing run as root.
Three choices make that true, and they are worth knowing before overriding anything:

- **No uid in the pod.** OpenShift does not run the image's user: it draws a uid from
  the namespace's range, adds group 0, and rejects a pod that names its own -
  `runAsUser: Invalid value: 65532: must be in the ranges: [...]`. So neither the chart
  nor the manifest above sets `runAsUser`, `runAsGroup` or `fsGroup`. **Do not add them
  back** in your values: it buys nothing anywhere else, since the image already carries
  its uid.
- **`/data` belongs to the root group, and the group writes.** Whatever uid OpenShift
  picks, it is in group 0, so the store can write its first file even where `/data` is
  a plain directory rather than a mounted volume.
- **The image's `USER` is numeric (65532).** On a plain Kubernetes namespace enforcing
  Pod Security `restricted`, the kubelet refuses an image whose user is a name, since it
  cannot prove it is not root. A number passes both there and on OpenShift.

Everything else already fits: every port the gateway listens on is above 1024, it
needs no capability, no privilege escalation and no host path, and the read-only access
the route editor asks for (above) is an ordinary Role.

**Exposing it.** A **Route** replaces the Ingress, one per plane, with the same rule:
nothing points at the control plane unless you mean it to.

```yaml
apiVersion: route.openshift.io/v1
kind: Route
metadata:
  name: meerkat
spec:
  host: apps.example.com
  to:
    kind: Service
    name: meerkat
  port:
    targetPort: app
  tls:
    # edge: the router holds the certificate and Meerkat sees HTTP with
    # X-Forwarded-Proto: https. reencrypt to encrypt the hop as well, to the
    # app-tls port, the plane holding a certificate for the Service's names.
    # passthrough instead when the gateway holds the public certificate itself
    # - which ACME needs, since the TLS-ALPN challenge must reach Meerkat
    # untouched.
    termination: edge
    insecureEdgeTerminationPolicy: Redirect
```

> [!NOTE] **Checked every night.**
> The above is not a promise: every night the CI installs this chart on MicroShift
> (OpenShift built from OKD), under the `restricted-v2` SCC, and checks the uid it
> was given, the write to `/data` and both Routes. See the
> [test platform](/project/test-platform).

## Before calling it done

- Whatever sends traffic probes `/readyz`, not `/healthz`.
- `MEERKAT_VAULT_KEY` is set, is the same value on every pod, and a copy is kept outside the cluster.
- Port 9090 is published nowhere: no Ingress rule, no LoadBalancer, no NodePort.
- `X-Forwarded-Proto` arrives, and the long-lived responses are neither buffered nor cut.
- More than one machine can answer the public address, and you have seen it happen.
- The database has a failover path, and the restore has been tried.
- Kill one pod during a load test and watch the figures: this is the cheapest rehearsal you will get.

One gateway on one volume is a simpler shape, and it has its own page: [One gateway](/docs/deploy/one-gateway).
