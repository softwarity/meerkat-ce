---
title: Général et sécurité
section: La console
order: 166
summary: Ce qu'est cette installation, les langues qu'elle parle, et les politiques auxquelles tous les comptes sont soumis.
---

# Général et sécurité

Deux écrans du plan **Application**. Ils regroupent ce qui vaut pour l'application
entière, et il faut la capacité `app admin` (ou `root`) pour y écrire.

## General

![L'écran General : l'interrupteur des tenants et les heures ouvrées, une piste par jour](img/console/general.webp)

L'interrupteur, puis les heures ouvrées : un fuseau horaire et une piste par
jour, de minuit à minuit. Un clic sur une piste ajoute une plage ; on règle une
plage en tirant une de ses extrémités, on la déplace en tirant son corps, au
quart d'heure ; on la retire en la sortant de sa ligne ou avec Suppr. Un jour
sans plage est fermé. Ce qui est réglé s'écrit en texte à côté de la piste,
avec son équivalent en UTC.

Une déclaration sur ce que cette installation **est**, et une plage d'accès.

**Several tenants.** Désactivé, cette gateway sert un seul tenant et
ne le nomme jamais : ses groupes et ses membres s'administrent ici même, sous
Application. Activé, les tenants ont leur propre entrée dans le rail. **Revenir**
à un seul tenant demande d'abord confirmation, en comptant ce qui cessera
d'être servi : rien n'est supprimé, et réactiver l'option rétablit aussitôt les
tenants et leurs accès.

> [!NOTE]
> Édition Enterprise : plusieurs tenants.

**Working hours** définit la plage d'accès de toute l'application : chaque tenant
en hérite, sauf s'il définit la sienne ; un compte, un membre ou un groupe (en mode
exclusif) peuvent à leur tour la remplacer, la plus précise l'emportant - voir
[les heures ouvrées](/docs/access/tenants#heures-ouvres).

> [!NOTE]
> Édition Enterprise : les heures ouvrées.

Les langues se déclarent route par route, sous **Routes >** (une route) **>
Locales** : les pages de connexion proposent l'union de ce que déclarent les routes.
Déployez une route qui parle polonais et la page de connexion propose le polonais ;
retirez-la et l'offre se réduit d'autant.

## Security

Les politiques auxquelles tous les comptes sont soumis. Un interrupteur ou un choix dans
une liste est enregistré dès qu'il change ; la politique de mots de passe et les limites
de tentatives, faites de nombres à saisir, ont chacune leur bouton Save, actif dès que
quelque chose y a changé.

![L'écran Security sur la politique de mots de passe : les types de caractères, l'historique, l'expiration et la durée de validité d'un mot de passe temporaire](img/console/security.webp)

- **Two-factor** - impose un second facteur à tout le monde ; un compte peut déroger à
  ce réglage, sur [Users](/docs/console/users). Juste à côté, **un code à usage unique envoyé
  par e-mail** sert de solution de secours à un utilisateur déjà enrôlé qui n'a pas
  accès à son application d'authentification : il nécessite un
  [relais de messagerie](/docs/console/mail-relay) et n'est proposé qu'aux comptes qui
  ont une adresse et ont déjà configuré une application d'authentification. Et, dans
  toutes les éditions, **l'approbation des connexions sur un téléphone**, avec l'état
  du relais de push par lequel elle passe : voir
  [Second facteur](/docs/auth/mfa#approuver-sur-un-tlphone), y compris ce que sa
  désactivation fait aux comptes qui s'appuyaient dessus.
- **Session duration** (la durée de vie d'une session, ou TTL) - le temps que vit
  une session avant que l'utilisateur doive se reconnecter.
- **Passwords** - ce que doit contenir un nouveau mot de passe : sa longueur, et le
  nombre de minuscules, de majuscules, de chiffres et de caractères spéciaux. **Zéro
  signifie que la règle n'est pas exigée**, et une règle qui n'est pas exigée n'est pas
  non plus montrée aux utilisateurs. L'écran affiche un aperçu exact de la liste que
  liront vos utilisateurs. Si les types de caractères exigent déjà plus de caractères
  que la longueur, il signale que la longueur sera relevée à l'enregistrement.
  - **No reuse of the last N** - les anciens mots de passe sont conservés sous forme
    d'empreintes et comparés au nouveau mot de passe choisi, celui en cours compris.
  - **Expires after (days)** - vérifié à la connexion, et non par une horloge : un mot
    de passe expiré envoie la personne sur la page de changement, au lieu de mettre fin
    à une session dans laquelle elle travaille. Un mot de passe dont l'âge est inconnu
    n'expire jamais.
  - **Temporary (hours)** - la durée pendant laquelle un mot de passe attribué par un
    administrateur fonctionne avant que son titulaire le remplace. Passé ce délai, la
    connexion avec ce mot de passe est refusée. La boîte de dialogue qui affiche le mot
    de passe indique sa durée de validité.
  - **Force a change for everyone** oblige chaque compte local à changer de mot de
    passe à sa prochaine connexion, le vôtre excepté. Le bouton n'est montré qu'à
    root ; l'API d'administration accepte aussi l'appel d'un app admin. Pour un seul compte à la fois,
    passez par [Users](/docs/console/users).
- **Rate limiting** - le nombre d'échecs de connexion par adresse et par compte sur une
  période donnée, et le nombre de codes de second facteur erronés par compte. Zéro
  désactive une limite.
- **Passkeys** - autorise les utilisateurs à enregistrer des passkeys et à s'en servir
  pour se connecter, à la place du mot de passe et du second facteur.
- **API tokens** - autorise les utilisateurs à créer des jetons d'accès personnels
  depuis leur profil, pour appeler les routes d'API situées derrière la gateway sans
  session de navigateur. Un jeton agit avec le contexte qu'avait l'utilisateur au
  moment de sa création. Il s'agit des jetons des utilisateurs, pas des
  [jetons d'administration](/docs/console/access-and-agents).
- **Trusted browsers** - autorise les utilisateurs à ne plus saisir le second facteur
  sur un navigateur qu'ils déclarent de confiance, pendant une durée que vous
  choisissez.

## Pièges

- **Rien, sur General, n'attend un bouton.** Le mode mono ou multi-tenant prend
  effet dès le clic, et les heures ouvrées s'enregistrent dès qu'un changement
  est terminé : une plage lâchée, un fuseau choisi. Il en va de même partout où
  des heures se règlent, sur un tenant, un groupe, un membre ou un compte.
- **Les langues sont celles des applications, pas celles de la console.** La console
  n'existe qu'en anglais, et ce que proposent les pages intégrées vient des routes.
- **Une politique de mots de passe vide accepte n'importe quoi**, même un mot de passe
  très court. L'écran le dit en toutes lettres.
- **Session duration se trouve dans Security, pas dans General** : la durée pendant laquelle
  on reste connecté est une politique de sécurité, au même titre que le second facteur
  qui protège cette même session.
