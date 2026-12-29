---
title: Meerkat fournisseur OpenID
section: Authentification
order: 118
summary: Laisser les applications servies derrière vos routes connecter leurs utilisateurs par Meerkat, comme avec n'importe quel fournisseur OpenID Connect - le client d'un upstream, la route, les claims, deux niveaux d'accès, les adresses, la déconnexion et le back-channel logout.
---

# Meerkat fournisseur OpenID

::: lead
Certaines applications ne connaissent qu'une façon d'apprendre qui les utilise :
envoyer la personne chez un fournisseur OpenID Connect et lire les jetons qu'il
leur rend. Meerkat peut être ce fournisseur pour les applications servies derrière
ses routes. La personne est déjà connectée à la gateway, elle passe donc sans voir
de page, et l'application reçoit des jetons standard qui disent qui elle est.
Édition Enterprise.
:::

## Quand s'en servir

**OIDC** est l'un des mécanismes que propose l'**Auth forward** d'une route pour dire à
son service qui appelle. Les deux autres ci-dessous sont plus simples - rien à régler dans
l'application, sinon faire confiance à la gateway : n'utilisez OIDC que quand ils ne
conviennent pas.

| Mécanisme | Ce que reçoit le service | À choisir quand |
|---|---|---|
| **Headers** | un en-tête par fait, à chaque requête | l'application a un mode "faire confiance au proxy" (un en-tête d'authentification) |
| **Signed JWT** | un jeton signé court, à chaque requête | le service vérifie un jeton bearer avec un JWKS ([Le JWT d'identité](/docs/auth/service-jwt)) |
| **OIDC** | rien sur la requête : l'application connecte elle-même, par Meerkat | l'application n'accepte qu'un fournisseur OpenID Connect, ou son code navigateur appelle son API avec un access token |

La liste propose aussi **JWT**, le même jeton non signé : il est laissé de côté ici, et
[Le JWT d'identité](/docs/auth/service-jwt#jwt-ou-signed-jwt) dit quand il convient.

Des recettes pour des applications courantes, une par mécanisme, sont dans
[Brancher une application](/docs/auth/connect-an-application).

## Le chemin rapide

1. Déclarez le nom public du plan applicatif dans **Infra > Domains & TLS**, onglet **Application** : il devient l'émetteur ([plus bas](#avant-tout-une-adresse-publique)).
2. **Infra > Routes**, **OIDC / JWT**, **New client** : l'**Upstream** de l'application et l'origine de son secret, puis les routes qui connectent par lui ([Déclarer le client](#dclarer-le-client)). Une application qui publie un document décrivant son client se lit plutôt avec **Connect client** ([Connecter un client depuis son document](#connecter-un-client-depuis-son-document)).
3. Ouvrez la route de l'application, **Auth forward** : avec le mécanisme **OIDC (the service signs in through Meerkat)**, elle affiche le client de son upstream. Dites dans sa section **Identity** ce que portent les jetons, et réglez qui peut se connecter dans sa section **Security** ([Sur la route](#sur-la-route)).
4. Copiez l'identifiant du client dans la liste **OIDC clients**, et donnez à l'application l'émetteur, l'identifiant du client et, pour un client confidentiel, le secret ([recettes](/docs/auth/connect-an-application)).
5. Cliquez sur **Try a sign-in** sur la ligne du client, pour une personne : il montre la route qui la laisse entrer et les claims de ses jetons ([Essayer une connexion](#essayer-une-connexion)). Puis connectez-vous à l'application pour de vrai.

## Le déroulé d'une connexion

1. La personne ouvre l'application par sa route. La gateway la connecte comme
   toujours : l'application n'y est pour rien.
2. L'application envoie le navigateur vers l'endpoint **authorize** de Meerkat,
   avec son identifiant de client.
3. Meerkat prend les routes de ce client - les routes de son upstream qui
   utilisent le mécanisme OIDC - dans l'ordre du routage, et la première dont la
   règle d'accès laisse entrer la personne décide. Il renvoie un
   code à l'application, à l'adresse qu'elle a demandée, pourvu que ses routes la
   servent. Pas de page, pas d'écran de consentement.
4. L'application échange le code contre un **ID token**, un **access token** et un
   **refresh token** : depuis son serveur avec son secret, ou depuis son code
   navigateur avec PKCE.
5. À chaque **refresh**, la route est choisie de nouveau, avec ce qu'est la
   personne à ce moment-là. Un rôle retiré, un tenant quitté, une route
   désactivée : chacun s'applique au refresh suivant, pas à la prochaine
   déconnexion.

Il n'y a pas d'écran de consentement parce que les clients sont déclarés par un
administrateur : celui qui a déclaré l'application a déjà décidé qu'elle peut
savoir qui s'y connecte.

## Avant tout : une adresse publique

Une application compare l'émetteur de ses jetons à celui que lui a donné la
découverte de son fournisseur : les deux doivent donc être une seule adresse, celle
qu'atteignent ses utilisateurs. L'émetteur ne se tape pas : c'est le **nom public**
du plan Application, déclaré dans **Domains & TLS**, onglet **Application**
([Domaines et TLS](/docs/operations/tls)), écrit `https://<nom>` - qui que ce soit
qui le serve, la gateway ou un proxy devant. Un nom de cette machine (`localhost`)
donne `http://localhost:<port du plan de données>`, pour la gateway d'un
développeur.

- **Un nom public** : c'est l'émetteur.
- **Plusieurs** : le tiroir **OIDC / JWT** les propose dans **Public address** ;
  tant qu'aucun n'est choisi, le premier. Un nom retiré emporte le choix, et
  l'émetteur passe au premier qui reste.
- **Aucun** : les jetons disent `meerkat`, le fournisseur reste éteint - chaque
  endpoint répond par la phrase qui dit où déclarer un nom - et le tiroir mène à
  l'onglet Application.

### Deux émetteurs, un par porte

Le nom public est l'émetteur de la porte **publique** : le document de découverte
public, et les jetons demandés sur le plan Application - par un navigateur (une
application sans serveur) ou par un serveur hors du cluster.

Un serveur **dans** le cluster a sa propre porte, le plan interne, et son propre
émetteur : le **nom complet du plan interne**, tel que le runtime le nomme (en
Kubernetes `https://<release>-internal.<namespace>.svc.cluster.local:7443` dès qu'un
certificat y est placé). Le document de découverte interne le nomme, et les jetons
que ce serveur demande sur le plan interne le portent. Le tiroir **OIDC / JWT** le
montre sous **Issuer (internal)**, à copier tel quel : il est comparé à la lettre.
Chaque lecteur trouve dans ses jetons l'émetteur que son document a nommé, et un
serveur du cluster n'a besoin de rien du DNS public.

Le JWT d'identité des routes (mécanismes **JWT** et **Signed JWT**) porte lui aussi
l'émetteur interne ([Le JWT d'identité](/docs/auth/service-jwt#lmetteur)).

## Déclarer le client

Un client est l'application derrière un **upstream** : l'adresse vers laquelle
les routes de l'application transmettent, par exemple
`http://billing.apps.svc:8080`. Un upstream a un seul client, et une route ne
choisit pas son client : c'est celui de son upstream. Deux routes sur le même
upstream partagent le client sans rien nommer
([Deux niveaux d'accès](#deux-niveaux-daccs)).

**Infra > Routes**, le bouton **OIDC / JWT** à côté de **Global**. Sous les clés,
**OIDC clients**, puis **New client**. Un seul formulaire, puis une étape :

| Champ | Ce qu'il décide |
|---|---|
| **Upstream** | l'adresse vers laquelle les routes de l'application transmettent. Tapez-la, ou cliquez sur le chevron du champ pour choisir parmi les upstreams des routes existantes : un upstream qui a déjà un client y est grisé, avec le nom de ce client. Un upstream qu'aucune route n'utilise encore peut être tapé : une route créée dessus plus tard sera celle de ce client |
| **Client secret** | d'où vient le secret, un choix parmi trois (ci-dessous) |
| **Back-channel logout** | un chemin de l'application, par exemple `/backchannel-logout`, appelé sur son upstream quand une session se termine ([Back-channel logout](#back-channel-logout)). Une adresse entière est acceptée aussi. Vide, l'application n'est pas prévenue |
| **Audience** | le `aud` des access tokens : le nom que l'application s'attend à y trouver. Vide, l'identifiant du client. Un texte de 255 caractères au plus, sans caractère de contrôle ; les espaces aux deux bouts sont retirés. Le `aud` de l'ID token est toujours l'identifiant du client |
| **Token lifetime** | la durée de vie des ID tokens et des access tokens : 5 minutes par défaut, de 1 minute à 24 heures. Un refresh les renouvelle |

Un client ne déclare aucune adresse de retour : ses routes disent où vit
l'application ([L'adresse de retour](#ladresse-de-retour)).

![Un nouveau client : son upstream et son secret dans le formulaire](img/console/oidc-client.webp)

**Next** mène aux routes de cet upstream. Celles qui ne transmettent encore rien
sont cochées : à **Create**, les routes cochées passent au mécanisme OIDC, et
rien d'autre n'y bouge. Une route garde les faits que sa section **Identity**
déclare, sous leurs noms ; celle qui ne déclarait rien envoie tous les faits,
comme cette section les montre cochés, avec `username` en `preferred_username`
et `fullname` en `name`. Les autres gardent ce qu'elles transmettent ; elles
peuvent être cochées aussi. Quand aucune route n'est sur cet upstream, la page
le dit.

![Les routes de l'upstream, celles qui ne transmettent encore rien cochées](img/console/oidc-client-routes.webp)

### L'identifiant du client

L'identifiant du client ne se tape pas : un client s'appelle par l'hôte de son
upstream, `http://billing.apps.svc:8080` donne donc `billing.apps.svc`. Il se lit
dans la liste **OIDC clients** une fois le client créé, avec un bouton de copie à
côté : c'est là qu'on le copie pour la configuration de l'application. Une fois
le client créé, son identifiant ne change plus.

- Un upstream qui est une adresse IP ou une référence au coffre ne donne aucun
  nom : un champ **Client id** apparaît alors pour en taper un - lettres
  minuscules, chiffres, `.`, `_` et `-`, 63 caractères au plus.
- Par l'API ou un agent, un `id` explicite peut toujours être donné.
- Un client déclaré avant que les clients aient un upstream garde son
  identifiant : au démarrage de la gateway, il a pris l'upstream de la route qui
  le nommait.

### Le secret du client

Un seul champ sous les trois choix, quel que soit le choix :

| Choix | Le champ | Quand |
|---|---|---|
| **No secret** | désactivé | du code qui tourne dans un navigateur ou sur un téléphone, qui ne peut rien cacher : il se prouve par **PKCE** (S256), qui devient obligatoire |
| **Given by the application** | collez le secret, ou choisissez une clé d'un Secret Kubernetes dans la liste qu'il ouvre | l'application impose le sien : son chart le génère, ou son éditeur l'a figé. Collé : de 16 à 256 caractères, sans espace |
| **Generated by Meerkat** | un secret qui commence par `mko_`, tiré dans le formulaire, avec un bouton de copie et un bouton pour en tirer un autre | l'application prend le secret qu'on lui donne : copiez-le dans sa configuration avant d'enregistrer |

Un secret tapé ou tiré n'est gardé que sous forme de son sha256, et ne se montre plus jamais :
la liste montre le début d'un secret tiré, `mko_...`, et pour celui de l'application
*application's secret* suivi de l'empreinte de son hash (`sha256:1a2b3c4d`) : aucun de
ses caractères n'est montré, ni dans la liste ni dans le journal d'audit. La longueur minimale est là parce que le sha256
voyage dans une configuration exportée, et qu'un secret court se retrouve à partir
de lui.

#### Un secret lu dans un Secret Kubernetes

Quand le chart de l'application écrit son secret dans un Secret Kubernetes, personne
n'a à le recopier : sous **Given by the application**, choisissez la clé dans la liste du
champ. Le secret est alors lu là à chaque connexion, et la rotation du secret par
l'application suffit.

::: details D'où viennent les clés, et ce que demande leur lecture
La liste du champ propose les clés que lisent dans des Secrets les applications **derrière les routes
déclarées** - trouvées dans leurs pods : une variable prise dans la clé d'un Secret
(`secretKeyRef`), un Secret entier en variables (`envFrom`) ou en fichiers (un
volume) - chacune avec les routes d'où elle vient. Choisie, la clé
(`namespace/nom/clé`) est l'endroit où le secret est **lu à chaque connexion** :
aucun hash n'est gardé, et la rotation du secret par l'application suffit. Tapée, la
valeur est le secret lui-même.

- La lecture demande `rbac.readSecrets` dans le chart, actif par défaut : `get` sur
  les Secrets du cluster, jamais `list` - la proposition vient des pods, aucun
  Secret n'est jamais listé ([Kubernetes](/docs/deploy/kubernetes)).
  `rbac.readSecrets: false` l'éteint ; le secret se colle alors.
- Une clé illisible est refusée au moment où on la choisit, avec la raison. Si elle
  le devient plus tard, l'application est refusée à sa connexion suivante, et le
  journal de la gateway dit pourquoi.
- La ligne de la liste indique **Secret** `namespace/nom/clé`.
:::

Modifier un client affiche le début de son secret et le garde tel quel. Tirez-en un
autre ou collez-en un autre et l'indication le dit : **le secret actuel cesse de
fonctionner à l'enregistrement**, et l'application ne connecte plus personne tant
qu'elle n'a pas le nouveau. Annuler le laisse fonctionner.

Une modification finit sur ses routes, comme une déclaration : **Next** liste les
routes de l'upstream, celles qui connectent par le client cochées. Une route que
vous cochez prend le mécanisme OIDC et garde les faits que sa section **Identity**
déclare. Une route que vous décochez s'arrête : elle ne transmet plus rien, et
garde ses faits pour le jour où elle est cochée de nouveau. Retirer le mécanisme
dans la route elle-même (**Auth forward**, **None**) les garde de la même façon.

![Les clients sous les clés : un secret tiré par Meerkat, celui de l'application, et aucun](img/console/oidc-clients.webp)

Chaque ligne de la liste donne l'identifiant du client, avec son bouton de copie,
et nomme les routes du client ; un clic en
ouvre une sur sa section **Auth forward**. Une marque d'avertissement signale
quand l'une d'elles couvre tout un hôte. L'icône de clé, présente pour un secret tiré
par Meerkat ou quand il n'y en a pas encore, ouvre le client sur un **nouveau
secret** tiré par Meerkat, en vigueur une fois enregistré ; un secret que donne
l'application, ou un Secret où il est lu, se change par **Edit**. Un client ne se supprime pas tant qu'une route y connecte ses utilisateurs (mécanisme OIDC), et le refus nomme ces routes.

Les clients voyagent dans une [configuration](/docs/console/configuration), le secret
sous forme de son sha256 seulement (`secretHash`) : importé sur une autre gateway, un
client garde le même secret. Un client qui lit son secret dans un Secret voyage
sous forme de la référence (`secretRef`) : importé sur un autre cluster, il lit le
Secret de ce cluster. Un client confidentiel importé sans lui n'a **pas encore
de secret**, et sa ligne le dit : l'icône de clé tire le premier.

Dans un fichier de configuration, un client porte son `upstream`, et le
`identity.client` d'une route est en lecture seule : il est déduit de l'upstream.
Un document écrit avant est repris tel quel : un client sans upstream prend celui
de la route qui le nommait.

## Connecter un client depuis son document

Certaines applications publient un document qui décrit leur client - un "OAuth
Client ID Metadata Document", en JSON. **Connect client**, à côté de **New
client**, le lit plutôt que de demander ce qu'il dit. Trois étapes :

1. **Upstream** et **Client document path** : le chemin du document sur cet
   upstream, par exemple `/oauth-client.json`. **Next** lit le document.
2. Ce que dit le document est affiché, pas demandé (ci-dessous). Restent à
   régler : le secret quand le document en demande un, **Audience** et **Token
   lifetime**.
3. Les routes de l'upstream, comme pour **New client**.

**Un seul nom, quelle que soit l'adresse.** Le document est lu sur l'upstream,
dans le cluster, et le client porte le nom qu'il y donne : pour une application
qui construit son document à partir de l'adresse par laquelle elle est appelée,
c'est l'adresse même du document, `http://app.apps.svc:8080/oauth-client.json`.
Le navigateur de cette application passe par une route, où le même document est
à `https://app.example.com/app/oauth-client.json`, et c'est sous ce nom qu'il se
connecte. Meerkat remonte la route : une adresse servie par une route, et qui
mène au nom que porte le client dans le cluster, désigne ce client. De même
celle qui mène au document depuis lequel il a été connecté, pour une application
qui se nomme autrement, par sa racine par exemple. Rien
n'est à saisir ni à choisir pour cela, et cela vaut pour toutes les routes de
l'application, sous n'importe quel préfixe.

- Les jetons nomment le client comme l'application s'est nommée : le nom
  qu'elle vérifie est celui qu'elle a envoyé.
- L'application est prévenue des déconnexions à l'adresse que donne son
  document, sur son upstream, par un jeton adressé au nom qu'elle y porte.
- Une adresse qui mène ailleurs - un autre chemin, la route d'une autre
  application, quelque chose d'ajouté - ne désigne personne, et la connexion est
  refusée pour client inconnu.
- Les adresses du document situées sur l'hôte où il a été lu sont celles de
  l'application : elles peuvent être en simple `http` dans un cluster.

| Dans le document | Ce qu'il donne |
|---|---|
| `client_id` | l'identifiant du client : le nom que l'application enverra |
| `client_name` | le nom du client |
| `token_endpoint_auth_method` | s'il garde un secret : `none`, `client_secret_basic` ou `client_secret_post`. Toute autre méthode est refusée par son nom, par exemple `private_key_jwt` |
| `backchannel_logout_uri` | l'adresse où il est prévenu qu'une session s'est terminée ([Back-channel logout](#back-channel-logout)) |
| `redirect_uris` | ses adresses de redirection, montrées seulement |

Les adresses de redirection sont **montrées et n'autorisent rien** : un code ne
repart que sous les routes du client ([L'adresse de retour](#ladresse-de-retour)).
La liste signale celles qu'aucune route ne sert.

Sont refusés, avec un message qui nomme la chose :

- un document sans `client_id` ;
- un type de grant autre que `authorization_code` et `refresh_token`, ou un type
  de réponse autre que `code` ;
- une adresse de redirection en `http` (hors `localhost`), avec un joker `*` ou
  avec un fragment `#` ;
- un document de plus de 64 Kio ;
- une réponse qui n'est pas du JSON - une application qui répond sa page
  d'accueil à n'importe quel chemin : le message dit de vérifier le chemin, ou
  de déclarer le client à la main ;
- un document qui renvoie la gateway vers un autre hôte.

Le document est lu sur l'upstream, dans le cluster : la règle d'accès de la route
n'est pas sur le chemin. Cette règle garde des personnes, pas la gateway.

Un client connecté a un bouton dans la liste pour relire son document (**Read
its document again**), et la gateway le relit toutes les heures. Une lecture qui
échoue ne change rien : le client garde ce qui avait été lu, et la liste affiche
pourquoi.

Son nom, son adresse de back-channel logout et le fait de garder un secret sont
ceux du document : on change le document, pas le client.

## Sur la route

Dans l'éditeur de route, **Auth forward**, le mécanisme **OIDC (the service signs
in through Meerkat)** connecte les utilisateurs de la route par le client de son
upstream. La section **OIDC client** affiche ce client. Quand l'upstream n'en a
pas, elle propose **New client** et **Connect client**, ouverts sur l'upstream
de la route.

Sur un upstream qui a un client, une route peut garder un autre mécanisme :

- En **JWT** ou **Signed JWT**, elle continue d'envoyer son jeton à chaque
  requête, ce jeton nomme la session (`sid`), et le client est prévenu quand
  cette session se termine ([Back-channel logout](#back-channel-logout)).
- En **Headers**, la route n'a pas de client.

Ce que les jetons disent de la personne ne se choisit pas ici : c'est la section
**Identity** de la route, lue comme la lit le mécanisme JWT. **Claims sent** en
montre le résultat, chaque claim avec ce qu'il dit pour la personne qui édite.

- **Un fait coché dans Identity** est un claim, sous le nom que lui donne son
  champ **as** : `username` as `preferred_username`, `fullname` as `name`. Sans
  nom donné, le fait voyage sous le sien. Les rôles passent par l'expression que
  leur donne **Shape of the roles**, sur le même onglet.
- **Une valeur fixe**, sur l'onglet **Route** d'Identity, est un claim que tout
  le monde reçoit, le même pour tous ceux qui se connectent par cette route.

Un fait qui n'est pas coché n'est pas envoyé : décochez ce dont l'application n'a
pas l'usage. Les champs propres du tenant et du membre voyagent aussi, dans leur
espace de noms, comme dans un JWT.

![Une route en OIDC : le client de son upstream, les claims que portent ses jetons et ce que chacun dit pour la personne qui l'édite](img/console/route-editor-oidc.webp)

Choisir le mécanisme nomme deux faits comme toute bibliothèque OpenID les lit,
sauf si vous les avez déjà nommés : `username` as `preferred_username`,
`fullname` as `name`. Un fait que la personne n'a pas est omis plutôt qu'envoyé
vide.

Le fournisseur écrit certains claims lui-même, et ils sont refusés comme nom :
`iss`, `aud`, `exp`, `iat`, `nbf`, `nonce`, `azp`, `auth_time`, `at_hash`, `jti`,
`client_id`, `scope`, `sid`, `events`. `sub` fait exception : il vaut par défaut l'identifiant du
compte et peut être fixé, par exemple à une valeur constante quand une application
doit voir un seul compte partagé.

**Issuer**, sous les claims, remplace le `iss` des jetons de cette route. Laissez-le
vide : les jetons portent l'émetteur de la porte où ils sont demandés
([Deux émetteurs](#deux-metteurs-un-par-porte)). N'en écrivez un que pour une
application qui attend une valeur fixée dans sa propre configuration.

La route porte toujours le trafic de l'application, comme toute route. En OIDC,
elle n'ajoute rien aux requêtes et laisse `Authorization` intact : c'est là que le
code navigateur de l'application envoie son access token.

## L'adresse de retour

À chaque connexion, l'application donne l'adresse où elle veut retrouver la
personne (sa `redirect_uri`), et le code n'y part que si cette adresse est bien la
sienne. L'application est servie par les routes de son client - les routes de
son upstream qui utilisent le mécanisme OIDC : ces routes disent où elle vit, et
rien d'autre n'est accepté. Une adresse est acceptée quand, pour **une même**
route active du client,

- son schéma et son hôte sont l'**adresse publique** de la gateway (celle de
  l'émetteur), ou un nom du prédicat **host** de la route (https, ou le schéma de
  l'émetteur), et
- son chemin est sous le début littéral d'un des motifs **path** de la route,
  segment par segment : `/rabbitmq/**` accepte `/rabbitmq/` et tout ce qui est
  dessous, jamais `/rabbitmqx`. Un motif s'arrête à sa première variable :
  `/api/{tenant}/**` accepte ce qui est sous `/api`.

L'hôte d'une route ne se marie jamais au chemin d'une autre, et une route
désactivée n'accepte rien. Une query string est conservée ; un fragment, ou un
segment `..` qui sortirait du chemin, est refusé. Un agent lit ces endroits dans
`list_oidc_clients` (`acceptedUnder`), par exemple
`https://apps.example.com/rabbitmq/`.

> [!WARNING]
> Une route sur `/**` couvre **tout son hôte** : n'importe quelle adresse de cet
> hôte peut alors recevoir un code pour le client, et la liste des clients le
> signale. Donnez à une telle route un hôte à elle, ou un chemin plus étroit.

Une application servie hors de la gateway, ou sous un nom qu'aucune route de son
client ne donne (un prédicat host à joker, `*.example.com`, ne nomme aucune
adresse), ne peut pas utiliser le fournisseur : mettez-la derrière une route.

Le code navigateur de l'application peut appeler les endpoints token et userinfo
depuis les mêmes origines : l'adresse publique de la gateway et les hôtes des
routes.

## Qui peut se connecter : la règle d'accès de la route

Le client ne dit rien des personnes. Qui peut se connecter à l'application, c'est
la **règle d'accès** de ses routes, chacune posée dans **Security** comme toute
autre. Une personne qu'elle refuse reçoit la réponse de la gateway elle-même :
le choix de tenant quand un autre tenant la laisserait entrer, sinon la
page de refus qui nomme la règle.

### Deux niveaux d'accès

Deux niveaux pour une application - par exemple les administrateurs et les
lecteurs - sont **deux routes sur les mêmes chemins et le même upstream**, chacune
avec sa règle d'accès et ses claims. Elles partagent le client de l'upstream sans
le nommer :

| Ordre | Route | Règle d'accès | Valeur fixe dans Identity |
|---|---|---|---|
| 1 | *Supervision - admins* | rôle `MONITORING_ADMIN` | `level` = `admin` |
| 2 | *Supervision - lecteurs* | connecté | `level` = `viewer` |

La **première** route qui accorde la personne décide, exactement comme le routage
le fait pour les requêtes : un administrateur correspond à la première, tous les
autres retombent sur la seconde. Le choix étant refait à chaque refresh, perdre le
rôle fait des jetons suivants ceux d'un lecteur.

## Les adresses

On ne donne qu'une chose à l'application : l'**émetteur**. Tout le reste est dans
le document de découverte. Le haut du tiroir **OIDC / JWT**, sur l'image sous
[Le secret du client](#le-secret-du-client), donne les adresses bien connues à copier : **Discovery (internal)**, **Issuer (internal)**, **OIDC
discovery (public)** - affichée tant que le fournisseur répond - et **JWKS**.

| | Adresse publique (plan de données) | Plan interne |
|---|---|---|
| Émetteur | `https://apps.example.com` | `http://meerkat:7070` (le nom complet du plan interne) |
| Découverte | `https://apps.example.com/.well-known/openid-configuration` | `http://meerkat:7070/.well-known/openid-configuration` |
| Authorize | `https://apps.example.com/meerkat/oidc/authorize` | - (la porte d'un navigateur, jamais sur le plan interne) |
| Token | `https://apps.example.com/meerkat/oidc/token` | `http://meerkat:7070/meerkat/oidc/token` |
| Userinfo | `https://apps.example.com/meerkat/oidc/userinfo` | `http://meerkat:7070/meerkat/oidc/userinfo` |
| Clés (JWKS) | `https://apps.example.com/meerkat/oidc/jwks` | `http://meerkat:7070/meerkat/oidc/jwks` |
| Déconnexion | `https://apps.example.com/logout` | - |

- Le document de découverte **public** ne répond que tant qu'au moins un client
  est déclaré. Avant, le chemin appartient aux routes comme n'importe quel autre :
  une application derrière une route peut servir le sien.
- Le **plan interne** est pour le **serveur** de l'application, dans le cluster :
  il y échange ses codes et y lit les clés sans ressortir par le nom public. Son
  document de découverte nomme l'**émetteur interne**, l'endpoint authorize public -
  c'est le navigateur de la personne qui y va - et les autres à l'adresse qu'a
  utilisée le serveur. Dès
  qu'un certificat est placé sur le plan interne, la même chose est servie en HTTPS
  sur **7443** ([TLS](/docs/operations/tls#un-certificat-depuis-le-systme-de-fichiers)).
  `meerkat` désigne le nom de la gateway dans le cluster ; le tiroir OIDC / JWT
  écrit le vrai.
- Une bibliothèque qui part du seul émetteur (go-oidc, Argo CD, `issuer-uri` de
  Spring) lit `{issuer}/.well-known/openid-configuration` et vérifie que le document
  nomme ce même émetteur. Donnez à un serveur du cluster l'**émetteur interne**,
  copié dans le tiroir : il y trouve le document interne, et des jetons qui le
  portent. Un serveur hors du cluster reçoit l'émetteur public.

Pris en charge : `response_type=code`, PKCE `S256`, `prompt=none`, les grants
`authorization_code` et `refresh_token`, l'authentification du client par
`client_secret_basic`, `client_secret_post` ou aucune, les scopes `openid`
(obligatoire), `profile` et `email`, des ID tokens signés en **RS256** avec les clés
de la gateway. Les autres scopes sont ignorés plutôt que refusés ; les claims
viennent de la route, quels que soient les scopes. Userinfo répond les claims de
l'access token qui concernent la personne.

## La déconnexion

Une seule session compte, celle de la gateway, et une seule façon d'y mettre fin :
le **`/logout`** du plan de données, que le document de découverte donne comme
`end_session_endpoint`. Faites pointer la déconnexion de l'application vers
`https://apps.example.com/logout`.

- Depuis une page du même site - l'application servie par la gateway -, un
  `GET /logout` déconnecte aussitôt et mène à la page de connexion.
- Depuis n'importe où ailleurs, ou quand un navigateur la précharge avant un clic,
  une page demande d'abord, avec un bouton **Sign out**.
- Aucune adresse de retour n'est lue dans la requête : la personne arrive toujours
  sur la page de connexion.

Mettre fin à la session de la gateway révoque les codes et les refresh tokens nés
dans cette session. Un access token déjà émis reste valable jusqu'à son expiration,
d'où la durée courte par défaut. Une application qui ne termine que sa propre
session laisse la personne connectée à la gateway, et sa prochaine connexion passe
sans page.

### Back-channel logout

L'application garde sa propre session, et une déconnexion à la gateway ne la
termine pas : la gateway prévient l'application (OpenID Connect Back-Channel
Logout 1.0). Le document de découverte l'annonce : `backchannel_logout_supported`
et `backchannel_logout_session_supported`. L'ID token porte `sid`, le nom de la
session.

Un client est prévenu s'il dit où : **Back-channel logout** sur un client déclaré
à la main, le `backchannel_logout_uri` de son document pour un client connecté.
Sinon il ne reçoit rien.

Il est prévenu quand la session se termine :

- la personne se déconnecte ;
- sa session est révoquée ;
- son compte est désactivé ou supprimé ;
- toutes ses sessions sont fermées (une réinitialisation de mot de passe) ;
- son tenant est supprimé.

Et, sans que la session s'arrête, quand ce que l'application a appris ne tient
plus :

- ses groupes ou son appartenance changent ;
- un groupe qu'elle a est supprimé ;
- un rôle existant est modifié ou supprimé ;
- elle change de tenant ou de groupe actif.

Dans ces derniers cas, l'application met fin à sa session et la personne se
reconnecte sans rien saisir, avec ses nouveaux droits.

Une session qui expire d'elle-même ne prévient personne : le refresh token cesse
de marcher avec elle.

Le message est un `POST` en `application/x-www-form-urlencoded` avec
`logout_token=<JWT>`. Le jeton est signé avec les mêmes clés que les autres
(RS256, à vérifier avec le JWKS) ; son en-tête porte `typ: logout+jwt` et le
`kid`. Ses claims :

| Claim | Ce qu'il dit |
|---|---|
| `iss` | le même émetteur que les jetons que l'application a reçus |
| `aud` | l'identifiant du client |
| `iat` | le moment de son émission |
| `exp` | deux minutes plus tard |
| `jti` | l'identifiant propre du jeton |
| `events` | `{"http://schemas.openid.net/event/backchannel-logout": {}}` |
| `sub` | la personne |
| `sid` | la session, comme dans l'ID token |
| `tenant` | le nom du tenant de la session, en plus de la norme |

Il ne porte jamais de `nonce`.

L'application répond 2xx. Sinon la gateway réessaie 30 secondes plus tard, puis
2 minutes plus tard : trois tentatives en tout. L'envoi ne retarde jamais celui
qui a terminé la session. La piste d'audit garde une ligne par jeton parti
(`oidc.logout.sent`) ou abandonné (`oidc.logout.failed`), sur le client.

Une adresse sous une route du client est appelée à travers cette route,
directement sur l'application, sans passer par la règle d'accès.

## Essayer une connexion

Le bouton **Try a sign-in** sur la ligne d'un client (son icône est une porte avec une
flèche) essaie une connexion pour n'importe qui, sans lui et sans rien émettre. Choisissez la personne, et le tenant dans lequel
sa session serait ouverte (le seul qu'elle ait, par défaut) :

- la route qui la laisse entrer - la première des routes du client, dans l'ordre de
  routage, dont la règle le fait - ou un refus quand aucune ne le fait ;
- les routes dont la règle l'a écartée ;
- les claims de l'**ID token**, de l'**access token** et de **userinfo**, non signés.

Les claims sont construits par le code qui construit les vrais jetons, avec les rôles
et les faits de la personne et le rattachement des rôles de la route : ce que vous
lisez est ce que l'application reçoit. Cela répond à "pourquoi cette personne ne voit
rien dans l'application" avant de lui demander de se reconnecter.

![Une connexion essayée pour une personne : la route qui la laisse entrer, et les claims de l'ID token](img/console/oidc-try.webp)

## Quand ça ne marche pas

Ce que voient la personne ou l'application, et la ligne que journalise la gateway
(`OIDC sign-in refused`, avec le client et la raison, jamais un secret ni un jeton).
La page où arrive la personne dit ce qui ne va pas avec ses mots à elle, et lui donne
une référence à transmettre : c'est la référence de la première colonne.

| Symptôme | Cause |
|---|---|
| une page, référence `unknown-client` | l'identifiant du client n'est pas déclaré, ou mal écrit : déclarez-le dans Routes, **OIDC / JWT** |
| une page, référence `return-address` | l'adresse n'est sous aucune route active du client : vérifiez que la route de l'application transmet vers l'upstream du client et utilise le mécanisme OIDC. La ligne de journal nomme ce qui est arrivé (`redirect_uri`) et ce qui aurait été accepté (`accepted_under`) |
| `unauthorized_client` | aucune route active de l'upstream du client n'utilise le mécanisme OIDC |
| l'enregistrement d'une route est refusé | la route utilise le mécanisme OIDC sur un upstream qui n'a pas de client : le message dit d'en déclarer un |
| la page de refus, ou `access_denied` avec `prompt=none` | aucune route du client ne laisse entrer cette personne |
| une page, référence `no-public-name`, ou `temporarily_unavailable` | le plan Application n'a pas de nom public : déclarez-en un dans Domains & TLS, onglet Application |
| une page, référence `unreadable-request` | l'application n'a pas envoyé une demande d'autorisation OpenID Connect valide |
| `invalid_client` | un secret faux, ou un secret envoyé par un client déclaré sans |
| `invalid_grant` sur un refresh | la session de la gateway est finie (déconnexion, expiration), ou plus aucune route n'accorde la personne |
| l'application refuse l'audience du jeton | l'audience qu'elle attend n'est pas l'**Audience** du client |

## Communauté et Enterprise

| | Édition Community | Édition Enterprise |
|---|---|---|
| Le tiroir OIDC / JWT : émetteur, clés, découverte interne et JWKS | oui | oui |
| La ligne de découverte OIDC publique | verrouillée avec la marque Enterprise, sans adresse | tant que le fournisseur répond |
| Les clients OIDC, le mécanisme OIDC sur une route | visibles, verrouillés avec la marque Enterprise ; l'API refuse de déclarer un client | oui |
| Les endpoints du fournisseur | absents du binaire : les chemins retombent sur les routes | oui |

L'API du plan de contrôle est `/api/oidc/clients`, chaque changement audité avec le
secret masqué, avec deux endpoints de plus : `POST /api/oidc/document`, qui lit un
document sans rien déclarer, et `POST /api/oidc/clients/{id}/refresh`. Un agent a
les outils correspondants (`list_oidc_clients`,
`save_oidc_client`, `regenerate_oidc_client_secret`, `delete_oidc_client`,
`try_oidc_sign_in`, `read_oidc_client_document`, `refresh_oidc_client`), ainsi que
pour l'émetteur et les clés (`get_signing_keys`,
`set_issuer`, `renew_signing_keys`) : un assistant peut mettre une application
derrière la gateway de bout en bout, et le prouver par un essai. `save_oidc_client`
accepte `upstream`, `backchannelLogoutUri`, `documentUrl` et `signInRoutes`. Par l'API
ou un outil, un client confidentiel sans `secret` en reçoit un tiré par le serveur et
montré une fois dans la réponse ; avec le sien, celui de l'application, il le garde
et ne renvoie rien.

## Pour aller plus loin

- [Brancher une application](/docs/auth/connect-an-application) - des recettes, par
  mécanisme.
- [La règle d'accès d'une route](/docs/access/route-access) - les règles qui décident qui se
  connecte.
- [Sessions](/docs/auth/sessions) - ce qui met fin à la session de la gateway.
- [Le JWT d'identité](/docs/auth/service-jwt) - les clés et l'émetteur partagés avec
  cette page.
