---
title: Utiliser l'application Meerkat
section: Meerkat Companion
order: 187
summary: Installer l'application, l'appairer depuis votre profil, ouvrir vos applications et lire vos notifications sur le téléphone, approuver vos connexions, et que faire d'un téléphone perdu.
---

# Utiliser l'application Meerkat

L'application Meerkat met les applications d'une
gateway sur votre téléphone ou votre tablette : les pages que vos accès
ouvrent, leurs notifications, et l'approbation de vos connexions. Cette page est
pour la personne qui l'utilise ; le côté administrateur est sur
[Proposer l'application](/docs/mobile/offering).

> [!NOTE] **Édition Enterprise.**
> L'application s'appaire à une gateway qui tourne avec l'image Enterprise.
> L'approbation de vos connexions fait exception : elle fonctionne avec toutes les
> éditions, Community comprise (voir [Approuver vos connexions](#approuver-vos-connexions)).

L'application est proposée quand votre administrateur l'a activée. Vous trouvez
alors un lien **Application mobile** dans votre profil, qu'ouvre le menu du
compte.

## L'installer

Cherchez **Meerkat Companion** sur l'App Store ou Google Play, ou suivez les
boutons des stores sur la page Application mobile du profil. L'application est
la même pour toutes les gateways : elle n'affiche rien avant un appairage.

## L'appairer

Sur un ordinateur, connecté à la gateway :

1. Ouvrez votre **profil** depuis le menu du compte, puis **Application
   mobile**.
2. **Confirmez que c'est vous.** Appairer un appareil ajoute un moyen d'entrer
   dans votre compte : la page demande d'abord une preuve fraîche, un code de
   votre application d'authentification, une passkey, un code envoyé par
   e-mail, votre mot de passe, ou une nouvelle connexion auprès d'une autorité
   déjà liée à votre compte (voir
   [Confirmer que c'est bien vous](/docs/auth/flow-pages#confirmer-que-cest-bien-vous)).
   Un compte qui n'a aucun de ces moyens ne peut pas appairer d'appareil : la
   page le dit. Juste après une connexion avec votre second facteur (dans les
   cinq dernières minutes), cette connexion tient lieu de preuve : la page
   affiche le QR code aussitôt.
3. **Scannez le QR code** que la page affiche alors, avec l'application
   (**Scanner**) ou avec l'appareil photo du téléphone, qui ouvre l'application,
   ou propose les stores quand elle n'est pas installée. Le code vaut deux
   minutes et se renouvelle seul.
4. Le téléphone affiche **un code à six chiffres**. Saisissez-le sur la page du
   profil : les cases apparaissent dès que le téléphone a scanné. Cinq codes
   faux annulent l'appairage, et un nouveau QR code recommence.

![La page Mobile app du profil après Confirm it is you, une fois le téléphone passé sur le code : le QR code avec le tenant de l'appairage, Acme Logistics, le téléphone en attente dans Your devices, et les six cases pour son code](img/console/mobile-pair.webp)

Le téléphone montre l'application, le tenant et la gateway auxquels il est
appairé. Il propose ensuite d'autoriser les notifications : refusez, et
l'appairage fonctionne sans elles ; vous pourrez les autoriser plus tard dans
les réglages du téléphone.

Une preuve ne sert qu'une fois : appairer un deuxième appareil en demande une
nouvelle.

Un appairage se fait **dans un tenant** : celui de votre session web, que la
page nomme sous le QR code quand il y en a plusieurs. Pour appairer le même
téléphone avec un autre tenant, passez votre session dans celui-ci et affichez
de nouveau le QR code. Une session dans aucun tenant n'a pas de page
Application mobile.

## Ouvrir sur mon téléphone

Une page ouverte dans le navigateur s'ouvre sur votre téléphone en un scan : l'icône
de téléphone dans la barre du portail, à côté de la cloche, ou **Ouvrir sur mon
téléphone** dans le bouton du compte quand il n'y a pas de barre du portail. Elle mène
à la page **Application mobile** de votre profil, cette page nommée. Son QR code
appaire le téléphone dans le tenant de votre session et ouvre la page dans
l'application ; sur un téléphone déjà appairé avec cette gateway, il ouvre la page
tout de suite.

Contrairement à l'approbation de vos connexions, cela demande que le téléphone joigne
la gateway : son nom public, le réseau de l'entreprise ou un VPN.

## Plusieurs comptes et tenants sur un téléphone

Un téléphone garde autant d'appairages que vous en faites : plusieurs tenants,
plusieurs gateways, même plusieurs comptes. La liste de l'application (l'icône
Meerkat) montre chacun avec son application, son tenant et son compte, et sa
gateway ; ses notifications non lues sont comptées sur sa ligne. Un appui
l'ouvre.

Un appui long sur l'icône Meerkat liste aussi vos applications, pour en ouvrir
une tout de suite.

::: gallery compact
![La liste des appairages de l'application : chaque ligne montre son application, son tenant et son compte, et sa gateway](img/companion/iphone-1-list.webp) La liste des appairages : une ligne par application, tenant et gateway, avec son compteur de non lues.
:::

Vous pouvez aussi en mettre une sur l'écran d'accueil avec sa propre icône : le
logo de l'application, avec un bandeau aux initiales du tenant et de la couleur
que vous choisissez. Sur Android, l'application pose le raccourci elle-même. Sur
iPhone et iPad :

1. Dans la liste, faites glisser l'appairage (ou appuyez longuement dessus), puis **Ajouter à l'écran d'accueil**. Safari s'ouvre et télécharge un profil.
2. Autorisez le téléchargement dans Safari.
3. Ouvrez **Réglages** : **Profil téléchargé** est tout en haut. Touchez-le.
4. Touchez **Installer**.
5. Saisissez le code du téléphone. L'icône apparaît sur l'écran d'accueil.

## L'application

Un appairage s'ouvre sur la première page de son menu, sous l'en-tête de
l'application : le nom de l'application, puis le tenant et votre compte.

- **Le menu** (en haut à gauche) liste les pages que vos accès ouvrent, dans
  l'ordre choisi par votre administrateur. Une entrée grisée est une
  application désactivée pour le moment. En dessous, **Notifications** avec son
  compteur de non lues, **Valider les connexions** quand la gateway l'autorise,
  et **Mes applications**, retour à la liste des appairages.
- **Clair ou sombre** : une icône dans l'en-tête, quand les applications du menu
  savent basculer. Chaque appui passe au choix suivant : automatique (celui du
  téléphone), clair, sombre.
- **La langue** : un globe dans l'en-tête, quand elles parlent au moins deux
  langues. La langue du téléphone, ou l'une des leurs.

Les deux choix sont gardés sur votre compte, comme sur le web : le navigateur
les suit à votre prochaine connexion.

Un lien vers un autre site s'ouvre dans le navigateur du téléphone, jamais dans
l'application.

::: gallery compact
![La page d'une application dans l'application Meerkat, connectée, sous l'en-tête de l'application](img/companion/iphone-2-dashboard.webp) Une page de votre application, sous l'en-tête de l'application Meerkat.
![Le menu de l'application : les pages que vos accès ouvrent, puis Notifications et Mes applications](img/companion/iphone-3-menu.webp) Le menu : vos pages, puis Notifications, Valider les connexions et Mes applications.
:::

## Les notifications

Autorisées sur le téléphone, les notifications arrivent application fermée :
l'application, le tenant, le titre et le texte. Un appui ouvre la page vers
laquelle elle mène, quand cette page est dans le menu de l'application ; sinon
l'écran des notifications. L'acquittement, et les actions qu'offre une
notification, y sont aussi (appui long sur iPhone).

**Chaque appairage a son écran de notifications**, depuis **Notifications**
dans son menu : vos notifications dans ce tenant, les plus récentes d'abord,
sous le même en-tête, la page où vous étiez gardée dessous. **Reçues** et
**Fermées** les séparent.

- un appui sur l'une la marque lue ;
- **Ouvrir** mène où elle mène, quand l'application peut montrer cette page, ou
  au navigateur du téléphone pour une adresse hors de la gateway ;
- **Acquitter**, quand elle le demande ;
- ses actions, deux au plus, chacune avec son résultat : envoi, fait, refusée
  par le service ;
- **Fermer** la range sous **Fermées**, où **Rouvrir** la rend ;
- les plus anciennes se chargent au bout de la liste.

Le compteur de non lues est sur l'icône Meerkat (tous les appairages ensemble),
sur chaque appairage de la liste, et sur **Notifications** dans le menu.

::: gallery compact
![Une notification native sur l'écran verrouillé, nommée par son application et son tenant](img/companion/iphone-4-notification.webp) Une notification application fermée : son application, son tenant, le titre et le texte.
:::

## Approuver vos connexions

Quand la gateway l'autorise, votre téléphone peut approuver vos connexions dans
n'importe quel navigateur, à la place d'un code (voir
[Second facteur](/docs/auth/mfa#approuver-sur-un-tlphone)). Cela fonctionne dans
toutes les éditions, et le téléphone n'a besoin que d'Internet : il parle au relais
de push de Softwarity, jamais à la gateway, si bien qu'une gateway sur un portable ou
dans le réseau d'une entreprise le propose aussi.

**Ajoutez un téléphone** depuis votre profil, **Sécurité**, **Approbation sur
mobile** :

1. Installez **Meerkat Companion**, gratuite : la page renvoie vers les stores.
2. La page affiche un QR code. Quand votre compte a déjà un second facteur (une
   application d'authentification, une passkey, un téléphone qui approuve), elle
   le demande d'abord : un téléphone ajouté là est un moyen de passer ce facteur.
3. Scannez-le avec l'application. La page nomme le téléphone qui a scanné, son nom
   et son modèle.
4. Saisissez sur la page le code à six chiffres qu'affiche l'application.

Ce téléphone est celui de votre compte, pas d'un tenant : dans l'application, il
affiche *Valide vos connexions*, sans menu. La même page du profil liste les
téléphones qui approuvent votre compte, chacun avec **Retirer**.

**Avec l'application déjà appairée** (édition Enterprise), activez-la plutôt avec
**Valider les connexions** dans le menu d'un appairage. Le téléphone a besoin d'un
verrouillage de l'écran : l'activer demande sa biométrie ou son code. Elle vaut pour
votre compte, sur cette gateway : un seul appairage suffit, quel que soit son
tenant.

**Puis, à une connexion :**

1. Après votre mot de passe, la page dit **Approuvez sur votre téléphone** et
   affiche deux chiffres.
2. Le téléphone reçoit **Connexion à approuver**. Pas de notification ? Ouvrez
   l'application Meerkat : la demande y attend.
3. L'application montre l'application, la gateway, le compte, le navigateur,
   son adresse et l'heure. Tapez les deux chiffres affichés par la page, puis
   **Approuver** : le téléphone demande votre biométrie, et la page continue
   d'elle-même.

![La page de connexion qui attend le téléphone : Approve on your phone, et les deux chiffres à y taper](img/console/phone-approval.webp)

Une demande vit deux minutes ; une nouvelle connexion remplace celle en
attente. Avec plusieurs téléphones, le premier qui répond l'emporte. **Utiliser
un code**, sur la page, reste offert tout du long.

**Ce n'était pas moi** refuse la connexion et vous prévient par e-mail : la
personne qui a essayé connaît votre mot de passe, changez-le. Un nombre faux
refuse aussi. Trois refus d'affilée suspendent l'approbation pendant un quart
d'heure ; le code fonctionne toujours. Un navigateur de confiance se passe du
téléphone, comme il se passe du code.

Si le relais de push est injoignable, la page propose un code de votre application
d'authentification ou un code de secours à la place. Gardez vos codes de secours, a
fortiori quand le téléphone est votre seul second facteur.

Si la biométrie du téléphone change, désactivez puis réactivez l'approbation.

## Retirer un appairage

- **Depuis l'application** : dans la liste, faites glisser l'appairage (ou
  appuyez longuement dessus), puis **Retirer cet appareil**. La gateway
  l'oublie et ses notifications cessent.
- **Depuis votre profil** : **Application mobile**, **Vos appareils**,
  **Retirer**. Cela met fin à la session que son application avait ouverte.
- **Un téléphone qui ne fait qu'approuver vos connexions** : profil, **Sécurité**,
  **Approbation sur mobile**, **Retirer**. Retiré dans l'application, il
  disparaît de la gateway en quelques minutes.

Un appairage retiré ailleurs, par vous ou par un administrateur, ou que votre
compte a perdu (un tenant quitté, un mot de passe réinitialisé), dit sur le
téléphone qu'il n'est plus appairé : retirez-le de la liste, et appairez de
nouveau si vous le voulez toujours.

## Un téléphone perdu

Depuis un ordinateur, tout de suite :

1. Votre **profil**, **Application mobile**, **Vos appareils** : **Retirer**
   chaque appairage de ce téléphone, un par tenant. Ses sessions se terminent,
   et il ne reçoit plus vos notifications ni n'approuve plus vos connexions. Un
   téléphone qui ne fait qu'approuver vos connexions se retire depuis **Sécurité**,
   **Approbation sur mobile**.
2. Si le téléphone servait à approuver vos connexions, connectez-vous avec un
   code de votre application d'authentification, ou un code de secours.
3. Si vous ne pouvez pas vous connecter, un administrateur le retire de votre
   compte.

Vous pensez que quelqu'un connaît aussi votre mot de passe ? Réinitialisez-le :
une réinitialisation par le lien envoyé par e-mail oublie tous les téléphones du
compte.

## Quand quelque chose est refusé

| L'application dit | Que faire |
|---|---|
| La caméra n'est pas autorisée | autorisez-la dans les réglages du téléphone, ou scannez le QR code avec l'appareil photo |
| Le QR code a expiré ou a déjà servi | affichez-en un nouveau sur la page du profil et scannez-le de nouveau |
| L'adresse n'est pas en https | la gateway doit être atteinte en HTTPS : demandez à votre administrateur |
| La gateway ne propose pas l'application sur ce type d'appareil | l'application n'est proposée que sur l'autre format |
| L'horloge du téléphone est décalée | réglez la date et l'heure en automatique |
| Le compte, le tenant ou les horaires refusent | la phrase dit lequel ; l'appairage revit une fois autorisé |
| Cet appareil n'est plus appairé | retirez-le de la liste, et appairez de nouveau depuis votre profil |
