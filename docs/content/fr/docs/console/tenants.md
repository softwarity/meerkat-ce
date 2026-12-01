---
title: Tenants
section: La console
order: 178
summary: Un tenant à la fois - son nom, ses horaires, ses groupes, ses membres, ses règles et les opérations irréversibles.
---

# Tenants

L'entrée **Tenants** n'existe que lorsque la gateway sert
[plusieurs tenants](/docs/console/application). Un clic dessus vous amène sur le
premier tenant que vous administrez ; le tiroir liste les autres et contient le
bouton **New tenant**. Il n'y a pas de page de liste : un tenant est un espace
dans lequel vous travaillez.

Les mêmes écrans servent au compte root, au propriétaire du tenant et à ses
administrateurs : c'est l'API qui délimite le périmètre de chaque appel.

## Créer un tenant

Root, ou un compte doté de la capacité *tenant creator*.

1. Cliquez sur **Tenants** dans le rail, puis sur **New tenant** en haut du tiroir.
2. Saisissez le **Tenant name**, et choisissez le **Group mode** : **Cumulative** (tous les groupes d'une personne comptent) ou **Exclusive** (un seul groupe est choisi à la connexion).
3. Cliquez sur **Create**. La console ouvre le nouveau tenant sur **General** ; vous en êtes propriétaire.
4. Ajoutez ses groupes dans **Groups** et ses membres dans **Members** : un compte se crée d'abord sur [Users](/docs/console/users).

## Les sections

![La section General d'un tenant : son nom, s'il est actif, sa description et ses heures ouvrées](img/console/tenants.webp)

Chaque section est une route à part entière : vous pouvez donc créer un lien direct
vers l'une d'elles.

| Section | Ce qu'elle contient |
|---|---|
| **General** | Le nom, la description, l'interrupteur d'activation et les horaires de travail |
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
- **Working hours** - la plage d'accès propre à ce tenant ou, s'il n'en
  définit pas, celle de l'application. Le formulaire indique de quoi il hérite.

> [!NOTE]
> Édition Enterprise : les horaires de travail.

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
- **Un membre n'est pas un compte.** Créez d'abord le compte sur l'écran
  [Users](/docs/console/users) ; ici, vous le rattachez au tenant.
