---
title: CSS et JavaScript par route
section: Personnalisation
order: 258
summary: Ce que la gateway injecte déjà dans une page qu'elle relaie, et où arrivent votre CSS et votre JavaScript.
---

# CSS et JavaScript par route

Meerkat réécrit le HTML des routes d'interface qu'il relaie, pour y ajouter le peu de
lui-même dont le visiteur a besoin - et pour y ajouter ce que vous écrivez sur la route.

Seules les réponses HTML sont modifiées, et uniquement sur les routes **UI**. Le JSON d'une
route d'API n'est jamais réécrit.

## Ce que la gateway injecte déjà

| Quoi | Où cela arrive | Quand |
|---|---|---|
| Le bundle de traçage | au début de `<body>`, avant tout le reste | quand la route est tracée (sa section **OpenTelemetry**) |
| L'agent de page, `/meerkat/page.js` | au début de `<body>` | sur toutes les routes UI |
| Le bouton utilisateur, ou la barre du [portail](/docs/customise/portal) | au début de `<body>`, avec l'agent | selon la route et le portail |
| L'écriture du mode clair ou sombre dans le stockage de l'application | au début de `<body>`, juste avant l'agent | quand la route en déclare une ([Clair et sombre](/docs/customise/color-scheme#les-applications-qui-gardent-leur-propre-thme)) |
| Vos blocs CSS et JavaScript | là où chaque bloc le dit : début de l'en-tête, fin de l'en-tête ou fin du corps | quand la route en contient |
| Le point d'accroche de la langue | après `<head>` | quand le mécanisme de langue de la route est un script |
| Le bandeau de maintenance | après `<head>` | uniquement pour un administrateur qui a choisi de passer pendant que la gateway est en maintenance, pour vérifier une application avant de la rouvrir |

L'agent transporte la langue du visiteur, son choix du clair ou du sombre, et la surveillance
de la session. **Aucune route ne peut s'en dispenser** : une page sans agent continue de
paraître connectée des heures après la fin de la session.

L'agent et le bouton forment **une seule** injection, dans cet ordre, et c'est voulu : les
deux scripts sont différés, ils s'exécutent donc dans l'ordre du document, et l'élément du
bouton ne doit pas s'initialiser avant que l'agent ait défini ce qu'il lit. Deux insertions
distinctes arriveraient chacune juste après `<body>`, ce qui placerait la seconde en premier.

L'agent et le bouton sont placés au début du **body**, jamais dans le head. Un élément
personnalisé placé dans `<head>` le referme à l'endroit où il se trouve, et tout ce qui le
suit - le jeu de caractères, le titre et `<base href>` - se retrouve dans le body, où une telle
balise est ignorée. Une application servie sous un préfixe résoudrait alors toutes ses
URL depuis la racine.

## Votre propre CSS et votre propre JavaScript

### Ajouter un bloc

1. Ouvrez **Infra, Routes**, ouvrez la route, et vérifiez que sa case **UI** est cochée.
2. Ouvrez la section **Page**. Sous **Injections**, cliquez sur **Add** et choisissez
   **CSS, written here**, **CSS file**, **JavaScript, written here** ou **JavaScript file**.
3. Écrivez le code (**Write it**), ou téléversez le fichier.
4. Choisissez **Where** : **Start of the head**, **End of the head** ou **End of the body**. Pour
   du JavaScript, choisissez comment il s'exécute, **Runs** (ci-dessous).
5. Cliquez sur **Save**.
6. Vérifiez : ouvrez l'application à travers la gateway, affichez la source, et trouvez votre
   bloc à sa place. Un fichier est lié depuis le chemin propre de la gateway.

Sur une route UI, la section **Page** contient une liste ordonnée de blocs. Chacun est du
CSS ou du JavaScript, écrit sur place ou téléversé en fichier, et placé au début de l'en-tête,
à sa fin, ou à la fin du corps ; la liste fait l'ordre à l'intérieur de chaque place. Le CSS
écrit est transporté dans une balise `<style>`, le JavaScript écrit dans une balise
`<script>`, l'un et l'autre tels quels ; un fichier est lié depuis le chemin propre de la
gateway.

![La section Page d'une route : les rôles et les infos de l'utilisateur posés sur body, les faits que déclare Identity, puis un bloc CSS écrit sur place et un fichier JavaScript, chacun avec sa place, son interrupteur et sa corbeille](img/console/route-editor-custom.webp)

Chaque bloc a un **interrupteur** sur sa ligne. Éteint, le bloc reste sur la route - son
code ou son fichier gardé - et sort de la page, et son fichier n'est plus servi ; rallumé,
il reprend sa place. C'est le moyen d'écarter un bloc pour trouver ce qui casse une page,
sans rien supprimer.

Un bloc JavaScript dit aussi comment il s'exécute, **Runs**. Une feuille de style n'a pas ce
réglage.

| Runs | Écrit comme | Permis sur |
|---|---|---|
| **In place** | un `<script>` classique, exécuté là où il se trouve | code écrit et fichiers |
| **Deferred** | `defer` : exécuté une fois le document analysé, dans l'ordre | fichiers seulement : un navigateur l'ignore sur du code écrit |
| **Async** | `async` : exécuté dès qu'il est chargé, sans ordre garanti | fichiers seulement |
| **Module** | `type="module"` | code écrit et fichiers |

| Règle | Pourquoi |
|---|---|
| Au plus `64 KiB` chacun | c'est largement assez pour retoucher une page ; au-delà, il s'agit d'un bundle, et un bundle a sa place dans l'application |
| `</style` et `</script` sont refusés à l'enregistrement | l'un comme l'autre ferait sortir le contenu de la balise qui le transporte |

Placé au début de l'en-tête, un bloc passe **avant** les feuilles de style et les scripts
de l'application, et les règles de l'application l'emportent à spécificité égale. Placé à
la fin de l'en-tête, une feuille de style passe après elles et les surcharge : c'est là que
va une surcharge, plutôt que de recourir d'emblée à `!important`.

## Adapter le style aux rôles du visiteur

Les **rôles effectifs** de la session peuvent être inscrits dans le HTML servi, **côté
serveur**. Aucun JavaScript côté client, aucun appel de retour vers la gateway. Votre CSS peut
alors masquer ou afficher des éléments selon le rôle, avec un simple sélecteur.

Cela se règle dans la section **Page** de la route, sous **Roles on the page** : cochez **Inject
the user's roles**, et choisissez **As** :

| As | Nom par défaut | Résultat pour une personne qui détient `BILLING` et `OPS` |
|---|---|---|
| **classes on a tag** | balise `body` | `<body class="BILLING OPS">` |
| **an attribute on a tag** | `data-roles` sur `body` | `<body data-roles="BILLING OPS">` |
| **a meta tag** | `meerkat-roles` | `<meta name="meerkat-roles" content="BILLING OPS">` |

Avec les rôles en classes sur `body`, cette règle masque le bouton de remboursement à qui ne
détient pas `BILLING_ADMIN` :

```css
body:not(.BILLING_ADMIN) .refund { display: none; }
```

### Sous les noms de l'application

Sans table de correspondance, la page porte les noms du catalogue. Une route qui a un **Role
mapping** porte ceux de son application, ceux que son jeton porte pour la même personne : qui
détient `orders-admin`, rattaché à `ROLE_ADMIN`, reçoit `<body class="ROLE_ADMIN">`. Un front teste
alors les mêmes noms que l'API derrière lui, quel que soit leur nom dans le catalogue. Seuls les
rôles rattachés sont écrits, comme dans le jeton.

Un front sans spec OpenAPI à lui nomme ses rôles dans sa propre section **Role mapping** :
cochez un rôle du catalogue, et donnez-lui le nom que l'application teste. Voir [les rôles que l'application déclare](/docs/access/endpoint-security#les-rles-que-lapplication-dclare).

### Les informations de l'utilisateur

La même section inscrit les informations propres à l'utilisateur, sous **User info on the page**,
avec **Inject the user info**, en **attributes on a tag** ou en **meta tags**. Lesquelles, et sous
quels noms, c'est la section **Identity** de la route : les informations cochées là (`username`,
`userid`, `fullname`, `email`, `tenant`, `tenantid`, `timezone`, `currency`, `locale`, et les
champs personnalisés que déclare votre installation), chacune sous le nom qu'Identity lui donne,
par défaut le champ lui-même : `tenantid="acme"`. La page et le service derrière lisent un seul
vocabulaire. Un nom qu'une page ne peut pas porter en attribut, un claim nommé par une URL, revient
au nom du champ. Une information que la personne n'a pas est omise : sans fuseau choisi sur son
profil, pas d'attribut de fuseau, et la page prend celui du navigateur.

**Preview the page**, dans la même section, montre ce que porte une page pour un utilisateur
fictif : ses rôles et ses informations, sous leurs noms.

> [!NOTE]
> Avant la 1.32, la page avait sa propre liste d'informations, chacune sous son propre nom. Une
> route enregistrée ou exportée ainsi est toujours lue : sur une route dont l'Identity ne déclarait
> rien, la liste devient son Identity ; sinon Identity parle pour la page, et l'ancienne liste est
> abandonnée.

Une règle CSS qui masque un élément est une commodité, pas une protection : quiconque ouvre la
page peut l'afficher de nouveau. Ce qu'une personne a le droit de faire se décide dans la
sécurité de la route et dans l'application.

> [!WARNING]
> Une page marquée de cette façon appartient à **une seule personne**. La gateway interdit
> donc de la conserver : elle pose `no-store` et retire les en-têtes qui pourraient dire le
> contraire - `Expires`, `Pragma`, `Last-Modified`, `ETag` - quoi qu'en dise l'application
> derrière elle. Sans cela, un `public, max-age=300` - le réglage par défaut de tous les
> serveurs de fichiers statiques - conduirait un CDN, un proxy d'entreprise ou un navigateur
> partagé à servir la page d'Alice à Bob.

Une requête anonyme n'est pas marquée et conserve la politique de cache de l'application.

## Le coût

Réécrire un corps de réponse oblige à le garder en mémoire. Le plafond se règle dans
**Infra, Routes**, **Global**, **Body rewriting ceiling** : entre un et deux cent cinquante-six
MiB ; il vaut vingt par défaut.
Au-delà, la réponse est transmise **intacte et entière** : rien ne casse, l'injection ne
s'applique tout simplement pas. Ce coût se paie pour chaque requête en cours de traitement à
un instant donné : un plafond élevé se multiplie donc par le nombre de requêtes qui arrivent
en même temps.

L'inscription des rôles est conditionnée par une vérification de session peu coûteuse, si
bien que les requêtes anonymes ne mettent jamais rien en mémoire tampon.

## Ce qui manque

- **La réécriture de `<base href>`** pour tenir compte d'un préfixe retiré : rien ne la
 réécrit, et c'est pourquoi l'injection veille à ne jamais refermer le head.
- **Un point d'accroche après l'authentification** et des préréglages pour les outils
 courants : le bloc JavaScript existe, pas le code qui s'exécuterait à la connexion.
- **La réécriture des spécifications OpenAPI dans les réponses relayées** : seul le portail
 de documentation destiné aux développeurs réécrit la spécification qu'il sert.
