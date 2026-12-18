---
title: Utilisateurs et champs de compte
section: La console
order: 170
summary: Les comptes, les capacités qu'ils détiennent, leur sécurité et les champs supplémentaires que cette installation enregistre sur une personne.
---

# Utilisateurs et champs de compte

**Application > Users** présente les comptes : qui existe sur cette gateway, ce que
chacun peut y faire, et comment il s'y connecte. **Infra > Model** en est le
complément : la structure d'un compte, définie une fois pour toutes.

Les deux écrans sont séparés à dessein. Définir un champ et le renseigner sont deux
actes, accomplis par deux personnes : l'une déclare *cette installation enregistre un
centre de coût*, l'autre indique *celui d'Alice est B200*. C'est aussi cette séparation
qui permet de transmettre un champ personnalisé en toute sécurité, puisque personne ne
peut s'attribuer lui-même un attribut auquel un service se fie.

![L'écran Users : six comptes, chacun avec ses cinq badges de capacité](img/console/users.webp)

Six comptes. Les badges sont des boutons : `admin` est root, et détient donc tout ;
`alice` porte `dev`, `carla` app admin, `dmitri` infra admin, `erin` tenant creator,
et `bob` rien. **Remove developer mode (1)** au-dessus du tableau compte le seul
compte, hors root, qui porte `dev`.

## La liste des utilisateurs

Une ligne par compte : le point d'activation, le nom d'utilisateur, le nom complet et
l'adresse e-mail, puis les **badges de capacité**. Un badge est un bouton : un clic
accorde ou retire la capacité sans ouvrir le tiroir.

| Capacité | Ce qu'elle ouvre |
|---|---|
| `root` | Toute la gateway : routes, utilisateurs, tenants, réglages |
| `infra admin` | Le plan de routage : routes, endpoints, autorités, TLS, relais de messagerie |
| `app admin` | L'identité applicative : utilisateurs, rôles, réglages, pages intégrées |
| `dev` | L'outillage développeur sur les applications servies |
| `tenant creator` | La création de tenants (en mode multi-tenant uniquement) |

Le tableau résume ; ce qu'ouvre chaque capacité, écran par écran, est décrit dans
[Capacités d'administration](/docs/access/capabilities).

Les actions de ligne activent et désactivent un compte. Vous ne pouvez ni désactiver ni
supprimer votre propre compte, ni retirer votre propre `root`, et personne d'autre que root ne modifie ses propres
capacités : un administrateur n'accorde ou ne retire qu'une capacité qu'il détient
lui-même, et à quelqu'un d'autre. Un compte root ne se modifie, ne se réinitialise, ne se
désactive et ne se supprime que par root : un app admin le lit, mais ne peut pas le
modifier.

Seule la capacité `dev` décide qui dispose de l'outillage développeur, et `root` l'a
toujours : sur un compte root, le badge `dev` est allumé et ne se clique pas. Pour
fermer la surface développeur d'une gateway de production, **Remove developer mode**
(au-dessus du tableau, grisé tant qu'aucun compte autre que root ne porte `dev`)
retire la capacité à tous les comptes sauf root, après avoir dit combien elle en
touche.

La recherche porte sur le compte. Le bouton **+** en crée un, et demande comment
son titulaire entrera la première fois - l'un ou l'autre, jamais les deux :

- **Show a temporary password** - un mot de passe généré, affiché une fois pour le
  remettre, à changer à la première connexion.
- **Send an invitation** - un lien envoyé à l'adresse du compte, valable 48 heures,
  qui ouvre la page où la personne choisit son mot de passe ; aucun mot de passe
  n'est affiché. Proposé quand un relais de mail est configuré, que les mots de
  passe locaux sont autorisés et que l'application a un nom public dont la gateway
  se porte garante ; sinon le formulaire dit ce qui manque. Si le mail ne part
  pas, le compte n'est pas créé.

### Créer un compte et lui donner accès

Il faut la capacité app admin ; placer le compte dans un tenant demande aussi
d'administrer ce tenant.

1. Sur **Application > Users**, cliquez sur le bouton rond **+** en bas à droite (*New user*).
2. Saisissez le **Username**, le **Full name** et l'**Email**.
3. Sous **First sign-in**, choisissez **Show a temporary password** ou **Send an invitation**, puis **Create**.
4. Avec un mot de passe temporaire, copiez-le depuis la fenêtre et remettez-le : il n'est affiché qu'une fois. Avec une invitation, la personne reçoit le lien par mail.
5. Placez le compte dans un tenant : sur **Application > Members** (avec plusieurs tenants, **Tenants**, le tenant, **Members**), cochez son appartenance et les groupes qui portent ses rôles. Un compte rattaché à aucun tenant se connecte et n'atteint rien.
6. Vérifiez : la personne se connecte, dans une fenêtre privée, et arrive sur les applications que ses rôles ouvrent.

## Le tiroir d'un compte

Trois pages dans un même tiroir, dont la première est la seule que vous
**remplissez**.

**La page du compte**

- Le nom d'utilisateur, le nom complet, l'adresse e-mail.
- **Access from** et **Access until** - la période de validité, exprimée en **jours
  et non en instants** : *jusqu'au 31* signifie toute la journée du 31. En dehors de
  cette période, la connexion est refusée et le message cite la date ; une session
  déjà ouverte est revérifiée, plutôt que coupée en plein travail.
- **Les champs propres à cette installation** - tous ceux que définit l'écran Model.

**Security** (à un clic, avec un bouton de retour)

- **Two-factor** - le second facteur est exigé, facultatif, ou hérité de la politique
  de l'application ; le libellé précise ce que donne l'héritage en ce moment.
- **Working hours** (Enterprise) - les heures propres du compte : posées, elles
  remplacent pour cette personne celles de l'installation et de ses tenants,
  sauf si une appartenance définit les siennes. Absent d'un compte root, qui n'est
  jamais soumis à des heures.
- **Password** - *Reset password* demande comment : un mot de passe temporaire à
  remettre à la personne, ou un lien envoyé par mail pour en choisir un nouveau
  (le mot de passe actuel reste valable tant que le lien n'est pas suivi). Seul
  root peut remettre un mot de passe temporaire : la réinitialisation d'un app admin
  est le lien envoyé par mail, et sans relais de mail ou sans adresse sur le compte,
  elle est refusée - le bouton est grisé, avec la raison. Créer un compte n'est pas
  une réinitialisation : là, un app admin reçoit toujours le mot de passe temporaire
  à remettre.
  *Force a change at next sign-in* conserve le mot de passe qu'elle connaît déjà, mais
  l'empêche d'aller plus loin sans en changer, ce qui épargne un appel téléphonique
  par personne. Un compte né auprès d'une autorité n'a pas de mot de passe local, et
  le bouton s'intitule alors *Set a password* : en définir un ouvre, en connaissance
  de cause, un second moyen de se connecter.
- **External authorities** - les autorités liées à ce compte.
- **Paired phones** (Enterprise) - les téléphones et tablettes appairés au compte par
  l'application Meerkat, dans tous les tenants, avec la date d'appairage et la
  dernière activité de chacun. **Remove** désappaire l'appareil et met fin à la
  session web que son application avait ouverte : il faut l'appairer de nouveau. Ce qui
  retire encore un téléphone est sur
  [Proposer l'application](/docs/mobile/offering#ce-que-lacte-dun-administrateur-fait-un-tlphone).

**Sign-in history** - toutes les connexions, avec leur origine et leur méthode. C'est
une porte d'entrée vers une autre page plutôt qu'une section : une liste aussi longue
que le compte est ancien repousserait hors de portée tout ce qui se trouve en dessous.

**Danger zone** - la suppression emporte le compte, ses appartenances, ses sessions et
ses jetons. Le journal d'audit en conserve une trace anonymisée.

## Les autres adresses d'un compte

![La fiche d'un compte : son adresse, et deux autres adresses en dessous](img/console/user-other-addresses.webp)

Une personne est rarement connue sous une seule adresse. Le compte porte celle où
arrive son courrier ; GitHub en connaît une privée, l'annuaire de l'entreprise une
troisième. Sans aide, une première connexion par une telle autorité ne trouve aucun
compte derrière l'adresse dont elle se porte garante : elle ouvre un second compte, ou
elle est refusée.

Les autres adresses sont sur la fiche du compte, sous **Email**. Le **+** au bout
d'Email ouvre une ligne : saisissez une adresse et validez par Entrée. La croix au bout
d'une ligne la retire. Chaque changement est enregistré aussitôt, et un compte en porte
cinq au plus.

La personne ajoute et retire les siennes depuis son profil, avec le **+** à côté de son
adresse : son mot de passe actuel est demandé, un code ou un lien part à la nouvelle
adresse, et l'adresse compte une fois celui-ci revenu. D'ici là elle figure dans le
profil en attente de confirmation : la confirmation peut être renvoyée, et l'adresse
retirée, après une faute de frappe par exemple. Son adresse propre est prévenue
de chaque ajout demandé et de chaque retrait. Il faut pour cela un relais de
messagerie ; sans lui, seul un administrateur ajoute des adresses.

![Le profil d'une personne : son adresse avec son + et son crayon, et en dessous deux autres adresses en attente de confirmation, chacune avec sa croix et son bouton Send the confirmation](img/console/profile-other-addresses.webp)

- **Elles reconnaissent, et rien d'autre.** Une connexion par une autorité qui se porte
  garante de l'une d'elles désigne ce compte.
- **Confirmée ou non.** Une adresse que la personne a confirmée, connectée, entre dans
  le compte sans autre code : la preuve a été donnée. Celle qu'un administrateur a
  saisie n'est confirmée par personne, et la fiche le dit : elle reçoit un lien auquel
  la personne répond connectée à son compte, et d'ici là le compte
  [prouve toujours qu'il est le sien](/docs/auth/overview#rattacher-une-autorit-un-compte-existant)
  à une première arrivée, par un code envoyé à son adresse propre. Cette preuve
  confirme aussi l'adresse.
- **Aucun autre courrier ne leur est envoyé.** Une réinitialisation de mot de passe, un
  lien de connexion, un code de second facteur ou une invitation ne suivent que l'adresse
  propre du compte, qui est aussi prévenue chaque fois qu'une connexion est rattachée au
  compte.
- **Une adresse appartient à un seul compte.** Celle qu'un autre compte détient, comme
  adresse propre ou comme autre adresse, est refusée, de même qu'à l'inscription ou comme
  nouvelle adresse dans le profil. Demandée depuis un profil, la réponse est la même que
  l'adresse soit libre ou prise.
- **Seule une adresse vérifiée compte.** Une autorité qui ne dit pas l'adresse vérifiée ne
  reconnaît personne par elle.

Une adresse confirmée est un moyen d'entrer dans le compte par toute autorité qui s'en
porte garante : une boîte abandonnée ou prise par un autre ouvre le compte à qui la
tient, au second facteur du compte près. Retirez les adresses qui ne sont plus celles
de la personne.

## Infra > Model : les champs que porte un compte

![L'écran Model, où se déclarent les champs que porte un compte](img/console/model.webp)

Ce que cette installation sait d'une personne et que le produit ne pouvait pas
deviner : un matricule, un centre de coût, une référence de contrat.

Chaque définition comporte un **Name** (la clé que transmet une route), un **Label**
(ce qu'affiche l'écran du compte) et un **Type** : texte, nombre, date, choix, choix
multiples, liste ou oui/non. Un champ de type **choix** reçoit aussi sa liste de valeurs,
séparées par des virgules, et c'est cette liste qui fait l'intérêt du type : elle fait
d'un centre de coût une donnée, au lieu de trois orthographes de la même chose. Un
**choix multiple** prend plusieurs valeurs dans sa liste, et une **liste** porte
plusieurs valeurs libres : les deux voyagent en tableau dans un JWT et en une ligne
séparée par des virgules dans un en-tête.

Sous chaque définition, une ligne dit comment un service la trouve : seulement par
une route qui la choisit, sous son propre nom sauf si la route la renomme. Sur l'écran
du compte, ce même nom est écrit sous chaque valeur.

Dès lors, un champ circule comme n'importe quelle autre information sur l'appelant :
cochez-le dans la section Identity d'une route : son Auth forward l'envoie à un
service, et sa section Page l'inscrit sur une page, sous le même nom.

> [!NOTE]
> **Aucun champ n'est jamais obligatoire.** Un champ défini aujourd'hui est vide sur
> tous les comptes qui existent déjà ; l'exiger bloquerait la prochaine personne qui
> ouvrirait l'un d'eux pour modifier autre chose.

Ajoutez un champ, retirez-en un, puis cliquez sur **Save** : cet écran n'a qu'un seul
bouton pour toute la liste.

## Pièges

- **Une capacité n'est pas un rôle.** Les capacités servent à administrer *cette
  console* ; les rôles sont ce que lisent vos applications. Accorder `app admin` ne
  donne aucun droit dans une application exposée par la gateway.
- **Une valeur absente de la liste d'un champ de type choix est refusée**, par un
  message qui nomme les valeurs permises. Il en va de même d'une route qui transmet un
  champ que le modèle ne définit pas.
- **Retirer un champ du modèle met fin à sa transmission.** Il ne reste pas en
  sommeil dans la route.
- **La période de validité est vérifiée à la connexion, puis revérifiée ensuite** :
  personne n'est éjecté en plein travail par une horloge, mais plus rien de nouveau ne
  s'ouvre non plus.
