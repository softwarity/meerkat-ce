---
title: Une gateway
section: Déployer
order: 234
summary: Docker Compose et Helm pour une gateway unique sur son propre volume, et ce que décide chaque variable d'environnement.
---

# Une gateway

Un binaire, trois ports, et chaque port est un **plan** : une entrée distincte, avec son propre
public. Seul le premier a sa place sur Internet.

| Port | Plan | Qui l'atteint | Le publier ? |
|---|---|---|---|
| `8080` | **plan de données**, affiché **Application** dans Infra, Domains & TLS | vos utilisateurs : les applications, les pages de connexion | oui, derrière votre nom public |
| `9090` | **plan de contrôle**, affiché **Console** | les exploitants : la console d'administration, l'API d'administration, l'endpoint MCP | non : gardez-le en interne |
| `7070` | **plan interne**, affiché **Internal** | vos services : le JWKS, l'API du scheduler | jamais : les services du même réseau l'atteignent par son nom |
| `22222` | le tunnel développeur (Enterprise) | les machines de vos développeurs, en SSH | seulement là où vos développeurs l'atteignent |

C'est exactement pour cette raison que le chart en fait trois Services : un Ingress placé devant
vos applications ne doit pas pouvoir atteindre la console par accident, et publier la console ne
doit pas publier ce qu'appellent les backends.

Tout ce que sait la gateway - les routes, les comptes, le coffre scellé, les
certificats - se trouve dans un seul répertoire. Donnez-lui un volume, et la
gateway peut redémarrer sans rien perdre ; sauvegardez ce volume, et vous
avez sauvegardé la gateway.

## Docker Compose

::: steps
### Télécharger le fichier

```bash
curl -fsSLO https://meerkat.softwarity.dev/deploy/docker-compose.yml
```

### Démarrer avec un premier mot de passe

Le mot de passe est lu une seule fois, au premier démarrage, pour créer le compte nommé `admin`.
Le fichier refuse de démarrer sans lui.

```bash
MEERKAT_ADMIN_PASSWORD='choose-one' docker compose up -d
```

### Vérifier que la gateway répond

```bash
curl -s http://localhost:8080/readyz
```

La réponse est `{"status":"UP","version":"..."}`. Un `503` nomme ce qui n'est pas encore prêt.

### Se connecter à la console

Ouvrez **http://localhost:9090** et connectez-vous en `admin` avec le mot de passe choisi.

### Changer ce mot de passe

La variable reste dans l'historique de votre shell et dans l'environnement du conteneur. Ouvrez
**http://localhost:8080/profile/password**, connecté en `admin`, et choisissez-en un nouveau.

### Placer votre première route derrière

Suivez [Votre première route](/docs/start/first-route).
:::

Le fichier Community, en entier :

```yaml
services:
  meerkat:
    image: docker.io/softwarity/meerkat-ce:latest
    ports:
      - "8080:8080"   # plan de données
      - "9090:9090"   # plan de contrôle - gardez celui-ci en interne
    environment:
      # Lu UNE SEULE FOIS, au premier démarrage, pour créer le compte admin.
      MEERKAT_ADMIN_PASSWORD: ${MEERKAT_ADMIN_PASSWORD:?set a password for the first admin}
      # Le runtime, à travers le proxy en lecture seule ci-dessous.
      DOCKER_HOST: tcp://docker-proxy:2375
    networks: [default, runtime]
    volumes:
      - meerkat-data:/data
    restart: unless-stopped

  # Le socket Docker derrière un filtre qui refuse toute écriture.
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

Le proxy permet à la gateway de lire le runtime sans pouvoir agir dessus : l'éditeur
de routes propose les conteneurs qu'il trouve, et la liste des routes montre si chaque
cible tourne et sur quelle image, d'après les événements de Docker (voir
[Santé des upstreams](/docs/operations/upstream-health)). Monter le socket dans la
gateway elle-même donnerait l'hôte entier à quiconque contrôle la gateway. Sans le
proxy, la gateway fonctionne comme avant, sans l'un ni l'autre.

> [!NOTE] **Garder l'adresse du client.**
> Avec `docker compose up` sur un seul hôte, il n'y a rien à faire : l'adresse de l'appelant
> arrive jusqu'à la gateway. Sur **Swarm** (`docker stack deploy`), un port publié en syntaxe
> courte passe par le routing mesh, qui réécrit la source de la connexion, et les limites par
> adresse, le journal d'accès et les compteurs de connexion lisent la mauvaise adresse. La
> correction est sur [Quelle architecture déployer](/docs/deploy/shapes#sur-docker-swarm).

## Ouvrir le tunnel développeur

Le tunnel branche la machine d'un développeur sur votre stack : un service
qu'il exécute sur son portable répond, pour lui, sous son nom dans le cluster,
et tout le reste continue de s'adresser à ce service comme s'il était toujours
déployé. C'est [plug](https://github.com/softwarity/plug), compilé dans la
gateway - avec l'image Community, plug tourne à côté de la gateway, ce
qui est son mode par défaut et ne demande rien à Meerkat. La page
[Mode développement](/product/dev-mode) explique à quoi sert l'ensemble.

Le déployer n'ouvre encore rien. Cinq étapes, dans cet ordre :

1. Lancez l'**image Enterprise** avec le port **22222** publié. Le fichier ci-dessous le fait.
2. Donnez le runtime à la gateway : le socket Docker monté (Docker), ou `plug.enabled: true`
   (Helm, la valeur par défaut).
3. Dans la console, ouvrez **Infra, Plug**, activez **Open the developer tunnel**, et
   renseignez **The address developers use** : l'hôte et le port que joignent leurs machines.
4. Donnez la capacité `dev` à chaque développeur : **Application, Users**, le badge `dev` dans
   la colonne **Capabilities**. Root l'a toujours.
5. Chaque développeur dépose sa clé publique SSH sur son propre profil, à `/profile/dev/key`
   sur le plan de données.

L'interrupteur du tunnel est livré désactivé. Une fois activé, l'écran dit ce que fait le
tunnel : **Listening on port 22222 in the container** quand il marche, ou la condition qui
manque. Voir [Plug](/docs/operations/plug) pour les commandes que lancent les développeurs.

![Infra, Plug : l'interrupteur du tunnel, l'adresse qu'utilisent les développeurs, et qui détient la capacité développeur](img/console/plug.webp)

Le fichier Enterprise diffère du fichier Community par plus que son image. Il publie le port
`22222`, monte le socket Docker **directement dans la gateway, en écriture**, et n'a **ni
service `docker-proxy` ni réseau `runtime`** : le tunnel doit agir sur le runtime, pas seulement
le lire, donc la gateway parle elle-même au socket. L'image est publique ; la licence est ce
qu'apporte un accord commercial - voir [les éditions](/product/editions).

```yaml
services:
  meerkat:
    image: ${MEERKAT_IMAGE:-docker.io/softwarity/meerkat:latest}
    ports:
      - "8080:8080"
      - "9090:9090"
      - "22222:22222"   # le tunnel développeur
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
> Monter le socket, c'est accorder un vrai pouvoir. Quiconque peut agir au nom
> de ce conteneur peut agir sur ce démon Docker. Montez-le sur les hôtes
> auxquels vos développeurs ont déjà accès en confiance, et nulle part
> ailleurs. Sans lui, la gateway fonctionne exactement comme avant : le
> tunnel écrit une ligne indiquant la ressource qui lui manque, et la
> gateway sert comme d'habitude.

Le fichier publié [docker-compose.ee.yml](/deploy/docker-compose.ee.yml) prend son
image dans `MEERKAT_IMAGE`, pour épingler une version :

```bash
MEERKAT_IMAGE=docker.io/softwarity/meerkat:1.23.0 docker compose -f docker-compose.ee.yml up -d
```

### Avant la licence

Sans licence, le même fichier est l'**évaluation** : tout ce que fait
Enterprise, avec une mention d'évaluation sur ses pages et dans sa console -
sans licence pour la production. Rien à changer pour l'essayer.

Pour installer la licence envoyée par Softwarity, au choix :

- **dans la console** : ouvrez **Meerkat, License**, cliquez sur **Change license**, collez le
  fichier, déposez-le ou utilisez **Choose a file**, puis **Save**. Elle est vérifiée avant
  d'être enregistrée ;
- **depuis un fichier** : montez-le et pointez `MEERKAT_LICENSE_FILE` dessus (exemple
  ci-dessous). Avec Helm, créez un Secret et passez `license.existingSecret`, comme sur
  [Quelle architecture déployer](/docs/deploy/shapes#une-gateway-enterprise). Une licence montée
  est la seule que la console affiche, et elle n'en accepte pas d'autre.

Dans les deux cas, la gateway devient Team ou Enterprise sans redémarrage, et l'écran License
montre l'édition, le titulaire de la licence et ce qu'elle couvre.

```yaml
services:
  meerkat:
    environment:
      MEERKAT_LICENSE_FILE: /run/secrets/meerkat-license
    volumes:
      - ./meerkat-license.txt:/run/secrets/meerkat-license:ro
```

![Meerkat, License : l'édition, le titulaire et ce que couvre la licence](img/console/license.webp)

## Kubernetes, avec Helm

Une gateway sur son propre volume - l'architecture ci-dessous. Plusieurs instances de la
gateway au service d'une même installation forment un autre ensemble d'objets (pas de volume,
une base de données partagée, trois répliques), qui a sa propre page :
[Cluster Kubernetes](/docs/deploy/kubernetes), avec les manifestes et avec la partie que
personne n'écrit - comment éviter que le point d'entrée ne devienne un point de défaillance
unique.

```bash
helm repo add meerkat https://meerkat.softwarity.dev/deploy

# Community :
helm install meerkat meerkat/meerkat \
  --set image.repository=docker.io/softwarity/meerkat-ce \
  --set admin.password='your-first-password'

# Team ou Enterprise, tunnel ouvert (`plug.enabled` vaut déjà true),
# avec la licence dans un Secret :
kubectl create secret generic meerkat-license --from-file=license=<le fichier envoyé par Softwarity>
helm install meerkat meerkat/meerkat \
  --set license.existingSecret=meerkat-license \
  --set admin.password='your-first-password'

# Évaluation : la même, sans licence. Tout ce que fait Enterprise, pas pour la production.
helm install meerkat meerkat/meerkat \
  -f https://meerkat.softwarity.dev/deploy/values-eval-one-node.yaml \
  --set admin.password='your-first-password'
```

Le chart nomme ses objets d'après la release : avec la release `meerkat`, les Services sont
`meerkat-meerkat` (plan de données), `meerkat-meerkat-admin` (console) et
`meerkat-meerkat-internal`. La console n'est pas publiée : atteignez-la par un tunnel, puis
ouvrez **http://localhost:9090** et connectez-vous en `admin` :

```bash
kubectl port-forward svc/meerkat-meerkat-admin 9090:9090
```

`helm install` affiche la même commande avec votre release et votre namespace. Un tunnel est
lié à un seul pod, donc un déploiement y met fin : relancez-le.

Ce que le chart accorde au ServiceAccount de cette gateway pour le tunnel développeur,
**dans son propre namespace uniquement**, c'est ce dont l'agent a besoin, et rien de plus :

| Sur | Verbes | Pour |
|---|---|---|
| `services` | get, list, create, update, patch, delete | faire pointer un nom du cluster vers la machine d'un développeur, puis le rétablir |
| `endpoints` | get, create, update, delete | l'adresse derrière ce nom |
| `endpointslices` | list, deletecollection | supprimer la slice que Kubernetes garde pour le pod déployé derrière un Service à port nommé - sans cela, une requête sur deux atteint encore ce pod |
| `deployments`, `statefulsets` | get, list, patch | remplacer les pods d'un workload par le remplaçant le temps d'une session puis les remettre, son propre redémarrage, et le nettoyage qui rétablit un workload mis de côté |
| `pods` | get, list, create, delete | hériter de l'environnement du service remplacé, et faire tourner - le temps d'une session - le pod qui sert ses volumes à la machine du développeur |
| `pods/exec` | get, create | lire cet environnement dans le pod mis de côté, comme le fait mirrord |
| `persistentvolumeclaims` | get | refuser un volume `ReadWriteOncePod` en donnant la raison, plutôt qu'avec un pod qui ne démarre jamais |

`pods/exec` est le plus large des sept : dans ce namespace, il revient à exécuter du code dans
les pods, et lire un environnement qu'un pod a **déjà résolu**, c'est lire les secrets qu'il a
résolus. C'est aussi pourquoi l'agent ne demande jamais `get secrets`. Il ne voit aucun autre
namespace, et la liste est celle de plug lui-même (`deploy/plug-k8s.yaml` dans ce dépôt) : un
droit dont l'agent aurait eu besoin depuis serait découvert au moment où quelqu'un utilise la
fonction, c'est-à-dire au pire moment.

Ces droits **suivent le tunnel**, et non un interrupteur qui leur serait propre. Le tunnel peut
s'ouvrir - il le fait dès que **Open the developer tunnel** est activé dans **Infra, Plug** et
qu'un compte détient la capacité `dev` - et le déploiement accorde donc ce qu'on pourra lui
demander d'utiliser. C'est pourquoi `plug.enabled` vaut **true** par défaut : la situation
inverse - le tunnel ouvert, les droits absents - est la seule combinaison qui ne peut pas
fonctionner, avec un agent qui répète chaque minute qu'il ne peut pas faire son travail.
`plug.enabled: false` refuse quand même purement et simplement ces droits, pour une
installation qui veut la surface développeur sans le tunnel.

Sur OpenShift ou OKD, le chart s'installe tel quel, sous la SCC par défaut - voir [OpenShift et OKD](/docs/deploy/kubernetes#openshift-et-okd) avant de surcharger son contexte de sécurité.

## Derrière un proxy ou un load balancer

La plupart des gateways ne sont pas jointes directement : un contrôleur Ingress, nginx,
Traefik, un load balancer de cloud ou un CDN se tient devant. La gateway apprend alors qui est
l'appelant par deux en-têtes qu'écrit ce proxy, `X-Forwarded-For` (l'adresse de l'appelant) et
`X-Forwarded-Proto` (le navigateur était-il en https). N'importe qui peut écrire un en-tête :
la gateway ne les croit donc **que venant d'un proxy de confiance**. Cela décide de chaque
compteur par adresse (échecs de connexion, réinitialisations de mot de passe, limite de débit
par adresse d'une route), de l'adresse que montrent l'historique des connexions et l'audit, de
l'attribut `Secure` d'un cookie de session, et de la redirection du port en clair vers https.

Trouvez votre situation, puis réglez-la dans **Infra, Domains & TLS**, sur l'onglet du plan
concerné (**Application** pour vos utilisateurs, **Console** pour les exploitants) :

| Votre situation | Ce qu'il faut choisir dans Infra, Domains & TLS |
|---|---|
| Jointe directement, depuis Internet ou par des personnes d'un réseau local | **HTTPS served by** : **Meerkat**, et déclarez les **Public names** du plan. Aucun en-tête transmis n'est cru : chaque adresse est celle de la connexion |
| Derrière un Ingress, nginx ou un proxy qui joint la gateway depuis une adresse privée | **A proxy in front**, déclarez les **Public names**, laissez **Proxy addresses (optional)** vide |
| Derrière un CDN ou un load balancer de cloud qui joint la gateway depuis des adresses publiques | **A proxy in front**, déclarez les **Public names**, et saisissez dans **Proxy addresses (optional)** les plages que publie le fournisseur, plus tout proxy privé entre lui et la gateway |

![Infra, Domains & TLS, onglet Application : HTTPS served by A proxy in front, deux noms publics, et Proxy addresses laissé vide](img/console/tls-proxied.webp)

Ce que chaque réglage fait croire au plan (voir
[Qui sert les noms publics](/docs/console/tls#qui-sert-les-noms-publics)) :

| Ce que dit le plan | De qui il croit les `X-Forwarded-*` |
|---|---|
| rien encore, ou **Meerkat** sans nom déclaré | le défaut : boucle locale et plages privées |
| **Meerkat**, avec des noms publics déclarés | **personne** : rien ne se tient devant, donc un pair qui écrit `X-Forwarded-For` est un appelant qui choisit sa propre adresse |
| **A proxy in front**, **Proxy addresses (optional)** laissé vide | le défaut : boucle locale et plages privées |
| **A proxy in front**, avec des **Proxy addresses** nommées | ces adresses seulement - plages CIDR ou adresses seules |

Le plan interne, qu'aucun navigateur ne joint, garde le défaut. Un nom que sert un
proxy placé devant est aussi su en https sans aucun en-tête : la requête qui le nomme a
atteint le navigateur en HTTPS, sur la parole de l'opérateur.

::: details Comment la gateway décide, ce que reçoit le service derrière, et ce qui se passe quand c'est faux
**Le défaut.** Là où rien d'autre n'a été dit, la gateway regarde l'adresse de l'autre bout de
la connexion - le pair TCP :

- un pair **de boucle locale ou privé** (`127.0.0.0/8`, `::1`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7`) est un proxy : ses en-têtes sont crus. C'est l'Ingress d'un cluster Kubernetes, le pont Docker, un réseau compose, un nginx sur la même machine ;
- tout **autre** pair est un inconnu : ses en-têtes `X-Forwarded-*` sont ignorés, et sa propre adresse est celle de l'appelant.

La plage du NAT des opérateurs (`100.64.0.0/10`) n'est pas de confiance - c'est là que vivent
les appareils des abonnés, un réseau Tailscale par exemple, pas des proxys -, pas plus que le
lien local.

**Plusieurs proxys.** `X-Forwarded-For` se lit de droite à gauche : chaque saut de confiance est
sauté, et la première adresse qui n'en est pas un est l'appelant. Ce que l'appelant a écrit plus
à gauche n'est jamais lu.

**Nommer les adresses du proxy.** Un load balancer de cloud qui ne passe pas par un réseau privé
joint les backends depuis des plages publiques (ceux de Google Cloud depuis `130.211.0.0/22` et
`35.191.0.0/16`, par exemple). La liste **remplace** les plages privées au lieu de s'y ajouter :
nommez aussi le proxy privé s'il y en a un entre le load balancer et la gateway. Une valeur qui
n'est ni une adresse ni une plage est refusée à l'enregistrement, avec un exemple de ce qui
l'est.

**Ce que reçoit le service derrière** est ce que la gateway croit, jamais plus :

- `X-Forwarded-Proto` vaut `https` quand le port HTTPS de la gateway a reçu la requête, que la
  requête nommait un nom public servi par un proxy placé devant, ou qu'un proxy de confiance a
  dit que celle du navigateur l'était - un service derrière un Ingress qui termine le TLS
  construit donc des liens `https://` ;
- `X-Forwarded-For` est la chaîne de confiance suivie de l'adresse du proxy, ou, venant d'un
  inconnu, sa seule adresse ;
- `X-Forwarded-Host` est l'hôte par lequel la gateway a été jointe ;
- `Forwarded` (RFC 7239) dit les trois mêmes choses en un seul élément,
  `for=<appelant>;host=<hôte>;proto=<schéma>`.

**Ce qui se passe quand c'est faux.**

- **Trop étroit** (le load balancer n'est pas de confiance) : chaque appelant est compté comme le load balancer. Les échecs de connexion d'une personne freinent tout le monde, l'historique et l'audit montrent l'adresse du load balancer pour tous, et derrière un load balancer qui termine TLS la gateway croit le navigateur en http - les cookies perdent `Secure` et la redirection vers https boucle.
- **Trop large** (l'adresse d'un appelant est de confiance) : cet appelant peut écrire l'adresse de son choix dans `X-Forwarded-For`, s'offrir un budget neuf à chaque requête et traverser tous les compteurs, et choisir l'adresse que l'audit enregistre.

L'audit ne montre jamais seulement ce qu'un en-tête prétendait : quand l'adresse vient d'un
proxy, la ligne garde les deux - `203.0.113.5 via 10.42.0.15`.
:::

## La surface développeur en production

L'outillage, la documentation des API, le mode de test des interfaces et le
tunnel suivent la capacité `dev` de chaque compte - root l'a toujours - et le
tunnel son propre interrupteur dans **Infra, Plug**, sur une gateway de
production comme ailleurs. Pour les fermer sur une gateway de production,
**Remove developer mode** dans **Application, Users** retire la capacité à tous
les comptes sauf root, en une fois. Rien dans l'environnement ne passe
par-dessus.

Les comptes sont stockés : une sauvegarde restaurée ou une base copiée depuis la
préproduction emporte leurs capacités avec eux.

## Ce que fait chaque variable

Les variables que règle habituellement un déploiement. La liste complète, avec l'option de ligne
de commande de chacune, est sur
[Installer](/docs/start/install#ce-que-la-gateway-lit-au-dmarrage).

| Variable | Valeur par défaut | Ce qu'elle décide |
| --- | --- | --- |
| `MEERKAT_ADMIN_PASSWORD` | - | Le mot de passe du premier compte, `admin`, au PREMIER démarrage uniquement. Elle n'est plus jamais lue ensuite. |
| `MEERKAT_DATA` | `data` (`/data` dans l'image) | L'endroit où la gateway conserve tout ce qu'elle sait. |
| `MEERKAT_ADDR` / `MEERKAT_ADMIN_ADDR` | `:8080` / `:9090` | Le plan de données et le plan de contrôle. Un port en clair éteint dans **Infra, Domains & TLS**, celui du plan interne compris, continue d'écouter, sur `127.0.0.1` seulement - voir [Couper le port en clair](/docs/operations/tls#couper-le-port-en-clair). |
| `MEERKAT_INTERNAL_ADDR` / `MEERKAT_INTERNAL_TLS_ADDR` | `:7070` / `:7443` | Le plan interne : le JWKS et l'API du scheduler, pour les services placés derrière la gateway. Jamais publié ; son port HTTPS s'ouvre quand un certificat y est placé. |
| `MEERKAT_TLS_ADDR` / `MEERKAT_ADMIN_TLS_ADDR` | `:8443` / `:9443` | Les ports HTTPS, ouverts dès qu'un certificat existe pour un nom. En posséder un, c'est cela l'activation - aucun interrupteur ne peut dire "activé" alors que rien n'est servi. |
| `MEERKAT_DATABASE_URL` | - | Un PostgreSQL externe à la place du stockage embarqué. Édition Enterprise, et condition préalable à un [cluster](/docs/deploy/kubernetes). |
| `MEERKAT_VAULT_KEY` | un fichier dans le répertoire de données | La clé maîtresse du coffre. Elle doit être fournie, et identique, sur chaque nœud d'un cluster. |
| `MEERKAT_VAULT_KEY_PREVIOUS` | - | La clé que remplace un renouvellement, pour que les secrets scellés avec elle restent lisibles. Voir [La renouveler](/docs/operations/vault#la-renouveler). |
| `MEERKAT_LICENSE_FILE` | - | Le fichier de licence envoyé par Softwarity, monté. Relu à chaque consultation : un fichier mis à jour sur place ne demande pas de redémarrage. Image Enterprise uniquement. |
| `MEERKAT_TENANCY` | `single` | `single` (un seul tenant implicite) ou `multi` (plusieurs tenants, Enterprise). Se choisit une fois, au premier démarrage ; c'est ensuite la console qui en décide. |
| `MEERKAT_CONFIG_FILE` | - | Une configuration YAML ou JSON qui amorce une gateway **vide** à son premier démarrage. |
| `MEERKAT_VAULT_FILE`, `MEERKAT_VAULT_PASSPHRASE` ou `MEERKAT_VAULT_PASSPHRASE_FILE` | - | Un fichier de coffre chiffré ingéré une fois, et sa phrase de passe. |
| `MEERKAT_PLUG_ADDR` | `:22222` | Change le port du tunnel développeur. Elle ne le désactive pas : c'est le rôle de l'interrupteur **Infra, Plug**, ou de la fermeture de la surface développeur. |
| `MEERKAT_LOG_LEVEL` | `info` | `debug`, `info`, `warn` ou `error`. L'écran **Logs** de la console le change à chaud, pour un temps. |
| `MEERKAT_LOG_FORMAT` | text | `json` ou `text`, pour ce qui est écrit avant que la gateway ait lu ses réglages. |
| `MEERKAT_UPDATE_FEED` | le fichier public de Softwarity | Où la vérification des mises à jour lit la liste des versions. La vérification reste éteinte tant que root ne l'active pas. |

> [!NOTE] **Retirées.**
> `MEERKAT_PRODUCTION` et `MEERKAT_TRUSTED_PROXIES` ne sont plus lues : posées, chacune ne fait
> qu'écrire un avertissement. La surface développeur se règle dans la console (voir
> [La surface développeur en production](#la-surface-dveloppeur-en-production)), et de qui les
> en-têtes transmis sont crus se dit plan par plan dans **Infra, Domains & TLS** (voir
> [Derrière un proxy ou un load balancer](#derrire-un-proxy-ou-un-load-balancer)). La valeur
> `trustedProxies` du chart a disparu aussi : le chart refuse le rendu tant qu'elle est posée.
