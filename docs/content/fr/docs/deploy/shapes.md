---
title: Quelle architecture déployer
section: Déployer
order: 233
navTitle: Les architectures
summary: Trois architectures et les fichiers de chacune : une gateway Community, une gateway Enterprise avec le tunnel, trois gateways Enterprise devant un même PostgreSQL.
---

# Quelle architecture déployer

Lisez cette page avant votre première installation, ou quand une installation grandit. Trois
architectures possibles, et le choix ne dépend pas du nombre d'utilisateurs : il dépend de ce
que vous acceptez de perdre quand une machine tombe, et du nombre de tenants que sert la gateway.

| Votre situation | Architecture | Édition | Fichier |
|---|---|---|---|
| Un tenant, et vous acceptez une courte coupure le temps de remplacer une machine | [Une gateway](#une-gateway-community) | Community | `docker-compose.yml`, `values-ce-one-node.yaml` |
| Plusieurs tenants, un annuaire d'entreprise, ou le tunnel développeur | [Une gateway](#une-gateway-enterprise) | Enterprise | `docker-compose.ee.yml`, `values-ee-one-node.yaml` |
| La gateway doit survivre à la perte d'une machine | [Trois gateways](#trois-gateways-enterprise) | Enterprise | `values-ee-cluster.yaml`, `stack.swarm.yml` |

::: figure shapes
Ce que contient chaque architecture, et le fichier qui la déploie.
:::

Quelle que soit l'architecture, le premier compte s'appelle **`admin`**, et son mot de passe est
celui que vous passez à l'installation. Il n'est lu qu'au premier démarrage.

## Une gateway, Community

Un conteneur, un volume, rien d'autre à côté. Le stockage embarqué contient les
routes, les comptes, les rôles, le coffre scellé et les certificats. C'est la
gateway complète pour un tenant, gratuite, production comprise.

Ce qu'elle ne sait pas faire, c'est survivre à la perte de sa machine : un
volume ne suit pas un conteneur d'un hôte à un autre. Sauvegardez le volume, et
vous avez sauvegardé la gateway.

```bash
# Docker
curl -fsSLO https://meerkat.softwarity.dev/deploy/docker-compose.yml
MEERKAT_ADMIN_PASSWORD='choose-one' docker compose up -d

# Kubernetes
helm repo add meerkat https://meerkat.softwarity.dev/deploy
helm install meerkat meerkat/meerkat -f https://meerkat.softwarity.dev/deploy/values-ce-one-node.yaml \
  --set admin.password='choose-one'
```

**Vérifier que cela marche.** Avec Docker, ouvrez **http://localhost:9090**. Avec Helm, la
console n'est pas publiée : ouvrez un tunnel vers elle, puis la même adresse.

```bash
kubectl port-forward svc/meerkat-meerkat-admin 9090:9090
```

Connectez-vous en `admin` avec le mot de passe choisi. Le Service porte le nom de la release :
`<release>-meerkat-admin`, donc `meerkat-meerkat-admin` pour une release nommée `meerkat`.
`helm install` affiche la commande exacte.

## Une gateway, Enterprise

La même architecture avec l'image Enterprise : plusieurs tenants, les
annuaires d'entreprise et le **tunnel développeur**. Ce dernier écoute sur le
port **`22222`** : c'est un port de plus à publier, là où vos développeurs
peuvent l'atteindre et nulle part ailleurs. Il ne parle pas HTTP mais SSH, et
la gateway y vérifie la clé publique que chaque développeur a déposée sur
son compte. Voir [Mode développement](/product/dev-mode).

L'image est publique ; ce qui en fait une Team ou une Enterprise, c'est la
licence, depuis un Secret :

```bash
kubectl create secret generic meerkat-license --from-file=license=<le fichier envoyé par Softwarity>

helm install meerkat meerkat/meerkat -f https://meerkat.softwarity.dev/deploy/values-ee-one-node.yaml \
  --set admin.password='choose-one' --set license.existingSecret=meerkat-license
```

Pour l'essayer d'abord, la même architecture sans licence, en évaluation :
`-f https://meerkat.softwarity.dev/deploy/values-eval-one-node.yaml`.

**Vérifier que cela marche** : le même tunnel et la même connexion que ci-dessus. **Meerkat,
License** montre alors l'édition et le titulaire de la licence.

## Trois gateways, Enterprise

Ce qui fait de trois pods UNE seule gateway, c'est la base de données qu'ils
partagent, et rien d'autre : les nœuds ne s'adressent jamais les uns aux
autres. Les sessions s'y trouvent aussi : il n'y a donc aucune affinité à
demander au load balancer, et une mise à jour progressive ne fait
perdre sa session à personne.

Il n'y a plus de volume : tout ce que sait la gateway est fait de lignes en
base. En revanche, la **clé maîtresse du coffre** doit être la même sur tous
les pods, faute de quoi un secret scellé par l'un est illisible pour les
autres.

**Avant de commencer**, un PostgreSQL doit déjà tourner, joignable depuis chaque nœud, avec une
base vide et un utilisateur qui en est propriétaire. Les commandes ci-dessous l'appellent
`postgres`.

Les valeurs cluster du chart lisent l'URL de la base et la clé du coffre dans un Secret nommé
**`meerkat-state`** (clés `database-url` et `vault-key`) : créez-le sous ce nom. Les manifestes
écrits à la main sur [Cluster Kubernetes](/docs/deploy/kubernetes#sans-helm-les-mmes-objets)
sont une voie à part, avec leur propre Secret.

```bash
kubectl create secret generic meerkat-state \
  --from-literal=database-url='postgres://meerkat:PASSWORD@postgres:5432/meerkat?sslmode=require' \
  --from-literal=vault-key="$(openssl rand -hex 32)"

kubectl create secret generic meerkat-license --from-file=license=<le fichier envoyé par Softwarity>

helm install meerkat meerkat/meerkat -f https://meerkat.softwarity.dev/deploy/values-ee-cluster.yaml \
  --set admin.password='choose-one' --set license.existingSecret=meerkat-license
```

Le même cluster sans licence, pour l'essayer avant de l'acheter :
`-f https://meerkat.softwarity.dev/deploy/values-eval-cluster.yaml`, avec le même
Secret `meerkat-state`.

**Vérifier que cela marche.** `kubectl get pods -l app.kubernetes.io/instance=meerkat` liste
trois pods, chacun `1/1 Running`. Ouvrez la console par le même tunnel que ci-dessus, connectez-vous
en `admin`, et ouvrez **Infra, Topology** : l'écran montre trois instances sur un même
PostgreSQL. C'est là que l'on voit que les trois pods forment une seule gateway.

![Infra, Topology : trois instances prêtes d'une même gateway sur un PostgreSQL partagé, toutes synchronisées](img/console/topology.webp)

### Sur Docker Swarm

La même architecture se déploie avec une stack. Swarm interpole les trois valeurs au moment du
déploiement, à partir du shell qui déploie : elles ne figurent jamais dans le fichier. Le
PostgreSQL doit être joignable depuis les tâches de la gateway sous le nom d'hôte de l'URL, ici
`postgres`.

```bash
curl -fsSLO https://meerkat.softwarity.dev/deploy/stack.swarm.yml
export MEERKAT_DATABASE_URL='postgres://meerkat:PASSWORD@postgres:5432/meerkat?sslmode=require'
export MEERKAT_VAULT_KEY="$(openssl rand -hex 32)"   # une seule fois, puis conservez-la
export MEERKAT_ADMIN_PASSWORD='choose-one'
docker stack deploy -c stack.swarm.yml meerkat
```

**Vérifier que cela marche.** `docker service ls` montre `meerkat_meerkat` à `3/3`. Ouvrez
`http://<un nœud>:9090`, connectez-vous en `admin`, et ouvrez **Infra, Topology**.

La stack fait aussi tourner, sur chaque nœud, un proxy du socket Docker en lecture
seule (`docker-proxy`, `mode: global`), sur un réseau que seule la gateway rejoint.
Il laisse passer les lectures et refuse toute écriture. À travers lui, l'éditeur de
routes propose les services Swarm, et la liste des routes montre les répliques prêtes
et l'image de chaque cible, à partir des événements de chaque nœud : les événements
d'un conteneur ne viennent que du nœud qui l'exécute.

> [!NOTE] **Garder l'adresse du client.**
> Le fichier est livré avec ses ports sur le routing mesh (`mode: ingress`) et des mises à jour
> progressives en `order: start-first`. N'importe quel nœud répond, mais le mesh réécrit la
> source de la connexion : la gateway voit une adresse du mesh au lieu de celle de l'appelant,
> et ses limites par adresse, son journal d'accès et ses compteurs de connexion lisent la
> mauvaise. Les deux changements qui gardent l'adresse du client sont montrés ci-dessous.

Publiez les ports en `mode: host`, et libérez le port avant que la nouvelle tâche le prenne,
car une tâche démarrée d'abord trouverait le port encore occupé :

```yaml
services:
  meerkat:
    ports:
      - target: 8080
        published: 8080
        mode: host        # au lieu de : ingress
      - target: 9090
        published: 9090
        mode: host        # au lieu de : ingress
    deploy:
      update_config:
        order: stop-first # au lieu de : start-first
```

Le prix : un nœud ne répond que tant qu'une tâche de la gateway y tourne, donc ce qui est devant
(DNS, load balancer) liste ces nœuds-là, et chaque tâche s'interrompt un instant pendant une mise
à jour.

> [!WARNING]
> Trois pods sur le stockage embarqué sont trois gateways : trois jeux de
> routes, trois jeux de comptes, et une console qui montre celle des trois
> qu'a atteinte votre requête. Le chart refuse de générer cette architecture
> et indique quoi régler à la place.

## Les fichiers

Ce sont les fichiers du dépôt lui-même, copiés ici à chaque publication du
site : ce que vous téléchargez est ce que déploie la version publiée.

| Fichier | Usage |
|---|---|
| [index.yaml](/deploy/index.yaml) | Le dépôt Helm : `helm repo add meerkat https://meerkat.softwarity.dev/deploy`. Il liste toutes les versions publiées : `helm install` prend la plus récente, et `--version 1.9.0` (ou une version épinglée dans Argo CD, Flux ou Terraform) reste installable après la release suivante |
| [meerkat-chart.tgz](/deploy/meerkat-chart.tgz) | Le chart Helm, à installer tel quel |
| [values-ce-one-node.yaml](/deploy/values-ce-one-node.yaml) | Une gateway Community sur son volume |
| [values-ee-one-node.yaml](/deploy/values-ee-one-node.yaml) | Une gateway Enterprise, tunnel développeur ouvert |
| [values-ee-cluster.yaml](/deploy/values-ee-cluster.yaml) | Trois gateways Enterprise sur un PostgreSQL partagé, qui lisent le Secret `meerkat-state` |
| [values-eval-one-node.yaml](/deploy/values-eval-one-node.yaml) | Une gateway sans licence (évaluation), tunnel développeur ouvert |
| [values-eval-cluster.yaml](/deploy/values-eval-cluster.yaml) | Trois gateways sans licence (évaluation), sur un PostgreSQL partagé |
| [docker-compose.yml](/deploy/docker-compose.yml) | Une gateway Community, en une commande |
| [docker-compose.ee.yml](/deploy/docker-compose.ee.yml) | Une gateway Enterprise avec le tunnel |
| [stack.swarm.yml](/deploy/stack.swarm.yml) | Trois gateways sur Docker Swarm |

Le dépôt distribue le **chart**, pas les images : le cluster les télécharge
lui-même, depuis le registre que désignent les valeurs. Il n'y a qu'un chart
pour les deux éditions, et l'édition, c'est l'image :

- **Team et Enterprise** : `docker.io/softwarity/meerkat`, publique - c'est la
  valeur par défaut du chart, avec la licence dans un Secret nommé par
  `license.existingSecret`. Les fichiers `values-ee-*` le disent ; c'est toute
  la différence au moment de l'installation.
- **Évaluation** : la même image sans licence - tout ce que fait Enterprise,
  avec une mention d'évaluation, pas pour la production. Ce sont les fichiers
  `values-eval-*`.
- **Community** : `docker.io/softwarity/meerkat-ce`, publique, donnée dans
  `image.repository`. Le fichier `values-ce-*` la définit.

Chaque fichier est commenté ligne par ligne : ce que fait une variable, et ce
qu'il en coûte de l'oublier. Le détail de chaque variable se trouve sur la page
[Une gateway](/docs/deploy/one-gateway), et les manifestes Kubernetes
écrits en entier sur la page [Cluster Kubernetes](/docs/deploy/kubernetes).
