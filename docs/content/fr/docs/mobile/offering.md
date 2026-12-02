---
title: Proposer l'application
section: Meerkat Companion
order: 186
summary: Activer l'application Meerkat, les menus téléphone et tablette et leur aperçu, les notifications et l'approbation des connexions sur le téléphone, les téléphones appairés, et ce que fait à un téléphone l'acte d'un administrateur.
---

# Proposer l'application

Softwarity publie une seule application, **Meerkat**
(Meerkat Companion sur l'App Store et Google Play), que toute gateway Meerkat
remplit. Une personne l'appaire à son compte depuis son profil. L'application
ouvre alors les applications de la gateway dans sa propre vue web, sous son
propre en-tête et son menu, reçoit leurs notifications en natif, application
fermée, et peut approuver les connexions du compte. Ce qu'elle apporte, en
bref, est sur [L'application Meerkat](/docs/mobile/overview).

> [!NOTE] **Édition Enterprise.**
> L'écran Mobile et tout ce que l'application demande à la gateway viennent avec
> l'image Enterprise. Pas l'approbation des connexions sur un téléphone : elle est
> dans toutes les éditions et ne demande pas que l'application soit proposée ici
> (voir [Approuver les connexions](#approuver-les-connexions)).

Vous ne publiez rien, n'avez ni compte Apple ni compte Google et n'écrivez aucun
code mobile : vous choisissez, dans la console, les pages que l'application
propose.

Cette page est celle de l'administrateur. Ce qu'une personne fait de
l'application est sur [Utiliser l'application Meerkat](/docs/mobile/using) ; ce
qu'une application placée derrière la gateway doit savoir est sur
[Vos pages dans l'application](/docs/mobile/applications).

## Ce dont la gateway a besoin

- **L'édition Enterprise.** L'image communautaire montre l'écran verrouillé et
  répond `404` à tout ce que demande l'application.
- **HTTPS.** L'application ne s'appaire avec rien d'autre. Atteinte en HTTP
  simple, la page du profil le dit au lieu d'appairer.
- **Son propre nom d'hôte.** La gateway est servie à la racine de son hôte,
  `https://apps.example.com`, jamais sous un chemin comme
  `https://example.com/gateway/` : l'application reçoit le schéma et l'hôte, et
  rien d'autre.
  Une gateway sans nom public, sur un portable ou un hôte interne, peut quand
  même essayer les menus de l'application avec un téléphone : voir
  [Mode test](/docs/mobile/test-mode). L'approbation des connexions n'en a pas
  besoin.
- **Une sortie vers le relais de push**, pour les notifications et les demandes
  de connexion qui atteignent un téléphone application fermée : du HTTPS
  sortant vers `https://push.softwarity.io`, rien d'entrant. Il est fixe : seul
  le relais de Softwarity détient les clés qui atteignent l'application. Sans
  lui, l'application montre quand même les notifications et une demande de
  connexion en attente à son ouverture, puisqu'elle les lit sur la gateway.

## L'activer

**Application, Mobile** (`/application/mobile`). Deux formats, **Phone** et **Tablet**, choisis en haut
de l'écran. Chacun a son interrupteur et son menu :

- **Offer the app on phones** - activé, les téléphones peuvent s'appairer et
  reçoivent ce menu ; coupé, ils ne peuvent pas s'appairer.
- **A menu of its own on tablets** - activé, les tablettes reçoivent ce menu ;
  coupé, elles reçoivent celui du téléphone.

L'application est proposée dès que l'un des deux est activé. Les deux coupés,
le profil n'a plus de page Application mobile et l'application apprend que la
gateway ne la propose plus.

| Téléphone | Tablette | Un téléphone reçoit | Une tablette reçoit |
|---|---|---|---|
| activé | coupé | le menu du téléphone | le menu du téléphone |
| coupé | activé | rien : refusé au scan | le menu de la tablette |
| activé | activé | le menu du téléphone | le menu de la tablette |
| coupé | coupé | l'application est coupée | l'application est coupée |

Le format qu'un appareil a déclaré à son appairage décide s'il se voit encore
proposer l'application. Coupez le format téléphone, et les téléphones déjà
appairés disent que l'application n'est plus proposée sur téléphone ; leur
appairage reste, et revit quand le format revient.

L'écran est celui de root et de l'administrateur de l'application. Chaque
changement est enregistré aussitôt.

## Proposer l'application

::: steps
### Vérifier les prérequis

L'image Enterprise, HTTPS, la gateway à la racine de son propre nom d'hôte, et du
HTTPS sortant vers `https://push.softwarity.io` (voir
[Ce dont la gateway a besoin](#ce-dont-la-gateway-a-besoin)).

### Activer le format téléphone

Ouvrez **Application, Mobile** (`/application/mobile`), laissez le format **Phone**
choisi en haut, et activez **Offer the app on phones**.

### Ajouter les entrées du menu

Appuyez sur **Add an entry**. Dans le tiroir, choisissez l'**Application (route)**, une
**Page (path)** facultative comme `m/dashboard`, un **Label** et une **Icon**, puis
**Save**. Ajoutez autant d'entrées que le menu en demande et faites-les glisser dans
l'ordre voulu.

### Vérifier l'aperçu

À côté de la liste, le téléphone montre le menu tel que le voit une personne qui peut
ouvrir toutes les pages, avec le nom, le logo et les couleurs de votre application.

### Appairer votre propre téléphone

Installez l'application et appairez-la depuis votre profil, comme n'importe quelle
personne : voir [L'appairer](/docs/mobile/using#lappairer).

![La page Mobile app du profil une fois le téléphone passé sur le code : le QR code, le tenant nommé dessous, et les cases pour le code à six chiffres du téléphone](img/console/mobile-pair.webp)

### Envoyer un test

De retour sur **Application, Mobile**, appuyez sur **Test on my phones**. Un message en
bas de l'écran dit à combien de vos appareils le test a été envoyé et combien le relais
de push en a accepté, par exemple *Test sent to 2 devices, 2 accepted by the push
relay.*, et la notification s'affiche sur votre téléphone. Si vous n'avez aucun appareil
appairé avec les notifications autorisées, le test est refusé avec *you have no paired
device with notifications on: pair one from your profile (Mobile app), and allow
notifications on it*. Un appareil que le relais n'a pas accepté est nommé, avec la
réponse du relais.
:::

Pour les tablettes, choisissez **Tablet** en haut et activez **A menu of its own on
tablets** ; sinon, les tablettes reçoivent le menu du téléphone.

## Les menus

Une **entrée** est une page : une application (une route d'interface), une page
dans celle-ci (un chemin comme `m/dashboard` ; vide, la page de la route
elle-même), un libellé (vide, le nom de la route) et une icône. Faites glisser
les entrées pour les ordonner ; un clic en ouvre une dans le tiroir, avec son
interrupteur et **Remove**.

Ce que voit chacun se calcule d'après ses accès :

- une entrée dont la route n'est pas ouverte par ses rôles dans le tenant est
  écartée ;
- une entrée dont la route est **désactivée** reste, grisée et sans lien,
  jusqu'au retour de la route ;
- une entrée que vous coupez ici, ou dont la route a été supprimée, est écartée.
  La liste signale les deux.

**Notifications est toujours dans le menu**, sous les entrées, et ce n'est pas
une entrée à ajouter : une personne à qui aucune page n'est ouverte ici reçoit
quand même ses notifications, et l'application s'ouvre dessus.

![Application, Mobile au format Phone : quatre entrées, dont une sur une page dans Billing, la ligne Notifications toujours dans le menu, et à côté l'aperçu du menu de l'application en clair](img/console/mobile-phone.webp)

## L'aperçu

À côté de la liste, un téléphone (ou une tablette) montre le menu de
l'application tel que le voit quelqu'un qui peut ouvrir toutes les pages, avec
le nom, le logo et la couleur de l'application tirés de la
[marque](/docs/customise/branding) et du [thème](/docs/customise/theme), en
clair ou en sombre. Chacun ne voit que ses propres entrées.

![Le format Tablet : un menu à lui avec sept entrées, en aperçu sombre sur une tablette, le réglage clair ou sombre dans son en-tête](img/console/mobile-tablet.webp)

L'en-tête de l'aperçu montre les deux réglages que l'application propose quand
les applications du menu les proposent :

- **clair ou sombre**, quand l'une d'elles laisse basculer ses pages (sa route
  propose le sélecteur, voir [Clair et sombre](/docs/customise/color-scheme)) ;
- **la langue**, quand elles parlent au moins deux langues à elles toutes (le
  **Locales** de chaque route).

Sur le web, la barre de la gateway ou le bouton de compte porte ces réglages.
Dans l'application ils s'effacent, et l'en-tête de l'application les porte à
leur place. Le choix est gardé sur le compte, comme sur le web, et les pages le
suivent.

Le menu montre aussi **Valider les connexions** quand la gateway l'autorise
(voir [plus bas](#approuver-les-connexions)).

## Les notifications sur le téléphone

Les [notifications](/docs/console/notifications) atteignent le téléphone quand
elles sont publiées sur le canal mobile : `channels` à `["mobile"]` ou
`["web", "mobile"]`, et en option `mobile.detail`, le lien propre au téléphone
(voir [le message](/docs/operations/notifications#le-message)). Sans `channels`,
une notification est seulement web. Le constructeur de notifications d'un
tenant, dans la console, envoie sur les deux canaux dès que l'application est
proposée, et le dit sous le message.

- **Qui la reçoit sur le téléphone** : la même règle que sur le web, appliquée
  au lien du téléphone, puis seulement les comptes qui ont un appareil appairé
  dans ce tenant.
- **Scellée de bout en bout.** Chaque push est chiffré pour un appareil, avec
  une clé que seuls la gateway et cet appareil détiennent. Le relais, Apple et
  Google voient un "Nouvelle notification" neutre dans la langue du lecteur ;
  l'application ouvre le vrai titre et le vrai texte sur le téléphone. Un
  message qui ne vient pas de la gateway n'est pas montré comme tel.
- **Retirée ou remplacée**, une notification disparaît du téléphone.
- **Ouvrir**, sur le téléphone, ne mène qu'à une page du menu de l'application
  pour ce format (la page d'une entrée ou une page en dessous), ou à une adresse
  https hors de la gateway, ouverte dans le navigateur du téléphone. Une page du
  poste ne s'ouvre jamais dans l'application. Sans un tel lien, l'appui ouvre
  l'écran des notifications.
- **L'acquittement et les actions** se font depuis le téléphone. Une action
  pressée là est faite par la gateway, par sa route, au nom du lecteur : le
  service reçoit la requête qu'il recevrait depuis le web.

**Test on my phones**, sur l'écran Mobile, envoie une notification de test à
vos propres appareils appairés et dit ce que le relais a répondu pour chacun. Il
faut un appareil à vous, appairé avec les notifications autorisées (voir
[Envoyer un test](#envoyer-un-test) pour ce qu'affichent une réussite et un échec).

## Approuver les connexions

Un téléphone peut servir de second facteur : la page de connexion affiche deux
chiffres, l'application les demande, et la biométrie du téléphone signe la
réponse. C'est dans toutes les éditions, et cela ne demande pas que l'application
soit proposée ici. Vous l'autorisez sur **Application, Security**
(`/application/security`) avec l'interrupteur **Allow approving sign-ins on a
phone** ; chacun ajoute ensuite un téléphone depuis son profil, **Sécurité**, par
le relais de push de Softwarity, sans adresse de la gateway que le téléphone
aurait à joindre. Un téléphone déjà appairé ici peut approuver lui aussi : la
personne l'active dans le menu de l'application. Voir
[Second facteur](/docs/auth/mfa#approuver-sur-un-tlphone) pour les règles, et
ce que la désactiver fait aux comptes qui en dépendaient.

## Les téléphones appairés

Un appareil est appairé par sa personne, depuis son profil, jamais par un
administrateur. Vous les voyez et les retirez :

- **Application, Users** (`/application/users`), le tiroir d'un compte, **Paired phones** : tous les
  tenants (voir [Utilisateurs](/docs/console/users)) ;
- le tiroir d'un membre, **Paired phones** : ceux de ce tenant seulement, ce que
  voit un administrateur de tenant (voir [Membres](/docs/console/organisation)).

**Remove** oublie l'appareil et met fin à la session web que son application
avait ouverte. La personne l'appaire de nouveau si elle le veut toujours.

## Ce que l'acte d'un administrateur fait à un téléphone

| Acte | Le téléphone |
|---|---|
| **Remove**, dans le tiroir d'un compte ou d'un membre | oublié, la session de son application terminée ; l'application dit qu'il n'est plus appairé |
| Le compte **désactivé** ou **supprimé** | tous ses appareils oubliés : le réactiver veut dire appairer de nouveau |
| Le membre **retiré** d'un tenant | les appareils appairés dans ce tenant oubliés |
| Le tenant **supprimé** | tous les appareils appairés dans ce tenant oubliés |
| Un **mot de passe réinitialisé** par le lien envoyé par e-mail | tous les appareils du compte oubliés, avec ses demandes de connexion en attente |
| Le compte hors de ses dates de validité ou de ses horaires, son appartenance ou le tenant désactivé, ou le compte qui n'est plus reconnu par son autorité | refusé, avec une phrase que la personne lit dans l'application ; l'appairage reste et revit une fois autorisé |
| Le format téléphone coupé | refusé, comme ci-dessus ; l'appairage reste |

Un appareil oublié ne reçoit plus rien, et l'application dit à la personne de
le retirer de sa liste et d'appairer de nouveau.

La piste d'audit garde chaque appairage demandé, confirmé ou échoué, chaque
appareil retiré (et par qui), et chaque approbation activée ou désactivée.

## Un raccourci sur l'écran d'accueil

L'application est la même pour toutes les gateways et tous les tenants : ce qui
les distingue, c'est le raccourci qu'une personne peut ajouter. Son icône est le
logo de l'application avec un bandeau aux initiales du tenant et d'une couleur
que la personne choisit ; son libellé est le nom du tenant, qu'elle peut
changer. La gateway dessine l'icône.

Le chemin le plus court n'a pas besoin de raccourci : un appui long sur l'icône
Meerkat liste les applications de la personne.

- **Android** : l'application épingle le raccourci sur l'écran d'accueil.
- **iPhone et iPad** : le raccourci est un profil de configuration que Safari
  télécharge et que Réglages installe. Quand la gateway détient le certificat de
  son nom public (voir [Domains & TLS](/docs/console/tls)), le profil est signé
  avec, et Réglages le montre **Vérifié** ; sinon il s'installe non signé,
  montré **Non vérifié**. Un proxy placé devant qui détient le certificat à sa
  place le laisse non signé.
