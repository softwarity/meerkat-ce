---
title: Remplacer un proxy d'authentification
section: Le produit
order: 6
summary: Passer une application interne d'oauth2-proxy, de Pomerium ou d'un forward-auth dans nginx ou Traefik à Meerkat - ce qui correspond à quoi, et les étapes.
---

# Remplacer un proxy d'authentification

Une application interne sans connexion à elle est d'ordinaire protégée par un
proxy d'authentification placé devant : oauth2-proxy, Pomerium, ou une règle de
forward-auth dans nginx (`auth_request`) ou Traefik (`ForwardAuth`) qui en
appelle un. Le proxy connecte la personne auprès d'un fournisseur d'identité et
passe son nom à l'application dans un en-tête.

Meerkat fait le même travail, et garde au même endroit ce qui entoure
d'habitude le proxy : les comptes et leurs rôles, la règle d'accès de chaque
application, le routage, les limites de débit et le journal d'audit.

## Ce qui correspond à quoi

| Devant l'application aujourd'hui | Dans Meerkat |
| --- | --- |
| Un proxy, ou une règle de forward-auth, par application | Une [route](/docs/concepts/routes) par application, toutes sur une même gateway |
| Le fournisseur d'identité auquel le proxy délègue | Le même fournisseur, par [OpenID Connect](/docs/auth/oidc) ; ou des comptes locaux, GitHub, et en Enterprise [LDAP](/docs/auth/ldap) et [SAML](/docs/auth/saml) |
| Domaines d'e-mail autorisés, groupes autorisés | La [règle d'accès](/docs/access/route-access) de la route : connecté, un rôle, une liste de personnes |
| L'en-tête qui porte le nom de l'utilisateur | **Identity** sur la route : chaque information sous le nom d'en-tête que l'application lit déjà |
| Un jeton que l'application vérifie | Un [JWT signé](/docs/auth/service-jwt), vérifié avec les clés publiées par la gateway |
| Des règles par chemin | Des [règles par endpoint](/docs/access/endpoint-security), lues dans la description OpenAPI de l'application |

Les en-têtes que pose Meerkat sont d'abord retirés de la requête entrante : un
appelant ne peut pas les falsifier à travers la gateway.

## Avant et après

Un oauth2-proxy typique devant une application de facturation : les gens se
connectent chez le fournisseur OpenID de l'entreprise, seules passent les
adresses du domaine de l'entreprise et les membres du groupe `ops`, et
l'application lit l'utilisateur dans deux en-têtes.

```bash
oauth2-proxy \
  --provider=oidc \
  --oidc-issuer-url=https://login.acme.example \
  --email-domain=acme.example \
  --allowed-group=ops \
  --upstream=http://billing:8080 \
  --pass-user-headers=true
```

L'upstream lit `X-Forwarded-User` et `X-Forwarded-Email`. La même chose dans
Meerkat, sur une route nommée `billing` :

| oauth2-proxy | Meerkat |
| --- | --- |
| `--provider=oidc`, `--oidc-issuer-url` | Le même fournisseur, déclaré une fois sous **Infra, Authentication** pour toutes les applications |
| `--email-domain=acme.example` | Seules les personnes que votre fournisseur connecte ont un compte |
| `--allowed-group=ops` | **Security**, **Who may call it** : le rôle `ops` (donné dans Meerkat, ou en Enterprise par une règle de groupe à partir des groupes du fournisseur) |
| `--upstream=http://billing:8080` | **Target** `http://billing:8080`, et un prédicat de chemin `/billing/**` |
| `X-Forwarded-User`, `X-Forwarded-Email` | **Identity** : `username` sous `X-Forwarded-User`, `email` sous `X-Forwarded-Email` ; **Auth forward** : mécanisme **Headers** |

L'application ne change pas : elle lit les deux mêmes en-têtes.

## Les étapes

### 1. Lancer Meerkat à côté du proxy actuel

Le [démarrage rapide](/docs/start/quick-start) le fait tourner en quelques
minutes, avec Docker, Compose, Swarm ou Helm.

### 2. Brancher les comptes

Déclarer le fournisseur d'identité qu'utilise le proxy aujourd'hui sous
**Infra, Authentication**, ou créer des comptes locaux. Les gens se connectent
sur les pages de Meerkat, à vos couleurs. Voir
[OpenID Connect](/docs/auth/oidc).

### 3. Ajouter une route pour l'application

**Infra, Routes**, **New route** : un prédicat de chemin ou d'hôte, et
l'adresse interne de l'application comme cible. Voir
[votre première route](/docs/start/first-route).

### 4. Dire qui passe

Dans la section **Security** de la route, **Who may call it** : connecté, ou
un rôle.

![L'éditeur de route sur la section Security : qui peut appeler la route, les rôles qui donnent accès, et les utilisateurs toujours admis](img/console/route-editor-security.webp)

### 5. Transmettre l'identité

Dans **Identity**, donner à chaque information le nom d'en-tête que
l'application lit aujourd'hui, et choisir le mécanisme **Headers** sous **Auth
forward** ; ou envoyer un JWT signé.
[Brancher une application](/docs/auth/connect-an-application) donne les
recettes pour Grafana, GeoServer et d'autres.

![La section Identity d'une route : chaque information cochée part sous le nom d'en-tête que l'application lit déjà, X-WEBAUTH-USER, X-WEBAUTH-NAME, X-WEBAUTH-EMAIL et X-WEBAUTH-ROLE, avec la valeur qu'obtient un appelant d'exemple](img/console/route-editor-identity.webp)

### 6. Vérifier avant de rien déplacer

Appeler la route par le plan de données de Meerkat, sans se connecter :

```bash
curl -i http://localhost:8080/billing/
```

Elle est refusée, ce qui prouve que la route prend la requête et que sa règle
tient :

```text
HTTP/1.1 401 Unauthorized
Www-Authenticate: Session

authentication required
```

Ouvrir la même adresse dans un navigateur : la page de connexion de Meerkat
vient d'abord, puis l'application, qui nomme la personne connectée. **Routing
test**, sur Infra, Routes, montre quelle route prend une requête et pourquoi.
Pour voir les en-têtes exacts que reçoit l'application, faire pointer une route
temporaire vers un service d'écho comme go-httpbin, dont `/headers` renvoie ce
qu'il a reçu.

### 7. Basculer le trafic

Faire pointer l'adresse publique de l'application vers le plan de données de
Meerkat, et ne laisser l'application joignable que par la gateway.

### 8. Retirer l'ancien proxy

Une fois le trafic basculé et l'application ne répondant plus que par Meerkat.

> [!WARNING]
> Un en-tête est cru parce que personne d'autre ne peut le poser. Gardez
> l'application hors de tout autre chemin - pas de port publié, pas d'ingress à
> elle - sinon quiconque l'atteint directement peut envoyer l'en-tête lui-même.

## Ce qui change pour l'application

Rien, quand elle lit les mêmes en-têtes qu'avant. Ce qui change est autour
d'elle : sa règle d'accès, ses rôles et son trafic sont dans la console avec
ceux des autres applications, et chaque modification est dans le
[journal d'audit](/docs/operations/audit).

Voir les [éditions](/product/editions) pour ce que comprend l'image gratuite.
