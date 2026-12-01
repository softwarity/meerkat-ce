---
title: Which shape to deploy
section: Deploying
order: 233
navTitle: The shapes
summary: Three shapes and the files for each: a community gateway, an Enterprise gateway with the tunnel, three Enterprise gateways in front of one PostgreSQL.
---

# Which shape to deploy

Three shapes, and the choice is not made on the number of users: it is made on
what you accept to lose when a machine goes, and on how many tenants the
gateway serves.

::: figure shapes
What each shape holds, and the file that deploys it.
:::

## One gateway, community

One container, one volume, nothing beside it. The embedded store holds the
routes, the accounts, the roles, the sealed vault and the certificates. That is
the whole gateway for one tenant, free, production included.

What it does not do is survive the loss of its machine: a volume does not
follow a container from one host to another. Back up the volume and you have
backed up the gateway.

```bash
# Docker
curl -fsSLO https://meerkat.softwarity.dev/deploy/docker-compose.yml
MEERKAT_ADMIN_PASSWORD='choose-one' docker compose up -d

# Kubernetes
helm repo add meerkat https://meerkat.softwarity.dev/deploy
helm install meerkat meerkat/meerkat -f https://meerkat.softwarity.dev/deploy/values-ce-one-node.yaml \
  --set admin.password='choose-one'
```

## One gateway, Enterprise

Same shape, Enterprise image: several tenants, the corporate
directories, and the **developer tunnel**. That one listens on **`22222`**, and
it is one more port to publish where your developers reach it and nowhere
else. It does not speak HTTP: it is SSH, and what the gateway checks there is
the public key each developer deposited on their account. See
[Development mode](/product/dev-mode).

The image is public; what makes it Team or Enterprise is the license, from a
Secret:

```bash
kubectl create secret generic meerkat-license --from-file=license=<the file Softwarity sent>

helm install meerkat meerkat/meerkat -f https://meerkat.softwarity.dev/deploy/values-ee-one-node.yaml \
  --set admin.password='choose-one' --set license.existingSecret=meerkat-license
```

To try it first, the same shape without a license, as an evaluation:
`-f https://meerkat.softwarity.dev/deploy/values-eval-one-node.yaml`.

## Three gateways, Enterprise

What makes three pods ONE gateway is the database they share, and nothing
else: the nodes never address each other. Sessions live there too, so there is
no affinity to ask of the load balancer, and a rolling update takes nobody's
session with it.

There is no volume any more: what the gateway knows is rows. But the **vault's
master key** has to be the same on every pod, or a secret sealed by one is
unreadable by the others.

```bash
kubectl create secret generic meerkat-state \
  --from-literal=database-url='postgres://meerkat:PASSWORD@postgres:5432/meerkat?sslmode=require' \
  --from-literal=vault-key="$(openssl rand -hex 32)"

kubectl create secret generic meerkat-license --from-file=license=<the file Softwarity sent>

helm install meerkat meerkat/meerkat -f https://meerkat.softwarity.dev/deploy/values-ee-cluster.yaml \
  --set admin.password='choose-one' --set license.existingSecret=meerkat-license
```

The same cluster without a license, to try it before buying it:
`-f https://meerkat.softwarity.dev/deploy/values-eval-cluster.yaml`, with the same
`meerkat-state` Secret.

On Swarm, the same shape deploys with the stack below. The three values are
interpolated by Swarm at deploy time, from the shell that deploys: they are
never in the file.

```bash
export MEERKAT_DATABASE_URL='postgres://meerkat:PASSWORD@postgres:5432/meerkat?sslmode=require'
export MEERKAT_VAULT_KEY="$(openssl rand -hex 32)"   # once, then keep it
export MEERKAT_ADMIN_PASSWORD='choose-one'
docker stack deploy -c stack.swarm.yml meerkat
```

The stack also runs a read-only proxy of the Docker socket on every node
(`docker-proxy`, `mode: global`), on a network only the gateway joins. It lets
reads through and refuses every write. Through it the route editor offers the
Swarm services, and the Routes list shows each target's ready replicas and
image, from the events of every node: a container's events come only from the
node it runs on.

> [!NOTE] Keep the client's address
> The stack publishes its ports on the routing mesh (`mode: ingress`): any node
> answers, but the mesh rewrites the connection's source, so the gateway sees an
> address of the mesh instead of the caller's - and its per-address bounds,
> access log and sign-in counters read the wrong one. Publish them in
> **`mode: host`** to keep the client's address. Then a node answers only while
> a gateway task runs on it, so whatever is in front (DNS, a load balancer)
> lists those nodes, and a rolling update has to free the port before the new
> task takes it: `update_config.order: stop-first`, since a task started first
> would find the port still held.

> [!WARNING]
> Three pods on the embedded store are three gateways: three sets of routes,
> three sets of accounts, and a console showing whichever one your request
> reached. The chart refuses to render that shape and says what to set instead.

## The files

These are the repository's own, copied here on every publication of the site:
what you download is what the released version deploys.

| File | For |
|---|---|
| [index.yaml](/deploy/index.yaml) | The Helm repository: `helm repo add meerkat https://meerkat.softwarity.dev/deploy`. It lists every released version: `helm install` takes the newest, and `--version 1.9.0` (or a version pinned in Argo CD, Flux or Terraform) stays installable after the next release |
| [meerkat-chart.tgz](/deploy/meerkat-chart.tgz) | The Helm chart, installed as it is |
| [values-ce-one-node.yaml](/deploy/values-ce-one-node.yaml) | One community gateway on its volume |
| [values-ee-one-node.yaml](/deploy/values-ee-one-node.yaml) | One Enterprise gateway, developer tunnel open |
| [values-ee-cluster.yaml](/deploy/values-ee-cluster.yaml) | Three Enterprise gateways on a shared PostgreSQL |
| [values-eval-one-node.yaml](/deploy/values-eval-one-node.yaml) | One gateway without a license (evaluation), developer tunnel open |
| [values-eval-cluster.yaml](/deploy/values-eval-cluster.yaml) | Three gateways without a license (evaluation), on a shared PostgreSQL |
| [docker-compose.yml](/deploy/docker-compose.yml) | One community gateway, one command |
| [docker-compose.ee.yml](/deploy/docker-compose.ee.yml) | One Enterprise gateway with the tunnel |
| [stack.swarm.yml](/deploy/stack.swarm.yml) | Three gateways on Docker Swarm |

The repository distributes the **chart**, not the images: the cluster pulls
those itself, from the registry the values name. There is one chart for both
editions, and the edition is the image:

- **Team and Enterprise**: `docker.io/softwarity/meerkat`, public - the chart's
  default, with the license in a Secret named by `license.existingSecret`. The
  `values-ee-*` files say so; that is the whole difference at install time.
- **Evaluation**: the same image without a license - everything Enterprise
  does, with an evaluation notice, not for production. The `values-eval-*`
  files are this.
- **Community**: `docker.io/softwarity/meerkat-ce`, public, set in
  `image.repository`. The `values-ce-*` file sets it.

Every file is commented line by line: what a variable does, and what it costs
to forget it. The detail of each variable is on
[One gateway](/docs/deploy/one-gateway), and the Kubernetes manifests written
out in full are on [Kubernetes cluster](/docs/deploy/kubernetes).
