---
title: Mode développement
section: Le produit
order: 7
summary: Le poste d'un développeur rejoint le cluster et prend la place d'un service déployé, et tous ceux qui regardent l'application savent lequel, et qui le remplace.
---

# Mode développement

Toutes les équipes connaissent le problème : le cluster contient tous les
services **et toutes les données**, et reconstruire cela sur un portable est
difficile, parfois interdit. Meerkat ne copie pas l'environnement. Il permet à
un développeur de faire tourner **un service sur sa propre machine, à la place
du service déployé**, le temps de travailler dessus - tout le reste reste en
place. Le tunnel qui le permet s'appelle [plug](https://github.com/softwarity/plug).

> [!NOTE] **Édition Enterprise.**
> plug lui-même est gratuit, et tourne à côté de n'importe quelle stack. Ce que
> décrit cette page - plug intégré à Meerkat, avec une clé par développeur, et
> la substitution nommée et annoncée à tous - relève d'Enterprise. Le Swagger
> des développeurs, plus bas, est dans toutes les éditions.

## Comment cela marche

Cinq étapes : la première par les administrateurs, les autres une fois par
poste de développeur, la dernière pour vérifier que cela marche.

### 1. L'activer

Deux interrupteurs, tenus par deux administrateurs :

1. Un administrateur d'infrastructure ouvre **Infra, Plug** (`/infra/plug`),
   active **Open the developer tunnel**, puis sous **The address developers
   use** saisit l'hôte (**Host**) et le port (**Port**) publiés que les postes
   des développeurs atteignent, et clique sur **Save**. La page dit ce que fait
   le tunnel : à l'écoute, ou fermé et pourquoi.
2. Un administrateur d'application ouvre **Application, Users**
   (`/application/users`) et clique sur le badge **dev** de la ligne de chaque
   développeur. Le badge s'allume : le compte a désormais les outils du
   développeur.

![Infra, Plug : l'interrupteur du tunnel développeur, l'hôte et le port publiés, et qui détient la capacité développeur](img/console/plug.webp)

![Application, Users : chaque compte avec ses badges de capacités, le badge dev allumé pour le développeur](img/console/users.webp)

### 2. Installer plug sur le poste du développeur

Il s'installe depuis la gateway elle-même, en une commande (macOS et Linux ;
Windows, depuis Git Bash, a la sienne) :

```sh
ssh -p 22222 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null get@<gateway-host> install | sh
```

Le bouton **On a developer's machine** de Infra, Plug donne ces étapes avec
l'adresse de cette gateway déjà dedans :

![Infra, Plug, On a developer's machine : le nom du profil, puis les commandes pour installer plug, créer la paire de clés et brancher un service, toutes avec l'adresse notée pour le tunnel](img/console/dev-plug-machine.webp)

### 3. Enregistrer la clé du poste

plug crée une paire de clés pour cette gateway, et le développeur dépose sa
moitié publique sur son profil (menu utilisateur, Développeur, clé plug) :

```sh
plug keygen -p <gateway-host>
plug pubkey -p <gateway-host>
```

![La page de clé plug d'un développeur : une clé de poste déposée, affichée par son empreinte et son commentaire, à côté des commandes qui installent plug depuis cette gateway et créent la paire de clés](img/console/dev-key.webp)

### 4. Brancher un processus

Le développeur lance son service à travers plug, à la place de celui qui est
déployé :

```bash
plug -p <gateway-host> -s user-mng-service:8080:3000 npm run start
```

- `-p <gateway-host>` nomme le **profil** : l'installateur en a créé un au nom
  de l'hôte de la gateway, et `plug rn <gateway-host> mon-cluster` le renomme.
- `-s user-mng-service:8080:3000` se lit **nom du service : port qu'appelle le
  cluster : port sur votre machine**. Le cluster appelle
  `user-mng-service:8080`, et plug le renvoie vers votre `3000` local.
- Vient ensuite la commande qui lance votre service, inchangée.

Ce qui se passe alors :

- **Le poste atteint le cluster** : le service local appelle les autres
  services par leur nom, comme s'il tournait dans le cluster.
- **Le cluster atteint le poste** : `-s` déclare une **substitution**. Le
  trafic destiné à `user-mng-service` part désormais vers la machine du
  développeur, et toutes les routes qui utilisent ce service suivent d'elles-mêmes.
- **Elle dure le temps de la session** : arrêtez le processus, et le service
  déployé revient. Un redémarrage de la gateway y met fin aussi.

### 5. Vérifier que cela marche

Ouvrez l'application dans un navigateur et connectez-vous. Avant
l'application, une page dit ce qui est substitué et par qui : votre nom, avec
`user-mng-service`. Cliquez sur **Continue** : le bandeau en bas de chaque page
le redit. Un appel qui atteint votre machine apparaît dans le journal de votre
service local.

![La page affichée à la connexion pendant une substitution : chaque développeur par son nom, avec les services que sert sa machine, puis Continue](img/console/dev-plugged.webp)

![Une page d'application avec le bandeau ouvert en bas : servi depuis la machine d'un développeur, alice pour orders-api et orders-ui, bruno pour billing-ui](img/console/dev-strip.webp)

Chaque système, l'installateur Windows et le détail de chaque étape :
[Plug](/docs/operations/plug).

## Retirer un accès

La clé est attachée au compte du développeur, et la gateway la vérifie à chaque
connexion. Retirez la clé, ou la capacité développeur, et le tunnel se ferme en
quelques secondes : aucun certificat ni jeton n'a été émis qui pourrait y
survivre, il n'y a donc rien à faire expirer ni à révoquer ailleurs. La page de
profil affiche l'empreinte de la clé exactement comme OpenSSH l'affiche.

## Tout le monde voit qui sert quoi

Une substitution change la nature même de l'application que vous avez sous les
yeux. Tous ceux qui l'utilisent en sont donc avertis, avec un nom : "checkout,
par Alice" plutôt que "checkout, par quelqu'un".

- **À la connexion**, une page indique ce qui est substitué et par qui, avant
  de donner accès à l'application. Elle vient en dernier, une fois le tenant
  choisi, et ne nomme que les services derrière une route que cette connexion
  peut ouvrir : une personne que la substitution ne peut pas atteindre n'est
  pas arrêtée pour elle.
- **Pendant que vous travaillez**, un petit bandeau le rappelle sur chaque
  page, et se met à jour en direct quand une substitution commence ou s'arrête.

Les deux sont montrés plus haut, sous
[Vérifier que cela marche](#5-vrifier-que-cela-marche).

> [!NOTE]
> C'est l'intégration qui permet de nommer : chaque développeur a sa propre
> clé, donc chaque connexion dit qui se connecte. Avec Community, plug tourne
> seul à côté de la gateway, avec une seule clé partagée : une connexion prouve
> alors que l'appelant *possède* plug, pas qui il est, et Meerkat ne sait rien
> de la substitution. Voir [Une gateway](/docs/deploy/one-gateway) pour le
> fichier compose et les valeurs Helm qui ouvrent le tunnel intégré.

## Le Swagger des développeurs, servi par la gateway

La gateway voit toutes les API de l'installation, et connaît la description
OpenAPI que déclare chaque route. Meerkat en fait donc une seule page, à
l'adresse `/meerkat/apidocs`, ouverte aux développeurs et à personne d'autre -
dans toutes les éditions.

Ce n'est pas juste un Swagger UI de plus, à côté d'un service :

- **Toutes les API au même endroit**, routes désactivées comprises : un
  développeur voit ce qui existe et ce qui est en construction.
- **Rien à installer, rien qui vienne d'un CDN.** Swagger UI est dans la
  gateway : une installation sans internet a la même page, et aucune requête ne
  part vers un tiers.
- **Les appels passent par la gateway**, avec son authentification, ses règles
  d'accès et ses réécritures. Ce que montre la page est ce que le service répond
  en production, pas ce qu'il répondrait si on l'appelait directement.
- **Et surtout, vous choisissez qui appelle.** *Try it out* peut agir sous un
  **utilisateur** donné, des **groupes** ou des **rôles**, et affiche l'identité
  qui en résulte. C'est la vraie question que se pose un développeur devant une
  API protégée : "que répond-elle à quelqu'un qui n'a que ce rôle ?". Sans cela,
  il faut un compte de test par cas, et chacun finit par tester avec le sien.

![Le Swagger des développeurs sur /meerkat/apidocs : l'API Orders, une opération ouverte en Try it out, et au-dessus la barre qui appelle en tant qu'alice avec un rôle, BILLING_ADMIN, coché dans By roles](img/console/dev-apidocs.webp)

### Les API de la gateway

À côté des routes, la même page liste ce que la gateway offre elle-même aux
services placés derrière elle : les **appels planifiés**, les **comptes et
tenants**, et dans l'édition Enterprise les **notifications** et le **mail**.
Ce sont les API qu'un service appelle depuis l'intérieur du cluster, sur le plan
interne, et ce ne sont pas des routes : rien d'elles n'apparaît dans la sécurité
des endpoints, les limites de débit ni l'audit des endpoints.

Un navigateur n'atteint pas le plan interne : *Try it out* passe donc par la
page, qui remet l'appel au plan interne sous votre nom. Aucun jeton n'est
demandé : essayer est ce à quoi sert la capacité développeur. C'est un vrai
appel : un mail part, une planification est créée. Une API qu'un administrateur
a coupée répond qu'elle est coupée. Votre service, lui, présente le
justificatif que l'administrateur a choisi pour cette API ; la page non.

Un message avec des fichiers s'envoie en `multipart/form-data`, et la page
affiche alors un sélecteur de fichiers.

![La doc des développeurs sur l'API Notifications : son introduction, les deux adresses, et les opérations qu'un service appelle pour publier, retrouver, remplacer et retirer](img/console/notifications-api.webp)

Le bouton **Back** de la barre revient à la page d'où la doc a été ouverte, et
**Applications** liste les applications que votre session peut ouvrir.

La console a sa propre référence pour l'API d'administration de Meerkat,
celle qu'utilisent la console et l'[agent IA](/docs/agent/overview) :
**Meerkat, API reference** (`/system/api`).

![Meerkat, API reference dans la console : l'API d'administration, opération par opération](img/console/api-reference.webp)

## Qui est branché, et le journal

La page Application, Plug liste qui est branché sur le cluster en ce moment, run par
run, avec ce que chacun sert, et termine une session en un clic : la commande du
développeur s'arrête, et le service mis de côté revient aussitôt. Le
[journal d'audit](/docs/operations/audit) garde l'ouverture et la fin de chaque
run et chaque nom servi. Ce que le processus branché lit du workload qu'il
remplace (ses variables, ses secrets, ses volumes) n'est pas un événement à
part : c'est l'environnement normal de ce service. Voir [Plug](/docs/operations/plug).
