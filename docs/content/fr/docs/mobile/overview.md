---
title: L'application Meerkat
section: Meerkat Companion
order: 185
summary: Vos applications sur les téléphones et tablettes de vos utilisateurs, connectées, avec des notifications natives et l'approbation des connexions, sans rien publier sur les stores.
---

# L'application Meerkat

Une seule application, **Meerkat** (Meerkat Companion
sur l'App Store et Google Play), publiée par Softwarity et remplie par votre
gateway. Vos utilisateurs l'installent, l'appairent à leur compte depuis leur
profil, et retrouvent sur leur téléphone ce que la gateway fait déjà pour eux
sur le web.

> [!NOTE] **Édition Enterprise.**
> Les menus et les notifications de l'application demandent une gateway qui
> tourne avec l'image Enterprise. L'approbation des connexions fonctionne avec
> toutes les éditions, Community comprise.

## Ce qu'elle apporte

**Vos propres applications sur le téléphone, sans publier d'application.** Vous
déclarez un menu téléphone et un menu tablette dans la console : les pages de
vos applications, dans l'ordre que vous choisissez. Vos utilisateurs retrouvent
ces pages dans l'application Meerkat, connectés, sous l'en-tête de l'application
(le nom, le logo et les couleurs de la vôtre) et son menu, chacun ne voyant que
les pages que ses accès ouvrent. Ni compte Apple ou Google, ni revue des
stores, ni code mobile : une page changée de votre côté l'est dans
l'application.

**Les notifications sur le téléphone.** Ce que vos services publient déjà
atteint le téléphone en notifications natives, même application fermée, quand
ils demandent le canal mobile. Chacune est scellée de bout en bout pour son
appareil : le relais de push, Apple et Google ne voient qu'un "Nouvelle notification"
neutre, jamais le titre ni le texte. L'acquittement et les
actions d'une notification se font depuis le téléphone ; un appui ouvre la page
vers laquelle elle mène, dans l'application.

**L'approbation des connexions sur le téléphone.** Un second facteur à côté du
code d'authentification : la page de connexion affiche deux chiffres, la
personne les tape sur le téléphone, et la biométrie du téléphone signe la
réponse. Cela vaut pour une connexion dans n'importe quel navigateur, un poste
partagé ou celui que pilote un test automatisé. C'est dans toutes les éditions,
sans que l'administrateur ait à proposer l'application : chacun ajoute un
téléphone depuis son profil, **Sécurité**, et le téléphone comme la gateway n'ont
qu'à joindre le relais de push de Softwarity, si bien qu'une gateway sans nom
public la propose aussi (voir [Second facteur](/docs/auth/mfa#approuver-sur-un-tlphone)).

Et autour :

- **plusieurs comptes et tenants sur un téléphone**, chaque appairage nommé
  par son tenant et son compte, avec son propre écran de notifications ;
- **les compteurs de non lues** sur l'icône Meerkat, sur chaque appairage et
  dans le menu ;
- **clair ou sombre, et la langue**, dans l'en-tête de l'application quand vos
  applications les proposent, gardés sur le compte comme sur le web ;
- **un raccourci sur l'écran d'accueil** par application et par tenant, son
  icône votre logo avec les initiales du tenant ;
- **Ouvrir sur mon téléphone** : une icône de téléphone dans la barre du portail,
  ou une entrée du bouton du compte, mène à un QR code qui ouvre la page en cours
  dans l'application (voir [Ouvrir sur mon téléphone](/docs/mobile/using#ouvrir-sur-mon-tlphone)) ;
- **les téléphones appairés dans la console** : un administrateur voit les
  téléphones d'un compte ou d'un membre et en retire un, un téléphone perdu
  compris ; un compte désactivé, un membre retiré ou un mot de passe
  réinitialisé emportent leurs téléphones.

::: gallery
![Les appairages de l'application](img/companion/iphone-1-list.webp) Une seule application pour toutes les gateways : chaque appairage montre son application, son tenant et la gateway.
![Une application dans l'application](img/companion/iphone-2-dashboard.webp) La page de votre application, connectée, sous l'en-tête de l'application à son nom.
![Le menu de l'application](img/companion/iphone-3-menu.webp) Le menu que la gateway donne à cette personne : seulement les pages que ses accès ouvrent, et les notifications.
![Une notification sur le téléphone](img/companion/iphone-4-notification.webp) Une notification native, application fermée, nommée par son application et son tenant.
:::

## Ce qui la tient

- **Un appairage est une clé dans le téléphone.** La personne affiche un QR code
  dans son profil, après avoir confirmé que c'est bien elle, et saisit le code
  que le téléphone affiche. Le téléphone signe ensuite ce qu'il demande avec une
  clé qui ne quitte jamais son matériel sécurisé. Aucun mot de passe n'est tapé
  dans l'application.
- **Chaque acte du téléphone passe par les mêmes contrôles qu'une connexion** :
  le compte, son appartenance, le tenant et les horaires. Retiré depuis le
  profil ou la console, un téléphone n'ouvre plus rien et ne reçoit plus rien.
- **Un relais, dit clairement.** Les notifications et les approbations de
  connexion atteignent le téléphone par un relais que Softwarity fait tourner
  sur Cloudflare, `push.softwarity.io` : il les remet à Apple et à Google, les
  seuls à pouvoir réveiller un téléphone. Ce qu'il transporte est scellé de
  bout en bout, pour le téléphone ou pour la gateway : il n'en lit rien, garde
  un appairage ou une réponse quelques minutes et le message d'un téléphone à
  sa gateway sept jours au plus, et ne journalise que des comptes.
- **La gateway a besoin** de l'édition Enterprise, de HTTPS, de son propre nom
  d'hôte, et d'une sortie HTTPS vers le relais de push de Softwarity pour les
  notifications qui atteignent une application fermée. L'approbation des
  connexions seule n'a besoin que de cette sortie vers le relais.

## Pour aller plus loin

| Vous êtes | À lire |
|---|---|
| l'administrateur qui l'active et construit les menus | [Proposer l'application](/docs/mobile/offering) |
| une personne qui l'utilise | [Utiliser l'application Meerkat](/docs/mobile/using) |
| le développeur d'une application derrière la gateway | [Vos pages dans l'application](/docs/mobile/applications) |
| le développeur d'un service qui notifie | [Notifier vos utilisateurs](/docs/operations/notifications) |

## Pour commencer

1. Un administrateur l'active et construit les menus : **Application, Mobile** (`/application/mobile`), voir [Proposer l'application](/docs/mobile/offering#proposer-lapplication).
2. Chaque personne installe l'application et l'appaire depuis son profil : voir [L'appairer](/docs/mobile/using#lappairer).
3. Un service envoie aux téléphones en ajoutant le canal mobile à une notification, `"channels": ["web", "mobile"]` : voir [Notifier vos utilisateurs](/docs/operations/notifications).

Pour la seule approbation des connexions, rien de tout cela : l'administrateur
active **Allow approving sign-ins on a phone** dans **Application, Security**, et
chacun ajoute un téléphone depuis son profil, **Sécurité** : voir
[Approuver vos connexions](/docs/mobile/using#approuver-vos-connexions).
