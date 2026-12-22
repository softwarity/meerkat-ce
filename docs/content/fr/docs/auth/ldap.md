---
title: LDAP et Active Directory
section: Authentification
order: 106
summary: Interroger directement un annuaire, avec l'identifiant et le mot de passe saisis dans le formulaire de connexion habituel.
---

# LDAP et Active Directory

> [!NOTE] **Édition Enterprise.**
> Les annuaires font partie de l'édition Enterprise. L'édition Community refuse
> d'enregistrer une autorité LDAP (`403`), et le choix *Directory* est grisé dans la
> console.

Une autorité de type annuaire reprend l'identifiant et le mot de passe saisis dans le
**formulaire de connexion habituel** et interroge elle-même l'annuaire. Aucun bouton
n'apparaît sur la page de connexion : il n'y a nulle part où envoyer le navigateur.

L'ordre est le suivant : le mot de passe local d'abord, puis, s'il est refusé, chaque
annuaire activé à tour de rôle. Une personne dont le mot de passe local et celui de
l'annuaire se trouvent être identiques n'entre par l'annuaire qu'une fois les comptes
locaux désactivés.

> [!WARNING]
> Une ligne d'annuaire peut arriver dans une édition Community par une configuration
> importée, ou par une base de données d'abord écrite par une édition Enterprise. L'édition
> Community ne contient **aucun pilote d'annuaire** : une telle autorité n'authentifie donc
> personne. La seule trace est une ligne `directory unavailable` dans le journal, et la
> personne voit le message habituel "identifiant ou mot de passe invalide". Si les comptes
> locaux sont eux aussi désactivés, le formulaire de connexion s'affiche toujours et plus
> personne ne peut entrer.

## Les champs

Ouvrez **Infra > Authentication**, cliquez sur le bouton **+** (**New authority**) et
choisissez **Directory**.

![Une autorité annuaire : Directory type, Server URL, Search base, Service account et son mot de passe tiré du coffre, User filter, Follow nested groups et la vérification du certificat](img/console/auth-provider-editor.webp)

| Champ | Ce qu'il faut y mettre |
|---|---|
| Directory type | *LDAP (OpenLDAP and others)* ou *Active Directory*. Il fixe les valeurs par défaut ci-dessous |
| Server URL | le schéma se choisit, il ne se saisit pas : `ldaps://dc1.acme.io:636` ou `ldap://...` |
| Switch to TLS before signing in (StartTLS) | `ldap://` seulement : la connexion passe en TLS avant que rien ne soit envoyé. Désactivé par défaut |
| Search base | le point de départ de la recherche, `dc=acme,dc=io` |
| Service account | le DN qui effectue la **recherche**, jamais une connexion : `cn=meerkat,ou=services,dc=acme,dc=io`. Laissez-le vide pour une recherche anonyme |
| Service password | son mot de passe, ou une référence au coffre |
| User filter | `%s` est remplacé par ce que la personne a saisi, après échappement. Vide, c'est la valeur par défaut du type d'annuaire qui s'applique |
| Follow nested groups | activé par défaut : un groupe contenu dans un groupe est pris en compte |
| Skip the certificate check (self-signed directory) | uniquement pour un annuaire au certificat auto-signé |

Ce que décide le type d'annuaire quand vous laissez vide le champ correspondant :

| | LDAP (OpenLDAP and others) | Active Directory |
|---|---|---|
| Filtre utilisateur | `(&(objectClass=inetOrgPerson)(uid=%s))` | `(&(objectClass=user)(sAMAccountName=%s))` |
| Attribut de l'identifiant | `uid` | `sAMAccountName` |
| Attribut du nom | `cn` | `displayName` |
| Attribut de l'e-mail | `mail` | `mail` |
| Lecture des groupes | une recherche sur `member` ou `uniqueMember` | l'attribut `memberOf`, puis une recherche des appartenances imbriquées |

Les noms d'attributs, la base de recherche des groupes, le filtre des groupes et
l'attribut du nom de groupe n'ont pas de champ dans la console : ils se règlent par l'API
d'administration (`PUT /api/auth-providers/<id>`) ou par un
[fichier de configuration](/docs/console/configuration), dans la `config` de l'autorité.
Tout le reste est à l'écran.

## Exemple : Active Directory

Un domaine `acme.io`, son contrôleur de domaine `dc1.acme.io`, et un compte de service
créé pour Meerkat dans une unité d'organisation `Services` :

| Champ | Valeur |
|---|---|
| Directory type | *Active Directory* |
| Server URL | `ldaps://dc1.acme.io:636` |
| Search base | `dc=acme,dc=io` |
| Service account | `cn=meerkat,ou=Services,dc=acme,dc=io` |
| Service password | le mot de passe du compte, rangé dans le coffre |
| User filter | vide : `(&(objectClass=user)(sAMAccountName=%s))`, les gens saisissent donc leur identifiant Windows |

La même autorité telle que la renvoie l'API d'administration, avec les attributs sans champ
réglés sur leurs valeurs Active Directory (un secret laissé vide dans un `PUT` conserve
celui qui est enregistré) :

```json
{
  "id": "corp-ad",
  "kind": "ldap",
  "name": "Corporate directory",
  "enabled": true,
  "config": {
    "dialect": "ad",
    "url": "ldaps://dc1.acme.io:636",
    "baseDn": "dc=acme,dc=io",
    "bindDn": "cn=meerkat,ou=Services,dc=acme,dc=io",
    "bindPassword": "${ad-bind-password}",
    "usernameAttr": "sAMAccountName",
    "emailAttr": "mail",
    "nameAttr": "displayName",
    "memberOfAttr": "memberOf",
    "groupIdAttr": "cn",
    "groupBaseDn": "ou=Groups,dc=acme,dc=io",
    "nestedGroups": true
  }
}
```

Pour que les gens saisissent `alice@acme.io` plutôt que `alice`, écrivez le filtre
utilisateur `(&(objectClass=user)(userPrincipalName=%s))`.

## Rechercher, puis s'authentifier

La séquence se résume à cela, et elle a son importance : le compte de service ne voit
jamais le mot de passe de qui que ce soit.

1. un identifiant vide **ou un mot de passe vide** est refusé d'emblée - un mot de passe vide équivaut à un bind anonyme, et un bind anonyme réussit ;
2. connexion au serveur ;
3. bind avec le compte de service, s'il y en a un de configuré ;
4. recherche dans le sous-arbre, à partir de la base de recherche et avec le filtre utilisateur, limitée à deux entrées. Aucune entrée signifie "identifiant ou mot de passe invalide". **À partir de deux entrées, la connexion est refusée** en signalant l'ambiguïté, plutôt que d'en choisir une ;
5. bind au nom de la personne, avec le DN qui vient d'être trouvé et le mot de passe qu'elle a saisi. C'est le seul usage qui est fait de ce mot de passe ;
6. nouveau bind avec le compte de service avant de lire les groupes ;
7. lecture de l'identité : le DN de l'entrée devient le sujet stable, auquel s'ajoutent l'identifiant, le nom complet, l'e-mail et les groupes.

Une adresse fournie par un annuaire est considérée comme **vérifiée** : un annuaire fait
autorité sur ses propres membres. Une connexion par annuaire dont un compte local
existant porte l'adresse peut donc lui être rattachée, mais seulement une fois que ce
compte a prouvé qu'il est le sien : voir
[Rattacher une autorité à un compte existant](/docs/auth/overview#rattacher-une-autorit-un-compte-existant).

Le nom d'un groupe est la feuille du DN, pas le DN entier :
`cn=developer,ou=groups,dc=acme,dc=io` est rapporté sous le nom `developer`. Les groupes
deviennent des appartenances et des rôles par l'intermédiaire d'une règle de groupe définie
sur un tenant.

## TLS

TLS s'applique quand l'URL commence par `ldaps://`, ou sur `ldap://` avec **StartTLS**
coché : la connexion passe en TLS avant l'authentification, avec les mêmes réglages, et un
annuaire qui ne propose pas StartTLS est refusé plutôt qu'utilisé en clair. Une adresse
`ldap://` sans StartTLS est acceptée, et la console signale sous le champ que les mots de
passe circulent en clair. La version
minimale est TLS 1.2. Il n'y a ni certificat client, ni
autorité de certification personnalisée : pour un annuaire au certificat auto-signé, la
seule option que propose l'écran, sans détour, est *Skip the certificate check*.

## Test the connection

Cliquez d'abord sur **Create** : une nouvelle autorité est créée désactivée, et le test
porte sur une autorité enregistrée. Puis rouvrez-la :

- **Test the connection**, en bas du tiroir, se connecte, s'authentifie avec le compte de service et exécute une fois votre filtre utilisateur sur un nom que personne ne porte. Il valide l'URL, le certificat, le compte de service, et que la base de recherche et le filtre sont corrects - l'essentiel de ce qui pose problème lors d'une première configuration.
- **Test**, dans le tiroir : saisissez un **Login** et cliquez sur **Look up**. Meerkat interroge l'annuaire sur cette personne avec le compte de service et sans mot de passe, et affiche ce qu'il a trouvé et ses groupes - y compris pour quelqu'un qui ne s'est jamais connecté ici.

![La section Test d'une autorité annuaire : un identifiant à rechercher, et les groupes vus à la connexion](img/console/auth-provider-test.webp)

## Vérifier que cela fonctionne

1. Activez l'interrupteur sur la ligne de l'autorité.
2. Dans une fenêtre privée, ouvrez `https://<plan-de-données>/login`. Il n'y a pas de bouton d'annuaire : saisissez l'identifiant et le mot de passe d'un utilisateur de l'annuaire dans le formulaire ordinaire.
3. Une première connexion arrive sur la page d'attente. Dans la console, le compte apparaît maintenant dans **Application > Users** : rattachez-le à un tenant et attribuez-lui des rôles (**Tenants**, le tenant, **Members**).

Les groupes rapportés par l'annuaire s'affichent sous **Seen at sign-in**, dans le tiroir
de l'autorité : ce sont les noms qu'une règle de groupe fait correspondre à des rôles.

## Deux choses que fait un annuaire, et pas une autorité par redirection

**Il revalide.** Quand une personne se connecte avec une passkey, Meerkat demande à
l'annuaire s'il la connaît toujours avant de la laisser passer. Une réponse claire "cet
objet n'existe pas" annule la connexion ; toute autre erreur signifie "impossible de poser
la question", et personne n'est déconnecté parce qu'un serveur a été momentanément
injoignable. Les fournisseurs d'identité atteints par redirection n'offrent aucun moyen de
poser cette question : ils n'annulent donc jamais une connexion par passkey.

**Il peut être la seule autorité.** Quand les comptes locaux sont désactivés et qu'un
annuaire est activé, le formulaire de connexion reste le moyen d'entrer : c'est le
formulaire de l'annuaire tout autant que celui des comptes locaux.
