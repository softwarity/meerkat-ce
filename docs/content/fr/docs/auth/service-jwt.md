---
title: Le JWT d'identité
section: Authentification
order: 117
summary: Le jeton signé qu'un service reçoit avec chaque requête, comment il le vérifie à partir du document de découverte du plan interne, et ce qu'une rotation des clés lui fait.
---

# Le JWT d'identité

::: lead
Une route peut dire à son service qui appelle au moyen d'un **JWT signé** : la
gateway signe un jeton court pour chaque requête qu'elle transmet, et le service
le vérifie avec les clés publiques que la gateway publie. Le service n'a besoin
d'aucun secret, d'aucune table de comptes ni d'aucun rappel vers qui que ce soit.
:::

## JWT ou Signed JWT

La liste **Auth forward** d'une route propose les deux. Choisissez **Signed JWT**
(`signed-jwt` dans l'API) : la gateway signe le jeton avec ses propres clés, et le service
prouve qu'il vient de la gateway avant d'en croire un mot.

**JWT** (`jwt`) envoie les mêmes claims dans un jeton **non signé** (`alg` `none`).
N'importe quel appelant capable de joindre le service directement peut en écrire un : il
ne convient donc qu'à un service qu'on ne peut joindre qu'à travers la gateway et qui se
contente de décoder le jeton - un essai rapide, ou une bibliothèque incapable de vérifier
une signature. Dans le doute, Signed JWT.

## La mise en place

Prérequis : une route vers le service, dans **Infra > Routes**.

1. Ouvrez la route, section **Identity** : cochez les faits dont le service a besoin (`username`, `email`, `roles`, `tenant`...) et, sous **As**, le nom du claim sous lequel chacun voyage.
2. Section **Auth forward** : **Mechanism** *Signed JWT*. Choisissez l'**Algorithm** (*ES256*, recommandé), le **Token TTL**, et une **Audience** que le service vérifiera (`orders-api`). Enregistrez.
3. Cliquez sur **Preview**, à côté du mécanisme : il montre le jeton que recevrait un service pour un appelant d'exemple.
4. Sur l'écran Routes, ouvrez le tiroir **OIDC / JWT** (à côté de **Global**) et copiez **Discovery (internal)**, par exemple `http://meerkat:7070/.well-known/openid-configuration`.
5. Configurez le service avec cette adresse et l'audience (exemples ci-dessous), déployez-le, et appelez la route en tant qu'utilisateur connecté : le service sait désormais qui appelle.

## Ce que reçoit le service

Le jeton arrive dans `Authorization: Bearer ...`, et tout `Authorization` envoyé
par le client est d'abord supprimé : un appelant ne peut pas en fabriquer un. Il
porte :

| Claim | Ce qu'il contient |
|---|---|
| `iss` | l'émetteur : l'**émetteur interne** de la gateway, le nom complet du plan interne (voir [L'émetteur](#lmetteur)), ou l'**Issuer** propre à la route quand elle en écrit un |
| `sub` | l'identifiant du compte de l'appelant |
| `aud` | l'**Audience** de la route, ou son nom quand le champ est vide : en poser une quand le service attend une valeur à lui, ou pour qu'un renommage de la route ne change pas ses jetons. La même règle que l'audience d'un client OIDC : un texte de 255 caractères au plus, espaces à l'intérieur compris, sans caractère de contrôle |
| `iat`, `exp` | quand il a été signé, et quand il cesse d'être valide : deux minutes plus tard par défaut, réglable par route |
| vos claims | les attributs que la route a choisi d'envoyer - nom d'utilisateur, e-mail, rôles, capacités, tenant - sous les noms que vous leur avez donnés |

Un contenu décodé, pour une route `orders-api` qui envoie `username`, `email`, `roles`
et `tenant` :

```json
{
  "iss": "http://meerkat-internal.shop.svc.cluster.local:7070",
  "sub": "usr_123",
  "aud": "orders-api",
  "iat": 1764583200,
  "exp": 1764583320,
  "username": "jdoe",
  "email": "jdoe@example.com",
  "roles": "ROLE_USER,billing-reader",
  "tenant": "acme"
}
```

L'algorithme est **ES256** par défaut (recommandé), EdDSA, ou RS256 pour une
bibliothèque qui ne connaît rien d'autre.

**Preview**, à côté du mécanisme dans **Auth forward**, montre le vrai résultat
avant tout trafic : un jeton signé par la clé de la gateway pour un utilisateur
d'exemple, l'algorithme et l'identifiant de clé, et ses claims décodés.

![La section Auth forward d'Orders API sur Signed JWT, son Preview ouvert : l'en-tête Authorization que reçoit le service, ES256 avec l'identifiant de clé, et les claims décodés](img/console/route-editor-signed-jwt.webp)

### La forme des rôles

L'attribut roles porte une expression, lue comme un pipeline de gauche à
droite. La même expression façonne l'en-tête des rôles, un claim JWT et un claim
OIDC ; un résultat qui est un tableau JSON arrive dans un claim comme un tableau.

| Verbe | Ce qu'il fait |
|---|---|
| `.Keep "tag:BILLING" "ROLE_USER"` | garde les rôles qui portent une étiquette du catalogue, ou nommés |
| `.Drop ...` | l'inverse : tout sauf ceux-là |
| `.Declared` | les rôles que l'application de la route déclare dans sa spec, rattachés sur Endpoint security : ceux que la personne détient, sous les noms de l'application |
| `cutHead "ROLE_"`, `cutTail`, `addHead`, `addTail` | retouchent chaque nom |
| `lower`, `upper` | changent la casse |
| `join ","`, `json` | le résultat : une liste séparée, ou un tableau JSON |

Sans expression, une route envoie tous les rôles séparés par des virgules
(`{{join "," .Roles}}`), ou, dès qu'elle rattache les rôles que son application
déclare, `{{.Roles | .Declared | join ","}}` (voir
[Sécurité par endpoint](/docs/access/endpoint-security#les-rles-que-lapplication-dclare)).
`.Keep`, `.Drop` et `.Declared` lisent les noms du catalogue : ils passent avant
tout verbe qui les retouche.

L'expression est le [text/template](https://pkg.go.dev/text/template) de Go, donc
elle peut aussi décider : une sélection qui ne garde rien est fausse, et `if`,
`else if`, `else` transforment un ensemble de rôles en la seule valeur qu'une
application attend. Le rôle d'organisation de Grafana, à partir de trois rôles
étiquetés `grafana` :

```text
{{if .Roles | .Keep "ROLE_ADMIN" "grafana-admin"}}Admin{{else if .Roles | .Keep "grafana-editor"}}Editor{{else}}Viewer{{end}}
```

D'autres formes, avec l'application pour laquelle elles ont été écrites, sont dans
[Adapter une application](/docs/concepts/fit-an-application#4-les-rles-sous-les-noms-de-lapplication).

## Comment un service le vérifie

Tout ce dont un service a besoin est servi sur le **plan interne**, port
**7070** : le port qu'appellent les services placés derrière la gateway,
jamais placé derrière un ingress. Rien hors du cluster n'a de raison de le
lire, donc rien hors du cluster ne l'atteint. Il ne demande aucun jeton : il ne
contient que des clés publiques, qui ne donnent aucun pouvoir, et un service
doit pouvoir les lire avant de détenir quoi que ce soit. `meerkat` ci-dessous
est le nom de la gateway dans nos fichiers de déploiement ; le tiroir OIDC / JWT écrit le
vrai, demandé au runtime - sur Kubernetes le nom complet du Service, par exemple
`http://meerkat-internal.shop.svc.cluster.local:7070`, sur Swarm ou compose celui
du service. Dès qu'un certificat est placé sur le plan interne, le même contenu est
servi en HTTPS sur **7443**, et le tiroir donne l'adresse en `https://` ; les
services font alors confiance à l'autorité qui l'a signé
([TLS](/docs/operations/tls#un-certificat-depuis-le-systme-de-fichiers)).

### Recommandé : le document de découverte

```
http://meerkat:7070/.well-known/openid-configuration
```

```json
{
  "issuer": "http://meerkat:7070",
  "jwks_uri": "http://meerkat:7070/.well-known/jwks.json",
  "id_token_signing_alg_values_supported": ["ES256", "EdDSA", "RS256"],
  "subject_types_supported": ["public"]
}
```

Une seule adresse, et la bibliothèque y apprend les deux choses qu'elle doit
vérifier : l'**émetteur** que portent les jetons, et les **clés** qui les
signent. Rien à recopier à la main dans la configuration du service, et une
rotation des clés lui parvient toute seule. `jwks_uri` est construit à partir
de l'adresse qu'a utilisée l'appelant : il nomme donc la gateway comme le
service l'atteint.

Les bibliothèques le prennent de l'une de deux façons :

- **L'adresse du document**, comme ci-dessus - `MetadataAddress` en .NET,
  `openid-client` en Node. Quel que soit l'émetteur, c'est la voie que doit
  prendre un service dans le cluster. En HTTP simple, dites-le là où la
  bibliothèque le demande (`RequireHttpsMetadata = false` en .NET).
- **L'émetteur seul** - `issuer-uri` chez Spring, le provider de go-oidc.
  Elles lisent `{issuer}/.well-known/openid-configuration` et vérifient que le
  document nomme ce même émetteur. L'émetteur interne est l'adresse même du plan
  interne : cela marche donc dans le cluster. Donnez à la bibliothèque l'émetteur
  que montre le tiroir sous **Issuer (internal)**, tel quel.

### Deux exemples

Un service Node, avec la bibliothèque `jose` (`npm install jose`) :

```js
import { createRemoteJWKSet, jwtVerify } from 'jose';

const issuer = 'http://meerkat-internal.shop.svc.cluster.local:7070'; // Issuer (internal)
const jwks = createRemoteJWKSet(new URL(issuer + '/.well-known/jwks.json'));

export async function caller(req) {
  const token = (req.headers.authorization || '').replace(/^Bearer /, '');
  const { payload } = await jwtVerify(token, jwks, { issuer, audience: 'orders-api' });
  return payload; // { sub, username, email, roles, tenant, ... }
}
```

Un service Spring Boot, en serveur de ressources OAuth2 (`application.yml`) :

```yaml
spring:
  security:
    oauth2:
      resourceserver:
        jwt:
          issuer-uri: http://meerkat-internal.shop.svc.cluster.local:7070
          audiences: orders-api
```

Dans les deux cas, un jeton signé par quelqu'un d'autre, destiné à une autre route ou
expiré est refusé avant que le code du service ne s'exécute.

### Le JWKS, pour une bibliothèque qui ne prend que des clés

```
http://meerkat:7070/.well-known/jwks.json
```

La partie publique des clés, sous forme de JWKS standard - pour une
bibliothèque qui ne connaît pas la découverte, comme le jeu de clés distant de
`jose`. Le `kid` du jeton désigne la clé, et la clé porte son algorithme : le
service prend donc l'algorithme dans la clé, jamais dans l'en-tête du jeton. Il
vérifie alors lui-même l'émetteur, celui que montre le tiroir sous **Issuer
(internal)**.

### Un PEM, pour un service qui ne peut rien lire

Le tiroir **OIDC / JWT**, à côté de **Global** sur l'écran Routes, montre la clé
publique de chaque algorithme au format PEM. Cette clé doit être remplacée à la
main à chaque rotation, là où les deux adresses ci-dessus la suivent toutes
seules.

## L'émetteur

Chaque jeton dit qui l'a émis dans `iss`, et un service le vérifie. Le JWT d'une
route part vers un service du cluster, qui lit les clés sur le plan interne : il
porte l'**émetteur interne** de la gateway, le nom complet du plan interne tel que
le runtime le nomme - en Kubernetes, le Service placé devant lui,
`https://<release>-internal.<namespace>.svc.cluster.local:7443` dès qu'un certificat
y est placé, `http://...:7070` avant. Il ne se tape pas : le tiroir **OIDC / JWT**
le montre sous **Issuer (internal)**, et le document de découverte interne le
nomme, **le même quel que soit le nom par lequel un service l'a lu** - un JWT que
personne ne demande doit porter le seul nom que tous les services ont appris. Une
gateway qui ne peut pas interroger son runtime (un binaire nu) prend son émetteur
public à la place.

Un service qui lit l'émetteur dans la découverte interne suit tout seul. Un service
qui écrit l'émetteur attendu dans sa propre configuration doit y écrire ce nom - ou
bien la route écrit la valeur qu'attend le service : **Issuer**, sous l'audience
dans **Auth forward**, remplace le `iss` des jetons de cette route.

Le nom public, choisi dans **Public address**, est l'émetteur de la porte publique :
celui des jetons du [fournisseur OpenID](/docs/auth/oidc-provider) demandés depuis
l'extérieur du cluster.

> [!NOTE]
> Le document de découverte décrit comment vérifier un jeton, pas comment en
> obtenir un : pour ce mécanisme, la gateway signe un jeton court pour chaque
> requête qu'elle transmet, et il n'y a rien à échanger. Une bibliothèque qui
> exige des endpoints d'autorisation et de jeton doit plutôt être pointée vers le
> JWKS. Une application qui veut connecter elle-même ses utilisateurs est un autre
> cas : avec le [fournisseur OpenID](/docs/auth/oidc-provider) (édition
> Enterprise), le même document nomme alors aussi ces endpoints.

## La rotation

**Renew keys**, dans le même tiroir, crée une nouvelle paire pour chaque
algorithme et signe aussitôt avec elle. Les anciennes clés publiques restent dix
minutes dans le JWKS, pour que les jetons déjà signés restent vérifiables jusqu'à
leur expiration.

Le JWKS est servi avec un cache de cinq minutes. Une bibliothèque qui relit le
JWKS quand elle rencontre un `kid` inconnu - c'est le cas de la plupart - suit
une rotation aussitôt. Une bibliothèque qui ne se fie qu'à son cache peut refuser
les nouveaux jetons jusqu'à cinq minutes après une rotation : vérifiez le
comportement de la vôtre avant de faire une rotation en production.

> [!WARNING] **Mise à jour depuis une version antérieure.**
> Les clés étaient servies sur le port applicatif (8080). Un service qui lit encore
> `http://...:8080/.well-known/jwks.json` ne peut plus vérifier ses jetons : faites-le
> pointer vers le plan interne, comme ci-dessus. Mêmes clés, mêmes jetons.

## Pour aller plus loin

- [Architecture](/docs/concepts/architecture) - les trois plans et ce qui les
  sépare.
- [Cluster Kubernetes](/docs/deploy/kubernetes) - le Service interne, et une
  NetworkPolicy qui tient la console à l'écart des backends.
- [Appels planifiés](/docs/operations/scheduler) et
  [notifications](/docs/operations/notifications) - les autres API du plan
  interne.
- [Meerkat fournisseur OpenID](/docs/auth/oidc-provider) - quand l'application
  connecte elle-même ses utilisateurs, avec les mêmes clés.
