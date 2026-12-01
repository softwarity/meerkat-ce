---
title: Contrôle d'accès
section: Concepts
order: 23
summary: Les rôles, les groupes et les tenants, et la manière dont la règle d'une route les lit pour décider si une requête passe.
---

# Contrôle d'accès

Savoir qui appelle est une question ; savoir s'il peut passer en est une autre.
Meerkat répond à la seconde avec quatre éléments : un catalogue de rôles, des
groupes qui distribuent ces rôles, des tenants qui délimitent les
groupes, et sur chaque route une règle qui lit le résultat.

## Les rôles

Un rôle est un nom dans un **catalogue unique, commun à toute la gateway**.
Les rôles forment une hiérarchie : un rôle parent implique ses enfants, de
sorte qu'accorder `finance-manager` accorde tout ce qui se trouve en dessous
sans avoir à l'énumérer.

Les rôles portent des étiquettes (tags), qui servent à classer et non à
autoriser. Les rôles marqués comme rôles système ne peuvent pas être
supprimés ; supprimer un rôle ordinaire fait remonter ses enfants au premier
niveau au lieu de les supprimer.

Le catalogue est global à dessein. Ce qui change d'un tenant à l'autre,
c'est qui détient quoi - pas le sens des mots.

![Application > Roles : BILLING avec BILLING_ADMIN en dessous, et OPS, chacun avec sa description et son étiquette](img/console/roles.webp)

Le catalogue se modifie dans **Application > Roles** ([Rôles et groupes](/docs/access/roles)).

## Les groupes

Un groupe appartient à un **tenant** et réunit des rôles du catalogue.
Les groupes sont attribués aux personnes tenant par tenant : c'est
ce qui permet à un même compte d'être administrateur dans l'un et simple
lecteur dans un autre.

Chaque tenant choisit la manière dont ses groupes s'additionnent :

| Mode | Dans la console | Signification |
|---|---|---|
| `MULTIPLE` | Cumulative | tous les groupes attribués au membre comptent, et leurs rôles se cumulent |
| `SINGLE` | Exclusive | un seul groupe à la fois, choisi à la connexion ; les autres ne s'appliquent pas tant que la personne ne se reconnecte pas |

`MULTIPLE` est la valeur par défaut. En mode `SINGLE`, une session pour
laquelle aucun groupe n'a été choisi n'a aucun rôle.

![Les groupes d'un tenant : les rôles sur le côté, une colonne par groupe, une coche là où le groupe accorde le rôle](img/console/groups.webp)

## Les tenants

Un tenant rassemble des personnes et
les groupes auxquels elles appartiennent. Une appartenance est de type `ADMIN` ou `USER`. La
propriété est un champ distinct du tenant, toujours renseigné,
transférable et indépendant de l'appartenance : le propriétaire n'est pas
nécessairement membre.

Un membre porte ses propres surcharges, qui s'ajoutent à celles du
tenant : son activation, sa fenêtre d'accès, la durée de vie de sa
session.

> [!NOTE]
> Édition Enterprise, au-delà d'un tenant. Une installation Community
> en sert exactement un, que la console ne nomme jamais : les écrans agissent
> simplement sur lui.

## La chaîne d'héritage

Deux réglages se résolvent dans l'ordre **membre, puis tenant, puis
installation**, le plus précis l'emportant :

- la durée de vie de la session ;
- la fenêtre d'accès métier (jours, heures, fuseau horaire).

> [!WARNING]
> Cette chaîne compte exactement deux réglages. Le second facteur n'en fait
> **pas** partie : il se résout au niveau du compte, puis de l'installation,
> sans niveau tenant, parce que l'étape MFA s'exécute avant qu'un
> tenant ait été choisi. Une règle par tenant n'aurait encore rien
> à lire.

Une troisième chaîne, distincte, existe par autorité d'authentification, pour
le MFA, les passkeys et la création automatique des comptes.

Les heures d'accès métier sont une fonctionnalité Enterprise, réalisée en
partie : il n'y a pas de nouveau contrôle en cours de session, et la console
n'a pas d'écran pour modifier la fenêtre d'un membre.

## Les capacités du compte

Certains droits ne sont pas des rôles : ce sont des indicateurs posés sur le
compte, parce qu'ils concernent l'administration de la gateway et non
l'usage d'une application.

| Indicateur | Dans la console | Ce qu'il ouvre |
|---|---|---|
| `root` | root | l'administration globale ; implique les deux suivants |
| `infraAdmin` | infra admin | le côté routage : routes, TLS, autorités, relais de messagerie |
| `appAdmin` | app admin | le côté application : comptes, rôles, réglages globaux, pages intégrées |
| `dev` | dev | l'outillage développeur sur les applications servies (root l'a toujours) |
| `tenantCreator` | tenant creator | peut créer des tenants |

Ils s'activent sur la ligne du compte, dans **Application > Users**. Ce que
chacun ouvre est détaillé dans [Capacités d'administration](/docs/access/capabilities).

Administrer un tenant n'est volontairement **pas** un indicateur : il
faut en être membre `ADMIN`, ou en être le propriétaire.

## La règle d'une route

Chaque route porte une règle, qui se lit selon **deux axes combinés par un
ET**.

Elle se règle dans la section **Security** de la route, dont le premier champ,
**Who may call it**, est le premier axe : le type d'appartenance exigé.

![La section Security d'une route : Who may call it, les rôles, et les comptes toujours admis](img/console/route-editor-security.webp)

| Niveau | Dans la console | Qui passe |
|---|---|---|
| *(vide)* | Anyone | tout le monde - la route ne demande rien et l'upstream décide |
| `auth` | Signed in | tout compte connecté |
| `tenant` | In a tenant | un compte connecté qui a un tenant actif |
| `tenants` | In one of these tenants | ...et ce tenant fait partie de ceux qui sont nommés |
| `capabilities` | With capabilities | un compte qui détient l'une des capacités nommées (root, infra admin, app admin, dev, ou l'administrateur du tenant actif). Les rôles donnés par les groupes ne comptent pas. Se pose sur une route entière seulement, jamais sur un endpoint |
| `deny` | Nobody | personne |

Le second axe, ce sont les rôles que l'appelant détient **dans son tenant
actif** (**Roles (any one grants access)** ; laissé vide, tout rôle passe).

Ainsi, `roles: [admin]` seul désigne un administrateur de n'importe quel
tenant, tandis que `tenants: [acme]` avec `roles: [admin]` désigne un
administrateur d'Acme. On peut y ajouter une liste de comptes nommés
(**Exception**, **Users always allowed**), et elle est lue en premier : une
personne nommée passe quel que soit le niveau exigé, `deny` compris.

### Un exemple : les administrateurs d'Acme

Une route pour le back-office d'Acme, ouverte aux administrateurs d'Acme et à
un compte de support :

```yaml
access:
  level: tenants
  tenants: [acme]
  roles: [admin]
  users: [support-desk]
```

| Appelant | Tenant actif | Rôles qu'il y détient | Résultat |
|---|---|---|---|
| un administrateur d'Acme | Acme | `admin` | passe |
| un lecteur d'Acme | Acme | `reader` | refusé : le rôle manque |
| un administrateur de Globex | Globex | `admin` | refusé : mauvais tenant. Si le compte est aussi membre d'Acme, on lui propose d'en changer |
| `support-desk` | aucun | aucun | passe : un compte nommé passe quel que soit le niveau exigé |

La manière de régler chaque partie dans la console est décrite dans [La règle
d'accès d'une route](/docs/access/route-access).

## À quoi ressemble un refus

La gateway répond en fonction de ce que la personne peut réellement faire,
dans cet ordre :

| Situation | Réponse |
|---|---|
| Pas de session, et il s'agit d'une navigation | la page de connexion, qui retient la destination |
| Pas de session, et il s'agit d'un appel d'API | 401 avec `WWW-Authenticate: Session` |
| Une étape de connexion reste à franchir | cette étape |
| Changer de tenant débloquerait la situation | le choix du tenant, avec l'explication |
| Aucune appartenance | la salle d'attente |
| Tout autre cas, sur une route UI | `/refused`, qui nomme la règle à l'origine du refus et propose ce que cette session peut ouvrir |
| Tout autre cas, sur une route de service | un simple 403 - personne ne lit un 403 dans un navigateur |

Chaque refus opposé à un appelant connecté écrit une ligne d'avertissement
portant le même code de motif que celui affiché sur la page : ce que la
personne rapporte et ce que dit le journal sont une seule et même chose.

## Les règles par endpoint

Une route qui expose une spec OpenAPI peut porter des règles par **opération** -
une méthode et un chemin, avec des gabarits `{var}` et `*` pour toute méthode -
posées sur l'inventaire des endpoints que la gateway a lu dans cette spec.
La première règle qui correspond l'emporte.
Elles se règlent dans **Infra > Endpoint security** ([Sécurité par
endpoint](/docs/access/endpoint-security)).

![Infra > Endpoint security : les opérations de la spec d'une route, chacune avec la règle qui s'y applique](img/console/endpoint-security.webp)

> [!NOTE]
> Une opération sans règle propre retombe sur la règle de la **route** : une spec
> qui s'est enrichie d'une opération pour laquelle personne n'a écrit de règle est
> couverte par la route. Pour fermer par défaut, mettez la règle de la route à
> **Nobody** et ouvrez les opérations une à une.

## Ce qui n'existe pas

- **L'emprunt d'identité** - se connecter à la place de quelqu'un pour reproduire ce qu'il voit. Rien n'existe : ni bandeau, ni double identité dans le journal d'audit, ni endpoint.
- **Un interrupteur global pour couper le RBAC** - un mode où tout compte connecté passe. L'équivalent s'écrit route par route : c'est une commodité, pas un mécanisme.
