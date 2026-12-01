---
title: Multi-tenance
section: Le produit
order: 6.5
summary: Plusieurs tenants derrière une même gateway - clients, filiales ou services - chacun avec ses membres, ses groupes, ses rôles et ses administrateurs, et le tenant transmis à vos services avec chaque requête.
---

# Multi-tenance

Plusieurs clients, filiales ou services utilisent souvent les mêmes
applications internes, et ne doivent pas se voir. Meerkat les sépare à la
porte : chacun est un **tenant**, et chaque requête est faite dans un
seul d'entre eux.

> [!NOTE] **Édition Enterprise.**
> Plus d'un tenant relève de l'édition Enterprise. L'image Community sert
> un seul tenant, qu'aucun écran ne nomme.

## Ce que contient un tenant

- **Des membres**, chacun administrateur ou utilisateur de ce tenant,
  actif ou non.
- **Des groupes**, qui donnent des rôles du catalogue de la gateway. Les rôles
  d'une personne sont ceux de ses groupes dans le tenant où elle travaille.
- **Un propriétaire**, qui n'a pas besoin d'en être membre.
- **Des réglages à lui** : durée de session, mode des groupes, et en
  Enterprise ses heures d'accès. Le **mode des groupes** est cumulatif (un
  membre reçoit les rôles de tous ses groupes) ou exclusif (le membre choisit
  un groupe à la connexion, une équipe de jour ou de nuit par exemple).

Un administrateur de tenant gère ses membres, ses groupes et ses règles de
groupe depuis la console, et rien en dehors.

![Un tenant dans la console : sa page General avec son nom, son propriétaire et ses heures d'accès, et ses sections Groups, Members, Group rules et Danger zone](img/console/tenants.webp)

## Activer plusieurs tenants

Il vous faut l'image Enterprise ou d'évaluation, et un compte qui a la
capacité root.

1. Ouvrez **Application, General** (`/application/general`) et activez
   **Several tenants**. Désactivé, un seul tenant se gère sous Application ;
   activé, chaque tenant se gère sous **Tenants**.
2. Dans le rail, ouvrez **Tenants**, puis **New tenant** : saisissez son nom,
   choisissez son **Group mode** (Cumulative ou Exclusive), et cliquez sur
   **Create**. Un compte qui a la capacité **tenant creator** peut aussi faire
   cette étape, et devient propriétaire des tenants qu'il crée.
3. Dans le nouveau tenant, ouvrez **Groups** pour créer ses groupes et cocher
   les rôles que chacun donne, puis **Members** pour cocher les comptes qui le
   rejoignent, avec le badge **admin** pour ceux qui l'administrent.

Pour vérifier : connectez-vous avec une personne membre de deux tenants. La
connexion demande dans lequel travailler, et le bouton utilisateur propose
ensuite d'en changer.

![Application, General : l'interrupteur Several tenants activé, au-dessus des heures de travail dont hérite chaque tenant](img/console/general.webp)

## À la connexion

Une personne qui n'a qu'une appartenance est placée dans ce tenant sans
question. Une personne qui en a plusieurs en choisit une, et peut en changer
ensuite depuis le bouton utilisateur. En Enterprise, une règle de groupe peut
faire d'un groupe d'annuaire, d'une équipe GitHub ou d'un claim OpenID Connect
une appartenance, à chaque connexion.

![Le choix du tenant d'une personne membre d'Acme Logistics et d'Acme Retail, ouvert ici par une application de l'autre tenant](img/console/select-tenant.webp)

## Ce que reçoivent vos services

Le tenant voyage avec la requête, à côté de l'identité et des rôles, dans
les en-têtes ou le JWT signé qu'envoie la route. Les règles de route et les
règles par endpoint sont jugées dans ce tenant. Un service apprend
dans quel tenant travaille l'appelant comme un fait, pas comme un
paramètre choisi par l'appelant.

Pour une route qui envoie un [JWT signé](/docs/auth/service-jwt) avec les faits
`username`, `email`, `roles`, `tenant` et `tenantid` sous ces noms, le service
reçoit par exemple :

```json
{
  "iss": "https://meerkat-internal.shop.svc.cluster.local:7443",
  "sub": "usr_123",
  "aud": "orders",
  "iat": 1796083200,
  "exp": 1796083320,
  "username": "john",
  "email": "jdoe@example.com",
  "roles": "ROLE_A,ROLE_B",
  "tenant": "Acme",
  "tenantid": "tnt_123"
}
```

Avec le mécanisme **Headers**, les mêmes faits arrivent en en-têtes de la
requête, sous les noms que leur donne la route, `X-Tenant: Acme` par exemple.

## Pour aller plus loin

- [Tenants](/docs/access/tenants), dans la documentation : les
  appartenances, le choix à la connexion, ce qu'un tenant peut
  surcharger, l'isolation.
- [Rôles et groupes](/docs/access/roles).
- [Éditions](/product/editions), et comment essayer Enterprise gratuitement.
