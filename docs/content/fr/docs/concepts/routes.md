---
title: Routes
section: Concepts
order: 21
summary: Une route répond à deux questions - cette requête est-elle pour moi, et qu'en fais-je - et tout dépend de l'ordre dans lequel les routes sont essayées.
---

# Routes

La route est l'unité de configuration de Meerkat. Elle porte tout : les
requêtes qu'elle veut, ce qu'elle leur fait, où elles vont, qui peut passer, le
temps accordé à l'upstream, le volume qu'il peut transporter. Il n'y a pas d'objet
service à créer au préalable : une route dotée d'une URL d'upstream est une route
complète.

Les routes vivent dans la base de données et se modifient depuis la console.
Une route enregistrée s'applique aussitôt.

![L'écran Routes](img/console/routes-list.webp)

## Les quatre parties

**Les prédicats** répondent à la question *cette requête est-elle pour moi ?*.
C'est la moitié qui reconnaît les requêtes, et ils se combinent par un **ET** :
une route qui porte un prédicat de chemin et un prédicat d'hôte exige les deux.

**Les filtres** transforment. Un filtre de requête réécrit ce qui part vers
l'upstream, un filtre de réponse réécrit ce qui en revient, un filtre de garde
(gate) refuse purement et simplement une requête, et un filtre terminal répond
à la place de l'upstream.

**L'upstream** est la destination de la requête : `http://`, `https://` ou
`h2c://` pour HTTP/2 en clair, le protocole que parle un service gRPC à
l'intérieur d'un cluster.

**L'accès** est la règle de la route : qui peut passer. Une règle vide signifie
que la route ne demande rien et que l'upstream décide seul.

## Ce qu'une route peut reconnaître

| Prédicat | Porte sur |
|---|---|
| `path` | le chemin de la requête, avec les motifs `*` et `**` |
| `host` | l'en-tête Host |
| `method` | le verbe HTTP |
| `header`, `cookie`, `query` | une valeur nommée, présente ou égale à une valeur donnée |
| `remote-addr` | l'adresse du pair, par CIDR |
| `x-forwarded-remote-addr` | la même chose, lue dans l'en-tête de transfert |
| `time-window` | une période, pour une route qui n'existe qu'à certaines heures |
| `version` | une plage de versions d'API, lue dans un en-tête, un paramètre de requête ou le chemin |
| `weight` | une part du trafic, tirée au sort à chaque requête, pour un déploiement canari |

> [!NOTE]
> Un prédicat de langue, l'exclusion par expression régulière et une option de
> barre oblique finale sont décrits mais pas encore réalisés. La liste
> ci-dessus correspond à ce qui existe.

## Ce qu'une route peut faire à une requête

Les filtres s'exécutent par phases, et la console les regroupe dans l'ordre où
ils s'exécutent :

- **Gates** refuse avant toute autre chose : `max-request-body`, `max-request-headers`.
- **Incoming** réécrit la requête : `strip-prefix`, `prefix-path`, `rewrite-path`, `set-path`, `set-host`, `preserve-host`, et toute la famille des opérations sur les en-têtes, les paramètres de requête et les cookies - définir, ajouter, supprimer, renommer, copier, réécrire.
- **Outgoing** réécrit la réponse : la même famille pour les en-têtes, plus `set-status`, `cache-control`, `security-headers`, `cookie-attributes`, `dedupe-response-header`, `rewrite-location`, `remove-json-fields`.
- Avec un filtre **Terminal**, la route répond d'elle-même : `redirect`, `maintenance`, `respond`, `files`. Ils n'ont pas de section à eux : ce sont les valeurs du **Mode** de la section Target, tous les modes sauf Proxy.

Une route qui porte un filtre terminal ne relaie rien : ses filtres entrants et
la transmission de l'identité sont donc abandonnés. La console désactive ces
sections plutôt que de vous laisser saisir des réglages qui ne serviraient à
rien.

## L'ordre, et pourquoi tout en dépend

Les routes sont essayées par **ordre croissant**, et c'est **la première qui
reconnaît la requête qui répond**. À ordre égal, le nom départage : une même
configuration se compile donc toujours en une même table.

Deux aspects de cet ordre surprennent, et tous deux sont voulus.

**La sécurité fait partie de la sélection.** Deux routes peuvent couvrir les
mêmes chemins et ne différer que par leur public. Un appelant que la règle
écarte **retombe sur la route suivante qui reconnaît la requête**. C'est ce qui
permet de placer une route `/reports/**` réservée aux rôles de la finance
au-dessus d'une route `/reports/**` ouverte à tous les autres.

**Une règle `deny` ne laisse jamais retomber.** La seule règle écrite pour
fermer un chemin le ferme. Tout autre comportement en ferait une redirection.

Si toutes les routes qui reconnaissent la requête ont écarté l'appelant, c'est
la **première** d'entre elles qui produit le refus - avec le motif qu'elle
connaît, et le changement de tenant qu'elle peut proposer. Un 404 sec
serait ici la seule réponse dont personne ne peut rien faire.

Si aucune route n'a reconnu la requête, la gateway répond 404 et le compte à
l'échelle de la gateway : un nombre croissant de requêtes non reconnues
trahit une erreur de configuration que quelqu'un doit voir.

Ce que porte ce 404 dépend de qui demande. Un **navigateur qui demande une
page** (`GET` ou `HEAD`, avec `text/html` accepté) reçoit une page de la gateway
elle-même, aux couleurs de l'installation et dans la langue du visiteur : elle
nomme le chemin demandé et dit où aller ensuite. Avec le
[portail](/docs/customise/portal), elle porte la barre de navigation qu'une page
proxifiée porte pour ce visiteur et renvoie à son menu. Sans portail, elle
liste les applications que le visiteur peut ouvrir, avec son profil s'il est
connecté et la connexion s'il ne l'est pas. Tout le reste - un client d'API, un
script qui charge une ressource, un formulaire envoyé - reçoit le
`404 page not found` brut. Dans tous les cas le statut reste 404, jamais une
redirection. Les deux formes de la page sont montrées dans
[Les pages intégrées](/docs/customise/built-in-pages#la-page-introuvable).

**La racine est la seule exception.** `/` est ce que tape quelqu'un qui ne
connaît que le nom du site : quand aucune route ne la sert, un navigateur ne
s'entend pas dire qu'elle n'existe pas. Il est redirigé vers la première route
UI, dans l'ordre de reconnaissance, que l'appelant peut ouvrir, qu'elle soit
au portail ou non. Un visiteur non connecté est envoyé vers la première route
UI ouverte à tous, et vers la page de connexion s'il n'y en a pas : elle le
ramène à `/` une fois connecté. Une personne connectée qu'aucune route n'admet
reçoit la page ci-dessus, qui le dit. Un client d'API qui demande `/` reçoit
toujours le 404 brut, et une route qui réclame `/` y répond comme avant.

## La route attrape-tout

Une route attrape-tout n'est pas un réglage : c'est une route ordinaire dont le
prédicat de chemin vaut `/**` et qui est placée en dernier. Elle n'a aucun
privilège : elle se trouve simplement essayée après toutes les autres, et
récupère donc tout ce qui n'a pas été reconnu, `/` compris.

Une installation neuve n'en a pas : un chemin non reconnu répond 404 - la page
ci-dessus, pour un navigateur. Ajoutez-en une quand vous voulez que ces chemins
mènent quelque part - à votre propre page d'accueil, par exemple. Elle passe
avant cette page : la page ne répond qu'à ce qu'aucune route ne sert.

> [!TIP]
> Une nouvelle route est créée avec l'ordre `0`, ce qui la place **en tête** de
> la table : elle est essayée avant toutes celles qui existent déjà. Pour
> changer cela, faites glisser les lignes sur l'écran Routes.

## Deux types de route

Toute route est une route de service. **UI** est un indicateur qui s'y ajoute - la
case **UI** dans la liste de gauche de l'éditeur de route - et qui ouvre les
options n'ayant de sens que pour ce qu'un navigateur affiche : le
bouton utilisateur injecté, le mode clair ou sombre, l'identité inscrite dans
la page. Sur une route UI, un refus mène à une page ; sur une route de service,
il reste un 403, parce que personne ne lit un 403 dans un navigateur.

Voir [Ce que la gateway injecte](/docs/concepts/data-plane-chrome).

## Ce qu'une route porte encore

| | Quoi, et d'où vient la valeur à défaut | Où cela se règle |
|---|---|---|
| Timeouts | connexion et première réponse, par route, sinon ceux de l'installation, sinon 5 s / 15 s. Le corps n'est jamais borné : un téléchargement ou un websocket qui a commencé dure aussi longtemps que nécessaire | **Target**, *When the service is slow or down* ; la valeur de l'installation sous **Global**, dans le bandeau de Infra > Routes |
| Disjoncteur | désactivé par défaut. Après N échecs consécutifs, la route cesse d'appeler l'upstream et sert la page d'indisponibilité, puis laisse passer une requête une fois le temps de repos écoulé. Un 500 ne compte pas : un service qui répond 500 fonctionne, et il a un bug | **Target**, *Stop calling this service when it stops answering* |
| Rate limits | plusieurs à la fois, chacun indexé sur un critère différent - la route, un utilisateur, un jeton, un tenant, une adresse. Le premier dépassé répond | **Rate limits** |
| Transmission de l'identité | ce que l'upstream apprend de l'appelant - par des en-têtes, ou par un JWT signé ; ou, dans l'autre sens, l'application connecte ses utilisateurs par Meerkat [fournisseur OpenID](/docs/auth/oidc-provider) | **Identity** (ce qui est transmis), **Auth forward** (comment) |
| Langues | les langues que propose la route, et la manière dont la langue est transmise à l'upstream | **Locales**, sur une route UI seulement |
| Spec OpenAPI | publiée par le service ou déposée ici ; c'est sur elle que se posent les règles par endpoint | **Target**, *The API contract* |

## Tester avant le trafic

Le bouton **Routing test**, dans le bandeau de **Infra > Routes**, compose une
requête qui n'est jamais envoyée - méthode, chemin, hôte, en-têtes, cookies,
adresse du client, heure, et l'identité sous laquelle elle sera jugée (**As
tenant**, **With roles**) - et, après **Play**, indique route par route laquelle
la prend. Chaque route a sa ligne, avec l'une des quatre réponses qui comptent :

| Ligne | Signifie |
|---|---|
| **takes this request** | cette route répond |
| **refused by** suivi d'un prédicat | ses prédicats ne reconnaissent pas la requête ; l'infobulle donne le détail |
| **matched, but its security refuses this caller** | les prédicats reconnaissent la requête, la règle d'accès écarte cette identité, et la route suivante est essayée |
| **not evaluated: a route above already matched** | une route placée plus haut dans la table a répondu avant |

![Le Routing test après Play, pour GET /billing/invoices en membre d'Acme Logistics : une ligne par route, avec les quatre réponses - reconnue mais refusée par sa sécurité, prend la requête, refusée par Path, non évaluée](img/console/routing-test.webp)

Quand aucune route ne prend la requête, la fenêtre dit que la gateway
répondrait 404. [Votre première route](/docs/start/first-route#vrifier-avant-vos-utilisateurs)
déroule un test complet.
