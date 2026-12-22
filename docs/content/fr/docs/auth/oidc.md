---
title: OpenID Connect
section: Authentification
order: 104
summary: Envoyer les personnes vers le fournisseur d'identité de votre entreprise - Keycloak, Entra ID, Okta, Auth0, Google - et le laisser prouver qui elles sont.
---

# OpenID Connect

Une autorité OIDC délègue le **premier facteur** à un fournisseur d'identité que votre
entreprise exploite déjà. Le navigateur part chez le fournisseur, revient avec un code,
et Meerkat l'échange contre un jeton d'identité qu'il vérifie avec les clés publiées par le
fournisseur. Rien n'est cru sur parole.

Disponible dans les éditions Community et Enterprise.

Un bouton OIDC apparaît sur la page de connexion dès que l'autorité est activée. Plusieurs
autorités OIDC peuvent cohabiter : deux fournisseurs, deux boutons.

## La mise en place

Prérequis : un compte d'administration chez le fournisseur, autorisé à créer un client
(un *enregistrement d'application* dans Entra ID), et le nom public par lequel on joint le
plan de données, par exemple `https://apps.acme.io`.

### 1. Commencer l'autorité dans Meerkat

Ouvrez **Infra > Authentication** et cliquez sur le bouton **+** (**New authority**) en bas
à droite. Choisissez **OpenID Connect** et saisissez un **Name** : c'est le libellé du
bouton sur la page de connexion, par exemple `Acme SSO`.

Le haut du tiroir, **Register these on the authority**, affiche alors la **Redirect URI**
avec un bouton de copie. Copiez-la : le fournisseur en a besoin à l'étape suivante. Elle a
la forme `/login/<identifiant>/callback`, sur l'hôte du **plan de données**, l'identifiant
étant déduit du nom (**Name and identifier** l'affiche, et il est figé une fois l'autorité
créée) :

```
https://apps.acme.io/login/acme-sso/callback
```

![Une nouvelle autorité OpenID Connect nommée Acme SSO : Register these on the authority montre la Redirect URI avec son bouton de copie, puis l'Issuer, le Client ID, le Client secret rangé dans le coffre-fort et les domaines e-mail autorisés](img/console/auth-provider-oidc.webp)

> [!WARNING]
> Cette adresse est construite à partir de l'hôte par lequel vous avez joint la gateway.
> Si vous faites la configuration via `localhost`, enregistrez plutôt le nom de domaine
> public : un fournisseur à qui l'on donne localhost renvoie tout le monde vers une machine
> qui n'est pas la leur. Le tiroir le signale sous l'adresse.

Les boutons de connexion apparaissent aussi sur la page de connexion de la console, sur le
port d'administration. Une connexion commencée là revient sur **cet** hôte, ce qui fait une
autre redirect URI. Pour avoir le SSO sur la console aussi, déclarez les deux adresses
chez le fournisseur.

### 2. Créer le client chez le fournisseur

Créez un client **confidentiel** (avec un secret) utilisant le flux standard par code
d'autorisation, collez la Redirect URI comme seule adresse de retour autorisée, et
vérifiez qu'il peut demander les portées `openid profile email`. Notez trois valeurs :
l'**émetteur**, le **client ID** et le **secret client**. Les exemples
[Keycloak](#exemple-keycloak) et [Entra ID](#exemple-microsoft-entra-id) ci-dessous donnent
les clics exacts.

Les émetteurs ont cette forme :

| Fournisseur | Émetteur |
|---|---|
| Keycloak | `https://sso.acme.io/realms/main` |
| Microsoft Entra ID | `https://login.microsoftonline.com/<directory-id>/v2.0` |
| Okta | `https://acme.okta.com/oauth2/default` |
| Auth0 | `https://acme.eu.auth0.com` |
| Google | `https://accounts.google.com` |

L'émetteur est l'adresse qui précède `/.well-known/openid-configuration` : ouvrez
`<émetteur>/.well-known/openid-configuration` dans un navigateur, et l'`issuer` qu'il
affiche est la valeur à saisir.

### 3. Remplir l'autorité

De retour dans le tiroir :

| Champ | Ce qu'il faut y mettre |
|---|---|
| Issuer | l'émetteur du fournisseur, d'après le tableau ci-dessus |
| Client ID | le client que le fournisseur vous a attribué |
| Client secret | son secret. Collez-le, puis cliquez sur **Move into the vault** : un secret saisi en clair bloque **Create** tant qu'il n'est pas rangé, et le champ contient alors une référence comme `${acme-sso-secret}` |
| Allowed e-mail domains | séparés par des virgules, par exemple `acme.io`. Vide, toutes les adresses connues du fournisseur sont acceptées |

Cliquez sur **Create**. Une nouvelle autorité est créée **désactivée**.

La liste des domaines autorisés est comparée, sans tenir compte de la casse, à ce qui suit
le dernier `@`, et le `@` initial est facultatif dans la liste : `acme.io` et `@acme.io`
fonctionnent tous les deux. Quand la liste n'est pas vide et que le fournisseur ne renvoie
aucune adresse, la connexion est refusée plutôt qu'acceptée. La barre oblique finale de
l'émetteur est retirée : `https://acme.eu.auth0.com/` et `https://acme.eu.auth0.com`
désignent la même autorité.

### 4. Tester la connexion

Rouvrez l'autorité et cliquez sur **Test the connection**, en bas du tiroir. Le test lit le
document de découverte et les clés de signature : "The authority answered" signifie que
l'émetteur est juste et joignable. Il ne vérifie pas le secret client, que seule une vraie
connexion met à l'épreuve.

### 5. L'activer et se connecter une fois

Activez l'interrupteur sur la ligne de l'autorité. Puis, dans une fenêtre privée, ouvrez
`https://apps.acme.io/login` : un bouton au nom de l'autorité figure sous le formulaire.
Cliquez dessus, connectez-vous chez le fournisseur, et vous revenez dans Meerkat.

Une première connexion crée un compte qui n'a encore accès à rien : la personne arrive sur
la page d'attente. Un refus donne sa cause sur la page et dans le journal de la gateway ;
les plus courantes sont une redirect URI qui ne correspond pas au caractère près, ou un
secret client erroné.

### 6. Placer le nouveau compte

Le compte apparaît maintenant dans **Application > Users**. Rattachez-le à un tenant et
attribuez-lui des rôles (**Tenants**, le tenant, **Members** ; ou **Application > Members**
sur une gateway à un seul tenant). À la page suivante, les applications s'ouvrent. Pour le
faire pour tous ceux qui arrivent par ce fournisseur, écrivez plutôt une règle de groupe :
voir [Qui la personne devient ici](#qui-la-personne-devient-ici).

## Exemple : Keycloak

Dans la console d'administration de Keycloak, dans le realm où vivent vos utilisateurs :

1. **Clients**, **Create client**. **Client type** *OpenID Connect*, **Client ID** `meerkat`, puis **Next**.
2. **Client authentication** *On* (un client confidentiel), **Standard flow** coché, puis **Next**.
3. **Valid redirect URIs** : la Redirect URI copiée depuis Meerkat, `https://apps.acme.io/login/acme-sso/callback`. **Save**.
4. Onglet **Credentials** : copiez le **Client secret**.
5. L'émetteur est `https://<hôte keycloak>/realms/<realm>` ; **Realm settings**, **Endpoints**, *OpenID Endpoint Configuration* ouvre le document de découverte qui le nomme.

Les portées `profile` et `email` sont des portées par défaut d'un nouveau client Keycloak :
`openid profile email` fonctionne tel quel. Keycloak n'envoie aucun groupe par défaut :
pour les recevoir, ouvrez les **Client scopes** du client, sa portée dédiée
(`meerkat-dedicated`), **Add mapper**, **By configuration**, **Group Membership**, avec
**Token Claim Name** `groups` et **Full group path** désactivé.

## Exemple : Microsoft Entra ID

Dans le centre d'administration Microsoft Entra :

1. **App registrations**, **New registration**. Un nom, **Accounts in this organizational directory only**.
2. **Redirect URI** : plateforme **Web**, la Redirect URI copiée depuis Meerkat. **Register**.
3. Sur la page **Overview**, copiez l'**Application (client) ID** et le **Directory (tenant) ID**.
4. **Certificates & secrets**, **New client secret** : copiez sa **Value** (pas le *Secret ID*) ; elle n'est affichée qu'une fois.
5. L'émetteur est `https://login.microsoftonline.com/<Directory (tenant) ID>/v2.0`.

Pour recevoir les groupes, **Token configuration**, **Add groups claim** : Entra envoie
les identifiants d'objet des groupes dans `groups`. Entra ne dit pas si une adresse est
vérifiée : une première connexion par Entra n'est donc jamais rattachée à un compte
existant par l'adresse, et la personne rattache Entra ID depuis son profil.

## Ce qui est vérifié au retour

Chaque connexion fait l'objet d'une vérification complète, sans rien présumer :

- le document de découverte est lu à `<issuer>/.well-known/openid-configuration` et mis en cache pendant une heure ; les clés de signature viennent de son `jwks_uri` et sont mises en cache pendant quinze minutes ;
- `state` doit correspondre à celui que Meerkat a généré, et **PKCE** (`S256`) est toujours envoyé, avec ou sans secret ;
- la signature du jeton d'identité est vérifiée avec les clés publiées - un `alg` valant `none` est refusé d'office ;
- `iss` doit être l'émetteur configuré, l'audience doit contenir le Client ID, `exp` doit être dans le futur et `nonce` doit correspondre.

Si le fournisseur ne renvoie pas d'`id_token`, le message le dit clairement : vérifiez que
la portée `openid` est accordée.

## Les claims

| Identité | Claim | Modifiable |
|---|---|---|
| Sujet, le lien stable avec le compte | `sub` | non |
| E-mail | `email` | non |
| Adresse garantie par le fournisseur | `email_verified` | non |
| Nom complet | `name` | non |
| Identifiant | `preferred_username`, à défaut `email` | oui, `usernameClaim` |
| Groupes | `groups` | oui, `groupsClaim` |

Les portées demandées sont par défaut `openid profile email`.

`usernameClaim`, `groupsClaim`, `scopes` et `useUserinfo` - ce dernier complète les
claims absents du jeton avec ce que renvoie l'endpoint *userinfo* du fournisseur - n'ont pas
de champ dans la console. Ils vivent dans la `config` de l'autorité, telle que la renvoie
`GET /api/auth-providers` sur le port d'administration :

```json
{
  "id": "acme-sso",
  "kind": "oidc",
  "name": "Acme SSO",
  "enabled": true,
  "config": {
    "issuer": "https://sso.acme.io/realms/main",
    "clientId": "meerkat",
    "clientSecret": "${acme-sso-secret}",
    "allowedDomains": ["acme.io"],
    "scopes": ["openid", "profile", "email", "groups"],
    "usernameClaim": "upn",
    "groupsClaim": "roles",
    "useUserinfo": true
  },
  "mfaExempt": true
}
```

Pour les changer, renvoyez l'objet entier avec `PUT /api/auth-providers/acme-sso` et un
[jeton du plan de contrôle](/docs/auth/api-tokens#jetons-du-plan-de-contrle), ou modifiez
l'autorité dans un [fichier de configuration](/docs/console/configuration). Un secret
laissé vide dans le corps conserve celui qui est enregistré.

## Qui la personne devient ici

Une identité venue d'un fournisseur est rapprochée d'un compte local dans cet ordre :

1. un **lien existant** pour cette autorité et ce `sub` - la réponse stable ;
2. un compte portant la **même adresse**, mais seulement si le fournisseur déclare cette adresse vérifiée, et **seulement une fois que ce compte a prouvé qu'il est le sien** : un code envoyé à l'adresse du compte, puis son second facteur s'il en a un. Sans relais de messagerie, la personne est invitée à se connecter avec le compte existant et à rattacher l'autorité depuis le profil. Une adresse non vérifiée n'est jamais rapprochée : ce serait permettre une prise de contrôle de compte ;
3. un nouveau compte, si cette autorité est autorisée à en créer.

Rien n'est rattaché sur la seule parole du fournisseur, pour aucun compte, root compris :
voir [Rattacher une autorité à un compte existant](/docs/auth/overview#rattacher-une-autorit-un-compte-existant).

Le lien est enregistré par autorité : une personne qui s'est inscrite avec un mot de passe
local et qui passe ensuite au SSO conserve donc son compte, ses tenants et ses rôles.
Un compte n'a pas de colonne *source* : il peut être connu de plusieurs autorités à la
fois, et la personne peut se connecter par n'importe laquelle.

Un compte tout juste créé n'a accès à **rien**. Il arrive dans la salle d'attente et y
reste jusqu'à ce qu'un administrateur le rattache à un tenant et lui attribue des
rôles.

Les groupes que rapporte le fournisseur sont enregistrés sur le lien. Ils ne deviennent des
appartenances et des rôles que par l'intermédiaire d'une **règle de groupe** définie sur
un tenant.

> [!NOTE] **Édition Enterprise.**
> L'écriture des règles de groupe - ce qui transforme un claim en appartenance et en
> rôles - fait partie de l'édition Enterprise. Les lire et les supprimer ne sont pas
> soumis à cette restriction.

## Les deux politiques

En bas du tiroir :

**Self-registration** - *Allowed*, *Refused*, ou hérité de l'interrupteur de l'application.
*Refused* signifie que seules les personnes déjà liées peuvent entrer : une personne qui
se présente pour la première fois est refusée avec le message "non invité", au lieu de
recevoir un compte.

**Exempt from Meerkat's two-factor** - cochée, cette case dispense du second facteur
propre à Meerkat les personnes arrivées par cette autorité : le fournisseur les a déjà
vérifiées, et demander deux fois est une contrainte, pas une protection. Une nouvelle
autorité démarre cochée.

> [!WARNING]
> Décochée, la case n'impose pas de second facteur à elle seule. Ce qui décide, c'est
> alors le réglage du compte et, à défaut, le réglage global dans **Application >
> Security**. Pour que Meerkat demande son propre code à tous ceux qui arrivent par ce
> fournisseur, exigez le second facteur pour tout le monde et laissez la case décochée.

Et cette dispense est une **déclaration**, pas une preuve. Meerkat ne lit pas les claims
`acr` et `amr` : il ne peut donc pas savoir si le fournisseur a réellement demandé un
second facteur. Ne laissez la case cochée que si vous en êtes certain.

Dans l'API d'administration et dans un fichier de configuration, la case s'appelle
`mfaExempt`.
