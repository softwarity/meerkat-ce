---
title: GitHub
section: Authentification
order: 109
summary: Se connecter avec un compte GitHub, en limitant l'accès aux organisations que vous indiquez.
---

# GitHub

GitHub parle OAuth2 et non OpenID Connect. Il prouve l'existence du compte, mais il ne
signe rien : il n'y a pas de jeton d'identité à vérifier avec des clés publiées. La
confiance repose donc sur l'échange du code lui-même et sur TLS. C'est un cran en dessous
d'un fournisseur OIDC, et mieux vaut le savoir avant de placer GitHub devant une
application interne.

Disponible dans les éditions Community et Enterprise. Il convient à une gateway dont les
utilisateurs sont des développeurs que vous connaissez déjà par leur organisation GitHub.

## La mise en place

Prérequis : un compte GitHub autorisé à créer une application OAuth (pour l'application
d'une organisation, un propriétaire de cette organisation), et le nom public par lequel on
joint le plan de données, par exemple `https://apps.acme.io`.

1. Dans Meerkat, ouvrez **Infra > Authentication**, cliquez sur le bouton **+** (**New authority**) et choisissez **GitHub**. Le haut du tiroir, **Register these on the authority**, affiche les deux valeurs que demande GitHub, avec des boutons de copie.
2. Cliquez sur **Create an OAuth app on GitHub** : le formulaire de création d'une application OAuth s'ouvre chez GitHub, connecté à votre compte.
3. Chez GitHub, nommez l'application et collez les deux valeurs (tableau ci-dessous), puis **Register application**.
4. Sur la page de l'application, copiez le **Client ID**, puis **Generate a new client secret** et copiez-le : GitHub ne l'affiche qu'une fois.
5. De retour dans Meerkat, collez le **Client ID** et le **Client secret** (puis **Move into the vault**), remplissez **Allowed organisations**, et cliquez sur **Create**.
6. Activez l'interrupteur sur la ligne de l'autorité, ouvrez `https://apps.acme.io/login` dans une fenêtre privée et cliquez sur le bouton GitHub. Une première connexion arrive sur la page d'attente : rattachez le compte à un tenant et attribuez-lui des rôles dans la console.

![L'autorité GitHub : la Homepage URL et l'Authorization callback URL à donner à GitHub, le bouton Create an OAuth app on GitHub, puis le Client ID, le Client secret rangé dans le coffre-fort et les organisations autorisées](img/console/auth-provider-github.webp)

| Libellé chez GitHub | Ce qu'il faut coller |
|---|---|
| Homepage URL | l'origine de votre plan de données, `https://apps.acme.io` |
| Authorization callback URL | `https://apps.acme.io/login/github/callback` |

Les champs dans Meerkat :

| Champ | Ce qu'il faut y mettre |
|---|---|
| Client ID | celui de l'application OAuth, une chaîne comme `Ov23li...` |
| Client secret | fourni au même endroit. **Obligatoire**, contrairement à OIDC |
| Allowed organisations | séparées par des virgules, par exemple `acme-io, acme-labs` |

> [!WARNING]
> Laisser **Allowed organisations** vide laisse entrer **n'importe quel compte GitHub au
> monde**. Associé à l'auto-inscription, cela signifie que toute personne possédant un
> compte GitHub obtient un compte ici - un compte qui n'a accès à rien tant qu'un
> administrateur ne l'a pas rattaché quelque part, mais un compte tout de même.

Si l'une de vos organisations restreint les applications tierces, un propriétaire de cette
organisation approuve l'application chez GitHub, faute de quoi la connexion échoue (voir
[plus bas](#comment-se-comporte-la-restriction-par-organisation)).

## L'échange

- Portées demandées : `user:email`, plus `read:org` **uniquement si vous avez indiqué des organisations**. L'ajout de cette seconde portée amène GitHub à redemander son consentement à la personne, une fois.
- `state` est généré puis vérifié. Il n'y a **ni PKCE ni nonce** ici : les applications OAuth de GitHub ne prennent en charge ni l'un ni l'autre, et `state` est donc la seule protection contre le rejeu d'un retour.
- L'habitude qu'a GitHub de renvoyer une erreur dans une réponse `200` est prise en compte.

## Ce que lit Meerkat

| Identité | Origine |
|---|---|
| Sujet, le lien stable | l'identifiant **numérique** du compte, jamais le login - un login peut être renommé puis repris par quelqu'un d'autre |
| Identifiant | `login` |
| Nom complet | `name` |
| E-mail | l'adresse du compte, puis la liste des adresses vérifiées, en préférant l'adresse principale vérifiée |
| Groupes | `<org>` pour chaque organisation, `<org>/<team>` pour chaque équipe |

Une adresse n'est marquée **vérifiée** que si elle figure dans cette liste d'adresses
vérifiées. Si la liste ne peut pas être lue, l'adresse reste non vérifiée, ce qui signifie
qu'elle ne sera pas rapprochée d'un compte local existant. C'est voulu : rapprocher des
comptes sur la foi d'une adresse non vérifiée, c'est permettre une prise de contrôle de
compte.

Une adresse vérifiée que détient déjà un compte existant n'est pas rattachée non plus sur
la seule parole de GitHub : ce compte prouve d'abord qu'il est le sien, par un code envoyé
à son adresse et son second facteur, ou en rattachant GitHub depuis son profil. Voir
[Rattacher une autorité à un compte existant](/docs/auth/overview#rattacher-une-autorit-un-compte-existant).

Les groupes ne sont récupérés que si vous avez indiqué des organisations. Ils deviennent
des appartenances et des rôles par l'intermédiaire d'une règle de groupe définie sur un
tenant.

## Comment se comporte la restriction par organisation

Le contrôle a lieu une fois l'identité reconstituée, et avant de toucher à quoi que ce
soit en local. Une entrée correspond s'il s'agit de l'organisation elle-même ou de l'une de
ses équipes : `acme-io` et `acme-io/platform` satisfont tous deux `acme-io`. La casse est
ignorée. Dans le cas contraire, la personne est refusée, et le message lui indique quelles
organisations sont autorisées.

Si Meerkat ne parvient pas du tout à lire les organisations du compte, la connexion
**échoue** au lieu d'être traitée comme "n'appartient à aucune organisation". L'erreur
nomme la cause habituelle : une organisation qui restreint les applications tierces doit
approuver cette application OAuth.

## Test the connection

Pour GitHub, ce bouton vérifie seulement que l'URL d'autorisation répond. Il ne peut pas
valider le secret client : seule une vraie connexion le fait.
