---
title: SAML 2.0
section: Authentification
order: 105
summary: Envoyer les personnes vers un fournisseur d'identité qui parle SAML - ADFS, Entra ID, Okta, Shibboleth - et vérifier sa réponse signée.
---

# SAML 2.0

Une autorité SAML fait ce que fait une autorité [OIDC](/docs/auth/oidc), pour les
entreprises dont le fournisseur d'identité parle SAML : le navigateur part chez le
fournisseur, la personne s'y connecte, et le fournisseur renvoie une **assertion
signée** qui dit qui elle est. Meerkat ne voit jamais son mot de passe. Édition
Enterprise.

La connexion est initiée par la gateway : elle commence sur sa propre page, avec un
bouton par fournisseur. Une assertion que le fournisseur enverrait de lui-même, sans
demande de cette gateway, est refusée : rien ne la lierait au navigateur qui la présente.

## La mise en place

Prérequis : l'édition Enterprise, un administrateur chez le fournisseur d'identité, et le
nom public par lequel on joint le plan de données, par exemple `https://apps.acme.io`.

### 1. Commencer l'autorité

Ouvrez **Infra > Authentication**, cliquez sur le bouton **+** (**New authority**),
choisissez **SAML** et saisissez un **Name** : c'est ce que dira le bouton de la page de
connexion, par exemple `Acme ADFS`.

### 2. Déclarer Meerkat chez le fournisseur

Le haut du tiroir, **Register these on the authority**, donne trois valeurs, chacune avec
son bouton de copie :

| Libellé de la console | Ce que le fournisseur appelle | Valeur |
|---|---|---|
| **Entity ID (audience)** | Entity ID, identifiant, identifiant de partie de confiance, audience | `https://apps.acme.io/login/<id>/metadata` |
| **Assertion consumer service (reply URL)** | ACS URL, reply URL, point de terminaison | `https://apps.acme.io/login/<id>/callback` |
| **This gateway's metadata** | métadonnées du fournisseur de service | la même adresse `/metadata` |

La plupart des fournisseurs importent l'adresse des métadonnées plutôt que de faire saisir
les deux autres. Les métadonnées de la gateway disent ce qu'elle attend : des assertions
signées, renvoyées par POST (HTTP-POST). Voir les exemples [ADFS](#exemple-adfs) et
[Entra ID](#exemple-microsoft-entra-id) ci-dessous.

![Une nouvelle autorité SAML : Register these on the authority donne l'Entity ID, l'assertion consumer service et les métadonnées de la gateway, chacun avec son bouton de copie, au-dessus de l'adresse des métadonnées du fournisseur d'identité](img/console/auth-provider-saml.webp)

### 3. Donner à Meerkat les métadonnées du fournisseur

| Champ | Ce qu'il faut y mettre |
|---|---|
| **Identity provider metadata URL** | l'adresse où le fournisseur publie ses métadonnées, pour ADFS `https://<hôte adfs>/FederationMetadata/2007-06/FederationMetadata.xml`. Relues toutes les heures : un nouveau certificat de signature publié avant un renouvellement est pris en compte tout seul. Une adresse en `http` simple est acceptée, avec un avertissement sous le champ : les métadonnées peuvent être modifiées en chemin |
| **Or its metadata, pasted** | pour un fournisseur qui ne publie pas d'URL : le XML lui-même |
| **NameID format** | la façon dont le fournisseur désigne la personne : *The identity provider's choice*, `persistent`, `emailAddress` ou `unspecified` |
| **Allowed e-mail domains** | séparés par des virgules, comme pour OIDC. Vide, toutes les adresses sont acceptées |

Les attributs sont quatre champs. Vides, les noms usuels sont essayés : les URI de claims
d'ADFS et d'Entra ID, les noms courts d'Okta et de Shibboleth.

| Champ | Ce qu'il porte | Exemple |
|---|---|---|
| **E-mail attribute** | l'adresse | `email` |
| **Name attribute** | le nom complet | `displayName` |
| **Groups attribute** | les groupes, que les règles de groupe d'un tenant font correspondre à des rôles | `groups` |
| **Subject attribute** | seulement quand le NameID est transitoire : un attribut stable par lequel lier le compte | `objectGUID` |

Cliquez sur **Create** : l'autorité est créée désactivée.

### 4. Tester

Rouvrez l'autorité et cliquez sur **Test the connection**. Le test lit les métadonnées du
fournisseur et dit ce qui manque : aucun certificat de signature, ou aucun point de
connexion pour le binding HTTP-Redirect par lequel la gateway envoie ses demandes.

### 5. L'activer et se connecter une fois

Activez l'interrupteur sur la ligne de l'autorité, puis ouvrez `https://apps.acme.io/login`
dans une fenêtre privée et cliquez sur le bouton de l'autorité. Après la page du
fournisseur, vous revenez dans Meerkat, sur la page d'attente pour une première venue.
Rattachez le compte à un tenant et attribuez-lui des rôles, comme pour
[OpenID Connect](/docs/auth/oidc#6-placer-le-nouveau-compte).

## Exemple : ADFS

Dans la console de gestion AD FS :

1. **Relying Party Trusts**, **Add Relying Party Trust**, *Claims aware*.
2. **Import data about the relying party published online** : collez **This gateway's metadata**. (Si ADFS ne joint pas la gateway, saisissez les données à la main : l'**Entity ID (audience)** comme identifiant de la partie de confiance, et l'**Assertion consumer service (reply URL)** comme point de terminaison *SAML 2.0 WebSSO*.)
3. Terminez l'assistant avec la stratégie de contrôle d'accès que vous utilisez.
4. **Edit Claim Issuance Policy**, **Add Rule**, *Send LDAP Attributes as Claims* : *E-Mail-Addresses* vers *E-Mail Address*, *Display-Name* vers *Name*, *Token-Groups - Unqualified Names* vers *Group*.
5. Ajoutez une seconde règle, *Transform an Incoming Claim* : *E-Mail Address* vers *Name ID*, format *Persistent Identifier* (ou *Email*).

Dans Meerkat, l'URL des métadonnées est
`https://<hôte adfs>/FederationMetadata/2007-06/FederationMetadata.xml`, et les quatre
champs d'attributs peuvent rester vides : les URI de claims d'ADFS sont essayées.

## Exemple : Microsoft Entra ID

Dans le centre d'administration Microsoft Entra :

1. **Enterprise applications**, **New application**, **Create your own application**, *Integrate any other application you don't find in the gallery (Non-gallery)*.
2. **Single sign-on**, **SAML**. Sous **Basic SAML Configuration**, **Edit** : **Identifier (Entity ID)** = l'**Entity ID (audience)**, **Reply URL (Assertion Consumer Service URL)** = l'**Assertion consumer service (reply URL)**. Enregistrez.
3. Sous **Attributes & Claims**, gardez **Unique User Identifier (Name ID)** sur `user.userprincipalname` au format *Persistent*, ou `user.objectid`. Pour recevoir les groupes, **Add a group claim**.
4. Sous **SAML Certificates**, copiez l'**App Federation Metadata Url** : elle va dans **Identity provider metadata URL**.
5. **Users and groups** : affectez les personnes qui pourront se connecter.

## Ce que la réponse doit respecter

Tout, avec un refus au premier écart :

- **la signature**, vérifiée avec le certificat du fournisseur tiré de ses
  métadonnées - par une bibliothèque qu'exercent des milliers de déploiements, jamais à
  la main : c'est sur le "signature wrapping" que cassent les implémentations SAML ;
- **l'émetteur**, l'entity ID du fournisseur ;
- **l'audience**, l'entity ID de cette gateway ;
- **la destination et le destinataire**, l'ACS de cette gateway ;
- **la période de validité** (`NotBefore`, `NotOnOrAfter`), et un certificat expiré ;
- **la demande à laquelle elle répond** (`InResponseTo`) : celle que ce même navigateur a
  faite, gardée dans son propre cookie ;
- **un rejeu** : une assertion n'est acceptée qu'une fois. Celles déjà utilisées sont
  gardées en base jusqu'à leur expiration : un second envoi de la même est refusé sur
  toutes les instances d'un cluster.

La réponse est renvoyée depuis le site du fournisseur, et un navigateur ne joint pas le
cookie de la gateway à ce genre d'envoi. La gateway y répond donc par une page qui
renvoie la même réponse à elle-même, depuis sa propre adresse : le cookie part, et rien
de la connexion en cours n'est gardé sur le serveur.

## Qui devient la personne ici

Le compte est lié au NameID, qui doit donc être **stable**. Un NameID **transitoire**
change à chaque connexion et créerait un nouveau compte à chaque fois : il est refusé,
avec une issue - nommez un attribut stable (l'adresse, un `objectGUID`) sous **Subject
attribute**, et le compte est lié par lui.

La suite est celle de toute autorité : un premier venu crée un compte en attente, ou est
refusé, selon la politique de l'autorité ; le second facteur et les passkeys suivent ses
politiques ; les groupes qu'elle envoie sont ce qu'une règle de groupe d'un tenant
fait correspondre à des rôles. Voir [OpenID Connect](/docs/auth/oidc).

## Demandes signées, assertions chiffrées

La plupart des fournisseurs signent leurs réponses et n'attendent rien de la gateway.
Deux cas demandent sa propre paire de clés :

- **Sign the requests**, pour un fournisseur qui l'exige ;
- **les assertions chiffrées**, que la gateway lit avec la même clé.

Collez le certificat de la gateway dans **This gateway's certificate (PEM)**, et sa clé
privée dans **This gateway's private key (PEM)** - un champ secret, rangé dans le
[coffre](/docs/console/vault). Le certificat apparaît alors dans les métadonnées de la
gateway, que le fournisseur peut reprendre.
