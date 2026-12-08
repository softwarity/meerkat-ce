---
title: Appels planifiés
section: Exploitation
order: 212
summary: La gateway appelle vos services à l'heure que vous indiquez, avec les rôles que la planification demande, et sans broker à installer.
---

# Appels planifiés

Un service demande à être appelé plus tard : "POST `/jobs/close` chez moi, tous les
jours". À l'heure dite, la gateway effectue cet appel **par sa propre porte
d'entrée**, avec une identité, et enregistre ce qui a répondu.

Votre service expose un endpoint - il en expose déjà. Aucune bibliothèque à
embarquer, aucun protocole maison, aucun broker à installer.

## Votre première planification

Il vous faut une route vers votre service (son identifiant est dans l'adresse de
l'éditeur de route, `/infra/routes/<id>`), et un rôle que cette route laisse passer.

::: steps
### Choisir qui peut appeler l'API

Ouvrez **Data plane, Scheduler** (`/data-plane/scheduler`) et appuyez sur **Access**.
Choisissez le mode : **None**, **Meerkat token** ou **Cluster token** (voir
[Qui peut l'appeler](#qui-peut-lappeler)). C'est un administrateur infra qui fait ce
choix.

### Créer le jeton, en mode Meerkat token

Dans le tiroir Access, **Create a token** ouvre **Infra, Access tokens** sur son filtre
**Internal**. Appuyez sur **New internal token**, nommez-le d'après le service qui le
détiendra, choisissez le périmètre **Scheduled calls only**, puis appuyez sur
**Create**. Le jeton ne s'affiche qu'une fois : copiez-le dans le secret du service,
sous le nom `MEERKAT_TOKEN` ci-dessous.

### Créer la planification, depuis le service

Depuis un pod du cluster, sur le plan interne :

```bash
curl -X POST http://meerkat:7070/api/schedules \
  -H "Authorization: Bearer $MEERKAT_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "orders hourly close",
    "routeId": "orders-api",
    "path": "/jobs/close",
    "roles": ["orders_batch"],
    "every": "PT1H"
  }'
```

La réponse est la planification, avec l'identifiant que prennent tous les autres
appels :

```http
HTTP/1.1 201 Created
Content-Type: application/json

{"id": "sch_83b4f3a9c1d24e6f9a0b7c5d2e1f4a38", "name": "orders hourly close",
 "routeId": "orders-api", "route": "Orders API", "roles": ["orders_batch"],
 "method": "POST", "path": "/jobs/close", "every": "PT1H", "paused": false, ...}
```

### La vérifier sur l'écran Scheduler

La planification apparaît aussitôt sur **Data plane, Scheduler**. Ouvrez-la et appuyez
sur **Run now** : l'appel part, et les exécutions du tiroir disent comment il s'est
terminé, avec ce qui a répondu. Un `403` à cet endroit signifie que la route ne laisse
pas passer `orders_batch`.
:::

## Ce que voit l'exploitant

**Data plane, Scheduler** liste tout ce qui est planifié, avec un filtre par
tenant et par service, et se met à jour en direct : une exécution qui
démarre, progresse et se termine apparaît sans rien rafraîchir. Les actions qui
s'y trouvent sont celles dont on a besoin à deux heures du matin : mettre en pause
(et reprendre), avancer le prochain tour, annuler l'exécution en cours, supprimer
- et écrire à quoi sert une planification quand son service ne l'a pas dit. Il
n'y a volontairement aucun
bouton pour en créer une ou changer ce qu'elle appelle : une planification appartient au service
qui en a besoin, et c'est lui qui l'écrit par l'API, sur le plan interne, depuis
ses propres écrans.

![L'écran Scheduler : une cadence, une ligne cron et une date unique, chacune avec ce à quoi elle sert sous son nom, sa prochaine exécution et sa dernière](img/console/scheduler.webp)

Une ligne par planification, **triée par nom**, si bien qu'une ligne reste à sa
place pendant qu'elle s'exécute : son nom et ce à quoi elle sert, **When**,
**Next run** et **Last run**. Une barre le long du bas de chaque ligne en donne
l'état : une piste discrète quand rien ne tourne, en mouvement pendant qu'un
appel attend sa réponse, qui se remplit avec la progression que le service
rapporte, et qui défile à l'envers en rouge pour une exécution perdue en attente
d'être renvoyée. Pendant une exécution, la ligne sous le nom dit en mots où elle
en est, et **Last run** affiche *running* et depuis quand : le résultat précédent
contredirait la barre. Il reste en tête des exécutions du tiroir, et la colonne
montre le nouveau quand l'exécution se termine. Ce qu'elle appelle - méthode, chemin et
route - est dans son tiroir, avec les rôles avec lesquels elle appelle et
**Created by**, l'appelant qui l'a écrite. Le tiroir s'ouvre sur sa
**description**, qu'un exploitant y écrit quand le service n'en a pas donné. **API** ouvre les appels que fait un service dans la doc des développeurs, **Access** décide qui peut
les faire. Supprimer une planification demande d'en taper le nom : le service qui
l'a écrite n'en est jamais averti, il n'est simplement plus appelé.

Une exécution en cours indique où elle en est - **calling**, en attente de la
réponse, **accepted**, le service a pris le travail, ou **lost, to be sent
again** -, de quelle tentative il s'agit, et ce que le service en a dit en dernier
("7 233 / 9 882 records"), en direct, sous le nom et dans son tiroir. Son prochain
tour affiche "after this run" : c'est la clôture qui l'arme, et "Run now" attend
ce moment. **Cancel run**, dans la section *Run in flight* du tiroir, l'arrête :
close tout de suite, le service prévenu à son compte rendu suivant.

Le tiroir d'une planification conserve **tous les tours qu'elle a exécutés** :
quand chacun s'est terminé, comment, ce qui a répondu, quel nœud a effectué
l'appel, de quelle tentative il s'agissait. En relancer un, c'est **Run now** :
le même appel, avec le payload d'aujourd'hui.

Une **action différée** déjà partie affiche "finished" et garde son résultat à
l'écran jusqu'à la purge. Un interrupteur les masque quand un service en envoie
assez pour noyer le reste, et root choisit juste à côté leur durée de conservation.

Les heures sont affichées dans le **fuseau de l'exploitant** - celui de son profil,
défini une fois et lu par les deux plans, UTC s'il n'en a choisi aucun : "2:24 AM"
ne veut rien dire tant que l'on ne sait pas de quel 2:24 il s'agit.

Un bouton **API** ouvre l'API du scheduler dans la
[doc des développeurs](/product/dev-mode#les-api-de-la-gateway) (`/meerkat/apidocs`),
dans un nouvel onglet : chaque opération avec l'adresse interne de **cette**
installation, et *Try it out* pour un compte qui a la capacité développeur.
L'écran ne crée rien : l'étape suivante est un appel que le service effectue
lui-même.

Le tiroir d'une planification conserve, replié, le **contenu qui permet de la
recréer** : les champs qu'une ligne ne peut pas montrer - le corps envoyé, les trois
réglages - et un exemple complet pour celui qui devra écrire la suivante.

Le filtre **Metadata** de cet écran accepte ce qu'accepte l'API - `station=42`, ou
`station=~^st-` - parce qu'un exploitant qui cherche une planification dans une
flotte la cherche d'après ce que le service a écrit dessus.

La création d'une planification n'en fait pas partie, à dessein : qui écrit une
planification choisit les rôles que portent ses appels, et cela regarde le service,
borné par qui peut appeler le plan interne - pas un formulaire que n'importe quel
administrateur remplit. Le plan de la console la refuse également, en toutes
lettres : écrire une planification revient au service, sur le plan interne.

## L'appel s'exécute sous le nom `meerkat`, avec les rôles que la planification demande

Tout le modèle de sécurité est là, et il tient en une phrase : **une planification
atteint exactement ce que ses rôles permettent d'atteindre**.

Il n'y a **aucun compte** derrière un appel planifié. La planification indique les
rôles que son appel doit porter (`roles`, ou `role` s'il n'y en a qu'un), la
gateway effectue l'appel sous le nom `meerkat`, muni de ces rôles, et tout ce qui
se trouve devant le service les lit comme il lit ceux de n'importe qui : les
prédicats, les filtres, la règle de la route, les règles par endpoint, les horaires
du tenant. Une planification qui demande le mauvais rôle n'est pas une
faille : c'est une planification qui échoue. À chaque tour, le `403` est retenté
deux fois, car il peut n'être qu'un moment (voir
[Quels échecs sont retentés](#quels-checs-sont-retents)) ; après la troisième
tentative, le tour se clôt en échec, et la console conserve la phrase qui
l'explique. Le tour suivant fait de même, jusqu'à ce que le rôle soit corrigé.

```json
{ "role": "station_fetch", "routeId": "stations-api", "path": "/fetch/station" }
```

Les rôles demandés passent par la **hiérarchie du catalogue**, exactement comme ceux
d'une session : demander un rôle parent accorde ce qu'il implique.

Pas de compte de service à créer, donc pas de droits à tenir à jour indéfiniment. Ce
qui borne une planification, c'est **qui peut en écrire une**, ce que décide
l'[accès](#qui-peut-lappeler) au plan interne : aucun titre, un jeton Meerkat ou le
jeton de ServiceAccount du pod, puis tout le monde ou seulement les services listés.
Qui peut écrire une planification peut demander n'importe quel rôle : c'est donc
cette liste qui fait la limite.

Si vous tenez à savoir à qui appartient une planification, notez-le dans les
**métadonnées** : `"metadata": { "owner": "stations-svc" }` est une clé comme une
autre, et vous pouvez chercher dessus.

## Quand l'endpoint appelé est protégé

**Fermé par la règle de la route, ou par une règle d'endpoint** : rien d'autre à
mettre dans la planification que `roles`. Le service reçoit l'identité, transmise
comme elle l'est pour un humain - par des en-têtes, par `REMOTE_USER` ou par un JWT
signé, selon ce que déclare la route. Un mauvais rôle produit un 403 que la console
affiche en toutes lettres, pas une faille.

**Fermé par un secret que le service attend lui-même** - une clé qui lui est propre,
un tiers : c'est le rôle de `headers`, avec une **référence au coffre** en guise de
valeur. Le secret n'est lu qu'au moment de l'appel : ni la base de données, ni
l'API, ni la console ne le voient.

## Au moins une fois

Un appel peut réussir de votre côté et échouer sur le chemin du retour, et une
gateway peut s'arrêter au beau milieu d'un appel. Chaque appel porte donc un
identifiant d'exécution, identique à chaque tentative :

```http
POST /jobs/close
Meerkat-Job: sch_83b4f3a9...
Meerkat-Job-Run: GvbDqbNG__YTOY00
Meerkat-Job-Attempt: 1
```

**Votre service doit ignorer un identifiant qu'il a déjà vu.** Le "exactement une
fois" exigerait une transaction partagée entre la gateway et votre service, donc
une base de données commune : précisément la dépendance dont ce produit se passe.

Quand la même exécution est-elle envoyée deux fois ? Uniquement quand personne ne
peut savoir si vous l'avez reçue :

| Ce qui s'est passé | Ce que fait la gateway |
|---|---|
| Vous avez répondu, quel que soit le statut | L'exécution se clôt sur cette réponse. Ce même appel n'est **jamais** renvoyé. Quelques échecs donnent droit à une autre tentative, sous la forme d'une nouvelle exécution dotée d'un nouvel identifiant - voir "Quels échecs sont retentés" |
| Vous avez répondu `202` | Le travail est à vous. Il n'est pas renvoyé, quoi qu'il arrive à la gateway - sauf si vous vous taisez au-delà du bail et que la planification le demande (`retryLost`, voir "Quand le service se tait") |
| L'instance qui effectuait l'appel s'est arrêtée avant votre réponse | Une autre instance le renvoie, avec le **même identifiant d'exécution** et un `Meerkat-Job-Attempt` augmenté de un |

La dernière ligne connaît trois bornes. **Trois tentatives** au plus, pour qu'un
appel qui fait tomber une gateway ne les fasse pas toutes tomber l'une après
l'autre. **Jamais plus tard que `catchUp`**, la même règle que pour un tour manqué
pendant que la gateway était arrêtée. Et **le délai de reprise** : immédiat quand
la gateway s'est arrêtée proprement - un déploiement progressif transmet ses
appels en cours en partant - et à l'expiration du bail, cinq minutes, quand elle est
morte brutalement.

## Un travail long répond 202

L'appel **démarre** le travail ; il n'en attend pas la fin. Un service qui répond
`202 Accepted` garde l'exécution ouverte et en rend compte jusqu'à la clore. C'est
ce qui permet d'exprimer un traitement de trois heures sans requête HTTP de trois
heures. Toute autre réponse clôt l'exécution sur-le-champ : 2xx, c'est un succès ;
le reste, un échec, avec le statut et ce que disait la réponse - une page d'erreur
est réduite à la phrase qu'un humain y lit, jamais à son doctype.

![Le tiroir d'une planification avec une exécution en cours : Accepted, the service reports its progress, la barre de progression et le détail 1 204 / 3 310 invoices locked, Cancel run, et sous Runs la tentative d'avant, en échec avec le 409 du service et ses mots](img/console/scheduler-run.webp)

### Le compte rendu

```http
PATCH /api/schedules/{id}/run
Content-Type: application/json

{"run": "GvbDqbNG__YTOY00", "progress": 73, "detail": "7 233 / 9 882 records"}
```

puis, à la fin, `{"run": "...", "state": "done", "detail": "9 882 records"}`.

| Champ | |
|---|---|
| `run` | Obligatoire : le `Meerkat-Job-Run` que portait l'appel (ou cet en-tête sur le compte rendu) |
| `state` | `running`, ou rien, pendant le travail ; `done` ou `failed` pour clore l'exécution |
| `progress` | De 0 à 100 : la barre de l'écran Scheduler |
| `detail` | Vos propres mots. Pendant l'exécution, affichés en direct sous le nom de la planification et dans son tiroir (200 caractères gardés) ; sur le compte rendu de clôture, gardés dans l'historique |
| `retryIn` | Avec `failed` seulement : rappelez-moi dans ce délai, une durée ISO - voir "Quand le service ne peut pas encore l'exécuter" |

**Avec quel jeton ?** Aucun. L'identifiant d'exécution est la preuve - 96 bits
aléatoires, donnés à votre service seul par l'appel -, donc un compte rendu est
accepté quel que soit le mode d'accès au plan interne. Exiger en plus le titre du
mode cassait toutes les exécutions en cours le jour où le mode changeait.

### La réponse à un compte rendu

La réponse est aussi la parole de la gateway à votre traitement, et un traitement
long l'entend à son compte rendu suivant :

| Statut | Sens | Ce que fait votre service |
|---|---|---|
| `204` | Enregistré | Il continue - ou, après `done`/`failed`, n'a plus rien à faire |
| `410 Gone` | **Arrêtez.** L'exécution est déjà close côté gateway | Il arrête le travail et ne rend plus compte de rien. Le corps dit pourquoi : `{"stop": "paused", "error": "..."}` |
| `409` | Un identifiant d'exécution que cette planification n'a jamais donné | Un bug : vérifier de quel `Meerkat-Job-Run` il rend compte |
| `422` | Le compte rendu contient une impossibilité (progression au-delà de 100, `retryIn` sur `done`) | Corriger le compte rendu |

Le `stop` d'un `410` :

| `stop` | Pourquoi |
|---|---|
| `paused` | La planification a été suspendue pendant l'exécution. L'exécution est close comme `cancelled` ; le tour suivant vient après une reprise |
| `cancelled` | Quelqu'un a annulé l'exécution - la console, un agent, ou un `DELETE /api/schedules/{id}/run` |
| `deleted` | La planification n'existe plus |
| `lost` | L'exécution a été close comme perdue : vous vous êtes tu au-delà du bail, et elle n'a pas été renvoyée |
| `closed` | L'exécution était déjà terminée - un compte rendu de clôture envoyé deux fois |

### Arrêter une exécution

Trois façons, toutes entendues par le service à son compte rendu suivant, qu'un
traitement long envoie de toute façon pour garder son bail :

- **Suspendre** la planification. L'exécution continue jusqu'au compte rendu
  suivant du service : il reçoit `410` avec `"stop": "paused"`, et l'exécution est
  close comme `cancelled`. Un compte rendu de **clôture** (`done`, `failed`) sur
  une planification suspendue est quand même accepté : le travail est fait, et
  jeter son résultat n'aiderait personne. Rien d'autre ne part avant la reprise ;
  un tour dû entre-temps part à la reprise, dans la limite de `catchUp`.
- **Annuler** l'exécution : le bouton **Cancel run** dans la section *Run in
  flight* du tiroir, l'outil agent `cancel_schedule_run`, ou
  `DELETE /api/schedules/{id}/run` (sur le plan de la console et sur le plan
  interne, pour qu'un service puisse arrêter sa propre exécution depuis ses
  propres écrans). L'exécution est close **tout de suite** comme `cancelled`,
  l'historique dit par qui, et le tour suivant est armé à l'heure de la
  planification. Tout compte rendu sur cette exécution, y compris de clôture,
  reçoit ensuite `410` avec `"stop": "cancelled"`.
- **Supprimer** la planification : son compte rendu suivant reçoit `410` avec
  `"stop": "deleted"`.

Un appel encore en attente de sa réponse quand il est annulé est lâché de la
même façon : ce qui revient pour lui ne correspond plus à l'exécution.

Pour en arrêter **plusieurs** d'un coup, suspendez-les par ce sous quoi vous les
avez classées - le filtre de la liste, qui répond par les planifications
trouvées, telles qu'elles sont maintenant :

```bash
curl -X POST "http://meerkat:7070/api/schedules/pause?meta.svc=stations&meta.job=import" -H "$AUTH"
curl -X POST "http://meerkat:7070/api/schedules/resume?meta.svc=stations&meta.job=import" -H "$AUTH"
```

Un appel qui ne nomme rien - ni `meta.*`, ni `tenant`, ni `route` - est refusé :
toutes les planifications de la gateway d'un coup, ce n'est pas à un seul appel de
le décider.

### Quand le service se tait

Chaque compte rendu renouvelle le **bail**. Restez silencieux cinq minutes, et
l'exécution est **perdue** (`lost`) : close au lieu de rester en cours
indéfiniment, et par défaut **pas** renvoyée - le 202 disait que le travail était
à vous, et seul votre service sait si le reprendre est sans danger.

Quand c'est sans danger - le service garde sa propre progression et repart de là
-, la planification le dit avec **`retryLost`**, une durée ISO d'une minute à un
jour :

```json
{ "name": "oscar import fr", "every": "P1D", "retryLost": "PT1M", ... }
```

Un service redémarré au milieu de son travail (un pod tué, un déploiement) perd
alors son bail, et la gateway attend `retryLost` avant de renvoyer **la même
exécution** : même `Meerkat-Job-Run`, `Meerkat-Job-Attempt` augmenté de un, pour
que le service reconnaisse l'exécution sur laquelle il travaillait et la reprenne.
Entre-temps la console affiche l'exécution *lost, to be sent again*, et un compte
rendu qui arrive pendant l'attente la reprend - le service était lent, pas parti.
Borné comme toute tentative d'un tour : **trois tentatives** au plus (celles
d'avant le 202 comptent), jamais sur une planification suspendue, jamais plus tard
que `catchUp`. Quand il n'en reste plus, l'exécution est close comme `lost` et
l'historique dit pourquoi elle n'a pas été renvoyée.

## Quand le service est arrêté

Il ne se passe rien de particulier, et c'est tout l'intérêt : l'appel entre par la
porte d'entrée, il obtient donc ce qu'un navigateur aurait obtenu. La gateway
répond `502` pour un service injoignable et `504` pour un service qui ne répond pas
à temps, l'exécution se clôt en échec, et la
console conserve la phrase : "502 Bad Gateway: Unavailable This application is not
responding".

- **Trois tentatives, puis le tour suivant.** Un échec qui mérite une nouvelle
  tentative - voir plus bas - est retenté 30 secondes plus tard, puis 2 minutes
  plus tard, et c'est tout. Un service arrêté toute la nuit coûte trois appels,
  puis un par cadence, jamais un par seconde.
- **Aucune exécution bloquée.** L'échec clôt le tour sur-le-champ ; le bail n'a
  rien à récupérer, et la planification n'est pas retenue par un tour qui ne
  reviendra jamais.
- **Aucune contagion.** Une planification qui échoue n'en suspend aucune autre, et
  ne se suspend pas elle-même : la mise en pause est une décision d'exploitant.
  Chaque appel est d'ailleurs effectué indépendamment : un service qui prend son
  temps retient son propre appel, et celui de personne d'autre.
- **Un appel qui ne répond pas** dans le `timeout` de la planification est clos
  par nous, et le dit - "no answer within the 3s this schedule allows" - au lieu
  de laisser croire à une panne du service alors que c'est nous qui avons cessé
  d'attendre.

Un service arrêté se lit donc comme un service arrêté, et se répare en le
redémarrant : rien à rejouer, rien à débloquer.

### Quels échecs sont retentés

Derrière un appel planifié se trouve un service interne : une poignée de réponses
traduisent donc le plus souvent un **état passager** plutôt qu'un verdict - une
gateway qui vient de redémarrer, une version encore en cours de déploiement :

| La réponse | Ce qui se passe |
|---|---|
| `401`, `403`, `404` | nouvelle tentative : le compte n'est pas encore connu, les rôles ne sont pas chargés, la route d'une version en cours de démarrage n'existe pas encore |
| `502`, `503`, `504`, ou aucune réponse dans le `timeout` | nouvelle tentative : personne n'a répondu |
| tout le reste, `500` en tête | **pas** de nouvelle tentative. Là, le service DIT quelque chose, et un bogue à l'autre bout se traite à l'autre bout |
| `lost` - il a pris le travail avec un `202` puis s'est tu | pas de nouvelle tentative : le travail est chez lui - sauf si la planification dit `retryLost`, et c'est alors la **même** exécution qui est renvoyée |

Une nouvelle tentative est une **nouvelle exécution**, avec son propre
identifiant : un service qui déduplique aurait sinon écarté un appel qu'il n'a
jamais traité. C'est en revanche le même **tour** : les tentatives se comptent donc
ensemble - trois au plus - et l'historique les relie.

Deux bornes s'ajoutent aux trois tentatives : le `catchUp` de la planification,
parce qu'un appel qui ne vaut que s'il part à l'heure ne vaut plus rien vingt
minutes plus tard, et l'attente croissante entre les tentatives, parce que ce que
l'on attend, c'est le redémarrage d'un service.

### Quand le service ne peut pas encore l'exécuter

Rien n'est cassé, le travail ne peut simplement pas être fait maintenant :
l'extraction n'est pas publiée, une dépendance n'a pas répondu. Le service sait
pourquoi, et il sait quand revenir - il le dit donc, au lieu de laisser la
gateway deviner :

```http
HTTP/1.1 424 Failed Dependency
Retry-After: 600

the daily extract is not published yet
```

Le tour revient à ce moment-là. `424` et non `503` : un `503` dit "je suis arrêté",
ce que les nouvelles tentatives couvrent déjà, alors qu'un `424` dit "je vais bien,
c'est ce dont j'ai besoin qui manque" - ce que seul le service peut savoir.

Pour un travail accepté avec un `202`, la même réponse passe par le compte rendu :

```json
{"run": "GvbDqbNG__YTOY00", "state": "failed",
 "detail": "the daily extract is not published yet", "retryIn": "PT10M"}
```

Dans les deux cas, la **raison reste attachée à l'exécution qui l'a donnée**, et le
tour suivant y renvoie : l'historique se lit "pas encore publié, reporté à 10 h 15,
terminé" comme une seule chaîne.

Trois bornes, vers lesquelles la valeur est ramenée plutôt que refusée - une
réponse raisonnable ne doit jamais coûter un tour : **une minute** au plus tôt, **un
jour** au plus tard, et **cinq reports d'affilée** au plus. Un service qui a demandé
cinq fois un report n'attend pas un état passager, il est en panne : le tour est
abandonné, la cadence propre à la planification reprend la main, et l'écran dit
pourquoi.

## L'API, et où elle se trouve

Sur le **plan interne**, le port 7070 : ni celui où répondent vos applications,
ni celui de la console. Un appel planifié est un service que la gateway rend aux
backends placés derrière elle : aucun navigateur ne l'appelle. C'est un
**backend** qui le fait, depuis l'intérieur du cluster, par le nom interne de la
gateway.

```
http://meerkat:7070/api/schedules
```

En HTTPS sur 7443 dès qu'un certificat est placé sur le plan interne ; la page du
scheduler donne l'adresse, telle que le runtime la nomme.

Ce port n'est jamais placé derrière un ingress, et une session de navigateur y
est refusée. L'intérieur du cluster est un lieu, pas un titre d'accès - n'importe
quel pod atteint un ClusterIP -, donc ce qu'un appelant doit présenter est une
décision, et c'est la vôtre : voir [Qui peut l'appeler](#qui-peut-lappeler).

| | |
|---|---|
| `POST /api/schedules` | créer - l'identifiant revient dans la réponse |
| `GET /api/schedules` | la liste, filtrée |
| `GET /api/schedules/{id}` | une planification |
| `PUT /api/schedules/{id}` | la modifier |
| `DELETE /api/schedules/{id}` | la supprimer |
| `POST /api/schedules/{id}/pause` | l'empêcher de se déclencher - son exécution en cours est priée de s'arrêter |
| `POST /api/schedules/{id}/resume` | l'autoriser de nouveau à se déclencher |
| `POST /api/schedules/{id}/run` | avancer le prochain tour |
| `GET /api/schedules/{id}/runs` | ce qu'a fait chaque tour, du plus récent au plus ancien |
| `PATCH /api/schedules/{id}/run` | rendre compte de l'exécution en cours - la réponse peut dire d'arrêter |
| `DELETE /api/schedules/{id}/run` | annuler l'exécution en cours |
| `POST /api/schedules/pause?meta.<clé>=...` | suspendre toutes les planifications que le filtre trouve |
| `POST /api/schedules/resume?meta.<clé>=...` | reprendre toutes les planifications que le filtre trouve |

### Qui peut l'appeler

Ce qu'un service présente sur ce port est un réglage : le bouton **Access** de
l'écran Scheduler, à côté d'**API**, l'ouvre dans un tiroir. Un administrateur de
l'infrastructure le change ; les autres lecteurs du Scheduler le voient.

![Le tiroir Access du Scheduler : les trois modes avec Meerkat token choisi, son bouton Create a token, et Only these services avec le jeton orders-api dans la liste](img/console/scheduler-access.webp)

Ici le mode Meerkat token, avec un seul jeton interne admis. **Create a token**
n'apparaît que sous ce mode, puisque les deux autres n'en demandent aucun, et ouvre
Access tokens sur son filtre **Internal** ([plus bas](#le-jeton)).

| Mode | L'appelant présente | Il est connu comme |
|---|---|---|
| **None** (sans) | rien | le nom de son jeton ou son ServiceAccount quand il en envoie un, sinon le workload qui tient son adresse : `apps/Deployment/reference-data` sur Kubernetes, le service ou le conteneur sur Docker et Swarm |
| **Meerkat token** | un jeton de périmètre `schedules` ([plus bas](#le-jeton)) | le nom du jeton |
| **Cluster token** | le jeton de ServiceAccount de son pod, que Kubernetes vérifie (TokenReview). Kubernetes seulement | `namespace/serviceaccount` |

```bash
# Cluster token : le pod envoie le jeton que Kubernetes a monté pour lui.
curl http://meerkat:7070/api/schedules \
  -H "Authorization: Bearer $(cat /var/run/secrets/kubernetes.io/serviceaccount/token)"
```

Puis **qui** : tout le monde, ou seulement les appelants listés, comparés au nom
que donne le mode. Un appelant que personne n'a pu identifier est refusé dès
qu'il y a une liste, et accepté quand tout le monde est admis. Chaque refus dit ce qui
manque et qui est admis. Un titre envoyé est vérifié dans tous les modes : un
jeton révoqué est refusé, il ne devient pas un appelant anonyme.

> [!WARNING]
> Une adresse n'est pas une preuve : None nomme un appelant pour le journal et
> pour la liste, dans un cluster qui se fait confiance. Et ni le mode ni la liste
> ne bornent les **rôles** qu'une planification demande, ni la **route** qu'elle
> appelle, qui peut être celle d'un autre service. Sous None avec tout le monde
> admis, n'importe quel pod peut planifier un appel avec n'importe quel rôle,
> `ROLE_ADMIN` compris, sur n'importe quelle route.

Chaque planification garde qui l'a créée et comment on l'a su - un jeton, un
ServiceAccount, un workload déduit de son adresse, ou personne, avec l'adresse
d'où il venait. Son tiroir nomme le créateur ; le journal d'audit dit aussi
comment on l'a su.

Une nouvelle installation démarre en **None**. Une installation mise à jour qui
détenait un jeton `schedules` garde **Meerkat token** : une mise à jour n'ouvre
rien. Le JWKS et le document de découverte, sur le même port, restent ouverts
dans tous les modes.

Sur Kubernetes, le chart accorde ce qu'il faut : `create` sur les TokenReviews et
`list` sur les ServiceAccounts (`rbac.internalCallers`), et `get` sur les
ReplicaSets là où il lit déjà les pods (`rbac.watch`, `rbac.watchNamespaces`). Un
pod d'un namespace que la gateway ne lit pas reste non identifié.

### Ce que fait la console, et ce qu'elle ne fait pas

La console lit les mêmes planifications, sur son propre plan, et agit sur celles
qui existent : **suspendre, reprendre, lancer maintenant, annuler une exécution, supprimer**. Elle n'en **crée aucune, et n'en modifie qu'un champ** : la description, pour une planification dont le service n'a pas dit à quoi elle sert. Aucun bouton ne permet le reste, et le plan de contrôle refuse `POST`, `PUT` et le compte rendu
d'exécution venant d'une session de console ou du jeton d'un exploitant, en
nommant le plan interne dans sa réponse. Une planification s'écrit par le
service qui en a besoin.

> [!NOTE]
> Avant le plan interne, cette API se trouvait sur le plan de contrôle
> (`:9090`). Un jeton de service qui l'appelle encore là continue de
> fonctionner, le temps de déplacer son backend, et la gateway écrit une fois
> dans son journal quel jeton l'a fait et où se trouve désormais sa porte. Seule
> l'adresse change : même jeton, mêmes chemins.

### Le jeton

Un jeton dont le **périmètre est `schedules`**, créé dans la console (Infra,
Access tokens, filtre **Internal**, **New internal token**, nommé d'après le
service qui le détient ou `global`, périmètre **Scheduled calls only** ;
**Create a token**, dans le tiroir Access, y mène) et utilisé sur le plan interne. C'est ce que demande le mode Meerkat token, et ce
que None lit quand il est envoyé. Il ouvre cette API et rien
d'autre - ni la configuration, ni les comptes, ni les routes, et rien du tout
sur le port de la console. Il est étroit à dessein : il vit dans un manifeste de déploiement, souvent
dans le dépôt d'une autre équipe, et c'est celui que personne ne pense à
renouveler.

**Ce que les appels peuvent atteindre** ne se décide pas ici : c'est le champ
`roles` de la planification elle-même. Un backend garde donc **un seul jeton** et
planifie des appels vers autant d'endpoints différents qu'il en sert - un jeton par
endpoint ferait un secret de plus à renouveler, pour une question à laquelle la
planification répond déjà.

### Les identifiants sont les nôtres

`POST` crée la planification et renvoie son identifiant ; tout le reste le prend en
paramètre. Vous préférez ne pas le conserver ? Classez la planification sous vos
propres **métadonnées** et retrouvez-la par ce biais - c'est ce que fait une boucle
de réconciliation.

Une planification désigne une **route**, jamais une URL : un service qui déménage
garde ses planifications.

```json
{
  "name": "station 42, hourly poll",
  "description": "Fetches the hourly readings of station 42",
  "roles": ["station_fetch"],
  "method": "POST",
  "routeId": "stations-api",
  "path": "/fetch/station",
  "every": "PT1H",
  "headers": { "X-Action": "fetch", "X-Api-Key": "${stations-key}" },
  "body": { "kind": "poll", "region": "west", "station": "42" },
  "metadata": { "svc": "stations", "station": "42", "env": "prod" }
}
```

### Le verbe, les en-têtes, le corps

**`method`** est le verbe de l'appel **sortant**, celui que la gateway enverra au
service : `POST` par défaut ; `POST`, `PUT`, `PATCH` et `DELETE` sont acceptés.
`GET` est refusé, et le message explique pourquoi : un appel planifié est une
action, et une planification qui ne fait que lire est une planification dont
personne ne regarde la réponse.

**`headers`** porte ce que le service a demandé à recevoir, en plus de ce que la
gateway écrit d'elle-même. Dix au maximum. Une valeur peut être une **référence
au coffre** - `${stations-key}` ou `$stations-key` - résolue au moment de l'appel,
dans la portée de l'application, ou dans celle du tenant quand la
planification en a un : la ligne conserve la référence, si bien que le secret
n'apparaît ni dans les réponses de cette API ni dans la console. Un nom absent du
coffre part **tel quel**, `$typo`, au lieu de devenir un en-tête vide, dont l'échec
serait bien plus déroutant.

Cinq noms sont refusés dès l'écriture de la planification, chacun avec sa raison :
`Authorization`, parce que la gateway l'écrit et qu'il s'agit de l'identité du
compte sous lequel la planification s'exécute ; `Host`, parce que c'est la route
qui en décide ; `Meerkat-Job`, `Meerkat-Job-Run` et `Meerkat-Job-Attempt`, parce que
la gateway les écrit et que c'est grâce à eux que votre service reconnaît un tour
qu'il a déjà vu.

**`body`** est du JSON. Un objet ou un tableau part tel quel, avec
`Content-Type: application/json`. Une **chaîne** JSON part sous la forme de son
contenu, en `text/plain; charset=utf-8` par défaut : c'est ainsi que l'on envoie un
formulaire, un document XML ou une ligne de texte depuis un champ qui, par
ailleurs, est du JSON. Un `contentType` explicite l'emporte toujours, puisque c'est
celui que le service a demandé.

### À quoi elle sert : la description

Le nom identifie une planification ; `description` dit ce qu'elle fait, en une
phrase ou deux (500 caractères au plus). Facultative, elle s'affiche sous le nom
dans la console. Quand le service ne la donne pas, un exploitant peut l'écrire
dans le tiroir de la planification ; c'est pourquoi un `PUT` **sans** description
garde celle qui est en place : un service qui réécrit ses planifications à chaque
démarrage ne l'efface pas.

### Les métadonnées : le système de classement du service

`metadata` est un objet libre, le vôtre : les clés que vous voulez, des valeurs
textuelles, que Meerkat stocke et sur lesquelles il filtre sans jamais chercher à
savoir ce qu'elles signifient. C'est ce qui fait qu'**un seul jeton suffit** - ce
sont les métadonnées qui distinguent une planification parmi mille.

Vous les retrouvez de la même manière :

```bash
# une station
curl "http://meerkat:7070/api/schedules?meta.station=42" -H "$AUTH"

# deux conditions, toutes deux requises
curl "http://meerkat:7070/api/schedules?meta.kind=poll&meta.region=west" -H "$AUTH"

# une expression, pour toute une flotte
curl "http://meerkat:7070/api/schedules?meta.station=~^[0-9]{1,2}$" -H "$AUTH"
```

`meta.<key>=<value>` correspond à une égalité stricte, `meta.<key>=~<expression>` à
une expression régulière. Deux autres filtres portent sur ce que la gateway sait
d'elle-même : `tenant` et `route`. Une expression qui ne compile pas produit un
refus qui le dit, jamais une liste vide qui se lirait comme "il n'y a rien".

Vingt clés au plus par planification : c'est un système de classement, pas un
endroit où stocker vos données.

> [!NOTE]
> Vos utilisateurs ne parlent jamais à Meerkat. Le service des stations demande ce
> qui appartient à la station qu'il a devant lui, et remet à son client ce qu'il
> décide de lui montrer.

## Une cadence, un calendrier ou une date unique

Une planification dit **quand** de trois manières possibles, jamais deux à la fois.

**`every`, une cadence** : une durée ISO 8601 - `PT30M`, `PT6H`, `P1D` - comptée à
partir de la **fin** de la dernière exécution. La plus courte est d'une minute.
C'est ce qu'attend un "toutes les six heures", et c'est ce qui évite à un
traitement lent de se redéclencher à l'instant même où il se termine.

**`cron`, un calendrier** : les cinq champs standard, avec les listes, les
intervalles, les pas, les noms `MON`-`SUN` et `JAN`-`DEC`, et les raccourcis
`@hourly`, `@daily`, `@weekly`, `@monthly`, `@yearly`.

```json
{
  "name": "monday report",
  "routeId": "orders-api",
  "method": "POST",
  "path": "/jobs/report",
  "cron": "0 3 * * MON",
  "timezone": "Europe/Paris"
}
```

**`at`, une date unique** : un instant RFC 3339, avec son décalage -
`2026-10-03T04:00:00Z`, `2026-10-03T06:00:00+02:00`. L'appel part à ce moment-là,
**une seule fois**, et la planification est **terminée** : rien n'est armé ensuite.

```json
{
  "name": "cart 4471, reminder",
  "routeId": "orders-api",
  "path": "/jobs/remind",
  "at": "2026-10-03T04:00:00Z",
  "metadata": { "cart": "4471" }
}
```

C'est l'**action différée** : le déclencheur est un événement qui s'est produit -
un panier abandonné, une réservation effectuée, un document déposé - et non une
échéance de calendrier. Votre service traite l'événement, envoie la date à
laquelle il veut être rappelé, et n'y pense plus.

Ce "une seule fois" a quelques conséquences :

- **La date porte son propre décalage** : `timezone` n'a donc aucun sens à côté
  d'elle, et il est refusé. `startAt` est refusé lui aussi : il fixe le premier
  tour de quelque chose qui se répète, et une date unique est son propre premier
  tour.
- **Une date déjà passée n'est pas une erreur** : l'appel part immédiatement si
  `catchUp` l'autorise encore, et il est abandonné sinon - exactement comme un
  tour manqué pendant que la gateway était arrêtée.
- **La ligne reste** une fois l'appel parti, avec son résultat, pour que l'on
  puisse constater qu'il est bien parti. Elle est purgée à l'issue d'une durée de
  rétention que root choisit sur l'écran Scheduler, un mois par défaut. Une
  planification qui se répète n'est jamais purgée.
- **Déplacer sa date** avec un `PUT` déplace le tour : c'est ainsi que l'on
  repousse une action différée, et que l'on donne une nouvelle date à une action
  terminée.

Choisissez le calendrier pour "tous les lundis à trois heures" ou "le premier du
mois" : une cadence ne sait pas le dire, et elle **dérive** un peu à chaque tour.

Choisissez la cadence pour une période. Un cron n'en exprime aucune : ses champs
sont des positions dans un calendrier, pas des pas dans une suite.

```
0 */7 * * *    00:00, 07:00, 14:00, 21:00, puis minuit    -> un trou de 3 heures
*/45 * * * *   0, 45, puis 60, puis 105                   -> un trou de 15 minutes
*/20 * * * *   0, 20, 40, 60                              -> celui-là tombe juste
```

`*/n` n'est une période que si `n` divise 60 ou 24. "Toutes les 90 minutes"
s'écrit `PT90M`, et pas autrement. Une cadence n'a en outre ni fuseau à choisir ni
nuit de changement d'heure à traverser, et cinquante planifications en `PT1H` se
répartissent d'elles-mêmes, là où cinquante planifications en `0 * * * *` partent
toutes à la même seconde.

Comme dans toute crontab, quand les **deux** champs de jour sont restreints, un
jour qui correspond à l'un **ou** à l'autre est retenu : `0 0 1 * MON` désigne le
premier du mois et tous les lundis.

### Un calendrier se lit quelque part

`timezone` est un nom IANA - `Europe/Paris` - et vaut **UTC** si vous ne précisez
rien : "trois heures du matin" signifie trois heures UTC tant que vous n'avez pas
écrit où. Un fuseau que cette gateway ne connaît pas est refusé dès l'écriture,
plutôt que remplacé discrètement par UTC.

Les deux nuits qui comptent sont prises en charge : au printemps, l'heure qui
**n'existe pas** décale le tour ; à l'automne, celle qui **se produit deux fois**
ne déclenche qu'un seul appel. Une cadence ignore ce champ.

## Trois réglages qui évitent trois surprises

| Réglage | Ce qu'il évite |
|---|---|
| `overlap`, `skip` et rien d'autre | Un traitement lent qui n'est pas terminé : le tour suivant ne part pas. Rien d'autre n'est dû tant qu'une exécution est en cours, et c'est sa clôture qui **arme le tour suivant**, compté à partir de là - un traitement lent ne trouve donc jamais, à l'instant où il se termine, un tour qui l'attend dans le passé. `run` - un second appel à côté du premier - est refusé : une planification n'a qu'une exécution en cours |
| `catchUp`, en secondes | Une gateway arrêtée toute la nuit qui déclenche douze tours à son réveil. Zéro signifie "exécutez-le dès que possible". Ce réglage borne aussi le retard avec lequel est renvoyé un appel interrompu par l'arrêt d'une gateway, et décide si une action différée dont l'heure est passée pendant un arrêt part encore |
| `timeout` | Un appel qui ne répond jamais. Il borne la **réponse**, pas le travail : c'est à cela que sert le 202. Deux minutes au plus (`PT2M`) |

## Ce que chaque tour laisse derrière lui

La planification elle-même conserve le **dernier** résultat, celui qu'affiche une
liste. Chaque tour terminé est également conservé séparément, et c'est ce qui
répond à "depuis quand est-ce en échec ?", "la clôture de cette nuit a-t-elle
tourné ?" et "qu'a-t-il répondu ?" :

```bash
curl "http://meerkat:7070/api/schedules/sch_9f2c/runs" -H "$AUTH"
```

```json
[
  {
    "id": "run-17906f3c9d2a4e10-9f2c11",
    "runId": "GvbDqbNG__YTOY00",
    "attempt": 1,
    "node": "meerkat-7d9c",
    "startedAt": 1790770190,
    "endedAt": 1790770191,
    "state": "done",
    "status": 200,
    "detail": "200 OK"
  }
]
```

Un tour se termine de cinq façons, et la différence compte :

| | |
|---|---|
| `done` | le service a répondu 2xx |
| `failed` | il a répondu autre chose, ou personne n'a répondu avant le timeout |
| `lost` | il a pris le travail avec un `202`, puis s'est tu au-delà de la durée du bail |
| `cancelled` | quelqu'un l'a arrêté : annulé, ou suspendu pendant l'exécution |
| `dropped` | le tour **n'est jamais parti** : son heure est arrivée plus tard que `catchUp` ne l'autorise |

`attempt` indique quelle tentative a terminé le tour : `2` signifie qu'une
gateway s'est arrêtée avant la réponse et qu'une autre a renvoyé le même appel.
`cause` et `ofRun` forment la chaîne - un tour ordinaire ne dit rien, une
réexécution nomme l'exécution qu'elle prolonge.

### Rejouer un tour

Un tour abandonné, ou en échec pour une raison corrigée depuis, se redemande par
son nom :

```bash
curl -X POST "http://meerkat:7070/api/schedules/sch_9f2c/run" -H "$AUTH" \
  -H "Content-Type: application/json" \
  -d '{"replayOf":"run-17906f3c9d2a4e10-9f2c11"}'
```

Il part comme une **nouvelle exécution**, avec un nouvel identifiant et **le
contenu d'aujourd'hui** - la planification telle qu'elle est maintenant, pas telle
qu'elle était cette nuit-là. Ce qu'il rejoue est inscrit dans l'historique, si bien
que les deux se lisent comme une seule chaîne. Sans corps, le même appel est le
simple "run now".

L'historique est purgé selon la même rétention qu'une action différée terminée -
un mois par défaut, modifiable par root - et disparaît avec la planification
quand elle est supprimée.

## Quand la gateway regarde, et en cluster

**Il n'y a pas de tic d'horloge.** La gateway dort jusqu'à la prochaine échéance
et se réveille à la seconde près. Écrire une planification, la mettre en pause,
l'avancer ou clore une exécution la réveille aussitôt ; un filet de sécurité couvre
le reste, une fois par minute.

Plusieurs instances de la gateway partagent une même table et **rien ne pose de verrou** :
prendre un tour est un `UPDATE` conditionnel, de sorte que deux instances au même
instant ne produisent qu'un seul gagnant. Les appels **se répartissent entre les
instances**, plusieurs à la fois sur chacune - un service lent retient son propre
appel, et celui de personne d'autre.

Ce qu'un cluster apporte réellement, c'est le **bail** : une exécution dont
personne ne dit rien pendant cinq minutes est réglée par la première gateway qui
la voit : renvoyée, mise en attente de `retryLost`, ou close comme perdue.

Tant qu'une exécution est en cours, rien d'autre n'est dû : "run now" répond `409`,
et c'est la clôture de l'exécution qui arme le tour suivant.

## Ce que ce n'est pas

**Une file de messages.** Pas de diffusion vers plusieurs consommateurs, pas
d'acquittement, pas de file de messages rejetés : une planification, un appel, au
moins une fois. Si vous avez besoin du reste, il vous faut un broker.

> [!TIP]
> Vous utilisez déjà des CronJobs Kubernetes et vous voulez qu'ils restent
> l'horloge ? Faites appeler `POST /api/schedules/{id}/run` par l'un d'eux, sur le
> plan interne - l'appel répond `409` tant que l'exécution précédente est en cours.
> La gateway garde l'identité, le cloisonnement et l'historique ; votre cluster
> garde le calendrier. Meerkat n'a besoin d'aucun droit sur votre cluster pour
> cela.
