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
| **dev** | l'outillage développeur : clés de développement, substitution d'un service |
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

**infra admin** - le plan *Infra* :

- Les routes, avec tout l'éditeur de route, le testeur de routage et l'état de santé des upstreams
- La sécurité par endpoint et les rate limits par endpoint
- L'authentification : les autorités et leur configuration
- Le relais de messagerie, TLS et les certificats
- Le modèle de compte : les champs supplémentaires que porte un compte
- Les métriques

**app admin** - le plan *Application* :

- Les réglages généraux
- Les utilisateurs, et le catalogue global des rôles
- La sécurité : la politique de mot de passe, la limitation des tentatives, le second facteur, les passkeys, les jetons, la durée de vie des sessions
- Les pages intégrées : thème, disposition, marque - et le portail de navigation
- Sur une installation à un seul tenant, les groupes, les membres et les règles de groupe de ce tenant
- Le passage d'un seul tenant à plusieurs, et inversement
- L'obligation, pour tous les comptes à la fois, de changer de mot de passe
- L'activation ou la désactivation d'un tenant

**infra admin ou app admin**, chacun pour son plan :

- Les jetons d'accès au plan de contrôle, et la connexion d'un agent

**root uniquement**, en plus des deux :

- La configuration : export, import, points de reprise, historique, sauvegarde
- L'attribution ou le retrait de **root**, et toute modification d'un compte root
- La réinitialisation d'un mot de passe en mot de passe temporaire, affiché une
  fois : pour tout autre administrateur, la réinitialisation envoie à la
  personne un lien pour en choisir un nouveau, et demande un relais de messagerie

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
| Licence | tout le monde - et tout ce que voit un compte qui n'administre rien | l'édition, et ce qu'elle débloque |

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

Un jeton du plan de contrôle agit avec les capacités de son propriétaire,
restreintes par son propre périmètre : un jeton limité au plan de routage ne
garde que *infra admin* et **perd root**, même si c'est un compte root qui l'a
émis. Un domaine qui laisserait root en place ne restreindrait rien. Voir
[Jetons d'API](/docs/auth/api-tokens).
