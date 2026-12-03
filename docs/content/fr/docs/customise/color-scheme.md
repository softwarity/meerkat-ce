---
title: Clair et sombre
section: Personnalisation
order: 255
summary: Comment dire à la gateway ce que votre application sait faire d'un mode de couleur, et comment composer avec une application qui garde le sien.
---

# Clair et sombre

Un visiteur choisit une fois le clair ou le sombre, dans le bouton utilisateur ou dans la barre
du portail, et s'attend à ce que tout suive : les pages de Meerkat **et** l'application qui est
derrière. Les pages, c'est à nous de les peindre. L'application est la vôtre, et il n'y en a pas
deux qui lisent un mode de la même façon - c'est pourquoi la route dit **si** Meerkat la
pilote, et **comment**, au lieu de laisser deviner.

Cette page s'adresse à la personne qui intègre une application. Pour les pages que Meerkat
sert lui-même, voir [les pages intégrées](/docs/customise/built-in-pages).

## Où est conservé le choix

Le choix du visiteur est un cookie, `MEERKAT_SCHEME`, qui vaut `light`, `dark` ou `auto`, gardé
un an et en `SameSite=Lax`. Il est aussi enregistré sur son compte, et donc rétabli sur un
navigateur qui ne l'a jamais vu.

`auto` veut dire "suivre le système", et c'est la valeur par défaut : rien n'est imposé tant que
personne n'a choisi.

## Où cela se règle

Dans l'éditeur de routes (**Infra, Routes**, ouvrez une route dont la case **UI** est cochée),
la section **Color scheme** commence par une question, **Light and dark** :

| Réponse | Ce qui se passe | Ce que vous réglez ensuite |
|---|---|---|
| **driven by Meerkat** | le choix du visiteur est appliqué à la page, et la bascule est proposée | le **Mechanism**, sa balise et ses valeurs, **This application has a system mode**, et **Override localStorage** |
| **left to the application** | la page n'est pas touchée, et aucune bascule n'est proposée | ce que portent le bouton utilisateur et la barre du portail : **the visitor's system**, **light** ou **dark** |

La bascule d'une route pilotée est dans la barre du portail quand le
[portail](/docs/customise/portal) est actif, sinon dans le bouton utilisateur. Aucun réglage ne
la cache : une page qui suit un choix doit laisser le visiteur le faire là.

![La section Color scheme d'une route : Light and dark piloté par Meerkat, le mécanisme class sur html, une valeur claire et une valeur sombre, This application has a system mode, et la surcharge du localStorage](img/console/route-editor-color-scheme.webp)

## Ce que la gateway fait sur une page pilotée

Sur chaque route UI, la gateway injecte un petit agent, `/meerkat/page.js`. Sur une route qui
pilote son application, quand un mode est choisi, il pose sur `<html>` :

- la propriété CSS `color-scheme`, pour que les contrôles de formulaire, les barres de
 défilement et le fond par défaut suivent ;
- `data-meerkat-scheme="light"` ou `"dark"`, pour une application qui préfère lire un attribut
 plutôt qu'un style calculé.

Sur `auto`, les deux sont retirés, et le navigateur suit de nouveau le système.

Cela suffit pour une application dont le CSS s'écrit avec `prefers-color-scheme` ou
`light-dark()`. Tout ce qui suit concerne les applications qui basculent autrement.

## Choisir le mécanisme

La liste **Mechanism**, telle que la console l'affiche, avec la valeur enregistrée sur la route :

| Mechanism | Enregistré comme | Ce qu'écrit la gateway | Balisage typique |
|---|---|---|---|
| **color-scheme only** | vide | la propriété CSS `color-scheme` seulement | votre CSS lit `prefers-color-scheme` ou `light-dark()` |
| **set attribute** | `attribute` | **un** attribut, nommé par vous, toujours écrit, avec la valeur claire ou la valeur sombre | `<html data-theme="dark">` |
| **add attribute** | `add-attribute` | les deux valeurs **sont** des noms d'attributs, ajoutés nus et retirés comme des classes | `<body dark-theme>` |
| **class** | `class` | les deux valeurs sont des noms de classes, les deux retirées et celle du moment ajoutée | `<body class="dark">` |
| **script** | `script` | rien par elle-même : elle appelle une fonction que vous écrivez | tout le reste |

Les champs qui suivent ce choix :

- **Tag name**, `html` sauf indication contraire. Une application qui lit son thème sur `<body>`
 ne l'a jamais vu sur `<html>`, et c'est de loin la raison la plus fréquente d'une bascule qui
 semble ne rien faire.
- **Attribute**, pour **set attribute** seulement : son nom, `data-theme` par exemple.
- **Light value** et **Dark value.** Pour **set attribute**, ce sont les deux valeurs de
 l'attribut ; pour **add attribute** et **class**, ce sont les noms eux-mêmes.

C'est pourquoi une **valeur vide a un sens** dans ces deux derniers cas : rien sur la balise dans
cet état. C'est la forme la plus répandue qui soit - rien en clair, `dark` en sombre :

| Mechanism | Light value | Dark value | Résultat |
|---|---|---|---|
| **class** | *(vide)* | `dark` | `<body>` en clair, `<body class="dark">` en sombre |
| **add attribute** | *(vide)* | `dark-theme` | `<body>` en clair, `<body dark-theme>` en sombre |
| **set attribute** sur `data-theme` | `light` | `dark` | toujours écrit, l'un ou l'autre |

**Quand l'agent s'exécute.** L'agent est un script différé injecté au début de `<body>`. Il
s'exécute une fois le document analysé, avant les scripts différés et les modules de
l'application, mais après tout script bloquant que l'application place dans son `<head>`. Une
classe n'est jamais écrite sur `<html>` à la place d'une balise qui n'existe pas : une classe
laissée sur le mauvais élément est un thème que rien ne retire.

### This application has a system mode

Cochée par défaut. Décochez-la pour une application qui connaît le clair et le sombre, et rien
d'autre : le "suivre mon système" du visiteur est alors traduit en clair ou en sombre avant de
lui parvenir, et la bascule propose deux choix au lieu de trois.

### Le mécanisme script

Pour une application qui bascule autrement - en échangeant deux feuilles de style, en émettant un
événement, en appelant une fonction exportée par son bundle - choisissez **script**, puis **Add a
script**. Vous écrivez le **corps** d'une fonction qui reçoit `colorScheme` : `"light"`, `"dark"`
ou, quand l'application a un mode système, `"auto"`. Elle est appelée au chargement de la page et
à chaque changement.

```js
// colorScheme vaut "light", "dark" ou "auto"
const dark = colorScheme === 'dark' ||
  (colorScheme === 'auto' && matchMedia('(prefers-color-scheme: dark)').matches);
document.querySelector('#theme-dark').disabled = !dark;
document.querySelector('#theme-light').disabled = dark;
```

Le corps est servi comme un fichier à part, de même origine, `/meerkat/scheme.js`, si bien que la
Content-Security-Policy d'une application (`script-src 'self'`) le laisse s'exécuter. Il est
limité à 4000 caractères : quelques lignes qui vont chercher l'application, pas un bundle.

## Laissé à l'application

Choisissez **left to the application** pour deux sortes d'applications, qui reviennent au même
pour Meerkat :

- celle qui **gère son apparence elle-même**, avec sa propre bascule, que Meerkat ne peut pas ou
 ne doit pas piloter ;
- celle qui n'a **qu'une apparence**, toujours claire ou toujours sombre.

L'agent laisse alors le document tranquille et aucune bascule n'est proposée sur cette route.
**Button and portal bar wear** dit l'apparence du chrome de Meerkat au-dessus de cette page :

- **the visitor's system**, par défaut : le chrome suit le clair ou le sombre du système ;
- **light** ou **dark** : le chrome porte cette apparence, pour aller avec une page toujours sombre
 au lieu d'y flotter en clair. Le `color-scheme` du document prend la même valeur, dont la barre
 du portail hérite.

> [!NOTE]
> Avant la 1.31, ce réglage était partagé entre un **Mechanism** à **always light** ou **always
> dark** et, dans la section **User button**, **Offer the color-scheme switch** et **The button
> wears**. Une route enregistrée sous cette forme, et une configuration exportée ainsi, restent
> lues : une route qui pilotait son application le reste et propose désormais la bascule, et une
> route qui ne la pilotait pas garde l'apparence que portait son bouton.

## Les applications qui gardent leur propre thème

Voici le cas qui pose problème, et la raison d'être de cette page.

Une application qui mémorise son propre clair ou sombre dans `localStorage` **le rétablit au
chargement**, par-dessus ce que la gateway vient d'appliquer. Le choix du visiteur tient jusqu'à
ce que le script de l'application s'exécute, puis revient en arrière. Le même portail paraît alors
juste dans un navigateur et faux dans un autre, et la seule différence est ce que ce navigateur
avait en mémoire.

Lutter contre cela sur le document ne marche pas. La façon de travailler **avec** l'application
est de parler son propre stockage, sous **Override localStorage** dans la section
**Color scheme** :

| Champ | Ce que c'est |
|---|---|
| Override the application's stored theme | l'interrupteur. Sans lui, la gateway ne touche jamais au stockage de l'application |
| Key | la clé `localStorage` sous laquelle l'application garde son choix : `theme`, `color-mode`, `vuetify:theme`... |
| System | le nom que porte là-bas "suivre le système". **Vide, il supprime l'entrée** à la place. Masqué quand l'application n'a pas de mode système |
| Dark | ce qu'il faut écrire pour le sombre. `dark` par défaut |
| Light | ce qu'il faut écrire pour le clair. `light` par défaut |

Les valeurs sont le **vocabulaire propre** de l'application - `dark`, `night`, `1` - et la
gateway ne les devine pas : deviner, ce serait écrire un dialecte que nous ne parlons pas.

Une valeur System vide est un choix à part entière : sans rien en mémoire, l'application revient
à son propre défaut, qui pour la plupart d'entre elles *est* le système.

L'écriture est un script en ligne placé au début de `<body>`, juste avant l'agent, et ne
s'exécute qu'une fois que le visiteur a choisi. Elle passe avant les scripts de démarrage
différés et les modules de l'application, si bien que la valeur est déjà en place quand
l'application la lit pour la première fois - et l'habillage hérite alors simplement du document.
Une application qui lit son stockage depuis un script bloquant de son `<head>` l'a lu avant.

> [!TIP]
> `ng-m3-theme`, de l'écosystème Softwarity, est le cas qui nous l'a appris : son service garde
> `system`, `light` ou `dark` sous une clé et, en mode `system`, il **efface** le `color-scheme`
> du document à chaque passage. Tout ce que la gateway posait était effacé un instant plus tard.
> Écrire plutôt le choix dans cette clé laisse l'application l'appliquer comme elle sait déjà le
> faire, avant son premier affichage - ici, la valeur System est donc `system`, et non vide.

## Deux exemples complets

### Une application Angular Material avec une classe sur body

Les styles de l'application basculent sur `<body class="dark-theme">`, et rien en clair.

| Champ | Valeur |
|---|---|
| Light and dark | **driven by Meerkat** |
| Mechanism | **class** |
| Tag name | `body` |
| Light value | *(vide)* |
| Dark value | `dark-theme` |

Le visiteur choisit le sombre, et la page devient :

```html
<html style="color-scheme: dark" data-meerkat-scheme="dark">
  <body class="mat-typography dark-theme">
```

### Une application Vuetify qui garde son thème dans localStorage

L'application range `light` ou `dark` sous la clé `vuetify:theme`, et la lit au démarrage.

| Champ | Valeur |
|---|---|
| Light and dark | **driven by Meerkat** |
| Mechanism | **color-scheme only** |
| This application has a system mode | décochée |
| Override the application's stored theme | cochée |
| Key | `vuetify:theme` |
| Dark | `dark` |
| Light | `light` |

Le visiteur choisit le sombre : avant que l'application démarre, la gateway a écrit
`localStorage['vuetify:theme'] = 'dark'`, et l'application s'habille en sombre comme elle l'a
toujours fait. Vérifiez-le dans les DevTools du navigateur, **Application**, **Local Storage**.

## Déboguer

Ce que la route a déclaré voyage sur la balise de script de l'agent lui-même : un coup d'oeil au
HTML servi dit ce que la gateway pense qu'on lui a demandé.

1. Ouvrez l'application à travers la gateway.
2. Affichez la source de la page (View source), ou les DevTools du navigateur, **Elements**.
3. Cherchez `/meerkat/page.js`, près du début de `<body>`.

```html
<script defer src="/meerkat/page.js?v=..."
 data-scheme="select"
 data-scheme-mechanism="attribute"
 data-scheme-tag="html"
 data-scheme-light="light"
 data-scheme-dark="dark"
 data-scheme-attribute="data-theme"
 data-scheme-storage="theme"
 data-scheme-storage-light="light"
 data-scheme-storage-dark="dark"
 data-scheme-storage-auto="system"></script>
```

`data-scheme="select"` dit que la route pilote son application et propose la bascule,
`data-scheme-no-auto="1"` que l'application n'a pas de mode système, et `data-scheme-wear`
l'apparence qu'une route **left to the application** donne au chrome, quand c'est clair ou
sombre. Avec **script**, la balise porte
`data-scheme-mechanism="script"` et est précédée de `<script defer src="/meerkat/scheme.js?...">`.

Si un champ que vous avez rempli en est absent, la route ne l'a pas enregistré. S'il est présent et
que rien ne se passe, la réponse tient le plus souvent au nom de la balise.
