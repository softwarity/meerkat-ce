---
title: Les pages intégrées
section: Personnalisation
order: 249
summary: Les pages que la gateway sert elle-même, leur disposition, et les langues dans lesquelles elles existent.
---

# Les pages intégrées

Ce sont les pages que Meerkat sert lui-même, devant vos applications. Il s'agit de simple
HTML produit par le serveur - pas de framework, pas de bundle, rien qui vienne d'un CDN - et
elles lisent les jetons du thème : elles suivent donc votre palette sans recompilation.

| Page | Où elle apparaît |
|---|---|
| `/login` | le formulaire de connexion et les boutons des autorités externes |
| `/totp` et `/totp-enroll` | la vérification et l'enregistrement d'un second facteur |
| `/update-password` | un mot de passe que la gateway vous impose de changer |
| `/forgot-password`, `/reset-password` | la réinitialisation du mot de passe |
| `/register`, `/confirm`, `/account-pending` | l'auto-inscription et sa confirmation |
| `/select-tenant`, `/select-group` | le choix du tenant ou du groupe au nom duquel agir |
| `/refused` | la raison pour laquelle un appelant ne passe pas |
| `/profile` et ses sous-pages | les pages du compte lui-même : mot de passe, second facteur, passkeys, autorités, historique, jetons |
| la page d'indisponibilité | une route dont le service est arrêté, ou l'interrupteur global |
| la page introuvable | un navigateur qui demande une page qu'aucune route ne sert : elle nomme le chemin, avec la barre du portail en mode portail, les applications du visiteur sinon (statut 404) |
| `/meerkat/notifications` | les notifications de la personne, les plus récentes d'abord (Enterprise) : voir [Notifications](/docs/operations/notifications) |

## La page introuvable

Un navigateur qui demande une page qu'aucune route ne sert, ou le chemin d'une
route désactivée, reçoit cette page au lieu d'une simple ligne de texte, avec
toujours le statut 404. Elle nomme le chemin demandé et dit où aller ensuite.
Sa forme suit l'installation, pas un réglage qui lui serait propre :

- **Derrière le portail**, elle se tient là où se tiendrait une application,
  sous la barre que ce visiteur voit sur chaque application, et renvoie au menu
  de cette barre. Quand la barre n'a rien à proposer à ce visiteur, la page
  prend l'autre forme.
- **Sans portail**, elle reprend la disposition et la marque des pages de
  connexion, et liste les applications ouvertes au visiteur, avec son profil
  s'il est connecté et **Se connecter** s'il ne l'est pas.

Quand le visiteur a suivi un lien mort depuis une page de ce site, un lien le
ramène à cette page.

![La page introuvable derrière le portail : la barre du visiteur en haut, et dessous le chemin demandé, avec la suite par le menu de la barre](img/console/not-found-portal.webp)

![La page introuvable sans portail, pour un visiteur qui ne s'est pas connecté : la marque, le chemin demandé, les deux applications ouvertes à tous, et le bouton de connexion](img/console/not-found.webp)

Seul un navigateur qui demande une page la reçoit (un `GET` ou un `HEAD` qui
accepte `text/html`) : un client d'API, un script qui charge une ressource ou
un formulaire envoyé reçoit le `404 page not found` brut. Une route
attrape-tout (`/**`) répond avant elle : la page ne répond qu'à ce qu'aucune
route ne sert. L'aperçu de l'éditeur de thème la montre sous le nom
**Not found**, si bien qu'une palette ou une disposition se juge aussi sur
elle.

## Un écran, quatre onglets, un aperçu

Tout ce que voit le visiteur se règle dans **Application, Built-in pages** : quatre onglets à
gauche, un aperçu à droite qui ne bouge jamais, avec le carrousel des thèmes entre ses deux
volets dans chaque onglet. Essayer une couleur tout en jugeant une disposition est la façon
normale de travailler.

| Onglet | Route | Ce qu'il règle |
|---|---|---|
| **Theme** | `/application/built-in-pages/theme` | la palette, les polices et les **Schemes offered** : voir [Le thème](/docs/customise/theme) |
| **Layout** | `/application/built-in-pages/layout` | la disposition, le côté, la taille du logo : voir [plus bas](#la-disposition) |
| **Branding** | `/application/built-in-pages/branding` | le nom, le logo, le fond, le contact : voir [La marque](/docs/customise/branding) |
| **Locale** | `/application/built-in-pages/locale` | chaque texte de chaque page, langue par langue : voir [Les langues](#les-langues) |

Les onglets sont de vraies URL : un marque-page posé sur la galerie des dispositions ramène
à la galerie des dispositions.

## La disposition

Un catalogue fermé de dispositions, chacune étant un bloc de CSS livré avec le produit. On en
choisit une sous **Arrangement** dans l'onglet **Layout** ; elle s'applique aussitôt.

![L'onglet Layout : la galerie des dispositions, la taille du logo et le côté, à côté de l'aperçu](img/console/built-in-pages-layout.webp)

| Disposition | Ce que cela donne |
|---|---|
| `centered` | la marque en haut, la carte au milieu, le fond derrière l'ensemble. C'est la valeur par défaut |
| `split` | l'image occupe une moitié de l'écran sur toute la hauteur et porte la marque, le formulaire occupe l'autre |
| `drawer` | l'image reste entière et un panneau opaque, plaqué contre un bord, porte la marque et le formulaire |
| `banner` | la marque dans un bandeau en haut de l'écran, la carte en dessous |
| `bare` | aucune carte : les champs reposent directement sur le fond |

Chacune, portée par une marque inventée : [six marques, les mêmes pages](/docs/customise/overview).

`split` et `drawer` sont faites de deux moitiés et demandent donc un **côté** : gauche ou
droite. Les autres l'ignorent, et le champ est vidé plutôt que conservé sans servir à rien.

> [!NOTE] **Édition Enterprise.**
> Changer la disposition fait partie de la marque blanche, le même achat que le retrait de la
> mention : il s'agit de donner à ces pages l'apparence de votre produit plutôt que du nôtre.

- Seul le **changement** est soumis à l'édition : enregistrer un autre réglage sur une gateway
  Community n'est jamais refusé à cause de la disposition en place.
- Une disposition en place **continue d'être servie** si la licence arrive à échéance.
- Revenir à `centered` est **toujours** permis.

## Clair, sombre, ou le choix du visiteur

L'intégrateur décide en premier, avec les cases **Schemes offered** sous le nom du thème, dans
l'onglet **Theme** : décochez **Dark** ou **Light**.

| Réglage | Ce que font les pages |
|---|---|
| les deux cochées : le visiteur décide | elles suivent d'abord son système, puis un bouton de bascule dont le choix est retenu |
| **Light** seule | clair uniquement, et le bouton de bascule disparaît |
| **Dark** seule | sombre uniquement, et le bouton de bascule disparaît |

Imposer un mode n'a rien d'un caprice. Ces pages sont placées **devant** une application qui
ne connaît peut-être qu'une seule apparence : une page de connexion qui suit le système en
mode sombre du visiteur, puis passe la main à un portail qui n'existe qu'en clair, donne
l'impression de deux produits différents - et vous ne pouvez pas le corriger de votre côté.

Quand le visiteur choisit, son choix est conservé un an dans un cookie **et** sur son compte.
Il est donc rétabli sur un navigateur qui ne l'a jamais vu - exactement comme sa langue. Voir
[clair et sombre](/docs/customise/color-scheme) pour ce qu'en fait une application placée
derrière la gateway.

## Les langues

![L'onglet Locale : les textes de la page de connexion en anglais, chacun modifiable, à côté de l'aperçu](img/console/built-in-pages-locale.webp)

Vingt-deux catalogues sont embarqués dans le binaire, à raison d'un fichier JSON par langue :
arabe, allemand, anglais, espagnol, français, hébreu, hindi, indonésien, italien, japonais,
coréen, néerlandais, polonais, portugais, roumain, russe, suédois, thaï, turc, ukrainien, vietnamien et chinois
simplifié.

L'anglais sert de référence : chaque autre catalogue lui est comparé au démarrage, et une clé
absente d'un catalogue est remplacée par son texte anglais plutôt que par un blanc. Les
messages d'erreur du serveur sont traduits de la même manière.

La langue vient du choix du visiteur - un cookie et son compte - et, à défaut, de ce que
demande son navigateur. Les langues *proposées* sont la réunion de celles dans lesquelles les
routes d'interface déclarent être écrites (**Infra, Routes**, une route, section **Locales**) :
il n'y a pas de réserve à élargir, chaque route apporte les siennes.

### Modifier un texte

1. Ouvrez **Application, Built-in pages**, onglet **Locale**.
2. Au-dessus de l'aperçu, choisissez la page dont vous voulez changer un texte, par exemple la
   page de connexion.
3. Dans le sélecteur de langue de l'aperçu, choisissez la langue avec ses flèches.
4. L'onglet liste chaque texte de cette page dans cette langue, chacun sous sa clé, avec sa
   valeur par défaut en dessous. Modifiez celui que vous voulez : l'aperçu suit.
5. Cliquez sur **Save**. La flèche circulaire à côté d'un texte, **Restore the default text**,
   le remet en place.

### Ajouter une langue

1. Dans l'onglet **Locale**, cliquez sur **Add a language** (le plus à côté du sélecteur de
   langue).
2. Saisissez son **BCP 47 language tag**, par exemple `ca` ou `pt-BR`.
3. Dans **Start from**, choisissez une langue à copier, ou **Empty (pages show English)**.
4. Traduisez les textes page par page, comme ci-dessus, et cliquez sur **Save**. Le compteur
   **missing** dit combien de textes s'affichent encore en anglais.
5. Proposez-la : ouvrez **Infra, Routes**, chaque route d'interface écrite dans cette langue,
   section **Locales**, **Add a locale**, et enregistrez la route avec **Save**.

### Déplacer des traductions

Le menu **More** de l'onglet Locale porte le reste :

| Entrée | Ce qu'elle fait |
|---|---|
| **Export this screen** | un fichier avec les textes de la page affichée, dans cette langue |
| **Export the whole language** | un fichier avec tous les textes de cette langue |
| **Import a file** | relit un tel fichier (JSON) et l'enregistre, après une confirmation qui dit combien de textes il porte |
| **Reset this language** | une langue livrée : rétablit tous les textes par défaut |
| **Delete this language** | une langue ajoutée ici : la supprime |

> [!WARNING]
> La console, elle, n'existe **qu'en anglais**, et c'est une décision, pas une lacune : c'est
> un outil d'exploitant. Les pages décrites ci-dessus sont celles que voient vos
> utilisateurs, et celles-là sont traduites.

## Ce qui manque

- **Votre propre HTML.** La disposition se choisit dans un catalogue ; remplacer le balisage
 d'une page par votre propre modèle n'est pas possible.
