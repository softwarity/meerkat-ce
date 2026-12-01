---
title: Votre première route
section: Démarrer
order: 3
summary: Placez l'un de vos services derrière la gateway, depuis la console, et vérifiez que c'est bien la bonne route qui répond.
---

# Votre première route

Une route répond à une question - *cette requête est-elle pour moi ?* - puis dit
ce qu'il faut en faire. Cette page en crée une qui relaie les requêtes vers un
service interne, et la vérifie avant d'y laisser entrer qui que ce soit.

Prenons une application de facturation, joignable dans votre cluster à l'adresse
`billing:8080`, que vous voulez servir sous `/billing`.

## Avant de commencer

- Une gateway en marche, et la console ouverte sur le port 9090 ([Démarrage rapide](/docs/start/quick-start)).
- Un compte qui peut modifier les routes : `admin`, ou tout compte doté de la capacité infra admin.
- Le service joignable **depuis la gateway**, sous le nom que vous allez saisir : sur le même réseau Docker, ou dans le même cluster.

## Créer la route

::: steps
### Ouvrir l'éditeur

Dans la console, allez dans **Infra > Routes** et cliquez sur le bouton rond
**+** en bas à droite de l'écran (son infobulle dit **New route**). L'éditeur
s'ouvre dans un tiroir, avec les sections de la route alignées à gauche. Deux
d'entre elles portent une étoile : sans elles, la route ne peut pas être
enregistrée. Ce sont **Target** et **Predicates**. Les autres sections
(Identity, Gates, Rate limits, Auth forward, OpenTelemetry...) sont facultatives :
laissez-les de côté pour l'instant.

### La nommer

Saisissez le nom dans le champ **Name**, en haut du tiroir - `billing` convient
très bien. C'est ce nom que vous retrouverez dans le tableau, dans les courbes
de trafic et dans le journal d'audit.

![L'éditeur sur une route existante, Orders API, ouvert sur Target : le mode, l'upstream et son port, les délais](img/console/route-editor-target.webp)

### Dire ce qui répond : Target

**Target** fixe la manière dont la route répond, avec sa liste **Mode**. Il
existe cinq modes, et seul le premier appelle un service :

| Mode | Ce qu'il fait |
|---|---|
| Proxy | interroge un upstream et renvoie sa réponse |
| Redirect | envoie le navigateur ailleurs ([redirect](/docs/filters/redirect)) |
| Maintenance | sert la page d'indisponibilité intégrée ([maintenance](/docs/filters/maintenance)) |
| Respond | répond à partir d'un gabarit, sans rien appeler ([respond](/docs/filters/respond)) |
| Files | sert des fichiers déposés sur la route ([files](/docs/filters/files)) |

Gardez **Proxy**. Dans **Upstream**, gardez **http** dans la petite liste devant
le champ et saisissez `billing:8080`. Le `http` simple est volontairement la
valeur par défaut : dans un cluster, TLS se termine en général sur la gateway, et
le dernier tronçon jusqu'au service circule en clair. Les deux autres choix sont
`https` et `h2c` ; pour `https`, lisez d'abord
[Si votre service est en https](#si-votre-service-est-en-https).

::: details Quand la gateway voit vos services
Quand la gateway peut lire son environnement d'exécution - un socket Docker ou
Swarm, ou un namespace Kubernetes vu de l'intérieur - le champ **Upstream**
propose les services qu'elle a trouvés dès que vous y placez le curseur, chacun
une seule fois : le nom court, avec dessous, en plus petit, le nom complet
qu'enregistre le choix (`billing.acme.svc` sur Kubernetes, `stack_billing` sur
Swarm). Son **Port** se trouve à côté, une liste quand le service en a
plusieurs. La saisie reste libre : un upstream extérieur au cluster se tape à la
main.
:::

La même section règle le temps accordé à cet upstream (**Connect within**,
**First answer within**) et dit s'il faut cesser de l'appeler quand il ne répond
plus. Ces deux réglages héritent de l'installation tant que vous ne les modifiez
pas : n'y touchez pas pour l'instant.

### Dire quelles requêtes : Predicates

**Predicates** correspond à la moitié *est-ce pour moi ?*. Ouvrez la section,
cliquez sur **Add**, choisissez **Path** et saisissez le motif `/billing/**`.

Une route peut porter plusieurs prédicats, combinés par un ET : un chemin, un
hôte et une méthode, c'est une route qui exige les trois. La liste sous **Add**
propose les onze : Path, Host, Method, Header, Cookie, Query, Remote addr,
X forwarded remote addr, Time window, Version et Weight
([Prédicats](/docs/predicates/overview)).

![Trois prédicats sur une même route : un chemin, une méthode et un en-tête](img/console/route-editor-predicates.webp)

### Retirer le préfixe

La gateway a reconnu `/billing/**`, mais l'application de facturation ignore
tout de ce préfixe : elle sert `/invoices`, pas `/billing/invoices`. Ouvrez
**Incoming**, cliquez sur **Add**, choisissez **Strip prefix** et laissez
**Segments to strip** à `1`.

Les filtres de la section Incoming transforment la requête : en-têtes,
paramètres de requête, chemin, hôte. **Outgoing** fait la même chose sur le
chemin du retour ([Filtres](/docs/filters/overview)).

![Les filtres entrants d'une route](img/console/route-editor-filters.webp)

### Dire si des personnes l'ouvrent : UI

La case **UI** se trouve dans la liste de gauche, au-dessus de Locales, Color
scheme, User button, User info et Custom, qu'elle déverrouille.

- **Cochez-la** pour des pages qu'une personne ouvre dans un navigateur.
  L'application de facturation en est une : cochez-la, et la gateway ajoute à
  ses pages le bouton utilisateur (qui est connecté, langue, déconnexion).
- **Laissez-la décochée** pour une API appelée par des programmes : il n'y a
  aucune page à laquelle ajouter quoi que ce soit.

Ce que reçoit une route UI est décrit dans [Ce que la gateway
injecte](/docs/concepts/data-plane-chrome).

### Dire qui peut passer : Security

Ouvrez **Security**. Son premier champ, **Who may call it**, dit ce que doit
être l'appelant :

| Choix | Qui passe |
|---|---|
| Anyone | tout le monde, connecté ou non : le service décide lui-même |
| Signed in | toute personne qui a un compte |
| In a tenant | un compte connecté avec un tenant actif |
| In one of these tenants | ...et ce tenant fait partie de ceux que vous nommez |
| With capabilities | un compte qui détient l'une des capacités d'administration que vous nommez |
| Nobody | personne, sauf les comptes que vous nommez sous **Exception** |

Choisissez **Signed in**. Un appelant qui ne remplit pas la condition n'atteint
jamais l'upstream. Les rôles, les tenants nommés et les exceptions sont
expliqués dans [La règle d'accès d'une route](/docs/access/route-access).

![La section Security d'une route : Who may call it réglé sur Signed in, les rôles, et les comptes toujours admis](img/console/route-editor-security.webp)

### Enregistrer

Cliquez sur **Save**, en bas à droite du tiroir. Quand il manque quelque chose,
un bouton **N to fix** à côté en dresse la liste, et chaque ligne vous mène à la
section concernée.

**Save** s'applique immédiatement : la table de routage est recompilée et, dans
un cluster, les autres nœuds sont prévenus. Il n'y a rien à redémarrer, aucun
fichier à recharger.

Une nouvelle route est créée avec l'ordre `0`, ce qui la place **en tête** de la
table. Ce n'est pas un détail : c'est la première route dont les prédicats
reconnaissent la requête qui répond. Une nouvelle route est donc essayée avant
toutes celles qui existent déjà.
:::

## Vérifier avant vos utilisateurs

::: steps
### Interroger le Routing test

Le bouton **Routing test** se trouve dans le bandeau de **Infra > Routes**. Il
compose une requête qui n'est jamais envoyée, et dit quelle route la prendrait.

1. Cliquez sur **Routing test**.
2. Gardez la méthode **GET** et saisissez le chemin `/billing/invoices`.
3. Cliquez sur **Play**. Avec **As tenant** laissé sur **Anonymous**, la ligne `billing` affiche **matched, but its security refuses this caller** : la règle fonctionne.
4. Choisissez un tenant dans **As tenant** (ou un rôle dans **With roles**). La ligne affiche maintenant **takes this request**.

Chaque route de la table a sa ligne : **takes this request** pour celle qui
répond, **refused by** suivi d'un prédicat pour une route dont les prédicats ne
reconnaissent pas la requête (le détail est dans l'infobulle), **not
evaluated** pour une route placée sous celle qui a répondu et dont les
prédicats l'auraient reconnue aussi. Quand aucune route ne reconnaît la
requête, la fenêtre dit que la gateway répondrait 404.

![Le Routing test après Play, pour GET /billing/invoices en membre d'Acme Logistics : une route réservée aux administrateurs de la facturation reconnaît la requête mais sa sécurité écarte l'appelant, Billing prend la requête, les routes du dessous sont refusées par leur chemin, et la route attrape-tout n'est pas évaluée](img/console/routing-test.webp)

### L'appeler pour de vrai

Depuis une machine qui atteint la gateway :

```bash
curl -i http://localhost:8080/billing/invoices
```

Personne n'est connecté sur cet appel, c'est donc la règle qui répond. Un
programme reçoit un `401` :

```text
HTTP/1.1 401 Unauthorized
Www-Authenticate: Session

authentication required
```

Un navigateur, qui demande du `text/html`, est envoyé vers la connexion, avec
le chemin du retour :

```bash
curl -i -H 'Accept: text/html' http://localhost:8080/billing/invoices
```

```text
HTTP/1.1 303 See Other
Location: /login?next=%2Fbilling%2Finvoices
```

Une fois connecté, c'est le service qui répond. Un script présente un
[jeton d'API personnel](/docs/auth/api-tokens), créé sur la page
`/profile/tokens` du plan de données :

```bash
curl -i -H 'Authorization: Bearer mk_...' http://localhost:8080/billing/invoices
```

```text
HTTP/1.1 200 OK
...
```

La suite de cette réponse est celle de votre service. Si vous obtenez plutôt
ceci, aucune route n'a reconnu la requête :

```text
HTTP/1.1 404 Not Found
Content-Type: text/plain; charset=utf-8

404 page not found
```

Vérifiez le prédicat de chemin et l'ordre des routes, avec le Routing test
ci-dessus. Un `502` signifie qu'une route a reconnu la requête mais que la
gateway n'a pas pu joindre l'upstream : vérifiez le nom et le port saisis dans
**Target**.

Un compte connecté que la règle écarte (un niveau qu'il n'atteint pas, un rôle
qu'il ne détient pas) reçoit un simple `403` s'il s'agit d'un script. Dans un
navigateur, sur une route UI, il arrive sur une page qui dit quelle règle l'a
refusé et ce qu'il peut faire ensuite.
:::

## Si votre service est en https

Un upstream en `https` dans un cluster est en général signé par l'autorité du
cluster, que la gateway ne connaît pas encore : la route répond 502, et le
journal dit `certificate signed by unknown authority`.

1. Ouvrez **Infra > Domains & TLS > Trusted authorities**.
2. Sous **From the cluster**, choisissez l'autorité qui signe vos services ([Trouvées dans le cluster](/docs/operations/tls#trouves-dans-le-cluster)).
3. Dans la section **Target** de la route, appelez le service par son nom complet, `billing.acme.svc`, et non par le simple `billing`.

Une autorité restreinte aux noms du cluster ne certifie jamais le simple
`billing`. L'éditeur signale un upstream en `https` resté sur un nom court, avec
un bouton qui écrit le nom complet.

## Ensuite

- Tout ce qui compose une route : [Routes](/docs/concepts/routes)
- Ce que la gateway ajoute à une page qu'elle relaie : [Ce que la gateway injecte](/docs/concepts/data-plane-chrome)
- La règle d'accès en détail : [La règle d'accès d'une route](/docs/access/route-access)
