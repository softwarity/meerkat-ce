---
title: Ce que la gateway injecte
section: Concepts
order: 25
summary: Le bouton utilisateur, la barre de navigation, l'agent de page et le mode clair ou sombre sont ajoutés par la gateway aux pages qu'elle relaie ; l'application n'a besoin d'aucune bibliothèque.
---

# Ce que la gateway injecte

Une route marquée **UI** sert des pages qu'un navigateur affiche, et la
gateway y ajoute quelques éléments au retour : un bouton utilisateur, une
barre de navigation, un petit script, et la préférence du visiteur entre clair
et sombre.

Elle les **ajoute**. On ne demande pas à l'application d'embarquer une
bibliothèque, d'appeler un endpoint, de parler un protocole ou d'être
reconstruite. C'est tout l'intérêt : une application interne qui tourne depuis
six ans reçoit un menu de déconnexion et un sélecteur de langue sans que
personne n'ouvre ses sources.

## Ce qui est ajouté

| | Ce que c'est | Activé par |
|---|---|---|
| Agent de page | `/meerkat/page.js`, qui installe `window.meerkatPage` | le fait que la route soit une route UI |
| Bouton utilisateur | un Web Component `meerkat-user-button` : qui vous êtes, le tenant, la langue, la déconnexion | un interrupteur sur la route |
| Portail de navigation | une barre `meerkat-portal-nav` qui liste les applications que cette personne peut ouvrir | le catalogue global en mode `portal` (Enterprise) ; elle remplace le bouton seul sur chaque page des applications qu'elle cite, avec son propre menu et son sélecteur de thème : la section **User button** d'une route ne s'y applique plus |
| Marquage d'identité | les rôles et les champs de l'utilisateur écrits dans le balisage même de la page, côté serveur | un interrupteur sur la route, champ par champ |
| CSS et JS personnalisés | les blocs de la section Page de la route, écrits là ou téléversés en fichiers | au moins un bloc |
| Point d'accroche de langue | une fonction que la gateway appelle quand le visiteur change de langue | une route dont la langue est transmise par script |

Le bouton utilisateur donne aussi accès à ce que la gateway détient pour
cette personne : ses applications, son profil, et **Signaler un problème**
lorsque le signalement de problèmes est activé. Avec les
[notifications](/docs/operations/notifications) activées (Enterprise), il porte
le nombre de ses non lues et une entrée **Notifications** qui les ouvre dans
un tiroir - sauf si la barre de portail porte sa cloche - et c'est lui qui
affiche un snackbar à l'arrivée d'une notification.

![Une page d'application avec le menu du bouton utilisateur ouvert : le compte et son tenant avec l'interrupteur clair ou sombre, Notifications avec son compteur, le sous-menu Applications déplié, Tenant, Languages, Developer, Report an issue et Sign out](img/console/user-button-menu.webp)

## Le menu Developer

Un compte qui a la capacité `dev` - root l'a toujours - trouve une entrée
**Developer** dans le menu du bouton utilisateur, sur la page de n'importe
quelle application. Sur une page sous le portail de navigation, le bouton est
celui du bout de la barre, et il porte le même menu.

| Entrée | Ce qu'elle ouvre | Quand elle est là |
|---|---|---|
| plug key | `/profile/dev/key`, où se dépose la clé publique du poste - cochée une fois déposée | le tunnel développeur est ouvert (**Infra, Plug**) |
| OpenAPI docs | la référence de l'API du plan de contrôle | toujours |
| UI test mode | la barre développeur, pour parcourir cette application sous une identité simulée | sur la page d'une route UI |

**La barre développeur** s'ouvre en haut de la page, avec un liseré ambre
autour qui marque chaque page servie sous l'identité simulée. Elle prend un
utilisateur et les rôles à cocher dans le catalogue, et les applique à votre
seule session sur cette route, pour une durée limitée : la page est servie
comme cette personne la verrait, et chaque appel arrive au backend marqué comme
un test et est journalisé sous votre vrai nom. L'onglet **DEV** sous la barre
la replie et la fait glisser le long du bord, hors de ce qu'elle couvre. La
bande plug, en bas d'une page servie depuis un poste de développeur, marche de
la même façon, depuis son onglet **plug**.

![La barre développeur sur une page d'application, dans son cadre ambre : la page servie en tant que bob, avec les rôles cochés pour le test, Apply et Exit test](img/console/ui-test-mode.webp)

Pour fermer tout cela sur une gateway de production, voir
[la surface développeur en production](/docs/deploy/one-gateway#la-surface-dveloppeur-en-production).

## L'agent de page

`window.meerkatPage` est la petite API sur laquelle s'appuient les éléments
injectés, et la page peut s'en servir elle aussi :

- `data()` - ce que la gateway sait de ce visiteur, les mêmes données que celles dont le bouton tire son affichage.
- `applyScheme`, `pickScheme` - lire et changer le mode clair ou sombre.
- `applyLanguage`, `pickLanguage`, `resolvedLanguage` - la même chose pour la langue.
- `onEvent`, `onLanguage` - s'abonner à ce qu'annonce la gateway.
- `signedOut` - ce qu'il faut faire quand la session a disparu.

L'agent surveille aussi l'échéance de la session, grâce à un cookie compagnon
lisible, et renvoie la page vers le parcours de connexion quand elle est
dépassée - plutôt que de laisser la personne remplir un formulaire qui sera
refusé.

> [!NOTE]
> L'agent est un script global, pas un Web Component. Le bouton utilisateur, lui,
> en est un.

## Clair et sombre

Le choix du visiteur est conservé dans un cookie pendant un an **et** sur son
compte : un navigateur qui ne l'a jamais vu applique donc le bon mode dès la
connexion. Sur la page elle-même, la gateway fait trois choses :

1. elle pose `color-scheme` et `data-meerkat-scheme` sur l'élément racine - cela suffit à toute application qui respecte la propriété CSS ;
2. elle pilote le mécanisme **propre** à l'application, si elle en a un : un attribut nommé, deux attributs sans valeur, ou une classe, sur la balise que vous désignez ;
3. elle écrit la clé `localStorage` de l'application, dans le vocabulaire de l'application - et elle l'écrit **avant** que l'application ne démarre, depuis un petit script en ligne placé avant tout le reste.

C'est ce troisième point qui permet à un framework lisant son thème dans le
stockage au démarrage de s'afficher directement dans le bon mode, au lieu de
faire apparaître le mauvais un instant avant de se corriger.

Le deuxième et le troisième se règlent dans la section **Color scheme** de la
route, sur une route UI :

![La section Color scheme de Billing : une classe sur la balise html avec une valeur par mode, et la clé localStorage de l'application écrite pour chaque mode](img/console/route-editor-color-scheme.webp)

> [!TIP]
> La palette du thème n'est **pas** injectée dans votre page. Elle voyage dans
> le JSON que récupèrent le bouton et la barre, et s'applique à l'intérieur de
> leur shadow root : rien de ce qu'ajoute la gateway ne peut modifier par
> accident le style de votre application.

## Ce que la page apprend de l'appelant

Il existe deux voies, qui répondent à des besoins différents.

**Le marquage** est écrit côté serveur dans le HTML, sans script et sans
aller-retour. Les rôles arrivent sous forme de classes, d'un attribut unique ou
d'une balise `<meta>`. Les champs de l'utilisateur arrivent de la même façon -
`username`, `email`, `tenant`, `tenantid`, `locale`, et les champs que votre
installation a définis. Tout est échappé à l'écriture.

C'est ce qui permet au CSS piloté par les rôles de fonctionner dès le tout
premier affichage : une page peut masquer un bouton à tous ceux qui ne
détiennent pas un rôle, avec une feuille de style et rien d'autre.

**Le JSON**, sur `/meerkat/user-button.json`, est ce que lit un script qui veut
la vue d'ensemble : l'identité, les tenants vers lesquels cette
personne peut basculer, les applications qu'elle peut ouvrir, ses rôles et ses
groupes. Il est servi en `no-store`.

Aucune de ces deux voies n'est celle par laquelle un **service upstream** apprend
qui appelle. Il s'agit d'un mécanisme distinct - des en-têtes ou un JWT signé,
configurés dans la section Identity de la route - et la gateway commence par
purger toute valeur entrante de ces en-têtes : un appelant ne peut donc pas se
faire passer pour quelqu'un d'autre. Une application peut aussi connecter elle-même
ses utilisateurs, par Meerkat comme fournisseur OpenID : voir
[Brancher une application](/docs/auth/connect-an-application).

## Votre propre CSS et JavaScript

La section **Page** de la route tient une liste de blocs. Chacun est du **CSS
ou du JavaScript**, **écrit dans la console** ou **téléversé en fichier**, et se
place à l'un de trois endroits :

![La section Page de Billing : les rôles et les infos de l'utilisateur posés sur body, une feuille de style écrite dans la console en fin de head, et un script téléversé en fichier, différé en fin de body](img/console/route-editor-custom.webp)

| Endroit | Où | À quoi il sert |
|---|---|---|
| Début du head | juste après `<head>` | un script qui doit tourner avant tout le reste |
| Fin du head | juste avant `</head>` | **le défaut.** Une feuille de style placée là vient après celles de l'application : à poids égal, ses règles l'emportent |
| Fin du body | juste avant `</body>` | un script qui a besoin du balisage de la page |

À un même endroit, les blocs gardent **l'ordre de la liste**, qui se réordonne
par glisser-déposer : une bibliothèque passe au-dessus du code qui s'en sert. Un
script **s'exécute** :

- **là où il est** : le navigateur suspend l'analyse de la page le temps qu'il
  tourne ;
- **différé** : une fois la page analysée, dans l'ordre de la liste (le défaut
  pour un fichier) ;
- **async** : dès qu'il arrive, sans ordre garanti ;
- comme **module**.

Différé et async ne valent que pour un **fichier** : un navigateur les ignore sur
un script écrit dans la page.

Un fichier téléversé n'est pas recopié dans la page : il est lié depuis
`/meerkat/route-assets/<id de route>/<nom>?v=<version>`. La version change avec
le contenu, donc le navigateur garde le fichier pour de bon et ne le
redemande qu'au téléversement d'une nouvelle version. Seuls les fichiers qu'un
bloc nomme sont servis là, et un fichier que la liste ne nomme plus est supprimé
au prochain enregistrement.

Un fichier se lit aux mêmes conditions que la page qui le lie : seulement sur les
noms d'hôte de la route, et sous sa règle d'accès (une route réservée aux
personnes connectées ne livre ses fichiers qu'à elles, et le navigateur ne les
garde qu'en cache privé). Un fichier qu'un navigateur afficherait comme un
document - HTML, SVG, XML - est servi avec `Content-Security-Policy: sandbox` :
ouvert directement, il ne peut exécuter aucun script avec la session du
visiteur.

Une route écrite avant cette liste avait deux blocs libres, CSS et JavaScript ;
ils en sont devenus les deux premières entrées, au début du head où ils étaient
injectés : aucune page n'a changé.

## D'où viennent les ressources

Tout ce qui se trouve sous `/meerkat/...` est servi par le moteur de la
gateway lui-même, et non par une route : `page.js`, `user-button.js`,
`portal.js` et les fichiers JSON qui les accompagnent. Les scripts sont mis en
cache cinq minutes ; tout ce qui porte une identité est en `no-store`.

> [!WARNING]
> `/meerkat/` est réservé. Une route dont les prédicats le couvrent ne recevra
> jamais les requêtes vers ces chemins.

## Sous la Content-Security-Policy de l'application

Une application qui envoie une Content-Security-Policy, en en-tête ou dans une
balise `<meta>`, n'y a pas inscrit les scripts de la gateway. La gateway les
déclare à la politique, et rien d'autre :

- chaque `<script>` et chaque `<style>` injecté porte un nonce tiré pour cette
  réponse, et la politique reçoit ce nonce ;
- là où la politique juge les fichiers de script par leur provenance (pas de
  `'strict-dynamic'`), elle reçoit `https://<votre hôte>/meerkat/`, le préfixe
  propre à la gateway, jamais toute l'origine : un script de la même origine que
  l'application a laissé hors de sa politique y reste ;
- là où elle restreint ce que les scripts peuvent appeler (`connect-src`), elle
  reçoit le même préfixe et les trois endpoints que le bouton utilisateur appelle
  en dehors, `/logout`, `/select-tenant` et `/select-group`.

Une politique qui admet déjà toute l'origine (`'self'`) reste telle qu'elle a été
écrite.

## Quand rien n'est injecté

Réécrire une réponse impose de la mettre en mémoire tampon ; la gateway
limite donc volontairement les cas où elle le fait. Rien n'est injecté quand :

- la réponse n'est pas du `text/html` ;
- le corps n'est pas un **document complet** - un fragment HTML renvoyé à une requête XHR n'a pas de `<head>` et repart intact, car ajouter quoi que ce soit en tête d'un gabarit casse le framework qui l'a demandé ;
- le statut est 204, 304 ou 206 ;
- la connexion est un upgrade, ou le corps est un flux server-sent events ;
- la réponse indique `Cache-Control: no-transform` ;
- le corps dépasse le plafond de réécriture - 20 Mio par défaut, réglable de 1 à 256 ;
- le corps est compressé dans un format que la gateway ne sait pas réencoder. Les encodages identity, gzip et brotli font l'aller-retour ; **zstd, non**, et une réponse en zstd est transmise telle quelle.

Une injection abandonnée ne laisse aucune trace : ni erreur, ni en-tête, ni
ligne de journal. Si le bouton manque sur une page, commencez par vérifier les
conditions ci-dessus. Deux commandes les testent depuis un terminal. La
première affiche les en-têtes qui décident (type, compression, cache) ; la
seconde compte la balise de l'agent de page dans la page, `1` quand la gateway a
injecté, `0` sinon :

```bash
curl -s -D - -o /dev/null -H 'Accept: text/html' https://apps.example.com/billing/ \
  | grep -i 'content-type\|content-encoding\|cache-control'
curl -s -H 'Accept: text/html' https://apps.example.com/billing/ | grep -c '/meerkat/page.js'
```

Sur une route qui exige un appelant connecté, ajoutez votre session aux deux,
copiée depuis le navigateur : `-b 'MEERKAT_SESSION=...'`. Sans elle, la gateway
répond par une redirection vers la connexion, et il n'y a pas de page à
examiner.

Une réponse réécrite perd l'`ETag` de l'upstream, puisque les octets ne sont plus
ceux dont l'upstream a calculé l'empreinte, et part en `no-cache` : le navigateur
interroge la gateway avant de la réutiliser, et un changement de
configuration se voit donc au chargement suivant. Cette question ne coûte rien
quand rien n'a changé : la page reçoit un `ETag` qui lui est propre, une
empreinte des octets réellement envoyés, et la gateway répond à un
`If-None-Match` concordant par un `304` vide. Modifiez quelque chose dans la
console, et les octets changent, donc l'empreinte aussi. Une réponse qui porte
une identité est marquée `no-store, private` à la place, sans validateur :
aucun cache partagé ne peut ainsi servir la page d'une personne à une autre.
