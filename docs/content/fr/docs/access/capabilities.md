---
title: Capacités d'administration
section: Administration
order: 140
summary: Les cinq indicateurs d'un compte qui ouvrent la console et l'API d'administration, et ce que chacun débloque exactement.
---

# Capacités d'administration

Les rôles décident de ce qu'une personne atteint **à travers** la gateway.
Les capacités décident de ce qu'elle peut administrer **dans** la gateway.
Ce sont deux mécanismes distincts : une capacité ouvre la console et l'API
d'administration, et n'accorde rien sur le plan de données - sauf quand une
route la demande nommément, avec le niveau
[With capabilities](/docs/access/route-access#with-capabilities).

Ce sont des indicateurs posés sur le compte, que l'on active ou désactive
depuis sa ligne dans **Application > Users**.

| Capacité | Ce qu'elle administre |
|---|---|
| **root** | toute la gateway. Implique les deux suivantes |
| **infra admin** | le plan de routage : routes, upstreams, autorités, TLS, relais de messagerie |
| **app admin** | l'identité de l'application : utilisateurs, rôles, réglages, pages servies |
| **dev** | l'outillage développeur : clés de développement, et un service lancé sur le poste d'un développeur à la place de celui qui est déployé (voir [Plug](/docs/operations/plug)) |
| **tenant creator** | peut créer des tenants, et possède ceux qu'il crée |

*Tenant creator* n'apparaît que sur les installations qui comptent plusieurs
tenants : là où il n'y en a qu'un et où l'on ne peut pas en créer un
second, le badge n'accorderait rien.

Chaque capacité est décrite de son propre point de vue - ce que voit son
détenteur, ce qu'il fait, ce qu'il laisse aux autres - dans
[Administrateur infra](/docs/access/infra-admin),
[Administrateur applicatif](/docs/access/app-admin) et
[Administrateur de tenant](/docs/access/tenant-admin).

## Ce que chacune ouvre dans la console

**infra admin**, le plan *Infra*, ouvert sur **Infra > Routes** :

- Topology, Routes (avec l'éditeur de route, le test de routage et l'état des upstreams)
- Endpoint security, Endpoint rate limits, Endpoint audit
- Authentication, Mail relay, Domains & TLS
- Access tokens et MCP
- Model (les champs supplémentaires que porte un compte), OpenTelemetry, Plug
- Sous Data plane, Metrics et Issues ; sous Meerkat, Audit, Logs et API reference

**app admin**, le plan *Application*, ouvert sur **Application > General** :

- General, Roles, Users, Built-in pages, Portal, Mobile (Enterprise), Security,
  Access tokens, et Plug tant que le tunnel développeur est ouvert
- Sur une installation à un seul tenant, les Groups, Members et Group rules de ce tenant
- Sous Data plane, Audit, Sessions, Scheduler, Notifications et Issues ; sous
  Meerkat, Audit et API reference
- Le passage d'un seul tenant à plusieurs, et l'activation ou la désactivation d'un tenant

**root**, en plus des deux :

- Meerkat > Configuration : export, import, points de reprise, historique, sauvegarde
- Meerkat > Sessions : qui est connecté à la console
- L'attribution ou le retrait de **root**, et toute modification d'un compte root
- La réinitialisation d'un mot de passe en mot de passe temporaire, affiché une
  fois : pour tout autre administrateur, la réinitialisation envoie à la
  personne un lien pour en choisir un nouveau, et demande un relais de messagerie
- **Force a change for everyone**, sur Application > Security. Le bouton n'est
  montré qu'à root ; l'API d'administration accepte aussi l'appel d'un app admin

Ces listes sont la navigation ; les pages
[Administrateur infra](/docs/access/infra-admin),
[Administrateur applicatif](/docs/access/app-admin) et
[Administrateur de tenant](/docs/access/tenant-admin) disent à quoi sert chaque écran.

Le dernier compte root actif ne peut être ni rétrogradé ni désactivé. La
gateway se garde toujours une porte ouverte.

## Qui attribue une capacité

Root attribue et retire chacune d'elles. Tout autre administrateur attribue ou
retire une capacité **qu'il détient lui-même** - un app admin fait un autre app
admin, pas un infra admin - et ne modifie jamais **les siennes** : un autre
administrateur s'en charge, ou root.

![Un compte et les capacités qu'il porte, sur l'écran Users](img/console/users.webp)

## Les écrans qui n'appartiennent à aucun plan

Certaines sections sont ouvertes à plusieurs capacités. Leur **contenu** est
alors restreint côté serveur, au lieu que la page soit masquée :

| Section | Qui peut l'ouvrir | Ce qu'il y voit |
|---|---|---|
| Vault | root, infra admin, app admin | les entrées du plan qu'il administre |
| Audit trail | root, infra admin, app admin, l'administrateur d'un tenant | les événements de son propre domaine |
| Issues | les mêmes | les signalements de son propre domaine |
| API docs | root, infra admin, app admin | les specs qu'il a le droit de lire |
| Metrics | root, infra admin | tout ce qui est passé par la gateway |
| Tenants | root, l'administrateur d'un tenant, un tenant creator | les tenants qu'il administre |
| License | tout le monde - et tout ce que voit un compte qui n'administre rien | l'édition, et ce qu'elle débloque |

## Administrer un tenant n'est pas une capacité

Il n'existe pas d'indicateur *tenant admin*. Une personne administre un
tenant quand elle en est **propriétaire**, ou qu'elle y détient une
adhésion **ADMIN** active - voir [Tenants](/docs/access/tenants). La
console le calcule côté serveur et lui montre les sections des tenants
concernés, et rien d'autre - voir [Administrateur de tenant](/docs/access/tenant-admin).

Une route peut pourtant l'exiger : le niveau
[With capabilities](/docs/access/route-access#with-capabilities) propose
**Tenant admin**, établi de la même façon, dans le tenant actif.

## La navigation est un confort, l'API est le contrat

La console masque ce que vous n'avez pas le droit d'utiliser : la navigation de
gauche est construite à partir des capacités que la gateway inscrit dans la
page, et un favori qui pointe vers une section interdite vous renvoie vers la
première qui vous est ouverte. C'est de l'ergonomie.

La règle est appliquée de nouveau à chaque appel de l'API d'administration, qui
répond `403` avec la phrase nommant ce qui est exigé - *infrastructure
administration requires root or the infra-admin capability*. Un appelant qui
contourne la console n'y gagne rien.

## Un jeton restreint, il n'élargit jamais

Un jeton de console agit avec les capacités de son propriétaire, restreintes par
son **périmètre**, choisi à sa création sur **Access tokens** :

| Périmètre | Ce que le jeton peut faire |
|---|---|
| **Scheduled calls only** | appeler `/api/schedules` sur le plan interne, rien d'autre |
| **Notifications only** | publier sur `/api/notifications` sur le plan interne, rien d'autre |
| **Read only** | lire ce que son propriétaire peut lire, et lancer les testeurs ; ne rien changer |
| **Full access** | tout ce que son propriétaire peut faire dans la console |

Un périmètre ne fait que retirer. Un jeton en lecture seule créé par root lit
tout ce que voit root et ne change rien ; un jeton en accès complet créé par un
infra admin n'ouvre toujours pas Users. Voir
[Jetons d'accès, MCP et API](/docs/console/access-and-agents#access-tokens).
