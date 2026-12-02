---
title: Second facteur
section: Authentification
order: 110
summary: Les codes d'une application d'authentification, un code par e-mail en solution de secours, les navigateurs de confiance, et qui est tenu de s'en servir.
---

# Second facteur

Le second facteur propre à Meerkat est **TOTP** : le code à six chiffres qu'affiche une
application d'authentification. Deux compléments l'entourent : un code par e-mail pour le
jour où l'application d'authentification n'est pas à portée de main, et les navigateurs de
confiance pour que le code ne soit pas demandé à chaque connexion.

Le code, sa solution de secours par e-mail, les navigateurs de confiance et
[l'approbation sur un téléphone](#approuver-sur-un-tlphone) sont disponibles dans
les éditions Community et Enterprise.

![Application > Security : la carte Two-factor, avec Require two-factor for everyone et Allow a one-time code by e-mail, au-dessus de Sign in by e-mail et de la durée de session](img/console/security.webp)

## Les codes d'une application d'authentification

Du TOTP standard, RFC 6238 : `6` chiffres, un nouveau code toutes les `30` secondes, et le
code précédent comme le code suivant sont eux aussi acceptés, si bien qu'un téléphone dont
l'horloge est légèrement décalée fonctionne quand même. Le secret fait `160` bits.

**L'enrôlement** se fait en libre-service, sur `/profile/mfa`. La page affiche un QR code -
dessiné par la gateway elle-même, sans rien aller chercher ailleurs - ainsi que le même
secret sous forme de texte, pour saisir la clé à la main. Rien n'est activé tant que vous
n'avez pas prouvé, avec un code valide, que cela fonctionne.

### S'enrôler, côté utilisateur

Prérequis : une application d'authentification sur votre téléphone (Google Authenticator,
Microsoft Authenticator, 1Password, Bitwarden...).

1. Connecté, ouvrez votre profil (`/profile`), **Sécurité**, puis **Double authentification**. La page est `/profile/mfa`.
2. **Activer la double authentification** affiche un QR code. Scannez-le avec l'application, ou saisissez à la main la **Clé de configuration** affichée dessous.
3. Saisissez le code à 6 chiffres qu'affiche l'application, et cliquez sur **Vérifier**.
4. **Conservez vos codes de secours** : dix codes, affichés cette seule fois. Imprimez-les ou rangez-les dans un gestionnaire de mots de passe, puis cliquez sur **C'est noté, continuer**.

La ligne **Double authentification** du profil indique alors qu'elle est activée, et la
connexion suivante demande un code après le mot de passe.

Le QR code porte le nom de votre application : l'émetteur qu'il contient est le nom de
l'application défini dans **Application > Built-in pages > Branding**. Si vous changez ce
nom, les enrôlements existants gardent l'ancien libellé : l'émetteur fait partie de ce que
l'application d'authentification a déjà enregistré.

**Les codes de secours.** L'enrôlement se termine par `10` codes à usage unique, affichés
une seule fois. Ils ont la forme `k7m2p-3xrqh` et sont tirés d'un alphabet sans caractères
faciles à confondre. Seules leurs empreintes sont conservées : une feuille perdue ne peut
donc pas être retrouvée, seulement remplacée, depuis la même page, qui génère dix nouveaux
codes et retire les anciens. La page indique combien il en reste.

**Changer le facteur le demande.** Remplacer l'application d'authentification, générer de
nouveaux codes de secours ou désactiver le second facteur demandent d'abord un code actuel -
ou un code de secours, pour qui a perdu le téléphone - sous le même compteur par compte que
la vérification. Une session seule, un portable emprunté ou un cookie volé, ne suffit pas à
faire pointer le facteur vers le téléphone de quelqu'un d'autre.

Refaire l'enrôlement, ou désactiver le second facteur, **efface tous les navigateurs de
confiance** du compte. C'est voulu : l'ancienne vérification n'existe plus, et tout ce qui
permettait de s'en dispenser disparaît avec elle.

> [!NOTE]
> Les secrets TOTP sont **scellés** dans la base de données avec la clé maîtresse du
> coffre, comme les secrets du coffre et les clés privées TLS : une copie de la base ne
> contient aucun secret à partir duquel quelqu'un pourrait calculer des codes. Voir
> [la clé maîtresse](/docs/operations/vault#la-cl-matresse).

## Un code par e-mail, en solution de secours

**Désactivé** par défaut. C'est un moyen de revenir pour une personne déjà enrôlée en TOTP
qui n'a pas accès à son application d'authentification - pas un second facteur à part
entière. Personne ne s'y enrôle, et il n'est jamais proposé à un compte sans TOTP.

Le lien n'apparaît sur la page de vérification que si toutes ces conditions sont réunies :

- l'interrupteur *Allow a one-time code by e-mail* est activé, dans **Application > Security** ;
- un relais de messagerie est configuré ;
- le compte a une adresse ;
- le compte est enrôlé en TOTP, ce qui l'a amené sur cette page.

Le code compte `6` chiffres, il est valable `10` minutes, à usage unique et lié au compte.
Il se saisit dans le même champ que le code TOTP. En redemander un dans les `45` secondes
affiche la même page "nous vous l'avons envoyé" sans envoyer de second e-mail. Une
connexion réussie supprime tout code encore en attente.

Quand l'interrupteur est désactivé, le lien est absent et l'endpoint qui se trouve derrière
répond `404`.

## Les navigateurs de confiance

**Désactivés** par défaut. Quand vous les activez, la confiance dure `7` jours (la console
propose un, sept, quatorze ou trente jours, dans **Application > Security**).

Après une vérification réussie, la personne peut cocher *faire confiance à ce navigateur*.
À la connexion suivante depuis ce navigateur, le code n'est plus demandé.

> [!WARNING]
> La confiance repose sur un **jeton aléatoire placé dans un cookie**, pas sur une
> empreinte de la machine. Au retour, rien n'est comparé : ni le navigateur, ni l'adresse,
> ni l'appareil. Le nom affiché dans le profil - `Chrome - macOS` - est un libellé tiré du
> user agent pour vous aider à vous y retrouver ; il n'est jamais vérifié. Quiconque
> détient le cookie échappe à la vérification, d'où l'intérêt de garder une durée courte.

Seule l'empreinte du jeton est enregistrée. La personne voit ses navigateurs de confiance
sur `/profile/mfa` (profil, **Sécurité**, **Double authentification**), sous **Navigateurs
de confiance** : celui qu'elle utilise est signalé, et elle les révoque un par un ou avec
**Révoquer tous les navigateurs de confiance**.
Désactiver le réglage rétablit immédiatement la vérification pour tout le monde : la
politique est relue à chaque connexion.

## Qui est tenu d'utiliser un second facteur

Deux niveaux, et rien de plus :

| Niveau | Où | Valeurs |
|---|---|---|
| L'installation | **Application > Security**, *Require two-factor for everyone* | activé ou désactivé, **désactivé** par défaut |
| Un compte | **Application > Users**, dans l'éditeur du compte | *Inherited*, *Required*, *Optional* |

Le réglage du compte l'emporte ; à défaut, c'est celui de l'installation qui s'applique.
*Optional* sur un compte l'en dispense, même quand l'installation l'exige.

Une personne pour qui le second facteur est **exigé** et qui n'en a pas est dirigée vers
l'enrôlement à sa prochaine connexion, avant d'atteindre quoi que ce soit. Elle ne peut pas
le désactiver ensuite : la désactivation en libre-service répond `403` et explique
pourquoi.

> [!NOTE]
> Il n'existe volontairement **aucun niveau par tenant** : le second facteur est
> demandé avant que le tenant soit connu, et une règle par tenant ne pourrait
> donc pas être lue à temps. Il n'existe **pas non plus de niveau par rôle**, pour la même
> raison.

Une autorité peut **dispenser** de cette vérification les personnes qui arrivent par elle :
c'est la case *Exempt from Meerkat's two-factor* sur une autorité OIDC, SAML, annuaire ou
GitHub, cochée sur une nouvelle autorité. Décochée, les règles de Meerkat ci-dessus
s'appliquent à ces personnes comme à n'importe qui. Pour que Meerkat demande son propre
code à tous ceux qui arrivent par GitHub, par exemple, exigez le second facteur pour tout le
monde et laissez cette autorité décochée. Voir [OpenID Connect](/docs/auth/oidc) pour ce
que fait cette case, et ce qu'elle ne fait pas.

## Exiger le second facteur pour tout le monde

Faites d'abord l'étape de sécurité : une personne qui perd son téléphone a besoin d'un
moyen de revenir, et un administrateur ne peut pas réinitialiser un second facteur
([plus bas](#le-seul-manque-anticiper)).

1. Configurez un relais de messagerie dans **Infra > Mail relay**, et envoyez son e-mail de test.
2. Dans **Application > Security**, carte **Two-factor**, activez **Allow a one-time code by e-mail**.
3. Dans la même carte, activez **Require two-factor for everyone**.
4. Dispensez les comptes qui ne doivent pas être sollicités, s'il y en a : **Application > Users**, le compte, **Security**, **Two-factor** sur *Optional*.

À leur prochaine connexion, tous ceux qui n'ont pas encore de second facteur arrivent sur
`/totp-enroll` après leur mot de passe : le même QR code et les mêmes codes de secours que
sur le profil, avant d'atteindre quoi que ce soit. Les sessions déjà ouvertes ne sont pas
interrompues. Les personnes qui arrivent par une autorité où *Exempt from Meerkat's
two-factor* est cochée ne sont pas sollicitées (voir plus haut).

## Approuver sur un téléphone

À côté du code, une connexion peut être approuvée sur un téléphone, dans toutes les
éditions : la page de connexion affiche deux chiffres, la personne les tape dans
l'application **Meerkat Companion** (gratuite, sur l'App Store et Google Play), et la
biométrie du téléphone signe la réponse. Cela compte comme second facteur. C'est
**désactivé** à la livraison : activez *Allow approving sign-ins on a phone* dans
**Application > Security**. La carte dit alors si le relais de push répond : *Push relay
reachable, checked at* suivi de l'heure, ou qu'il est injoignable, avec la raison.

![La page de connexion après le mot de passe, pour un compte dont le téléphone approuve les connexions : Approve on your phone, avec les deux chiffres que demande l'application](img/console/phone-approval.webp)

### Ajouter un téléphone, côté utilisateur

1. Connecté, ouvrez votre profil (`/profile`), **Sécurité**, puis **Approbation sur mobile**. La page est `/profile/phone`.
2. Installez **Meerkat Companion** depuis les liens des stores de la page.
3. La page affiche un QR code. Un premier second facteur ne demande rien de plus que d'être connecté, comme une première application d'authentification. Quand le compte en a déjà un (une application d'authentification, une passkey, un téléphone qui approuve), la page le demande d'abord (voir [Confirmer que c'est bien vous](/docs/auth/flow-pages#confirmer-que-cest-bien-vous)) : un mot de passe ou un code par e-mail n'en tiennent pas lieu, puisqu'un téléphone ajouté là est un moyen de passer ce facteur.
4. Scannez-le avec l'application. La page nomme le téléphone qui a scanné, son nom et son modèle.
5. Saisissez sur la page le code à six chiffres qu'affiche l'application.

![La page Approbation sur mobile du profil pour un premier téléphone : les liens des stores, les téléphones qui approuvent le compte (aucun encore), et le QR code à scanner avec Meerkat Companion, qui ne porte aucune adresse de la gateway](img/console/phone-profile.webp)

La même page liste les téléphones qui approuvent le compte, chacun avec **Retirer**. Un
tel téléphone appartient au **compte**, pas à un tenant : le second facteur vient avant
le choix du tenant. Dans l'application, il affiche *Valide vos connexions*, sans menu.
Dans l'édition Enterprise, une application appairée pour
[les menus de l'application](/docs/mobile/overview) peut approuver elle aussi
([Approuver vos connexions](/docs/mobile/using#approuver-vos-connexions)).

### Par le relais de push

L'appairage et les réponses passent par le relais de push de Softwarity,
`push.softwarity.io`, qui tourne sur Cloudflare, scellés de bout en bout : le relais ne lit rien et ne peut pas
forger une approbation. Le téléphone ne joint jamais la gateway, et le QR code ne porte
aucune adresse de celle-ci. Une gateway sur un portable, dans le réseau d'une
entreprise ou connue seulement par un nom interne propose l'approbation, du moment
qu'elle joint `https://push.softwarity.io` (sortie HTTPS) et que le téléphone a
Internet.

Ce que le téléphone change ensuite, un nouveau jeton de push ou son propre retrait dans
l'application, atteint la gateway en quelques minutes : la gateway relève sa boîte au
relais toutes les quelques minutes.

### À la connexion

*Not me*, sur le téléphone, refuse la connexion et prévient le compte par e-mail. Un
nombre faux refuse aussi. Trois refus d'affilée suspendent l'approbation pendant un
quart d'heure ; le code reste ouvert pendant ce temps. Un navigateur de confiance se
passe du téléphone comme il se passe du code. Ce que la personne voit sur le téléphone
est sur [Utiliser l'application Meerkat](/docs/mobile/using#approuver-vos-connexions).

Si le relais est injoignable, la page de connexion propose le code ou un code de
secours à la place. **Gardez vos codes de secours**, a fortiori quand le téléphone est
votre seul second facteur.

**La désactiver** ne laisse personne avec son seul mot de passe. Un compte dont le
téléphone était le seul second facteur est dirigé vers la configuration d'une
application d'authentification à sa prochaine connexion, que le second facteur soit
exigé pour lui ou non, et en est prévenu par e-mail quand un relais est configuré. Ses
téléphones gardent leur clé d'approbation : réactiver l'approbation les lui rend tels
quels.

## Le seul manque à anticiper

**Un administrateur ne peut ni réinitialiser, ni effacer, ni désactiver le second facteur
de quelqu'un.** Il n'existe ni endpoint ni écran pour cela : l'enrôlement appartient au
compte, et l'API d'administration ne touche jamais à ces colonnes.

Une personne qui perd son application d'authentification **et** ses codes de secours, sur
une installation où le code par e-mail est désactivé, n'a donc plus aucun moyen de revenir
sur ce compte. Les moyens de revenir sont, dans l'ordre : un code de secours, le code par
e-mail ou - si le second facteur n'est pas exigé pour elle - sa désactivation par la
personne elle-même. À défaut, il ne reste qu'à supprimer le compte et à en créer un autre.

Activer le code par e-mail est l'assurance la moins coûteuse contre ce genre d'appel.
