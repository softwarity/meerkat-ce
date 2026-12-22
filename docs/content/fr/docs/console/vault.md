---
title: Coffre
section: La console
order: 180
summary: Toutes les valeurs et tous les secrets nommés auxquels la configuration fait référence, sous la forme ${name}.
---

# Coffre

L'entrée **Vault** du rail rassemble, en un seul endroit, toutes les valeurs auxquelles
la configuration fait référence. Deux types d'entrée partagent le même espace de noms :

| Type | Relecture | Usage |
|---|---|---|
| **Secret** | Jamais. Il est chiffré au repos, et l'API indique qu'il est défini, pas ce qu'il contient | Un secret client, un mot de passe SMTP, une clé HMAC |
| **Valeur** | Oui, en clair | Une URL, un DN de base, un identifiant client - tout ce qui n'est pas secret mais change d'un environnement à l'autre |

Les deux se référencent de la même manière, par **`${name}`**, partout où un champ accepte
une référence. C'est tout l'intérêt : transformer une valeur en secret ne change rien à
ce qui pointe dessus.

![L'écran Vault : trois entrées - deux secrets et une valeur - avec leur type, leur valeur et ce qui les utilise](img/console/vault.webp)

Deux secrets, qui affichent *encrypted, never shown*, une valeur lisible en clair, et la
colonne *Used by*, qui nomme la route pointant sur chaque entrée.

## La liste

Le nom et la description, le type, la valeur (ou *encrypted, never shown*) et **Used
by**, la colonne qui permet de distinguer une entrée utilisée d'un reliquat. Un clic sur
une ligne ouvre l'éditeur ; le + crée une entrée.

Un secret que la clé maîtresse de cette gateway ne sait pas ouvrir affiche *cannot be
decrypted with this master key*, et une ligne au-dessus de la liste les compte. C'est ce
que laisse une migration faite sous une autre clé : tous les noms sont listés et aucune
valeur ne se résout. La gateway vérifie chaque secret en l'ouvrant, et ne renvoie qu'un
oui ou un non - jamais la valeur. Démarrez-la avec la clé sous laquelle les secrets ont
été scellés (`MEERKAT_VAULT_KEY`, ou `MEERKAT_VAULT_KEY_PREVIOUS` pendant une rotation),
ou saisissez à nouveau chaque valeur.

Une entrée **sans valeur** l'affiche (*no value*). C'est ce que laisse un import : une
configuration porte les noms que ses routes attendent, jamais leurs valeurs - encore moins
celle d'un secret -, donc l'import crée vide chaque entrée manquante, et elle ne se résout
en rien tant que personne ne l'a remplie. Une entrée dont la **date de rappel** est passée
affiche *expired on* et ce jour. Ces entrées passent en tête de la liste, marquées sur leur
bord gauche. Un avis au-dessus de la liste compte chaque cas, et son **Show only these**
réduit la liste à celles-là ; **Vault** porte une pastille dans le rail tant qu'il en reste
une que vous pouvez remplir.

![Le Vault après un import : deux entrées sans valeur et une entrée dont la date de rappel est passée viennent en tête, marquées sur leur bord, sous un avis qui les compte](img/console/vault-attention.webp)

**Used by** donne une pastille par sorte d'usage : une entrée que plusieurs emplacements git
partagent affiche *git location: platform, billing, storefront +2*, la liste complète au survol.

Une entrée comprend :

- **Name** - ce que désignera `${name}`.
- **Kind** - valeur ou secret, à choisir avec un bouton à bascule.
- **Value** - saisie une seule fois dans le cas d'un secret. Le champ d'un secret
  enregistré reste fermé, puisque la valeur ne revient jamais vers la console ; son
  **crayon** l'ouvre pour en saisir une nouvelle, et annuler garde le secret enregistré.
- **Description** - pour la personne qui retrouvera l'entrée dans six mois.
- **Reminder date** - le jour où le secret expire chez celui qui l'a émis. **Ce n'est
  qu'un rappel** : la gateway ne peut pas savoir qu'un jeton a été renouvelé chez le
  fournisseur, et `${name}` continue donc d'être résolu. Cette date alimente le
  [récapitulatif quotidien](/docs/console/mail-relay), qui liste les échéances proches
  et celles qui viennent de passer - jamais la valeur.

## D'où viennent les entrées

La plupart sont créées depuis le champ qui en a besoin. Un champ sensible propose
**Move into the vault** et refuse d'être enregistré sous forme littérale :
l'administrateur détient la valeur, c'est donc à lui de la ranger. Un champ qui accepte
une valeur en clair propose la même chose pour les valeurs.

L'ordre habituel est donc l'inverse de celui que vous pourriez attendre : vous
renseignez un relais de messagerie, une autorité ou un certificat, et l'entrée du coffre
en découle.

Une référence s'écrit `${`, le nom de l'entrée, puis `}`, partout où un champ en accepte une.
Ici, la route *Billing* envoie la valeur `support-email` à son service dans un en-tête
de requête : le champ contient `${support-email}`, et la gateway met
`support@acme.example` dans l'en-tête à chaque requête.

![La section Incoming de la route Billing : un filtre set-request-header dont la valeur est la référence au coffre ${support-email}](img/console/route-editor-filters.webp)

### Créer une entrée à la main

Pour une valeur qu'aucun champ ne propose de ranger, une URL que partagent plusieurs
routes par exemple :

1. Ouvrez **Vault** dans le rail et cliquez sur le bouton **+** (*New entry*).
2. Saisissez le **Name**, `support-email` : c'est ce que dira `${support-email}`.
3. Choisissez le **Kind** : **Value** pour une donnée lisible, **Secret** pour une donnée qui ne doit jamais revenir.
4. Saisissez la valeur, et une **Description** pour la personne qui la retrouvera dans six mois.
5. Cliquez sur **Save**. Vérifiez : l'entrée est dans la liste, et sa colonne **Used by** indique *not used* tant qu'aucun champ n'y fait référence.

## Le coffre sous forme de fichier

**Export** et **Import** sont les deux boutons en haut de l'écran, à côté de son
titre. **Export** écrit le coffre dans un seul fichier chiffré, protégé par une phrase secrète
que Meerkat ne conserve pas. **Import** relit un tel fichier. C'est la moitié qu'un
export de configuration ne contient jamais, et c'est elle qui permet d'amorcer un second
environnement ou de déménager une gateway.

> [!WARNING]
> Un coffre exporté ne vaut que ce que vaut sa phrase secrète, et conserver les deux au
> même endroit annule le chiffrement. Il en va de même d'un
> [snapshot](/docs/console/configuration) dont la clé maîtresse est stockée à côté de
> la base de données.

## Ce que vous pouvez voir

Le coffre se restreint de lui-même au périmètre de l'appelant : un administrateur infra
voit les entrées de l'infra, un administrateur applicatif celles de l'application.
L'écran est ouvert à quiconque administre un plan qui contient des entrées.

## Pièges

- **Une référence est publique, un littéral ne l'est jamais.** `${stripe-key}` peut
  apparaître dans un export, un diff ou une capture d'écran sans conséquence. C'est
  toute la raison d'être du coffre.
- **Un secret ne peut pas être relu**, ni par vous ni par l'API. Si vous le perdez, il
  faut le remplacer à la source.
- **Appliquer une configuration peut laisser des manques** : des entrées auxquelles
  elle fait référence et que cette gateway n'a pas. L'écran
  [Compose](/docs/console/configuration#compose) les nomme avant toute application ;
  elles sont réservées vides, à renseigner ici.
- **Supprimer une entrée utilisée** casse tout ce qui pointait dessus. Consultez
  d'abord la colonne *Used by*.
