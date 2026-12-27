---
title: Tenants
section: Contrôle d'accès
order: 138
summary: Les appartenances, le choix à la connexion, le propriétaire, et les réglages qu'un tenant peut surcharger.
---

# Tenants

Un tenant est une organisation servie par la passerelle : un client, une
filiale, un service. C'est ce au nom de quoi une personne travaille, et le
périmètre dans lequel vivent les rôles : les groupes appartiennent à un tenant,
et une session sans tenant actif ne détient aucun rôle.

Toute installation en possède un dès son premier démarrage, et bien souvent
elle n'en aura jamais besoin d'un autre.

> [!NOTE] **Édition Enterprise.**
> Disposer de plusieurs tenants fait partie de l'édition Enterprise.
> L'image Community sert un **seul** tenant, qu'aucun écran ne nomme
> jamais : ses groupes, ses membres et ses règles s'administrent depuis
> **Application**, et la notion n'apparaît nulle part ailleurs. Le passage au
> mode multi-tenant est une décision du compte root, sur une image
> Enterprise.

Revenir au mode à un seul tenant ne supprime rien : les autres
tenants cessent simplement d'être servis, et celui qui reste servi est
le plus ancien.

**Créer un tenant** (Enterprise, plusieurs tenants) : root ou un compte doté de
la capacité *tenant creator* clique sur **Tenants** dans le rail, puis sur le
bouton **+** à côté du nom du tenant, saisit le **Tenant name**, choisit le **Group mode**,
puis **Create**. Son créateur en est propriétaire. Voir [Tenants](/docs/console/tenants).

## Les membres

Une appartenance, c'est une personne dans un tenant, de type **ADMIN**
ou **USER**, active ou non. L'énumération s'arrête là : il n'existe pas
d'appartenance OWNER.

**La propriété est un attribut du tenant**, pas une appartenance : un
tenant a toujours un propriétaire, la propriété peut être transférée, et
le propriétaire n'est pas obligatoirement membre. Qui crée un tenant en
est le propriétaire.

Une appartenance **ADMIN**, ou la qualité de propriétaire, permet à une
personne d'administrer ce tenant depuis la console : le tenant
lui-même, ses membres, ses groupes, ses règles de groupe, la réinitialisation
du mot de passe d'un membre par un lien envoyé par mail, la lecture de
l'historique de connexion d'un membre dans ce tenant. Un membre qui détient une
capacité de la gateway échappe à cette portée : son mot de passe et ses connexions
ne relèvent pas du tenant. Elle n'accorde rien en dehors de ce tenant, et notamment pas
le catalogue global des rôles.

![Les membres d'un tenant, et ce que chacun y est](img/console/members.webp)

## Le choix à la connexion

Une fois le premier et le second facteur validés :

| Appartenances | Ce qui se passe |
|---|---|
| aucune | la session est émise sans tenant. Une personne qui n'administre rien arrive sur `/account-pending`, la salle d'attente |
| une seule | elle est inscrite dans la session, sans rien demander |
| plusieurs | la personne choisit, sur `/select-tenant` |

Seules comptent les appartenances actives dans des tenants actifs.

Une session sans tenant, dont le titulaire obtient par la suite
exactement une appartenance, l'adopte à la requête suivante : l'ajout à un
tenant prend effet sans qu'il faille se déconnecter.

Le changement de tenant se fait ensuite depuis le bouton utilisateur. La page
où vous étiez est gardée si le tenant choisi l'ouvre ; sinon vous êtes conduit
à la première entrée du portail qu'il ouvre, ou à défaut à la première route
d'interface qu'il ouvre. Il rejoue aussi l'étape du groupe : le nouveau tenant peut avoir un autre mode de
groupe et d'autres groupes.

## Heures ouvrées

Un tenant peut restreindre les moments où ses membres peuvent entrer :
jours de la semaine, plages horaires, dates de début et de fin, dans un fuseau
horaire nommé.

> [!NOTE] **Édition Enterprise.**
> Les heures ouvrées font partie de l'édition Enterprise.

Les heures qui s'appliquent viennent du **niveau le plus précis qui en
définit**, et s'appliquent **entières**. Du plus précis au plus général :

1. l'**appartenance**, posée par l'administrateur du tenant dans le tiroir du membre ;
2. le **groupe**, seulement dans un tenant en mode de groupe **exclusif**, où un seul groupe est choisi par session (équipe de jour, équipe de nuit). En mode cumulatif, une personne a plusieurs groupes à la fois : un groupe n'y a donc pas d'heures ;
3. le **compte**, posé par l'administrateur de l'application dans le tiroir du compte, page Security ;
4. le **tenant**, dans sa section General ;
5. l'**installation**, sur **Application > General**.

Des heures posées à un niveau sont une autre règle pour les personnes qu'il
couvre, pas une règle plus étroite : un membre à qui l'on donne ses soirées entre
à 20:00 même si le tenant ferme à 18:00. Les dates de début et de fin de
l'appartenance s'appliquent quel que soit le niveau d'où viennent les heures. Sans
tenant, ce sont les heures du compte, sinon celles de l'installation. La valeur
par défaut ouvre tous les jours, 24 heures sur 24. Root n'est jamais soumis à des
heures : la personne qui répare la gateway n'en est jamais exclue.

Avec plusieurs tenants, l'écran de choix montre grisés ceux dont les heures sont
fermées pour cette personne, avec la mention *Hors horaires d'accès* ; une
connexion alors qu'ils sont tous fermés est refusée. Le choix du groupe fait de
même avec les groupes fermés, et la session est alors bornée par les heures du
groupe choisi.

Les heures sont vérifiées à la connexion et à l'entrée ou au changement de
tenant, et la session **se termine à leur fermeture**, quelle que soit sa durée de
vie. La page revient à la connexion, qui dit alors que les heures sont fermées.
Des heures modifiées en cours de journée s'appliquent à la connexion suivante. Un
refus pour cause d'horaires le dit clairement : il ne ressemble jamais à un mot
de passe erroné.

**Exemple.** Un tenant ouvert en semaine de 08:00 à 18:00. Une session ouverte à
17:55 prend fin à 18:01 : la minute 18:00 fait partie de la plage. Le lendemain
matin, une connexion à 07:50 est refusée, et la page dit que les heures sont
fermées ; à 08:00, elle passe.

## Ce qu'un tenant peut surcharger

| Réglage | Niveaux, du plus précis au plus général | Où il se modifie |
|---|---|---|
| Durée de vie de la session | appartenance, tenant, installation | l'installation dans la console ; les deux autres par l'API d'administration |
| Heures ouvrées | appartenance, groupe (mode exclusif), compte, tenant, installation | toutes dans la console : le tiroir du membre, le tiroir du groupe, le tiroir du compte (Security), le tenant, Application > General |
| Mode de groupe | tenant uniquement | l'écran du tenant |
| Second facteur | **compte, puis installation** | les deux dans la console |

Le second facteur n'a volontairement **aucun niveau tenant** : il est
demandé avant que le tenant soit connu, et une règle par tenant ne
pourrait donc pas être lue à temps.

Tout le reste - la politique de mot de passe, la limitation des tentatives, les
passkeys, le thème, les langues, le relais de messagerie - vaut pour toute
l'installation.

## Un tenant limité à ses propres routes

Un tenant peut être refermé sur lui-même : sur son écran **General**, **Only the
routes that name this tenant**. Connectée sous un tel tenant, une personne
n'ouvre que les routes dont l'accès est *In one of these tenants* et le cite.
Les rôles et les capacités n'ouvrent plus rien d'autre, pour root comme pour
tout le monde.

C'est fait pour une session qui doit montrer une chose et rien de plus : un
tableau sur un écran de salle de contrôle, une borne, la page unique d'un
partenaire.

| Route | Sous un tenant limité à ses propres routes |
|---|---|
| accès *In one of these tenants*, ce tenant dans la liste | ouverte, si les rôles de la route sont tenus aussi |
| tout autre niveau qui demande quelque chose (connecté, dans un tenant, capacités, personne) | refusée |
| la personne fait partie des utilisateurs nommés de la route | ouverte |
| aucune condition (tout le monde) | refusée aussi. Déconnectée, la même personne l'ouvre comme tout visiteur |

Un navigateur qui va vers une page fermée, ou vers une adresse qu'aucune route
ne sert, est conduit à la première route d'interface que le tenant ouvre, dans
l'ordre des routes : la session montre sa page quelle que soit l'adresse
saisie. S'il n'y en a aucune, il reçoit une page qui dit pourquoi. Un appel
d'API reçoit un `403` dont le message donne la raison. Le portail, le menu Applications et les
notifications ne proposent que ce qui s'ouvre encore.

**Exemple.** Un tenant *Salle de contrôle*, limité à ses propres routes, et une
route `/board` dont l'accès est *In one of these tenants* : Salle de contrôle.
Le compte de l'écran n'est membre que de ce tenant : il ouvre `/board` et rien
d'autre, quels que soient les rôles qu'on lui donne ensuite. Un opérateur qui
est aussi membre d'un autre tenant change de tenant depuis le bouton utilisateur
et retrouve les règles habituelles.

Cela règle ce qu'une telle session se voit proposer, cela ne protège pas une
route : celle qui ne demande rien reste ouverte à qui n'est pas connecté. Une
route à protéger porte sa propre condition.

Les pages intégrées (profil, notifications) ne sont pas des routes et restent
accessibles. Seuls root et les app admins actionnent l'interrupteur : les
administrateurs du tenant le voient grisé.

## Isolation

Chaque requête porte le tenant dans lequel elle est faite, et c'est à
lui que sont confrontées les règles de route, les règles d'endpoint et
l'identité transmise à l'upstream. Votre service reçoit le tenant comme un
fait établi au sujet de l'appelant, et non comme une demande de sa part.

Un point à connaître : **désactiver un tenant, ou une appartenance, ne
met pas fin aux sessions qui y travaillent déjà.** Cela empêche les nouvelles
connexions de l'adopter, mais une session qui porte déjà ce tenant le
conserve, avec les rôles qu'elle y détient, jusqu'à son expiration.

Ce qui prend effet immédiatement, en revanche, c'est le retrait d'une personne
d'un **groupe** : ses rôles sont recalculés à la requête suivante. Le moyen le
plus rapide de retirer un accès sur-le-champ est donc de vider les groupes, et
non de désactiver l'appartenance.
