---
title: Le catalogue d'applications
section: Personnalisation
order: 252
summary: La liste des applications que propose la gateway, et les trois façons de la présenter - rien, un menu ou une barre de navigation.
---

# Le catalogue d'applications

Plusieurs routes d'interface derrière une même gateway, ce sont plusieurs
applications : le visiteur arrive sur l'une et n'a aucun moyen de rejoindre la
suivante. Le catalogue est la liste de celles que vous proposez, dans l'ordre
que vous choisissez.

Il se règle dans **Application > Portal**, il est **global** comme le thème, et
il est livré vide.

![L'écran Portal en mode Portal : le sélecteur à trois états, l'agencement, et la vraie barre en maquette interactive](img/console/portal.webp)

## Proposer vos applications dans une barre

Chaque application doit déjà être une route d'interface (**Infra, Routes**, case **UI** de la
route cochée).

1. Ouvrez **Application, Portal**. L'écran s'intitule **Applications**.
2. Dans le sélecteur à trois états, choisissez **Portal** (Enterprise), ou **Links** pour un menu
   dans le bouton de compte.
3. Cliquez sur **Add a module**. Dans le tiroir, choisissez la route sous
   **Application (route)**, saisissez un **Label** (vide, c'est le nom de la route qui sert),
   choisissez une **Icon**, et cliquez sur **Save**. Une nouvelle route d'interface n'apparaît
   pas dans la liste tant que vous ne l'ajoutez pas ici.
4. Pour regrouper des applications, cliquez sur **Add a container**, donnez-lui un **Label**,
   puis ouvrez un module et utilisez **Move under** pour le placer dans ce conteneur.
   **Top level** l'en ressort.
5. Choisissez la **Primary navigation** (**Header mode** ou **Rail mode**), le **Rail side**, ce
   que montrent les entrées (**Header entries show**), et si le **Logo in bar** et l'**App name
   in bar** apparaissent.
6. Vérifiez la barre vivante à droite, en pleine largeur, en largeur tablette ou téléphone.
   Chaque modification sur cet écran s'enregistre aussitôt.
7. Ouvrez l'une des applications sur le plan de données en tant qu'utilisateur : la barre est en
   haut, avec les entrées que cet utilisateur a le droit d'ouvrir.

![Le tiroir d'un module : la route de l'application, son libellé, Make room for the bar et l'icône](img/console/portal-module.webp)

## Un catalogue, trois rendus

Un sélecteur à trois états décide de ce qui est affiché. **La liste, elle, ne
change pas** : passer d'un menu à une barre est une décision d'affichage, pas
une raison de ressaisir vos applications.

La barre fait partie de l'image Enterprise (licences Team et Enterprise).
L'image Community refuse d'enregistrer le mode Portal, et lit un catalogue
déjà dans ce mode - importé, ou venu de l'autre image - comme Links : la même
liste, dans le menu du bouton utilisateur.

| Mode | Ce qu'obtient le visiteur |
|---|---|
| **None** | Aucune liste. Le bouton utilisateur et les pages que Meerkat sert lui-même portent le nom de votre marque, sans rien à cliquer. C'est le bon choix quand il n'y a qu'une application |
| **Links** | La liste, dans l'ordre que vous avez choisi, dans le sous-menu **Applications** du bouton utilisateur et sur les pages que sert Meerkat (connexion, profil) |
| **Portal** | Une barre de navigation sur chaque page de chaque application. Les pages intégrées ne proposent alors qu'**un seul** lien, la première entrée que l'appelant a le droit d'ouvrir : la navigation, c'est la barre, et une page extérieure aux applications n'a besoin que d'une porte d'entrée. **Enterprise** |

## Modules et conteneurs

Une entrée est l'une de deux choses :

- un **module** - une application : il ouvre une route d'interface, et hérite de
  son adresse **et de ses règles d'accès** ;
- un **conteneur** - pas de route : un libellé, une icône et une description à
  lui, et des modules à l'intérieur, ses sous-modules. Un clic dessus ouvre le
  **premier sous-module que le visiteur a le droit d'ouvrir**, et un conteneur
  dont le visiteur ne peut ouvrir aucun sous-module n'est pas proposé du tout.
  Un conteneur contient des modules, jamais un autre conteneur.

| Champ | Ce qu'il fait |
|---|---|
| Application (route) | la route d'interface d'un module. Un conteneur n'en a pas |
| Label | le nom sous lequel l'entrée est proposée. Obligatoire pour un conteneur ; pour un module, laissé vide, c'est le nom de la route qui sert |
| Description (tooltip) | l'infobulle de l'entrée |
| Enabled | l'interrupteur en haut du tiroir. Désactivé, l'entrée est masquée pour tout le monde sans quitter la liste |
| Move under | place un module dans un conteneur, ou le ramène au **Top level** |

En mode **Portal**, une entrée porte en plus une icône et un placement :

| Champ | Ce qu'il fait |
|---|---|
| Icon | un pictogramme cherché dans la bibliothèque de la console, ou votre propre SVG collé ou chargé avec **Choose a file**. Son dessin est gardé (formes, traits, masques et découpes), pas ses couleurs : il prend la couleur de la barre, dessiné comme un masque CSS - aucune police d'icônes n'est jamais chargée. Les scripts, images, textes et références hors du dessin sont écartés. Laissé vide, c'est l'initiale du libellé qui sert |
| Make room for the bar | activé par défaut, sur un module : la page de l'application est décalée sous la barre et à côté du rail. Désactivé, la barre se dessine par-dessus la page (voir plus bas) |

En mode **Links**, un conteneur est un intertitre au-dessus de ses modules, dans
le menu du bouton de compte comme sur les pages intégrées ; un module qui revient
au premier niveau après lui ouvre une section à part. Un conteneur dont le
visiteur ne peut ouvrir aucun module n'affiche pas d'intertitre.

## Le catalogue dit ce qui existe, la route dit qui le voit

Une entrée hérite des **règles d'accès de la route à laquelle elle est liée** :
un visiteur ne se voit donc proposer que ce que ses droits autorisent. Aucune
règle d'accès ne se décide ici : ce serait loger une décision de sécurité dans
un réglage d'affichage.

Les données envoyées au navigateur ne contiennent aucune règle non plus : le
filtrage a lieu avant leur écriture, et c'est pourquoi la page ne contient rien
à lire ni à falsifier.

C'est aussi la raison pour laquelle le catalogue est global plutôt que propre à
chaque tenant : il est déjà personnalisé, par les routes.

## En-tête ou rail

En mode **Portal** uniquement. Un seul axe, qui s'inverse :

| Disposition | Les entrées | Leurs enfants |
|---|---|---|
| `header` | un bandeau d'onglets en haut | un rail |
| `rail` | un rail | un bandeau d'onglets en haut |

Le rail se place du côté que vous choisissez, et ce côté a toujours un sens
puisque l'une des deux surfaces est toujours un rail.

| Réglage | Ce qu'il fait |
|---|---|
| **Header entries show** | **Icon & label**, **Icon** ou **Label**, pour toute la barre |
| **Logo in bar** | le logo de la [marque](/docs/customise/branding) en tête de la barre, activé par défaut ; son curseur règle le **Corner radius**, du carré au cercle. Grisé tant qu'aucun logo n'est posé |
| **App name in bar** | le nom de l'application défini dans la marque, à côté du logo, désactivé par défaut : le logo seul suffit à faire la marque |

## La cloche

Avec les [notifications](/docs/console/notifications) activées (Enterprise), la
barre porte une **cloche** à une place fixe, juste avant le sélecteur de
color-scheme : en bas du rail, au bout à droite de l'en-tête. Elle porte
l'**unique badge** des non lues de la personne, en direct, et ouvre ses
notifications dans un tiroir contre la barre. Ce n'est pas une entrée du
catalogue, qui ne tient que des applications. Sans la barre, le bouton de
compte porte le badge, et son entrée Notifications ouvre le même tiroir.

![L'écran Portal, avec la cloche de la barre qui porte le nombre de notifications non lues](img/console/portal-notifications.webp)

## Ce que la barre remplace

En mode **Portal**, elle prend la place du bouton utilisateur propre à chaque
route, sur toutes les routes d'interface **que le catalogue cite**. Le bouton ne disparaît pas : il
s'installe **dans** la barre, où il perd son sous-menu Applications, puisque ce
rôle revient désormais à la barre elle-même. La navigation et le menu du compte
occupent une seule surface, et non deux coins de l'écran.

Une route d'interface que le catalogue ne cite pas, ou dont l'entrée est
désactivée, ne porte pas la barre : elle reste servie, à qui son accès l'ouvre,
avec son propre bouton utilisateur si la route en a un, et rien du tout sinon.
C'est ainsi qu'une page faite pour tenir seule - un tableau sur un écran mural,
une borne - reste nue.

La barre n'est jamais affichée dans une iframe : une page incorporée ailleurs
n'est pas un endroit où naviguer.

L'entrée marquée comme courante est celle sur laquelle vous avez cliqué, tant que
les pages viennent de l'application qu'elle a ouverte : deux entrées peuvent
ouvrir la même application à deux endroits (son accueil, un de ses tableaux de
bord), et celle que vous avez choisie reste sélectionnée pendant que vous y
naviguez, rechargement compris. Une autre entrée cliquée, ou une autre
application atteinte, et c'est de nouveau l'adresse de la page qui décide.

## La page sous la barre

Une application derrière le portail n'a pas été écrite avec une barre au-dessus
d'elle. Par défaut, la barre lui **fait donc de la place** : la page est décalée
sous le bandeau et à côté du rail, éléments fixes compris - une barre d'outils
collée en haut de la fenêtre, un menu latéral, une boîte de dialogue restent dans
l'espace laissé à la page. L'application n'est pas modifiée et n'en sait rien.

Ce qui lit encore la fenêtre entière peut passer sous la barre : une hauteur de
`100vh`, une position calculée depuis la souris ou `getBoundingClientRect()`, la
largeur de la fenêtre. La plupart des applications n'en montrent rien ; celle qui
en montre quelque chose s'ajuste de son côté.

**Make room for the bar** se règle par module, dans le portail. Désactivé, la
barre se dessine par-dessus la page, et l'application fait la place elle-même à
partir de trois variables CSS que la barre pose sur la racine de la page :

| Variable | Ce qu'elle contient |
|---|---|
| `--meerkat-top` | la hauteur du bandeau |
| `--meerkat-left` | la largeur du rail, quand il est à gauche |
| `--meerkat-right` | la largeur du rail, quand il est à droite |

Une route absente du portail n'est jamais décalée : la barre s'y dessine
par-dessus la page, puisqu'aucune entrée ne dit où elle va.

Techniquement, c'est un simple élément personnalisé doté d'un shadow DOM, servi
comme le bouton utilisateur, qui prend le thème du plan de données et le mode
clair ou sombre du visiteur.

## Modifier le catalogue

En mode **Links**, la console montre la liste pour ce qu'elle est : des entrées
numérotées, les modules d'un conteneur en retrait sous lui, deux flèches pour
l'ordre, **Add an application** et **Add a container** - et à côté, le vrai bouton de compte,
menu ouvert, qui dessine la liste comme un visiteur la verra.

![L'écran Portal en mode Links : la liste numérotée à gauche, le menu du bouton de compte ouvert à droite](img/console/portal-links.webp)
 En mode **Portal**, elle montre une
maquette interactive de la barre pendant que vous la construisez : la
disposition se juge ainsi là où elle sera lue, plutôt que dans une liste de
champs.

## Ce qui n'est pas réalisé

- **L'arrivée sur la première application accessible.** Un visiteur qui ne peut
 pas ouvrir l'application sur laquelle il arrive n'est pas redirigé vers une
 application qu'il peut ouvrir.
- **Le glisser-déposer** : les flèches réordonnent, et **Move under** change une entrée de
 niveau.
- **Un agencement par tenant.** Ce serait la première surcharge visuelle
 par tenant du produit, alors que le thème et la marque sont aujourd'hui
 globaux.
