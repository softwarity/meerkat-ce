---
title: Meerkat Companion
section: Le produit
order: 6.8
summary: Vos applications sur le téléphone de vos utilisateurs, connectées, avec les notifications natives et la validation des connexions, sans publier d'application sur les stores.
---

# Meerkat Companion

Mettre une application interne sur un téléphone, c'est d'habitude un projet
mobile : un compte sur les stores, une revue, une application à construire et
à maintenir, et une façon de s'y connecter. **Meerkat Companion** supprime
tout cela. C'est une seule application, publiée par Softwarity sur l'App Store
et Google Play, et **remplie par votre passerelle** : vos utilisateurs
l'installent, l'appairent avec leur compte et y retrouvent vos applications,
déjà connectés.

> [!NOTE] **Édition Enterprise.**
> Le portail mobile et les notifications sur le téléphone demandent une
> passerelle en édition Enterprise. La validation des connexions fonctionne
> avec toutes les éditions, Community comprise.

::: gallery
![Les appairages de l'application](img/companion/iphone-1-list.webp) Une seule application pour toutes les passerelles : chaque appairage montre son application, son tenant et la passerelle.
![Une application dans l'application](img/companion/iphone-2-dashboard.webp) La page de votre application, connectée, sous l'en-tête de l'application à son nom.
![Le menu de l'application](img/companion/iphone-3-menu.webp) Le menu que la passerelle donne à cette personne : seulement les pages que ses accès ouvrent, et les notifications.
![Une notification sur le téléphone](img/companion/iphone-4-notification.webp) Une notification native, application fermée, nommée par son application et son tenant.
:::

## Vos applications sur le téléphone, sans publier d'application

Vous choisissez, dans la console, les pages que vos applications proposent sur
un téléphone et sur une tablette. Vos utilisateurs les retrouvent dans Meerkat
Companion, au nom, au logo et aux couleurs de votre application, chacun ne
voyant que les pages que ses accès ouvrent. Pas de compte Apple ou Google, pas
de revue sur les stores, pas de code mobile : une page changée chez vous est
changée dans l'application. La passerelle sait déjà qui sont vos utilisateurs
et ce qu'ils peuvent ouvrir ; l'application l'emmène dans leur poche.

![Application > Mobile dans la console : les pages proposées sur téléphone, dans l'ordre du menu, et l'aperçu du menu de l'application à côté](img/console/mobile-phone.webp)

## Les notifications sur le téléphone

Ce que vos services publient déjà arrive sur le téléphone en **notifications
natives**, même application fermée, quand ils demandent le canal mobile.
Chacune est **scellée de bout en bout** pour son appareil : le relais de push,
Apple et Google ne voient qu'un « Nouvelle notification » neutre. La personne
l'acquitte, ou appuie sur l'une de ses actions, depuis le téléphone ; un appui
ouvre la page vers laquelle elle mène, dans l'application. Le nombre de non
lues s'affiche sur l'icône de l'application et dans son menu. Comment un
service en publie une, et ce que vos utilisateurs voient sur le web :
[Notifier vos utilisateurs](/product/notifications).

## La validation des connexions

Un second facteur à côté du code d'authentification : la page de connexion
affiche deux chiffres, la personne les tape sur le téléphone, et la biométrie
du téléphone signe la réponse. Cela marche pour une connexion depuis n'importe
quel navigateur, un poste partagé ou un poste piloté par un test automatique,
et un push accepté par habitude n'approuve rien.

C'est dans toutes les éditions. Une personne ajoute un téléphone depuis son
profil, **Sécurité** : l'appairage et les réponses passent par le relais de push
de Softwarity, scellés de bout en bout, si bien que le téléphone n'a jamais
besoin de joindre la passerelle, et qu'une passerelle sur un portable ou dans le
réseau d'une entreprise la propose aussi.

## Et autour

- **Plusieurs comptes et tenants sur un téléphone**, chaque appairage
  affichant son tenant et son compte, avec ses propres notifications.
- **Clair ou sombre, et la langue**, proposés dans l'application quand vos
  applications les proposent, gardés sur le compte comme sur le web.
- **Un raccourci sur l'écran d'accueil** par application et par tenant.
- **Ouvrir sur mon téléphone** : une icône de téléphone dans la barre du
  portail, ou une entrée du bouton du compte, mène à un QR code qui ouvre la
  page en cours dans l'application.
- **Les administrateurs gardent la main** : ils voient dans la console les
  téléphones appairés d'un compte et en retirent un, un téléphone perdu
  compris ; un compte désactivé, un membre retiré ou un mot de passe
  réinitialisé emportent les téléphones avec eux.
- **Pensée pour la sécurité** : l'appairage demande une preuve fraîche que
  c'est bien la personne, le téléphone signe chaque requête avec une clé qui
  ne quitte jamais sa puce sécurisée, et chaque geste du téléphone passe par
  les mêmes contrôles qu'une connexion (le compte, le tenant, les horaires).

## Pour commencer

Trois étapes, une par personne concernée. La passerelle doit être en édition
Enterprise et joignable depuis les téléphones à son adresse publique.

1. **L'administrateur propose l'application.** Dans la console,
   **Application, Mobile** (`/application/mobile`) : activez **Offer the app on
   phones**, puis **Add an entry** pour chaque page qu'offre le menu du
   téléphone. L'aperçu à côté de la liste montre le menu de l'application tel
   qu'une personne le verra. Les tablettes reçoivent le même menu, ou le leur
   avec **A menu of its own on tablets**. Voir
   [Proposer l'application](/docs/mobile/offering).
2. **Chaque utilisateur appaire son téléphone.** Il installe **Meerkat
   Companion** depuis l'App Store ou Google Play, puis, sur un ordinateur, ouvre
   son profil, **Mobile app** (`/profile/mobile`), confirme que c'est bien lui,
   scanne le QR code avec le téléphone et saisit sur la page le code à six
   chiffres qu'affiche le téléphone. Voir
   [Utiliser l'application Meerkat](/docs/mobile/using).
3. **Vos services publient vers le téléphone.** Une notification l'atteint
   quand elle est publiée avec le canal mobile, `"channels": ["web", "mobile"]`.
   Voir [Notifier vos utilisateurs](/docs/operations/notifications).

Seulement la validation des connexions ? Rien de tout cela : activez **Allow
approving sign-ins on a phone** dans **Application, Security**, et chacun ajoute
un téléphone depuis son profil, **Sécurité**. Voir
[Second facteur](/docs/auth/mfa#approuver-sur-un-tlphone).

![La page Mobile app d'un utilisateur, étape 2 : le QR code à scanner avec le téléphone, le tenant de l'appairage, et une fois scanné, les cases pour le code à six chiffres qu'affiche le téléphone](img/console/mobile-pair.webp)

Pour vérifier : le téléphone liste l'appairage avec le nom de votre
application, le tenant et la passerelle, et ouvre le menu déclaré ; dans la
console, **Application, Users**, le tiroir de la personne le liste sous
**Paired phones** ; et **Test on my phones**, sur Application, Mobile, envoie une
notification de test à vos propres téléphones appairés.

## Pour aller plus loin

- [L'application Meerkat](/docs/mobile/overview) : ce qu'elle apporte et ce
  qui la tient.
- [Proposer l'application](/docs/mobile/offering) : pour l'administrateur.
- [Utiliser l'application Meerkat](/docs/mobile/using) : pour vos
  utilisateurs.
- [Vos pages dans l'application](/docs/mobile/applications) : pour les
  équipes dont elle montre les pages.
- [La galerie](/showcase/index) : les écrans mobiles de la console.
