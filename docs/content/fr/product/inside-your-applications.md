---
title: Dans vos applications
section: Le produit
order: 6.3
summary: Ce que la passerelle ajoute à chaque page qu'elle sert, quel que soit le langage de l'application - un bouton utilisateur, le menu de vos applications, les notifications, des signalements avec capture d'écran, du CSS selon les rôles et un mode test sous une identité simulée.
---

# Dans vos applications

Une installation a rarement une seule application. Elle a un écran de
facturation écrit il y a des années, un outil acheté sur étagère, un tableau de
bord, une nouvelle application monopage, chacun d'une autre équipe et d'un
autre framework. Chacun a besoin d'un moyen de se déconnecter, de changer de
tenant, de rejoindre les autres, de signaler un bug. Écrit dans chacun, c'est
écrit cinq fois et cela diverge de cinq façons.

Meerkat sert toutes ces pages : il ajoute donc ces éléments **au passage**, les
mêmes partout. L'application n'embarque aucune bibliothèque, n'appelle aucun
endpoint et n'est pas reconstruite : un outil qui tourne sans changement depuis
six ans reçoit un menu de déconnexion et un choix de langue sans que personne
n'ouvre son code.

> [!NOTE] **Édition Enterprise.**
> Tout ce que décrit cette page est dans l'édition Community, sauf la barre de
> navigation entre vos applications et les notifications, qui relèvent de
> l'édition Enterprise.

## Le bouton utilisateur

Un petit bouton se pose sur chaque page d'une route qui sert une interface. Il
dit qui est connecté, et propose ce que la passerelle tient pour cette
personne :

- **Son profil** : mot de passe, second facteur, passkeys, sessions, jetons
  d'API.
- **Le tenant**, changé en un clic par une personne qui travaille dans
  plusieurs.
- **La langue, et le clair ou le sombre**, appliqués à l'application comme
  elle les lit déjà : un attribut, une classe, une valeur stockée, la langue
  envoyée avec la requête, ou quelques lignes de script pour une application
  qui fait à sa façon.
- **La déconnexion**, de toutes les applications à la fois.
- **Le menu des applications** : vos applications, dans l'ordre choisi,
  regroupées sous des intertitres, chacun ne voyant que celles que ses accès
  ouvrent.

![Une page d'application avec son bouton utilisateur ouvert : qui est connecté et dans quel tenant, clair ou sombre, Notifications, le menu Applications déplié, Tenant, Languages, Developer, Report an issue et Sign out](img/console/user-button-menu.webp)

![L'écran Portail en mode Links : la liste avec les modules d'un conteneur, et à côté le menu Applications du bouton de compte tel qu'un visiteur le voit](img/console/portal-links.webp)

## Une barre de navigation entre vos applications

En Enterprise, la même liste devient une vraie barre de navigation sur chaque
page de chaque application, en en-tête ou en rail sur le côté : des icônes, des
groupes de modules, votre logo, et le bouton de compte au bout. On passe d'une
application à l'autre, écrites par des équipes différentes, comme dans un seul
produit. Chaque entrée suit la règle d'accès de sa route : chacun ne voit que
ce qu'il peut ouvrir, et une application coupée garde sa place, grisée, jusqu'à
son retour.

## Les notifications là où l'on travaille

En Enterprise, la barre porte une cloche avec le nombre de notifications non
lues, ou le bouton de compte quand il n'y a pas de barre. Ce que vos services
publient s'ouvre dans un tiroir par-dessus la page, et un snackbar apparaît
sur la page que la personne a sous les yeux quand une notification arrive. Tout
arrive en direct, par un canal que la passerelle ouvre pour la page, sans rien
à intégrer. Voir [Notifier vos utilisateurs](/product/notifications).

## Des signalements avec capture d'écran

Activez-le, et chaque bouton utilisateur propose **Report an issue**. Un
panneau s'ouvre à côté de la page, qui reste utilisable : la personne décrit le
problème, prend une capture de l'écran, d'une fenêtre ou de l'onglet, et la
recadre sur ce qui compte. L'adresse de la page, le navigateur, la taille de la
fenêtre, la langue et la sortie récente de la console sont joints d'eux-mêmes.

![Report an issue ouvert à côté d'une page d'application : le problème décrit, et la capture de l'onglet recadrée sur le tableau, avec Crop, Reset, Retake et Remove dessous](img/console/issue-report.webp)

Le signalement arrive sur l'écran **Issues** de la console, avec qui l'a
envoyé, depuis quel tenant et quand. Votre équipe le fait passer d'ouvert à en
cours puis à clos, et le commente ; l'administrateur d'un tenant voit les
signalements de son tenant. Fini les "ça ne marche pas" sans adresse et sans
image.

![L'écran Issues : l'interrupteur qui propose "Report an issue" dans le bouton utilisateur, et les signalements avec leur statut](img/console/issues.webp)

## Masquer en CSS ce qu'un rôle ne doit pas voir

La passerelle peut écrire les rôles de la personne dans la page elle-même, côté
serveur, avant que le navigateur ne la voie : en classes sur une balise de
votre choix, en un attribut ou en meta. Une feuille de style suffit alors pour
masquer un bouton à tous ceux qui n'ont pas un rôle, dès le premier affichage :

```css
body:not(.BILLING) .send-reminder { display: none; }
```

Cela masque, cela ne protège pas : l'appel derrière le bouton reste refusé par
les règles de la route et sa sécurité par endpoint. Une page ainsi marquée
appartient à une seule personne : la passerelle la rend non stockable quoi que
dise l'application, et aucun cache, proxy ou navigateur partagé ne peut la
servir à quelqu'un d'autre.

## Votre CSS et votre JavaScript, par route

Chaque route tient une liste de blocs CSS et JavaScript, écrits dans la console
ou téléversés en fichiers, placés en début ou en fin de head ou en fin de body,
dans l'ordre que vous fixez, chacun avec un interrupteur pour le retirer sans
le perdre. Une retouche à la mise en page d'un outil acheté, un bandeau, un
script qui pose ce que l'application attend dans le navigateur : ni fork, ni
reconstruction.

## Tester à la place de quelqu'un d'autre

Un développeur trouve **UI test mode** dans le menu Developer du bouton
utilisateur. Une barre s'ouvre en haut de la page, avec un cadre ambre autour :
il choisit un utilisateur, coche des rôles du catalogue, et l'application est
servie à sa propre session, sur cette route et pour un temps limité,
exactement comme cette personne la verrait. Les rôles sont posés sur la page,
les règles d'accès appliquées, l'identité transmise au service. Chaque appel
arrive au service marqué comme un test, et lancer ou arrêter un test s'inscrit
au journal d'audit sous le vrai nom du développeur.

![Le mode test UI sur une page d'application : le cadre ambre autour de la page, la barre en haut avec l'utilisateur bob et les rôles cochés pour le test, Apply et Exit test](img/console/ui-test-mode.webp)

"Que voit un lecteur sur cet écran ?" trouve sa réponse en une minute, sans un
compte de test par rôle.

## Pour aller plus loin

- [Ce que la gateway injecte](/docs/concepts/data-plane-chrome) : le bouton, la
  barre, l'agent de page et le menu Developer.
- [CSS et JavaScript par route](/docs/customise/injections), et le style selon
  les rôles du visiteur.
- [Le catalogue d'applications](/docs/customise/portal) : le menu et la barre.
- [Audit et Issues](/docs/console/audit-and-issues) : les signalements dans la
  console.
- [Mode développement](/product/dev-mode) : le poste d'un développeur à la
  place d'un service déployé.
