---
title: Tenants
section: La console
order: 178
summary: Un tenant à la fois - son nom, ses horaires, ses groupes, ses membres, ses règles et les opérations irréversibles.
---

# Tenants

L'entrée **Tenants** n'existe que lorsque la gateway sert
[plusieurs tenants](/docs/console/application). Un clic dessus vous amène sur le
premier tenant que vous administrez. Il n'y a pas de page de liste : un tenant
est un espace dans lequel vous travaillez.

## Changer de tenant

Le nom en tête de page est un menu : il liste les tenants que vous administrez,
chacun avec sa description, et une coche marque celui où vous êtes. En choisir
un autre vous laisse dans la section où vous étiez : comparer les membres ou
les groupes de deux tenants prend un clic. Depuis **General** ou la **Danger
zone**, vous arrivez sur General.

![Le menu des tenants ouvert en tête de page : les tenants avec leur description, une coche sur le tenant courant, et le bouton qui en crée un à côté du nom](img/console/tenant-switch.webp)

Les mêmes écrans servent au compte root, au propriétaire du tenant et à ses
administrateurs : c'est l'API qui délimite le périmètre de chaque appel.

## Créer un tenant

Root, ou un compte doté de la capacité *tenant creator*.

1. Cliquez sur **Tenants** dans le rail, puis sur le bouton **+** à côté du nom du tenant. S'il n'y a encore aucun tenant, la page le dit et porte un bouton **New tenant**.
2. Saisissez le **Tenant name**, et choisissez le **Group mode** : **Cumulative** (tous les groupes d'une personne comptent) ou **Exclusive** (un seul groupe est choisi à la connexion).
3. Cliquez sur **Create**. La console ouvre le nouveau tenant sur **General** ; vous en êtes propriétaire.
4. Ajoutez ses groupes dans **Groups** et ses membres dans **Members** : un compte se crée d'abord sur [Users](/docs/console/users).

## Les sections

![La section General d'un tenant : son nom, s'il est actif, sa description, l'interrupteur qui le limite aux routes qui le citent, l'offre que lui donne l'application, et les champs qu'il se définit](img/console/tenants.webp)

Chaque section est une route à part entière : vous pouvez donc créer un lien direct
vers l'une d'elles.

| Section | Ce qu'elle contient |
|---|---|
| **General** | Le nom, la description, l'interrupteur d'activation, la limitation du tenant à ses propres routes, les champs du tenant et les horaires de travail |
| **Groups** | La matrice des rôles par groupe, et le mode de groupe |
| **Members** | Qui fait partie de ce tenant, et de quels groupes |
| **Group rules** | Ce que déclare une autorité, traduit ici en appartenances |
| **Notifications** | Si ce tenant reçoit des notifications, ce qui lui a été envoyé et qui l'a lu, et un tiroir pour en envoyer une. Enterprise : voir [Notifications](/docs/console/notifications#la-section-notifications-dun-tenant) |
| **Danger zone** | Le transfert de propriété et la suppression |

**Groups**, **Members** et **Group rules** sont les écrans décrits dans
[Groups, Members et Group rules](/docs/console/organisation). En mode
mono-tenant, ils se trouvent sous Application, puisqu'il n'y a qu'un seul
tenant et que personne ne le nomme.

## General

- **Name** et **Description** - le nom est ce qu'affichent le tiroir, les règles
  d'accès et le sélecteur de tenant de la page de connexion.
- **Enabled** - il est enregistré avec le bouton Save de cette section ; ce n'est pas
  un interrupteur placé dans l'en-tête. Seuls root et les app admins activent ou
  désactivent un tenant : pour ses propres administrateurs l'interrupteur est grisé,
  puisque ce seraient eux qui le réactiveraient.
- Sous le nom, une ligne indique quand le tenant a été créé, par qui, et qui en
  est le propriétaire.
- **Only the routes that name this tenant** - referme le tenant sur lui-même :
  connectée sous ce tenant, une personne n'ouvre que les routes dont l'accès est
  *In one of these tenants* et le cite, quels que soient ses rôles et ses
  capacités. Même les routes ouvertes à tous lui sont fermées. Seuls root et les app admins
  le changent. Voir
  [Un tenant limité à ses propres routes](/docs/access/tenants#un-tenant-limité-à-ses-propres-routes).
- **Extra fields** - les champs de tenant que l'application définit dans
  **Infra > Model**, comme une offre ou une région. Root et les app admins les
  remplissent ; les administrateurs du tenant les voient grisés, parce que les
  services derrière la gateway leur font confiance.
- **Tenant's own fields** - les champs que le tenant se définit lui-même, avec
  les mêmes types (valeurs multiples comprises), définis et remplis par ses
  administrateurs. Toute route qui transmet l'identité les envoie, sans les
  nommer un par un : `Tenant-<nom>` en en-tête, `tenant:<nom>` dans un JWT, une
  liste de valeurs sous forme de tableau. Un service les distingue de ceux de
  l'application à ce préfixe : c'est la parole du tenant sur lui-même.
- **Member fields** - les champs que le tenant définit pour chacun de ses membres,
  remplis dans le tiroir de chaque membre sur l'écran Members : une même personne
  a une valeur par tenant. Toute route qui transmet l'identité les envoie, sous leur
  propre préfixe : `Member-<nom>` en en-tête, `member:<nom>` dans un JWT. Un service
  distingue ainsi ce que le tenant dit de lui-même de ce qu'il dit d'une personne.
  20 champs au plus, les deux listes ensemble.
- Sous chaque définition, l'écran affiche le nom exact sous lequel un service la
  lit, et sous chaque valeur ce même nom, préfixe compris.

![Les champs propres du tenant et ses champs de membre : tenant:territory et sa valeur, member:warehouse et member:badgeNumber, chacun avec les noms d'en-tête et de JWT que lit un service](img/console/tenant-fields.webp)

- **Working hours** - la plage d'accès propre à ce tenant ou, s'il n'en
  définit pas, celle de l'application. Le formulaire indique de quoi il hérite.

> [!NOTE]
> Édition Enterprise : les horaires de travail, les champs de tenant, les champs propres au tenant et les champs de membre.

## Danger zone

- **Transfer ownership** - un tenant n'a qu'un seul propriétaire, et la
  propriété ne dépend pas de l'appartenance : l'ancien propriétaire conserve son
  appartenance telle quelle, et le nouveau n'a pas besoin d'être administrateur.
- **Delete this tenant** - supprime le tenant, ses appartenances et ses groupes,
  après une confirmation qui vous demande de saisir son nom, et avec eux les sessions
  qui y travaillent, les jetons et les planifications qui lui sont liés, et ses
  notifications. L'opération est irréversible.

## Pièges

- **Désactiver un tenant arrête les nouvelles connexions, pas les sessions déjà
  ouvertes.** Elles gardent le tenant et ses rôles jusqu'à leur expiration. Pour
  retirer l'accès tout de suite, sortez les personnes des groupes : leurs rôles
  sont recalculés à la requête suivante. Désactiver ne supprime rien.
- **Repasser la gateway en mode mono-tenant ne sert plus que le plus ancien.**
  Les autres ne sont pas supprimés, et l'écran **License** indique combien ne sont
  plus servis.
- **Un champ propre au tenant, ou un champ de membre, n'est pas un champ de l'application.** Une route
  ne peut ni le renommer ni l'écarter, et un service ne devrait pas ouvrir un
  accès sur lui : ce sont les administrateurs du tenant qui le posent. Ce qu'un
  client envoie sous `Tenant-` ou `Member-` est retiré avant d'atteindre le service.
- **Un tenant limité à ses propres routes ferme aussi les autres applications**
  à quiconque est connecté sous lui, root compris. Changer de tenant depuis le
  bouton utilisateur rend le reste.
- **Un membre n'est pas un compte.** Créez d'abord le compte sur l'écran
  [Users](/docs/console/users) ; ici, vous le rattachez au tenant.
