---
title: Les pages servies par la gateway
section: Authentification
order: 120
summary: Connexion, second facteur, changement de mot de passe, choix du tenant - les pages que Meerkat affiche lui-même, et jusqu'où vous pouvez les personnaliser.
---

# Les pages servies par la gateway

Tout ce qu'une personne doit voir avant d'atteindre votre application est servi par la
gateway elle-même : aucune bibliothèque dans votre application, aucune page à écrire,
aucun gabarit à déployer. Ces pages sont compilées dans le binaire, elles portent vos
couleurs et votre logo, et elles parlent vingt-deux langues.

Elles sont toutes servies avec `Cache-Control: no-store` : une page qui nomme une personne
ne doit jamais séjourner dans un cache partagé.

## Les pages

| Chemin | Ce que c'est |
|---|---|
| `/login` | la page de connexion : le formulaire d'identification, un bouton par fournisseur d'identité, le bouton passkey, et les liens pour s'inscrire ou récupérer un mot de passe quand ces fonctions sont ouvertes |
| `POST /logout` | met fin à cette session et revient à la page de connexion |
| `GET /logout` | la déconnexion vers laquelle le bouton d'une application envoie : depuis une page du site, elle met fin à la session aussitôt, comme le POST ; depuis ailleurs, elle demande d'abord, avec un bouton **Sign out** |
| `/totp` | la demande du second facteur, avec la case *faire confiance à ce navigateur* et le lien pour recevoir un code par e-mail quand ils sont disponibles |
| `/totp-enroll` | l'enrôlement imposé, quand un second facteur est exigé et que le compte n'en a pas |
| `/update-password` | le changement imposé : mot de passe temporaire ou expiré |
| `/forgot-password`, `/reset-password` | la récupération par e-mail, et la page où mène le lien |
| `/register`, `/confirm` | l'auto-inscription et la confirmation de l'adresse |
| `/confirm-email` | le lien qui confirme une nouvelle adresse, modifiée depuis le profil |
| `/select-tenant` | le choix du tenant dans lequel travaille cette session |
| `/select-group` | le choix du groupe, en mode groupe exclusif |
| `/account-pending` | la salle d'attente : un compte qui existe mais auquel rien n'a encore été accordé |
| `/refused` | la personne est connectée, mais refusée. La page nomme la règle qui a refusé et propose ce que cette session *peut* ouvrir |
| `/verify-identity` | *Confirmer que c'est bien vous* : une preuve fraîche demandée avant un acte qui ajoute un moyen d'entrer dans le compte, ou le second facteur demandé avant qu'une autorité soit rattachée à un compte existant. Voir [plus bas](#confirmer-que-cest-bien-vous) |
| `/profile/...` | les pages personnelles : identité, mot de passe, second facteur, passkeys, autorités, téléphones appairés (Enterprise), historique des connexions, sessions actives, jetons d'API |
| `/meerkat/notifications` | les notifications de la personne, de tous ses tenants. Enterprise : voir [Notifier vos utilisateurs](/docs/operations/notifications) |

Le bouton de déconnexion d'une application pointe vers `GET /logout` sur le plan de
données. Depuis une page servie par la gateway, il déconnecte aussitôt, et la personne
arrive sur la page de connexion :

```html
<a href="/logout">Se déconnecter</a>
```

La page d'indisponibilité n'a pas de chemin propre : pendant une maintenance, elle répond
`503` sur **tous** les chemins, donne un motif tiré d'une liste fermée et laisse à un
administrateur un moyen de passer.

La page de connexion de la console repose sur le même mécanisme, sur le port
d'administration, à une différence près : elle est toujours en anglais et toujours sombre.
La console est la porte de Meerkat lui-même, elle ne reprend pas les réglages de
l'intégrateur.

## Le profil

`/profile` est la page personnelle de chacun, la même côté applications et côté
console. Deux choses y dépassent la page elle-même.

**Le chemin du retour vers les applications.** Le profil propose un seul
contrôle pour retourner au travail, le premier de ceux-ci qui s'applique :

1. **Retour**, vers la page d'où vient la personne, tant qu'elle lui est encore
   ouverte dans le tenant où elle travaille ;
2. en mode Portal, un bouton au nom de l'application, qui mène au premier module
   qu'elle peut ouvrir ;
3. en mode Links, une liste d'une ligne du [catalogue](/docs/customise/portal),
   ses conteneurs en groupes ;
4. en mode None, une liste des routes UI qu'elle peut ouvrir.

Une liste d'un seul choix est un simple bouton à son nom, et une route sur un
autre hôte est proposée à son adresse complète. Quand rien ne lui est ouvert, un
bouton **Applications** mène à la page qui dit qu'aucune application n'est
encore ouverte à son compte.

**Le fuseau horaire.** Choisi une fois, il sert partout où la personne lit une
heure : les pages de la gateway, la console pour un administrateur, et les
applications qui le demandent.

- Sans choix, la première option, **Fuseau du navigateur**, chaque écran suit le
  navigateur. **UTC** est dans la liste comme n'importe quel fuseau, et à un clic
  avec le bouton à côté du champ.
- Toute date et toute heure s'écrivent d'une seule façon, en ISO sur une ligne :
  `2026-10-25T17:41`, suivi de `Z` en UTC, et `2026-10-25` pour un jour seul.
- Une application reçoit le fuseau que la personne a choisi. Sans choix, elle ne
  reçoit pas de `timezone` du tout, et prend celui du navigateur.

Un compte qui était en UTC seulement parce que personne n'avait choisi suit le
navigateur depuis que ce choix existe ; qui veut UTC le choisit de nouveau.

## Confirmer que c'est bien vous

Une session prouve que quelqu'un s'est connecté, il y a un certain temps, dans ce
navigateur. Elle ne prouve pas que la personne qui s'y trouve maintenant est celle qui
l'a fait. Deux actes du profil, qui ajoutent au compte un moyen d'entrer qui survivrait à
la session, demandent donc d'abord une preuve fraîche, sur `/verify-identity` :

- **rattacher une autorité** depuis la page des autorités du profil ;
- **confirmer l'appairage d'un téléphone** (Enterprise), au moment où le code affiché par
  le téléphone est confirmé.

La personne choisit la preuve parmi celles dont son compte dispose :

- un code de son application d'authentification, ou un code de secours ;
- l'une de ses passkeys ;
- un code à six chiffres envoyé à son adresse, quand un relais de messagerie est configuré ;
- son mot de passe, quand le compte en a un local ;
- une nouvelle connexion auprès d'une autorité déjà liée au compte.

Une preuve vaut dix minutes, pour cet acte seulement, et ne sert qu'une fois. Un compte
qui n'a aucun de ces moyens ne peut pas appairer de téléphone : la page le dit.

La même page demande le second facteur quand une connexion par une autorité est en train
d'être [rattachée à un compte existant](/docs/auth/overview#rattacher-une-autorit-un-compte-existant),
après que le code envoyé par e-mail a prouvé l'adresse.

## Les couleurs

**Application > Built-in pages > Theme.** Six couleurs sources, un niveau de contraste
et un color match génèrent toutes les couleurs des pages, en clair et en sombre. Voir
[Le thème](/docs/customise/theme).

## Clair et sombre

Le visiteur choisit avec un bouton à trois états présent sur la page - suivre le système,
clair, sombre. Ce choix est conservé pendant un an dans le cookie `MEERKAT_SCHEME` **et**
sur le compte : un navigateur qui n'a jamais vu cette personne applique donc son mode
d'affichage dès qu'elle s'est connectée. Pour retirer ce choix, décochez un mode dans
l'éditeur de thème : le mode restant est imposé et le bouton disparaît.

## Disposition et marque

**Application > Built-in pages > Layout** choisit l'une des cinq dispositions :
*centered* (la seule de l'édition Community), *split*, *drawer*, *banner* et *bare*.
**Branding** regroupe le nom, le logo, l'icône d'onglet et l'image de fond. Voir
[Les pages intégrées](/docs/customise/built-in-pages) et [La marque](/docs/customise/branding).

::: gallery compact
![Une page de connexion en disposition centered, en clair](img/login-examples/glimmo-centered-light.webp) *centered* : la carte au milieu de la page.
![Une page de connexion en disposition split, en clair](img/login-examples/halvern-split-light.webp) *split* : une image sur une moitié, sur toute la hauteur.
![Une page de connexion en disposition drawer, en clair](img/login-examples/velune-drawer-light.webp) *drawer* : un panneau contre un bord d'une image plein cadre.
![Une page de connexion en disposition banner, en clair](img/login-examples/basketa-banner-light.webp) *banner* : un bandeau à vos couleurs en haut.
![Une page de connexion en disposition bare, en sombre](img/login-examples/monoforge-bare-dark.webp) *bare* : les champs sur l'image, sans carte.
:::

## Les langues

Vingt-deux langues sont intégrées, l'anglais servant de référence. Les pages proposent une
langue quand une route dit la parler : les langues proposées sont **déduites**, jamais
déclarées. Pour en ajouter une, déclarez-la dans la section **Locales** d'une route ; pour
corriger une phrase ou ajouter une langue que le binaire ne contient pas, utilisez
**Application > Built-in pages > Locale**. Voir
[Les langues](/docs/customise/built-in-pages#les-langues).

Pour une requête donnée, la langue est choisie dans cet ordre :

1. le cookie `MEERKAT_LANG`, s'il désigne une langue que vous proposez ;
2. `Accept-Language`, comparé sur le code de langue ;
3. l'anglais si une route le parle, sinon la première langue proposée.

Le choix d'une personne est enregistré sur son compte et replacé dans le cookie à sa
connexion : sa langue la suit ainsi sur un nouveau navigateur. L'arabe et l'hébreu
s'affichent de droite à gauche.

## Ce que vous ne pouvez pas changer

**Votre propre HTML.** Les pages sont des gabarits inclus dans le binaire ; les points de
personnalisation sont le thème, la disposition, la marque et les catalogues de langues. Il
n'existe ni réglage pour remplacer un gabarit, ni fichier que la gateway lirait au
démarrage. Si vous avez besoin d'une page de connexion entièrement à vous, la réponse
honnête est qu'aujourd'hui Meerkat ne le permet pas encore.
