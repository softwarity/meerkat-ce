---
title: Comment on se connecte
section: Authentification
order: 100
summary: Les autorités capables de reconnaître une personne - comptes locaux, OIDC, SAML, annuaire, GitHub - et l'ordre dans lequel se déroule une connexion.
---

# Comment on se connecte

Toutes les portes d'entrée du plan de données tiennent sur un seul écran, à raison d'une
ligne chacune : **Infra > Authentication**. Les comptes que Meerkat gère lui-même y
occupent une ligne, à côté des fournisseurs d'identité et des annuaires. Une seule liste
répond ainsi à la question "qui peut prouver son identité ici ?".

![Infra > Authentication : les comptes locaux, un annuaire d'entreprise et une autorité GitHub, chacun avec son interrupteur, sous l'interrupteur d'auto-inscription](img/console/auth-providers.webp)

Une autorité établit **qui** est la personne. Elle ne décide jamais de ce que cette
personne a le droit de faire : une première connexion crée un compte qui n'a accès à rien
tant qu'un administrateur ne l'a pas rattaché à un tenant et ne lui a pas attribué
de rôles. Cette seconde moitié relève du [contrôle d'accès](/docs/access/overview).

## Quelle page lire ?

| Vous voulez | Lisez |
|---|---|
| que les gens se connectent avec un mot de passe que Meerkat conserve | [Comptes locaux](/docs/auth/local-accounts) |
| la connexion unique de votre entreprise (Keycloak, Entra ID, Okta, Google...) | [OpenID Connect](/docs/auth/oidc), ou [SAML 2.0](/docs/auth/saml) pour ADFS et les autres fournisseurs SAML |
| que les gens se connectent avec leur mot de passe Active Directory ou LDAP | [LDAP et Active Directory](/docs/auth/ldap) |
| que des développeurs se connectent avec GitHub | [GitHub](/docs/auth/github) |
| une connexion plus forte | [Second facteur](/docs/auth/mfa) et [Passkeys](/docs/auth/passkeys) |
| qu'un script ou une tâche planifiée appelle une application | [Jetons d'API](/docs/auth/api-tokens) |
| que l'application derrière une route sache qui est l'utilisateur | [Brancher une application](/docs/auth/connect-an-application) |

## Les cinq types

| Type | À quoi il sert | Sur la page de connexion | Édition |
|---|---|---|---|
| **Comptes locaux** | les comptes que Meerkat gère lui-même, avec un mot de passe qu'il conserve | le formulaire identifiant et mot de passe | les deux |
| **OpenID Connect** | un fournisseur d'identité d'entreprise : Keycloak, Entra ID, Okta, Auth0, Google | un bouton par fournisseur | les deux |
| **SAML 2.0** | un fournisseur d'identité qui parle SAML plutôt qu'OIDC : ADFS, Entra ID, Okta, Shibboleth | un bouton par fournisseur | **Enterprise** |
| **Annuaire** | un annuaire LDAP ou un Active Directory, interrogé directement | aucun bouton : il répond au même formulaire | **Enterprise** |
| **GitHub** | un compte GitHub, limité aux organisations que vous indiquez | un bouton | les deux |

> [!NOTE]
> Kerberos - la connexion unique de Windows - n'est pas encore implémenté. Ne bâtissez
> aucune intégration dessus.

Plusieurs autorités du même type peuvent coexister - deux fournisseurs OIDC, deux
annuaires - chacune avec son nom, son bouton et ses politiques. L'autorité locale fait
exception : il n'en existe qu'une, que l'on ne peut ni créer, ni dupliquer, ni supprimer,
seulement désactiver.

Désactiver toutes les autorités est permis, et c'est parfois le bon choix : une gateway
qui ne sert que des routes publiques ne laisse personne se connecter, et la page l'indique
sans préciser quelle porte est fermée.

## Ce que porte chaque autorité

| Champ | Ce qu'il détermine |
|---|---|
| Name | le libellé du bouton sur la page de connexion |
| Identifier | le segment de l'URL de connexion, qui entre aussi dans l'adresse de retour communiquée au fournisseur. Figé après la création |
| Enabled | si l'autorité répond ou non : l'interrupteur sur sa ligne |
| Self-registration | si une personne qui se présente pour la première fois obtient un compte, ou si elle est refusée faute d'invitation |
| Exempt from Meerkat's two-factor | si Meerkat demande en plus son propre second facteur aux personnes qu'elle reconnaît |

Les paramètres de connexion - un émetteur, un secret client, une URL de serveur, un compte
de service - dépendent du type d'autorité. Chacun peut être une référence au coffre plutôt
que la valeur elle-même.

La liste, comme les boutons de la page de connexion, place les comptes locaux en premier,
puis les autres autorités par ordre alphabétique de nom. La console n'a aucun champ pour
changer cet ordre : c'est le champ `order` de l'autorité, du plus petit au plus grand,
réglé par l'API d'administration (`PUT /api/auth-providers/<id>`) ou par un fichier de
configuration.

## L'ordre dans lequel se déroule une connexion

1. **Le premier facteur.** Un mot de passe saisi dans le formulaire, une redirection vers un fournisseur, une passkey ou un [code reçu par e-mail](/docs/auth/email-code). Pour un mot de passe saisi, les comptes locaux sont interrogés en premier ; s'ils refusent, chaque annuaire activé est interrogé à son tour, dans l'ordre de la liste. Un mot de passe erroné, un identifiant inconnu et un compte désactivé reçoivent tous la même réponse.
2. **Un mot de passe à changer** - temporaire, ou expiré au regard de la politique. La session existe, mais elle reste bloquée à cette étape : toute navigation y ramène.
3. **Le second facteur**, si le compte y est soumis.
4. **Le tenant.** Si le compte n'en a aucun, la personne patiente sur [la page d'attente](/docs/auth/flow-pages#les-pages), `/account-pending`, jusqu'à ce qu'un administrateur rattache le compte à un tenant (**Tenants**, le tenant, **Members** ; ou **Application > Members** sur une gateway à un seul tenant) et lui attribue des rôles. S'il en a un seul, il est inscrit sur la session sans rien demander. S'il en a plusieurs, la personne choisit.
5. **Le groupe**, en mode groupe exclusif, quand le tenant en compte plusieurs.

Une passkey règle d'un coup les étapes un à trois : elle vaut pour les deux facteurs, et la
personne arrive directement au choix du tenant.

## La règle sur le cumul des facteurs

C'est l'autorité qui reconnaît le compte qui a le dernier mot : elle décide si Meerkat
demande ou non son propre second facteur. Une autorité où la case *Exempt from Meerkat's
two-factor* est cochée déclare que "ce fournisseur a déjà vérifié la personne", et Meerkat
ne redemande rien. Une nouvelle autorité démarre cochée.

Deux points importants :

- C'est une **déclaration, pas une preuve**. Meerkat ne lit pas les claims `acr` et `amr` qu'un fournisseur peut envoyer : rien ne vérifie donc que le fournisseur a réellement exigé un second facteur. Ne laissez la case cochée que si vous en êtes certain.
- Décochée, l'autorité n'impose pas de second facteur à elle seule : ce sont les règles de Meerkat qui décident, le réglage du compte, puis celui de l'installation. Pour que Meerkat demande son code à tous ceux qui arrivent par une autorité, exigez le second facteur pour tout le monde et décochez cette autorité. Voir [Second facteur](/docs/auth/mfa).

Un compte n'a pas de colonne *source*. Les autorités qui connaissent une personne sont
enregistrées sous forme de liens - un par autorité et par sujet. Un même compte peut donc
être ouvert à la fois par un mot de passe, par un fournisseur et par un annuaire, et une
personne qui s'est inscrite localement conserve tout lorsqu'elle passe au SSO.

## Rattacher une autorité à un compte existant

Une autorité qui se porte garante d'une adresse ne prouve pas que la personne en face
d'elle est celle qui détient le compte ici. Une première connexion par une autorité ne
**rattache donc jamais** un compte existant au seul motif que l'adresse vérifiée
correspond - pour tous les comptes, root compris. L'adresse qui correspond est l'adresse
propre du compte, ou l'une de ses
[autres adresses](/docs/console/users#les-autres-adresses-dun-compte) que personne n'a
confirmée. Une autre adresse que la personne a confirmée elle-même, connectée et par un
code lu dans cette boîte, est la seule exception : c'était la preuve, et seul le second
facteur du compte est demandé. Sinon le compte prouve d'abord qu'il est le sien :

- **Avec un relais de messagerie**, un code à six chiffres part à l'adresse du compte,
  valable dix minutes et seulement dans ce navigateur. Puis le second facteur du compte
  est demandé, s'il en a un : code d'authentification, passkey ou téléphone appairé.
  Alors seulement l'autorité est rattachée et la connexion aboutit.
- **Sans relais**, rien ne peut porter cette preuve : la page invite à se connecter avec
  le compte existant et à rattacher l'autorité depuis le profil, où Meerkat demande
  d'abord à la personne de [confirmer que c'est bien elle](/docs/auth/flow-pages#confirmer-que-cest-bien-vous).

## L'autre sens : les applications

Tout ce qui précède est la façon dont une personne prouve qui elle est **à
Meerkat**. Dire aux applications derrière les routes qui est cette personne vient
ensuite, et c'est un réglage de route : des en-têtes ou un JWT signé à chaque
requête, ou, pour une application qui tient à connecter elle-même ses utilisateurs,
Meerkat comme fournisseur OpenID (édition Enterprise). Voir
[Brancher une application](/docs/auth/connect-an-application) et
[Meerkat fournisseur OpenID](/docs/auth/oidc-provider).

## Où se configure quoi

| Écran | Ce qu'on y trouve |
|---|---|
| **Infra > Authentication** | les autorités, leurs paramètres de connexion et leurs politiques, ainsi que la valeur par défaut de l'auto-inscription |
| **Infra > Mail relay** | le relais par lequel partent les e-mails de confirmation, de réinitialisation et de second facteur |
| **Application > Security** | la politique de mot de passe, la limitation des tentatives de connexion, le second facteur, la connexion par code reçu par e-mail, les navigateurs de confiance, les passkeys, les jetons d'API personnels, la durée de vie des sessions |
| **Application > Built-in pages** | l'apparence des pages de connexion |
| **Application > Users** | les comptes eux-mêmes, et les réglages propres à chacun |
| **Infra > Access tokens**, **Application > Access tokens** | les jetons du plan de contrôle, et les jetons d'API de chacun, pour en révoquer un. Voir [Jetons d'API](/docs/auth/api-tokens) |
| **Data plane > Sessions** | qui est connecté aux applications, et mettre fin à une session. Voir [Sessions](/docs/auth/sessions#voir-les-sessions) |
