---
title: Cluster Kubernetes
section: Déployer
order: 235
summary: Plusieurs instances de la gateway pour une même installation : l'installation avec Helm, le Deployment, les trois Services, l'Ingress, et comment éviter que le point d'entrée ne devienne un point de défaillance unique.
---

# Cluster Kubernetes

Plusieurs instances de la gateway au service d'une même installation, devant les mêmes applications.
Toute l'architecture découle d'une propriété du produit : les nœuds ne se parlent jamais.
Toute la coordination passe par la base de données qu'ils partagent, et c'est ce qui permet
à un déploiement Kubernetes de rester un déploiement ordinaire.

Vous déployez un Deployment de trois répliques, trois Services ClusterIP (un par plan : données,
contrôle, interne), un Ingress devant le plan de données, et un PostgreSQL externe. Pas de
StatefulSet, pas de Service headless, pas de PersistentVolumeClaim, pas de sidecar, pas de
Redis.

C'est une capacité Enterprise : l'image Community n'embarque aucun pilote PostgreSQL, si bien
qu'une URL de base y reçoit une phrase qui nomme ce qui est disponible plutôt qu'une erreur de
pilote. Sans licence, l'image Enterprise tourne en évaluation.

## Installer le cluster avec Helm

::: steps
### Avoir un PostgreSQL que chaque nœud atteint

Une base vide et un utilisateur qui en est propriétaire. Pointez vers un nom qui suit le primaire
plutôt que vers un seul hôte : voir [Le point fragile, c'est la base](#le-point-fragile-cest-la-base).

### Créer le Secret d'état

Les valeurs cluster du chart lisent l'URL de la base et la clé maîtresse du coffre dans un
Secret nommé `meerkat-state`. La clé du coffre doit être la même sur tous les pods : générez-la
une fois, et gardez-en une copie là où vous gardez vos clés - la perdre, c'est perdre tous les
secrets du coffre.

```bash
kubectl create secret generic meerkat-state \
  --from-literal=database-url='postgres://meerkat:PASSWORD@postgres.data.svc:5432/meerkat?sslmode=require' \
  --from-literal=vault-key="$(openssl rand -hex 32)"
```

### Créer le Secret de licence

Sautez cette étape pour une évaluation, et utilisez plutôt `values-eval-cluster.yaml` ci-dessous.

```bash
kubectl create secret generic meerkat-license --from-file=license=<le fichier envoyé par Softwarity>
```

### Installer le chart

Le premier mot de passe admin est une valeur du chart (`admin.password`), ou un Secret à vous
nommé par `admin.existingSecret`.

```bash
helm repo add meerkat https://meerkat.softwarity.dev/deploy
helm install meerkat meerkat/meerkat \
  -f https://meerkat.softwarity.dev/deploy/values-ee-cluster.yaml \
  --set admin.password='choose-one' \
  --set license.existingSecret=meerkat-license
```

### Vérifier que cela marche

```bash
kubectl get pods -l app.kubernetes.io/instance=meerkat
kubectl port-forward svc/meerkat-meerkat-admin 9090:9090
```

La première commande liste trois pods, chacun `1/1 Running`. Le tunnel ouvert, allez sur
**http://localhost:9090**, connectez-vous en `admin`, et ouvrez **Infra, Topology** : trois
instances sur un même PostgreSQL, synchronisées.
:::

![Infra, Topology : trois instances prêtes d'une même gateway sur un PostgreSQL partagé, toutes synchronisées](img/console/topology.webp)

Le chart nomme ses objets d'après la release : avec la release `meerkat`, les Services sont
`meerkat-meerkat` (plan de données), `meerkat-meerkat-admin` (console) et
`meerkat-meerkat-internal` (plan interne), sous la forme `<release>-meerkat-...`. Les
manifestes écrits à la main plus bas s'appellent `meerkat`, `meerkat-admin` et
`meerkat-internal`.

Placez ensuite un Ingress devant le plan de données ([L'Ingress](#lingress)), et assurez-vous
que plus d'une machine peut répondre sur votre adresse publique
([Ce qui se trouve devant](#ce-qui-se-trouve-devant)).

## Pourquoi c'est construit ainsi

**Un Deployment, pas un StatefulSet.** Un StatefulSet donne aux pods un nom stable, un ordre
stable et un volume à eux, pour qu'ils se trouvent et gardent leur propre état. Meerkat n'a
besoin d'aucun des trois. Un nœud ne s'adresse jamais à un autre : quand l'un écrit une route,
il incrémente une version en base et envoie un NOTIFY, et les autres l'entendent sur la
connexion qu'ils tiennent déjà. C'est LISTEN/NOTIFY de PostgreSQL, et c'est pourquoi PostgreSQL
est la seule option externe. Pas de pair-à-pair, pas de quorum, pas de liste de graines : passer
à l'échelle, c'est un nombre, et un pod en vaut un autre.

**Aucune affinité de session à demander.** Les sessions vivent en base. Chaque nœud garde un
cache de cinq secondes, invalidé par les mêmes notifications, si bien qu'une révocation sur le
nœud A n'est pas servie périmée par le nœud B. Une requête peut arriver sur n'importe quelle
réplique, et une mise à jour progressive n'emporte aucune session. Le compteur anti-force brute
est en base lui aussi : cinq tentatives sont cinq pour l'installation où qu'elles arrivent, et
non cinq par pod.

**Ce qui reste par nœud.** Les limites de débit comptent en mémoire, par nœud : N nœuds
autorisent jusqu'à N fois la limite - la console le dit là où le nombre se saisit. Un message en
direct publié sur un nœud atteint les pages ouvertes sur les autres.

**Un PostgreSQL qu'elles partagent.** Le stockage embarqué est un fichier que possède un seul
processus. Faites-y pointer trois pods et vous avez trois gateways indépendantes : trois jeux de
routes, trois jeux de comptes, et une console qui montre celle qu'a atteinte votre requête. Rien
ne paraît cassé côté binaire. Un cluster commence donc par `MEERKAT_DATABASE_URL` pointée vers
un PostgreSQL que chaque nœud atteint, et rien d'autre à faire tourner : les notifications sont
le bus, et un verrou consultatif est l'exclusion dont le produit a besoin.

**Le répertoire de données, et la seule chose qui n'est pas en base.** Le répertoire désigné par
`MEERKAT_DATA` est toujours créé, mais routes, comptes, sessions, piste d'audit et certificats
sont des lignes : un emptyDir suffit. L'exception est la clé maîtresse du coffre. Elle scelle ce
qui est DANS la base, donc elle n'y est pas gardée. Livré à lui-même, chaque pod générerait sa
propre clé dans son propre emptyDir, et un secret scellé par un nœud serait illisible pour les
autres - un mot de passe d'upstream qui marche sur une réplique sur trois. D'où
`MEERKAT_VAULT_KEY`, identique sur chaque pod, depuis le même Secret.

## Sans Helm : les mêmes objets

Les manifestes ci-dessous sont la même chose écrite à la main, pour un cluster qui n'utilise pas
Helm. C'est une voie à part : leur Secret s'appelle `meerkat` et porte aussi le mot de passe
admin, ce qui n'est **pas** ce que lit le chart (le chart lit `meerkat-state`, et prend le mot de
passe admin dans `admin.password` ou `admin.existingSecret`).

### Le Secret

Trois valeurs, créées par une commande plutôt que versionnées. Un manifeste contenant un
champ en base64 est un secret dans git, et le base64 n'est pas du chiffrement.

```bash
# Trois valeurs, et aucune n'a sa place dans git.
kubectl create secret generic meerkat \
  --from-literal=database-url='postgres://meerkat:PASSWORD@postgres.data.svc:5432/meerkat?sslmode=require' \
  --from-literal=admin-password='the-first-admin-password' \
  --from-literal=vault-key="$(openssl rand -hex 32)"
```

`MEERKAT_ADMIN_PASSWORD` n'est lue qu'au PREMIER démarrage, pour créer le compte `admin` : le
premier pod qui y parvient le crée, les autres le trouvent déjà en place. Une fois que vous vous
êtes connecté et que vous avez créé votre propre compte, elle peut être retirée du Secret.

### Le Deployment

Les deux sondes existent sur les deux ports, et elles ne sont pas interchangeables :

- **`/healthz` est la liveness** et répond UP sans condition. Cette sonde décide s'il faut tuer
  le processus : une sonde qui échouerait parce que la base est injoignable transformerait un
  incident passager de la base en redémarrage simultané de tous les nœuds.
- **`/readyz` est la readiness**. Elle interroge le stockage et vérifie que la table de routage
  a été compilée, et répond 503 en nommant celui des deux qui manque. Un nœud qui accepte des
  connexions sans avoir encore compilé sa table répond 404 à tout.

La règle qui en découle : tout ce qui envoie du trafic sonde `/readyz`, jamais `/healthz`.

Les sondes sont une commande lancée dans le conteneur,
`/meerkat health http://127.0.0.1:8080/healthz` (`/readyz` pour la readiness), qui sort en 0 sur
une réponse 2xx. Le port en clair d'un plan peut être éteint dans **Infra, Domains & TLS**, et il
n'écoute alors plus que sur la boucle locale : le kubelet ne le joindrait plus, la commande de la
gateway le joint toujours. Le chart fait de même - voir
[Couper le port en clair](/docs/operations/tls#couper-le-port-en-clair).

::: details Le Deployment complet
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
      # Rien de local à transmettre : le nouveau pod peut donc servir avant
      # que l'ancien ne parte. Aucune session n'est perdue et aucune
      # configuration n'est manquée.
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
      # Le ServiceAccount auquel s'appliquent les droits ci-dessous (voir
      # "Optionnel : laisser la gateway voir le namespace"). Sans droit, il ne
      # lit rien.
      serviceAccountName: meerkat
      # Trois pods sur une seule machine : il suffit d'une machine perdue
      # pour ne plus avoir de gateway du tout.
      topologySpreadConstraints:
        - maxSkew: 1
          topologyKey: kubernetes.io/hostname
          whenUnsatisfiable: ScheduleAnyway
          labelSelector:
            matchLabels:
              app.kubernetes.io/name: meerkat
      containers:
        - name: meerkat
          # La base externe est une capacité Enterprise : l'image Community
          # n'embarque aucun pilote PostgreSQL. Épinglez une version plutôt
          # que de suivre "latest" sur ce qui tient votre porte d'entrée. Sans
          # licence elle tourne en évaluation, avec une mention - pas pour la
          # production ; une licence collée dans la console, ou montée avec
          # MEERKAT_LICENSE_FILE, en fait une Team ou une Enterprise.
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
            # La base partagée. C'est cette seule ligne qui fait de trois
            # pods une gateway au lieu de trois gateways.
            - name: MEERKAT_DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: meerkat
                  key: database-url
            # La clé maîtresse du coffre, LA MÊME sur tous les pods. Elle
            # scelle ce qui est dans la base, elle n'y est donc pas rangée.
            # Sans elle, chaque pod génère la sienne et ne lit aucun des
            # secrets des autres.
            - name: MEERKAT_VAULT_KEY
              valueFrom:
                secretKeyRef:
                  name: meerkat
                  key: vault-key
            # Lu UNE SEULE FOIS, au premier démarrage, pour créer le compte
            # admin.
            - name: MEERKAT_ADMIN_PASSWORD
              valueFrom:
                secretKeyRef:
                  name: meerkat
                  key: admin-password
          # Les trois sondes tournent DANS le conteneur, sur la boucle locale :
          # l'image n'a pas de shell, c'est donc le binaire de la gateway qui
          # interroge. Un port en clair éteint sur Domains & TLS n'écoute plus
          # que sur 127.0.0.1 - hors de portée du kubelet, jamais de cette
          # commande.
          #
          # STARTUP : le stockage est ouvert et migré avant l'ouverture des
          # ports. Jusqu'à deux minutes pour cela, avant que la vivacité ne
          # compte.
          startupProbe:
            exec: { command: ["/meerkat", "health", "http://127.0.0.1:8080/healthz"] }
            periodSeconds: 2
            failureThreshold: 60
          # LIVENESS : ce processus sert-il encore ? Elle répond UP sans rien
          # regarder, et c'est la bonne réponse - cette liveness probe décide s'il
          # faut TUER le processus.
          livenessProbe:
            exec: { command: ["/meerkat", "health", "http://127.0.0.1:8080/healthz"] }
            periodSeconds: 10
          # READINESS : ce nœud peut-il prendre une requête maintenant ? Elle
          # vérifie le stockage et la table de routage compilée, et répond
          # 503 en nommant celui des deux qui a échoué. C'est celle-ci qu'un
          # load balancer doit sonder.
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
        # Avec une base partagée, ce répertoire ne contient rien qui doive
        # survivre au pod : pas de PersistentVolumeClaim, et donc pas de
        # volume ReadWriteOnce à faire passer d'une machine à une autre.
        - name: data
          emptyDir: {}
```
:::

## Trois Services, parce qu'il y a trois plans

Le port 8080 est le plan de données - vos applications, les pages de connexion, le canal
temps réel. Le port 9090 est le plan de contrôle - la console d'administration, l'API
d'administration et l'endpoint MCP auquel s'adresse un agent. Le port 7070 est le plan
interne - ce qu'appellent les services placés derrière la gateway. Seul le premier a sa
place sur Internet, et c'est exactement pour cette raison qu'il y a trois Services : un
Ingress placé devant vos applications ne doit pas pouvoir atteindre la console par
accident, publier la console ne doit pas publier ce qu'appellent les backends, et un
Service unique à plusieurs ports n'en est qu'à une annotation.


::: details Les trois Services
```yaml
# Le plan de données : ce qu'atteignent vos utilisateurs.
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
# Le plan de contrôle : la console, l'API d'administration et l'endpoint MCP.
# Un SECOND Service, à dessein : un Ingress placé devant les applications n'a
# alors aucun moyen d'atteindre la console par accident.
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
# Le plan interne : le JWKS et l'API du scheduler, pour les services de ce
# cluster. Un TROISIÈME Service, jamais derrière un Ingress : publier la console
# ne doit pas publier ce qu'appellent les backends.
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

**Atteindre la console.** Pour un usage occasionnel, un tunnel : il arrive sur la boucle locale
du pod, et répond donc encore une fois le port en clair de la console éteint dans Domains & TLS.
Quand une équipe en a besoin tous les jours, un second Ingress sur un contrôleur réservé au
réseau interne, ou sur le même contrôleur restreint par adresse source et par certificat client.
Jamais sur le même hôte public que les applications.

```bash
kubectl port-forward service/meerkat-meerkat-admin 9090:9090   # Helm, release "meerkat"
kubectl port-forward service/meerkat-admin 9090:9090           # les manifestes ci-dessus
```

**Le plan interne** est ce qu'appellent vos services. Avec la release Helm `meerkat`, l'hôte est
`meerkat-meerkat-internal` ; avec les manifestes ci-dessus, `meerkat-internal` :

- `http://meerkat-meerkat-internal:7070/.well-known/jwks.json` pour vérifier le [JWT d'identité](/docs/auth/service-jwt) ;
- `http://meerkat-meerkat-internal:7070/api/schedules` pour les [appels planifiés](/docs/operations/scheduler) ;
- `http://meerkat-meerkat-internal:7070/api/notifications` pour [notifier les utilisateurs](/docs/operations/notifications) (Enterprise).

Ce qu'un service y présente est le réglage d'[accès](/docs/operations/scheduler#qui-peut-lappeler) du scheduler : rien, un jeton Meerkat, ou le jeton de ServiceAccount de son pod, que la gateway vérifie par une TokenReview (le `rbac.internalCallers` du chart, plus bas) - le JWKS reste ouvert dans tous les modes, puisqu'il ne donne aucun pouvoir. L'intérieur du cluster n'est pas un titre d'accès : sans NetworkPolicy, chaque pod de chaque namespace atteint un ClusterIP, et une nouvelle installation démarre en None.

En HTTPS aussi, sur `:7443`, dès qu'un certificat y est placé : le chart monte un Secret TLS dans `/etc/meerkat/tls/internal` (`internalTls.secretName`, ou `internalTls.openshiftServingCert` sur OpenShift), et la console le prend depuis le système de fichiers - voir [Un certificat depuis le système de fichiers](/docs/operations/tls#un-certificat-depuis-le-systme-de-fichiers). Sans personne pour écrire ce Certificate, `internalTls.certManager: true` laisse la gateway le demander elle-même à cert-manager - voir [Demandé à cert-manager](/docs/operations/tls#demand-cert-manager).

C'est aussi ce qu'une NetworkPolicy peut séparer : la console réservée aux exploitants, pendant
que les backends gardent ce dont ils ont besoin.

::: details Une NetworkPolicy pour les trois plans
```yaml
# Dès qu'une policy sélectionne les pods de la gateway, tout port qu'elle ne
# liste pas leur est fermé : listez les ports HTTPS une fois TLS activé, et le
# port de plug si le tunnel développeur sert.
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
    # Le plan de données, depuis l'endroit où tourne votre contrôleur d'ingress.
    - ports: [{ port: 8080 }]
    # Le plan interne, depuis les backends qui l'appellent - ici, les pods
    # étiquetés meerkat-client, dans n'importe quel namespace.
    - ports: [{ port: 7070 }]
      from:
        - namespaceSelector: {}
          podSelector:
            matchLabels:
              meerkat-client: "true"
    # La console, depuis le namespace des exploitants seulement.
    - ports: [{ port: 9090 }]
      from:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: ops
```
:::

## L'Ingress

La gateway relaie des WebSockets et tient un canal temps réel ouvert sur `/meerkat/events`. Ce
sont deux réponses de longue durée, et un Ingress par défaut les casse par intermittence, pour
certains utilisateurs seulement. Sur l'Ingress :

- **les délais** : montez les délais de lecture et d'envoi bien au-delà des soixante secondes
  par défaut du contrôleur (`3600` ci-dessous) ;
- **la mise en tampon** : désactivez la mise en tampon des réponses ;
- **`X-Forwarded-Proto`** : ce qui termine TLS en amont doit l'envoyer. Sans lui, les cookies de
  session perdent `Secure`, la console annonce des URL en `http://`, et la redirection vers
  HTTPS boucle. nginx et Traefik le posent par défaut ; tout ce qui est fait maison doit être
  vérifié.

Puis, dans la console, dans **Infra, Domains & TLS**, onglet **Application** :

- réglez **HTTPS served by** sur **A proxy in front** ;
- déclarez les **Public names** que sert l'Ingress : une requête pour l'un d'eux est alors sue
  en https sans aucun en-tête ;
- laissez **Proxy addresses (optional)** vide : un contrôleur Ingress du cluster joint les pods
  depuis une adresse privée, que le plan croit par défaut. Un load balancer ou un CDN qui joint
  les pods depuis des adresses publiques s'y nomme à la place - voir
  [Derrière un proxy ou un load balancer](/docs/deploy/one-gateway#derrire-un-proxy-ou-un-load-balancer).
  Il n'y a pas de valeur du chart pour cela.

Meerkat peut aussi terminer TLS lui-même (`MEERKAT_TLS_ADDR`, `MEERKAT_ADMIN_TLS_ADDR`),
l'émission ACME étant sérialisée par un verrou consultatif pour que N nœuds demandent un seul
certificat et non N. Dans Kubernetes, on termine plutôt TLS au niveau de l'Ingress, et les deux
fonctionnent.

Pour chiffrer aussi le saut de l'Ingress vers la gateway (un backend en HTTPS -
`nginx.ingress.kubernetes.io/backend-protocol: "HTTPS"` avec ingress-nginx - dirigé vers le
port `app-tls` ou `admin-tls` du Service), le plan a besoin d'un certificat qui porte les
noms du Service lui-même, `<release>-meerkat` pour l'application et
`<release>-meerkat-admin` pour la console, sous leurs quatre formes. Avec
`internalTls.certManager: true`, **Add certificate, Ask cert-manager** sur ce plan le
demande (`<release>-meerkat-app-issued`, `<release>-meerkat-console-issued`) ; un Secret que
vous montez vous-même, choisi **From the file system**, convient aussi - voir
[Derrière un proxy qui termine le TLS](/docs/operations/tls#derrire-un-proxy-qui-termine-le-tls).

::: details L'Ingress complet
```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: meerkat
  annotations:
    # La gateway relaie des WebSockets et tient un canal temps réel ouvert
    # (/meerkat/events). Ce sont deux réponses de longue durée : un Ingress
    # qui les met en tampon, ou qui ferme au bout de ses 60 s par défaut,
    # casse des pages qui fonctionnaient.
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
                # meerkat-meerkat avec la release Helm "meerkat"
                name: meerkat
                port:
                  name: app
# Rien ici ne pointe vers le Service de la console, et c'est tout l'intérêt.
```
:::

## Ce qui se trouve devant

Un Service ClusterIP n'est joignable que de l'intérieur du cluster : il faut
quelque chose devant lui pour porter l'adresse que saisissent vos utilisateurs.
C'est alors cette adresse qui peut faire tomber l'installation - trois
répliques derrière un nom qui se résout vers une seule machine, c'est un
cluster d'une machine, en plus compliqué.

Sur un cluster managé (EKS, GKE, AKS) : `type: LoadBalancer` sur le Service du
plan de données, et le fournisseur vous rend une adresse stable et répartie.

Sur du bare metal, ce fournisseur n'existe pas et `type: LoadBalancer` reste en
attente. MetalLB (en mode L2 ou BGP), ou une adresse IP virtuelle keepalived
placée devant un contrôleur Ingress, répondent à ce besoin. C'est une décision
d'infrastructure, pas un réglage de Meerkat : la gateway se joint de la même
manière quelle que soit la solution retenue.

**Garder l'adresse du client.** Avec `externalTrafficPolicy: Cluster`, la valeur
par défaut de Kubernetes, un nœud qui reçoit une connexion peut la confier à un pod
d'un autre nœud, et réécrit sa source au passage : la gateway voit alors l'adresse
d'un nœud au lieu de celle de l'appelant, et chaque borne par adresse, le journal
d'accès, les plages d'adresses d'un jeton d'API et les compteurs de connexion lisent
la mauvaise. `externalTrafficPolicy: Local` la conserve, et le chart la pose par
défaut sur chacun de ses Services publié en `LoadBalancer` ou en `NodePort`
(`service.externalTrafficPolicy`). Le prix : seuls les nœuds qui portent un pod de
la gateway reçoivent du trafic, la répartition se fait par nœud et non par pod, et
quand un pod change de nœud, le load balancer met quelques secondes à s'en
apercevoir. `--set service.externalTrafficPolicy=Cluster` remet l'ancien
comportement. Derrière un contrôleur Ingress, la même question se pose sur le
Service du contrôleur lui-même.

> [!NOTE] Traefik n'en remplace que la moitié
> Traefik - comme nginx, HAProxy ou Envoy - **est** un contrôleur Ingress : il
> remplace l'objet Ingress ci-dessus, et vous écririez à la place un
> IngressRoute. Mais ses pods restent des pods : sur du bare metal, il a besoin
> exactement de la même adresse d'entrée hautement disponible. Deux répliques
> de Traefik ne vous donnent pas deux adresses d'entrée.

## Le point fragile, c'est la base

Les répliques permettent à la gateway de survivre à la perte d'une machine. Elles ne
font rien pour ce qu'elles lisent toutes : il n'y a qu'une base, et aucun nombre de pods
n'en fait deux. Une fois que l'adresse d'entrée peut se déplacer, la base est le point de
défaillance unique de l'installation, et c'est là que doit porter le travail qui reste.

Ce qui se passe quand elle tombe a au moins le mérite de l'honnêteté. /readyz répond 503 en
donnant la raison - le stockage ne répond pas - et Kubernetes retire donc ces pods des
endpoints du Service, tandis que /healthz continue de dire UP et que rien n'est redémarré.
La gateway cesse de servir plutôt que de servir des réponses fausses, et elle revient
d'elle-même quand la base revient : pas de redémarrage, pas d'étape manuelle, rien à
débloquer.

Faites donc pointer `MEERKAT_DATABASE_URL` vers un nom qui suit le primaire
plutôt que vers un hôte, et mesurez la fenêtre de bascule de votre base : c'est
pendant cette fenêtre qu'aucun nœud n'est prêt.


## Optionnel : laisser la gateway voir le namespace

La gateway lit le cluster pour plusieurs choses : l'éditeur de routes propose des Services, si
bien qu'un upstream se choisit dans une liste au lieu d'être une URL à saisir ; la liste des
routes montre, pour chaque service, combien de ses répliques sont prêtes et quelle image elles
font tourner (vert quand toutes le sont, orange quand certaines le sont, rouge quand aucune -
voir [Santé des upstreams](/docs/operations/upstream-health)) ; et le plan interne peut
reconnaître un pod à son jeton de ServiceAccount. Aucun interrupteur pour cela : ce qui les
ouvre, ce sont les droits accordés au déploiement. Le chart les accorde avec ces valeurs, toutes
actives par défaut :

| Valeur | Défaut | Ce qu'elle accorde | Sans elle |
|---|---|---|---|
| `rbac.read` | `true` | `get`, `list`, `watch` sur les services, et `get` sur les pods, dans le namespace de la gateway | l'éditeur de routes ne propose aucun Service ; la saisie libre reste ce qu'elle était, et la console dit quel droit manque |
| `rbac.watch` | `true` | `list` et `watch` sur les pods, et `get` sur les replicasets, dans le namespace de la gateway | les cibles sont vérifiées par une connexion, sans nombre de répliques ni image. Mettez-la à false là où les manifestes des pods portent un secret en clair : lire les pods, c'est lire leur environnement |
| `rbac.clusterServices` | `true` | un ClusterRole qui lit les Services de tout le cluster, rien d'autre | la gateway s'en tient à son namespace : l'éditeur de routes n'affiche pas de choix **Namespace** |
| `rbac.watchNamespaces` | `[]` | un Role par namespace listé, qui lit ses services et ses pods (et ses replicasets) | les répliques et l'image d'un service d'un autre namespace ne sont pas montrées ; il est vérifié par une connexion |
| `rbac.internalCallers` | `true` | un ClusterRole pour créer des TokenReviews et lister les ServiceAccounts | le mode jeton du cluster du plan interne est refusé : un jeton de ServiceAccount n'est pas vérifié |
| `rbac.readSecrets` | `true` | un ClusterRole avec `get` sur les secrets, jamais `list` | le secret d'un client OIDC ne peut pas être lu dans un Secret Kubernetes : collez-le à la place |
| `trustDiscovery.certManager` | `true` | lister les émetteurs cert-manager, et créer un Certificate jetable pour apprendre le certificat d'un émetteur | **Trusted authorities, From the cluster** dit que cert-manager manque |
| `trustDiscovery.trustManager` | `true` | lister les Bundles trust-manager et lire leur ConfigMap dans le namespace | la même chose, pour trust-manager |

**Les autres namespaces.** Une route pointe très souvent hors du namespace de la gateway -
Grafana dans `monitoring`, une application dans le sien. Avec `rbac.clusterServices`, l'éditeur
de routes propose un choix **Namespace** au-dessus de l'upstream : les namespaces qui contiennent
un Service, et **External**. Un namespace choisi, l'upstream se prend parmi ses services sous
leur nom qualifié (`grafana.monitoring.svc`), et seul le chemin de base se saisit. External est
l'endroit où se saisit librement un site public ou une machine du réseau, de même que le pod d'un
StatefulSet (`pg-0.pg.data.svc`), qu'aucun Service ne liste.

![La section Target de l'éditeur de routes : un choix Namespace, et l'upstream pris parmi les services qui s'y trouvent](img/console/route-editor-target.webp)

**Les Secrets.** Le secret d'un client OIDC peut être lu là où le chart de l'application l'écrit, une clé d'un Secret Kubernetes ([Meerkat comme fournisseur OpenID](/docs/auth/oidc-provider#un-secret-lu-dans-un-secret-kubernetes)). La console propose les clés que lisent les pods derrière les routes, trouvées dans les manifestes de ces pods, si bien qu'aucun Secret n'est jamais listé. C'est tout de même une lecture de tout Secret dont la gateway connaît le nom : mettez `rbac.readSecrets: false` là où elle ne le doit pas.

Pour les autorités de confiance, voir [Trouvées dans le cluster](/docs/operations/tls#trouves-dans-le-cluster).
Le tunnel développeur demande davantage, et ce qu'il accorde est détaillé sur
[Une gateway](/docs/deploy/one-gateway#kubernetes-avec-helm).

À la main, le ServiceAccount a besoin de `list` et `watch` sur les services et les pods de son
propre namespace pour les deux premières lignes ; le reste est facultatif.

::: details Le ServiceAccount, le Role, le ClusterRole et leurs bindings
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
  # Lire les Services et les pods de CE namespace, et rien d'autre : aucun
  # secret, aucun autre namespace. watch est ce qui tient l'écran des routes
  # à jour sans interroger à intervalle régulier.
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
# Facultatif : les autres namespaces, pour le choix Namespace de l'éditeur
# de routes. Les Services du cluster, lus ; rien d'autre.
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
    namespace: meerkat   # le namespace où tourne la gateway
# Le Deployment ci-dessus le nomme déjà : serviceAccountName: meerkat
```
:::

## OpenShift et OKD

La même image et le même chart s'installent sur OpenShift et OKD sous la SCC par défaut
`restricted-v2` : aucune SCC supplémentaire à accorder, aucune valeur à changer, rien qui
s'exécute en root. Trois choix rendent cela possible, et il vaut mieux les connaître avant
de surcharger quoi que ce soit :

- **Aucun uid dans le pod.** OpenShift n'exécute pas l'image sous l'utilisateur qu'elle
  déclare : il tire un uid dans la plage du namespace, ajoute le groupe 0, et rejette un pod
  qui nomme le sien - `runAsUser: Invalid value: 65532: must be in the ranges: [...]`. Ni le
  chart ni le manifeste ci-dessus ne définissent donc `runAsUser`, `runAsGroup` ou
  `fsGroup`. **Ne les rajoutez pas** dans vos valeurs : cela n'apporte rien ailleurs,
  puisque l'image porte déjà son uid.
- **`/data` appartient au groupe root, et le groupe a le droit d'écrire.** Quel que soit
  l'uid choisi par OpenShift, il fait partie du groupe 0 : le stockage peut donc écrire son
  premier fichier même là où `/data` est un simple répertoire et non un volume monté.
- **Le `USER` de l'image est numérique (65532).** Dans un namespace Kubernetes ordinaire qui
  applique le niveau Pod Security `restricted`, le kubelet refuse une image dont
  l'utilisateur est un nom, faute de pouvoir prouver que ce n'est pas root. Un nombre passe
  aussi bien là que sur OpenShift.

Tout le reste convient déjà : tous les ports sur lesquels écoute la gateway sont
au-dessus de 1024, elle n'a besoin d'aucune capacité, d'aucune élévation de privilèges ni
d'aucun chemin de l'hôte, et l'accès en lecture seule que demande l'éditeur de routes
(ci-dessus) est un Role ordinaire.

**L'exposer.** Une **Route** remplace l'Ingress, à raison d'une par plan, avec la même
règle : rien ne pointe vers le plan de contrôle à moins que vous ne le vouliez.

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
    # edge : le routeur détient le certificat et Meerkat voit du HTTP avec
    # X-Forwarded-Proto: https. reencrypt pour chiffrer aussi le saut, vers le
    # port app-tls, le plan détenant un certificat pour les noms du Service.
    # Préférez passthrough quand la gateway détient elle-même le certificat
    # public - ce qu'exige ACME, puisque le défi TLS-ALPN doit parvenir
    # intact à Meerkat.
    termination: edge
    insecureEdgeTerminationPolicy: Redirect
```

> [!NOTE] Vérifié chaque nuit
> Ce qui précède n'est pas une promesse : chaque nuit, la CI installe ce chart sur
> MicroShift (OpenShift construit à partir d'OKD), sous la SCC `restricted-v2`, et vérifie
> l'uid qui lui a été attribué, l'écriture dans `/data` et les deux Routes. Voir la
> [plateforme de test](/project/test-platform).

## Avant de dire que c'est fini

- Tout ce qui envoie du trafic sonde /readyz, et non /healthz.
- `MEERKAT_VAULT_KEY` est définie, avec la même valeur sur tous les pods, et une copie est gardée hors du cluster.
- Le port 9090 n'est publié nulle part : ni règle d'Ingress, ni LoadBalancer, ni NodePort.
- X-Forwarded-Proto arrive, et les réponses de longue durée ne sont ni mises en tampon ni coupées.
- Plus d'une machine peut répondre sur l'adresse publique, et vous l'avez constaté.
- La base a un chemin de bascule, et la restauration a été essayée.
- Tuez un pod pendant un test de charge et regardez les chiffres : c'est la répétition la moins chère que vous aurez.

Une gateway sur un volume est une architecture plus simple, et elle a sa propre page :
[Une gateway](/docs/deploy/one-gateway).
