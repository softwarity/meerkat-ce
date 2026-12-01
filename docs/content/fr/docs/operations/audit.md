---
title: Le journal d'audit
section: Exploitation
order: 206
summary: Chaque modification d'administration avec son diff champ par champ, chaque connexion réussie ou refusée, et qui a le droit de les lire.
---

# Le journal d'audit

Le journal comporte deux volets :

- **Les modifications.** Tout ce qui est modifié par le plan de contrôle : qui l'a fait, sur
  quel objet, et - pour une mise à jour - les champs précis qui ont changé, avec leur valeur
  avant et après.
- **La sécurité des comptes.** Chaque connexion, chaque connexion refusée avec son vrai motif et
  l'adresse d'où elle venait, et chaque moyen d'accès à un compte que son titulaire a ajouté
  ou retiré.

Le journal fonctionne **en ajout seul**. Il ne connaît que l'insertion et la purge : aucun
endpoint ne permet de modifier un événement.

## Où le lire

| Écran | Ce qu'il montre |
|---|---|
| **Meerkat, Audit** (`/system/audit`) | les modifications faites par la console, l'API ou un agent, et les connexions à la console |
| **Data plane, Audit** (`/data-plane/audit`) | les connexions à vos applications (onglet **Sign-ins**) et les appels aux opérations que vous avez choisi d'auditer (onglet **Operations**) |

![Meerkat, Audit : les modifications avec leur acteur et leur cible, l'une d'elles ouverte sur son diff champ par champ](img/console/audit.webp)

### Comment...

- **...savoir qui a modifié la route X ?** Ouvrez **Meerkat, Audit**, choisissez
  **Changes**, tapez le nom de la route dans **Search**. Chaque ligne nomme l'acteur (et
  le jeton, pour un agent ou un script) ; ouvrez-la pour voir les champs qui ont changé.
- **...savoir pourquoi alice a été refusée ?** Ouvrez **Data plane, Audit**, onglet
  **Sign-ins**, tapez `alice` dans **Search**. Une connexion refusée porte son vrai motif
  (voir [les motifs de refus](#la-scurit-des-comptes)) et l'adresse d'où elle venait.
- **...remettre le journal à un auditeur ?** Filtrez l'écran sur la période et le type
  voulus, puis appuyez sur **Export CSV** (Enterprise) : une ligne par événement, le diff
  en JSON dans sa propre colonne.

### Un événement, tel que l'API le renvoie

Une route désactivée par un agent, lue avec `GET /api/audit` :

```json
{
  "id": "019ad8f3a1000000c41e9b2a7f3d5e81",
  "at": 1764583200,
  "actorName": "admin",
  "actorToken": "Claude Code",
  "action": "route.update",
  "target": "route",
  "targetId": "orders-api",
  "targetName": "Orders API",
  "changes": [
    { "field": "enabled", "from": true, "to": false }
  ]
}
```

## Ce qu'un événement porte

| Champ | Ce qu'il dit |
|---|---|
| quand | l'instant de l'événement, à la seconde près |
| acteur | le compte, et le **jeton** quand il y en a eu un |
| action | `route.update`, `theme.branding`, `settings.update`, `maintenance`, `backup.snapshot`... |
| cible | le type d'objet, son identifiant et son nom |
| tenant | quand la modification relève de l'un d'eux |
| changements | une entrée par champ modifié, avec son `from` et son `to` |
| détail | une note, pour les créations, les suppressions et les actions sans diff ; le motif d'une connexion refusée |
| adresse | dans le volet sécurité, l'adresse que la gateway a résolue |

Un import, une restauration ou un changement de configuration n'écrit qu'une ligne, dont le
détail dit ce qui a été fait : les décomptes, puis les objets ajoutés, modifiés et supprimés
et, pour un réglage, les champs qui ont changé - `setting tls (redirect)` plutôt qu'un simple
"8 updated". La liste s'arrête à quatre-vingts noms ; au-delà, le reste est seulement compté.

Une mise à jour dont le diff est vide n'écrit **rien** : enregistrer un formulaire sans
changer aucune valeur n'est pas un événement.

Le diff est calculé de façon générique, en comparant l'ancien objet et le nouveau champ par
champ. Il fonctionne donc pour une route, un compte, un tenant ou un bloc de réglages
sans code propre à chaque type. Un objet imbriqué ou une liste sont comparés sur leur encodage
complet : un changement à l'intérieur, où qu'il soit, fait apparaître le champ entier.

## Le jeton qui a agi est nommé

Une modification faite par un agent ou par un script apparaît comme
`admin, via claude-desktop`, et non comme `admin`. La mention est ajoutée au moment même où
l'événement est écrit, et non dans le code qui appelle cette écriture : aucun endpoint ajouté
plus tard ne peut donc l'oublier. Un journal qui nomme l'agent quatre fois sur cinq est pire
qu'un journal qui ne le nomme jamais : la cinquième fois, on croit qu'une personne a agi.

## Les secrets n'entrent jamais dans le journal

Un champ dont le nom contient `password`, `secret`, `token` ou `hash` est enregistré sous la
forme `***`, quelle que soit sa profondeur dans un objet imbriqué. Une image envoyée sous
forme de data URI est résumée - son type et sa taille - au lieu d'être stockée deux fois en
base64 : un enregistrement de la marque en transporte deux, l'ancienne et la nouvelle.

Les champs qui n'apprennent rien sur une modification sont ignorés : les identifiants, les
horodatages posés par le serveur, et les noms purement décoratifs qui ne font que
l'aller-retour avec l'objet.

## La sécurité des comptes

Ces lignes sont écrites par les pages de connexion et par le profil, jamais par le plan de
contrôle. Elles ont leurs deux types de cible : `account` pour un compte applicatif,
`console` pour une connexion à la console.

| Action | Quand | Détail |
|---|---|---|
| `signin` | une session a été ouverte | par quel moyen : `password`, `totp`, `passkey`, `email-code`, `external-totp`... |
| `signin.organisation` | l'entrée dans un tenant, choisi après la connexion ou rejoint plus tard | son nom |
| `signin.refused` | une porte est restée fermée | le motif (voir ci-dessous) |
| `signin.locked` | la tentative qui a déclenché le blocage | `throttled`, ou `bad-code` pour un second facteur |
| `signout` | le compte s'est déconnecté | `remote` quand la session a été fermée depuis *Active sessions* |
| `password.change` | le titulaire a changé son mot de passe | `required` quand le changement était imposé |
| `password.forgot` | un lien de réinitialisation a été envoyé par e-mail | |
| `password.reset` | le lien a été utilisé | |
| `mfa.enroll`, `mfa.remove` | un second facteur a été ajouté ou retiré | |
| `passkey.add`, `passkey.remove` | une passkey a été enregistrée ou révoquée | le navigateur, pour un ajout |
| `email.change.request` | une nouvelle adresse a été demandée et son lien envoyé | la nouvelle adresse |
| `email.change` | l'adresse a changé (après confirmation, ou immédiatement s'il n'y a pas de relais) | la nouvelle adresse |
| `token.create`, `token.revoke` | un jeton d'API personnel | son nom |
| `register`, `register.confirm` | une auto-inscription et sa confirmation | |
| `devkey.add`, `devkey.remove` | une clé plug déposée ou retirée, une par poste de travail | son empreinte, jamais la clé |
| `uitest.start`, `uitest.stop` | un test UI lancé ou arrêté sur une route (Apply de la barre développeur, sa sortie) | la route, l'utilisateur simulé et, au lancement, ses rôles |

Les motifs de refus d'une connexion : `bad-credentials`, `disabled`, `outside-validity`,
`unconfirmed`, `outside-hours`, `bad-code`, `passkey`, `not-recognised` (l'autorité ne
connaît plus le compte), `not-invited`, et `provider:<id>` quand c'est un fournisseur
d'identité qui a refusé.

La page affichée au visiteur dit la même chose pour un mauvais mot de passe, un nom inconnu
et un compte désactivé : elle ne permet donc pas de deviner quels comptes existent. Le
journal, lui, donne le vrai motif : son lecteur est un administrateur.

Un nom refusé qui ne correspond à aucun compte n'a pas d'acteur. Ce qui a été saisi est
enregistré, tronqué, comme nom de la cible : la ligne dit ainsi ce qui a été tenté.

**Un matraquage ne remplit pas la table.** La tentative qui déclenche le blocage écrit
`signin.locked`, et celles qui sont refusées ensuite n'écrivent rien : un attaquant qui
enchaîne mille essais par seconde ne produit pas mille lignes par seconde.

Chaque ligne porte l'**adresse** que la gateway a résolue, jamais un `X-Forwarded-For`
écrit par l'appelant. Elle porte aussi le **tenant** quand il y en a un : sur la
connexion elle-même pour un compte qui n'appartient qu'à un seul tenant, sur la ligne
`signin.organisation` quand il est choisi ensuite. C'est cette mention qui rend la ligne
visible aux administrateurs du tenant.

Ces lignes ne sont pas poussées en direct vers la console : une liste de comptes rechargée à
chaque connexion de n'importe qui ne serait que du bruit. L'[historique des
connexions](/docs/auth/flow-pages) propre au compte reste sur le profil, et il disparaît avec
le compte. Le journal, lui, lui survit.

## Qui voit quoi

Le journal est un écran transversal à part entière, et chacun y lit la part que couvrent ses
capacités :

| Appelant | Ce qu'il lit |
|---|---|
| root | tout, y compris les connexions à la console |
| infra-admin | les routes, les fournisseurs d'identité, les certificats, les réglages, les signalements |
| app-admin | les comptes, les rôles, les thèmes, les langues, les planifications, les réglages, les signalements, et la sécurité des comptes applicatifs |
| l'administrateur d'un tenant | les événements des tenants qu'il administre, y compris les connexions de leurs membres à ces tenants |
| tous les autres | rien, et l'endpoint refuse au lieu de renvoyer une page vide |

Les connexions à la console sont réservées à root : elles disent où et quand travaillent
ceux qui exploitent la gateway.

L'outil `read_audit` de l'agent passe par cette même fonction : un agent qui verrait un
journal plus large que celui de la console serait un moyen de contourner le modèle de
capacités, sans que ce soit la faute de qui que ce soit en particulier.

## Envoyé à un collecteur

**Infra, OpenTelemetry**, onglet **Audit** (Enterprise), deux interrupteurs :

- *Send the audit logs* : le plan de données - les connexions des comptes, les refus, les
  changements de mot de passe et de second facteur, ainsi que les appels aux opérations
  auditées dans **Endpoint audit**, conservés dans Meerkat dans tous les cas et envoyés
  au collecteur seulement quand cet interrupteur est activé ;
- *Also send the console audit* : les modifications faites dans la console et les
  connexions à celle-ci.

Chaque événement part aussi sous la forme d'un **log** OpenTelemetry dont la ressource dit ce
qu'il audite : `audit=orders-api` pour l'appel d'une opération auditée d'une route dont
l'upstream est `orders-api`, `audit=meerkat` pour les événements de la passerelle elle-même
(connexions, changements dans la console). Une ligne sans cet attribut est un log : le
Collector et le backend tiennent l'audit à l'écart avec un seul sélecteur, `{audit=~".+"}`
dans Loki, avec sa propre requête, sa propre durée de conservation et ses propres lecteurs.
L'action constitue le corps ; l'acteur (`user.id`, `user.name`), la cible, le tenant,
l'adresse du client et les changements champ par champ sont des attributs ; l'identifiant de
trace est celui de la requête, ce qui relie l'événement à sa trace et à sa ligne d'accès.

C'est une copie, jamais échantillonnée : le journal reste ici. L'enregistrement d'un
événement n'attend jamais le réseau - l'événement est mis en file et envoyé par lots, avec de
nouvelles tentatives tant que le collecteur ne répond pas. Ce qu'une file pleine oblige à
abandonner est compté, et l'onglet l'indique.

## Auditer les opérations d'une route

**Infra, Endpoint audit** (Enterprise) liste les opérations du contrat OpenAPI de chaque
route, avec un interrupteur par opération. Un appel audité devient un événement d'audit :
conservé dans le journal, où **Data plane, Audit, Operations** l'affiche, et envoyé au
collecteur avec le reste du journal quand l'onglet **Audit** d'OpenTelemetry est activé.

Un événement nomme l'appelant tel que la gateway l'a authentifié (compte, tenant,
groupe, rôles), l'opération, le chemin tel qu'il a été demandé, le statut, l'adresse et
l'identifiant de trace, puis les champs que l'opération tire de l'appel et, si elle le
demande, le corps JSON avec ses secrets masqués.

Ils sont écrits hors de la requête, par lots : un appel n'attend jamais le journal, et une
file qui ne suit plus abandonne des événements plutôt que de ralentir le trafic - l'écran
indique combien depuis le démarrage de la gateway. Leur volume suit le trafic : ils ont donc
leur propre durée de conservation, un mois par défaut, que root règle sur le même écran
(**Keep operations for**) : de sept jours à un an, indépendamment de l'année pendant
laquelle on garde les modifications. Un administrateur des applications lit tous les appels ;
l'administrateur d'un tenant, ceux faits dans son tenant.

Sur l'image Community, l'écran est verrouillé : un événement que rien n'enverrait jamais,
c'est un journal qui semble tenu et qui ne l'est pas. Les règles qu'une configuration apporte depuis l'image Enterprise sont conservées
avec la route sans être appliquées, et vous pouvez toujours les supprimer.

![Endpoint audit : les opérations de la spec d'une route, et celles qui laissent un événement d'audit](img/console/endpoint-audit.webp)

| Toujours transmis | |
|---|---|
| l'appelant | `user.id`, `user.name`, `user.roles` (une liste), `tenant.id`, `tenant.name` |
| ses propres champs | chaque champ personnalisé du compte sous `user.<nom>`, de son tenant sous `tenant.<nom>`, une liste pour un choix multiple |
| l'opération | `gateway.route` (la route par laquelle il est passé), `http.request.method`, `http.route` (le gabarit), `url.path` (le chemin demandé) |
| la réponse | `http.response.status_code` - un refus est aussi un événement |
| le reste | `client.address`, l'identifiant de trace, et la description en guise de corps (préremplie à partir du résumé OpenAPI) |

Sur demande, pour chaque opération :

- **des champs tirés de l'appel**, transmis sous le nom `audit.field.<name>` : une variable
  de chemin, un paramètre de requête, un en-tête, ou un pointeur JSON dans le corps
  (`/order/id`) ;
- **le corps JSON**, 64 Ko au maximum, dans lequel les champs contenant des secrets sont
  remplacés à n'importe quelle profondeur (`password`, `token`, `secret`, `apiKey`... - la
  liste se modifie opération par opération).

L'audit observe et ne décide de rien : il enveloppe la sécurité des endpoints, voit la
réponse reçue par l'appelant, et ne peut ni ouvrir ni fermer une opération. Une route sans
contrat OpenAPI ne peut pas être auditée de cette façon : déposez son contrat, ou laissez le
service s'auditer lui-même.

### Ce que dit un événement de ce qu'il audite

Sous les interrupteurs de l'onglet **Audit**, **Selector in your log backend** règle
l'attribut (`audit` par défaut) et sa valeur (`{servicename}` par défaut). La valeur est un
gabarit : `{servicename}` est le service derrière la route, le premier segment du nom d'hôte
de son upstream (`orders-api.shop.svc.cluster.local` donne `orders-api`), si bien que
plusieurs routes vers un même service le partagent ; les événements de la passerelle donnent
`meerkat`. Une ligne sous la valeur la montre résolue sur l'un de vos services. Pour que votre
backend de logs sélectionne dessus, indexez l'attribut : dans Loki, une entrée `index_label`
pour `audit` dans `otlp_config`.

![L'onglet Audit : ses deux interrupteurs, puis le sélecteur, l'attribut audit et la valeur {servicename}, avec dessous la valeur résolue sur l'un des services](img/console/opentelemetry-audit.webp)

Une route règle sa propre valeur dans la partie **Audit** de sa section **OpenTelemetry**,
`audit = [ ... ]`, avec en placeholder la valeur de l'installation résolue pour cette route.
Le champ n'apparaît que si la route a un contrat OpenAPI. Les règles voyagent avec l'export de
la [configuration](/docs/console/configuration).

![La section OpenTelemetry d'Orders API : les traces choisies ici, où se décident les métriques et l'audit, deux opérations auditées, et la valeur que portent ses appels, audit=orders](img/console/route-editor-telemetry.webp)

## Filtres, rétention, et ce qui manque

Les connexions aux applications ont leur propre écran, **Data plane, Audit**.
**Meerkat, Audit** filtre le reste sur le volet du journal (**All**, **Changes**,
**Console sign-ins**). Les deux filtrent sur la période et proposent une zone de texte
libre qui cherche aussi dans le motif et dans l'adresse, et celui de Meerkat filtre en
plus sur le type de cible d'une modification. L'API y ajoute l'acteur, l'identifiant de
la cible, et `notTarget` pour écarter un type : `GET /api/audit?kind=security`,
`GET /api/audit?notTarget=account`.

La **rétention** est d'un an par défaut, appliquée par le nettoyage périodique. Root la
choisit en haut de l'écran - trois mois, six mois, un an, deux ans ou cinq ans (**Keep events
for**). Ce choix est réservé à root : celui qui peut raccourcir le journal peut du même coup
effacer ses propres traces. Si la durée est raccourcie, les événements plus anciens sont
supprimés au nettoyage suivant.

**Export CSV** (Enterprise) extrait le journal dans un fichier destiné à un auditeur ou à un
SIEM : il reprend les filtres de l'écran et le périmètre du demandeur - jamais plus que ce
que montre son écran -, avec une ligne par événement et le diff en JSON dans une colonne à
part. L'export écrit lui-même une ligne dans le journal (`audit.export`, lue par root) : le
fichier contient des adresses et des noms. `GET /api/audit/export` accepte les mêmes
paramètres que la liste.

Ce qui manque encore : la pagination côté serveur, l'activité du tunnel lui-même, un export
Parquet.
