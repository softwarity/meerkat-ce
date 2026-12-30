---
title: Le point d'entrée des agents
section: Exploitation
order: 230
summary: Meerkat parle MCP : un assistant peut ainsi lire et modifier la gateway avec des outils, plutôt qu'en devinant des appels REST.
---

# Le point d'entrée des agents

Meerkat ouvre son **plan de contrôle** (l'API qu'appelle la console elle-même, par
opposition au trafic de vos applications) à un assistant IA par **MCP** (Model Context
Protocol). L'assistant n'a pas à apprendre une API REST : il reçoit une liste d'outils, avec
leurs noms, leurs descriptions et les schémas de leurs arguments, et il les appelle.

Ce qu'un agent a le droit de faire, c'est son **périmètre** : lecture seule, ou lecture et
modification. Il se choisit au moment où l'agent est approuvé, ou vient du jeton qu'il
utilise (voir [Jetons d'accès, MCP et API](/docs/console/access-and-agents)).

## L'activer

L'endpoint est **désactivé par défaut**. Il faut le compte **root** : approuver un agent
lui donne les pouvoirs de root sur la gateway, dans le périmètre que vous choisissez.

::: steps
### Activer l'endpoint

Ouvrez **Infra, MCP** (`/infra/mcp`) et activez **Accept agents on the control plane**.
L'adresse que les agents utilisent s'affiche à côté de l'interrupteur : l'adresse de la
console elle-même, suivie de `/mcp`.

![L'écran MCP : l'interrupteur, l'adresse, un onglet par client avec sa commande, et la liste des agents connectés](img/console/mcp.webp)

### Copier la commande de votre client

Sous **Connect an agent**, choisissez votre client (Claude Code, Gemini CLI, Kimi CLI,
Codex CLI, ou Other (JSON) pour un fichier de configuration) et copiez sa commande. Pour
Claude Code :

```bash
claude mcp add --transport http -s user meerkat https://console.example.com/mcp
```

### La lancer, puis approuver dans le navigateur

Lancez la commande dans un terminal. Le premier appel ouvre cette console dans votre
navigateur, sur une page **Connect an agent** qui nomme l'agent et la machine à laquelle
part sa réponse. Connectez-vous en root si on vous le demande, choisissez **Read only**
(par défaut) ou **Read and change**, puis appuyez sur **Connect**. Aucun jeton n'est copié
nulle part.

### Vérifier qu'il répond

Demandez à l'agent de décrire la gateway. Il appelle `describe_gateway`, qui répond avec
l'édition, la version et son propre périmètre :

```json
{
  "product": "Meerkat, an app-gateway that also holds the identity of the applications behind it",
  "version": "1.24.0",
  "edition": "ee",
  "enterprise": true,
  "tenancy": "multi",
  "routes": 12,
  "users": 48,
  "tenants": 3,
  "actingAs": "admin",
  "perimeter": { "token": "Claude Code", "mayChange": false }
}
```

### Le voir dans la console

De retour sur **Infra, MCP**, l'agent figure sous **Connected agents**, avec son périmètre
et l'heure de son dernier appel. Le bouton **Disconnect** à côté de lui le coupe aussitôt.
:::

### Quand le certificat vient d'une autorité privée

Quand la console est servie en HTTPS avec un certificat signé par votre propre autorité, ou
autosigné, l'agent le refuse tant qu'il ne fait pas confiance à cette autorité. Ouvrez
**My certificate comes from a private authority** sur le même écran et choisissez votre
système : un client Node.js (Claude Code, Gemini CLI) lit `NODE_EXTRA_CA_CERTS`, les autres
utilisent les autorités du système.

```bash
echo 'export NODE_EXTRA_CA_CERTS=/path/to/ca.crt' >> ~/.zshrc && source ~/.zshrc
```

Relancez ensuite l'agent depuis un nouveau terminal.

### Quand le client ne sait pas ouvrir un navigateur

Ouvrez **My client cannot do that**. Créez un jeton de console sur **Infra, Access tokens**
(`/infra/access-tokens`, **New console token**), gardez-le dans la variable d'environnement
`MEERKAT_MCP_TOKEN`, et utilisez la commande affichée à cet endroit, qui l'envoie en
en-tête :

```bash
claude mcp add --transport http -s user meerkat https://console.example.com/mcp \
  --header "Authorization: Bearer $MEERKAT_MCP_TOKEN"
```

L'endpoint répond aussi à un simple appel HTTP avec ce jeton, ce qui est le moyen le plus
rapide de le vérifier depuis un script :

```bash
curl -X POST https://console.example.com/mcp \
  -H "Authorization: Bearer $MEERKAT_MCP_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
```

> [!NOTE] **Pas de page de navigateur.** L'endpoint refuse les appels qui portent une
> origine de navigateur. Un jeton du plan de contrôle n'est pas une session, et une page
> dans un navigateur n'a aucune raison d'en détenir un.

## Ce qu'un jeton permet de faire

Les outils que voit un appelant sont ceux que son périmètre ouvre : un agent en lecture
seule ne se voit pas proposer les outils d'écriture. Les mêmes garde-fous que dans la
console s'appliquent : la personne qui administre un domaine obtient les outils de ce
domaine, et personne n'obtient davantage en passant par un assistant plutôt qu'en cliquant.

## Un exemple d'échange

Vous demandez : *quelle route répond à GET /api/orders/42 ?* L'agent appelle
`test_routing` :

```json
{ "request": { "method": "GET", "path": "/api/orders/42" } }
```

La réponse nomme la route gagnante et ce que chaque autre route a fait de la requête (son
chemin ne correspondait pas, son hôte non plus, sa règle d'accès a refusé l'appelant). Si
la route attendue n'est pas la gagnante, sa ligne dit pourquoi. Passez `as` pour poser la
même question pour une personne donnée : la règle d'accès d'une route compte dans son
choix.

## Les outils

### Gateway et routes

| Outil | Ce à quoi il répond |
|---|---|
| `describe_gateway` | Quelle édition, quelle version, combien d'éléments de chaque sorte, et le périmètre de l'appelant. À appeler en premier. |
| `list_routes`, `get_route` | Les routes, puis l'une d'elles en entier. |
| `test_routing` | Quelle route atteindrait une requête donnée, et pourquoi. |
| `list_operations`, `call_route` | Ce que propose le service d'une route, puis un vrai appel à travers la gateway. |
| `save_route`, `delete_route` | Écrire une route et l'appliquer immédiatement. |
| `list_route_bricks` | Le catalogue des prédicats et des filtres, avec leurs paramètres. |
| `list_services` | Ce que la gateway voit tourner autour d'elle. |
| `read_traffic` | Ce qui passe en ce moment. |
| `read_logs` | Les dernières lignes du journal de la gateway, sur le nœud qui a répondu. |
| `read_audit` | Le journal d'audit, dans le périmètre de l'appelant. |

### Accès : comptes, tenants et rôles

| Outil | Ce à quoi il répond |
|---|---|
| `list_users`, `save_user` | Les comptes ; ajouter un compte local, ou changer son nom, son e-mail, sa langue, son activation ou les valeurs de ses champs personnalisés. |
| `list_tenants` | Les tenants, avec leurs champs personnalisés et le nom exact sous lequel un service lit chacun. |
| `save_tenant_fields` | Les champs d'un tenant : ses champs propres et leurs valeurs, la définition de ses champs de membre, et les valeurs des champs de tenant de l'application. |
| `list_members`, `save_member` | Les personnes d'un tenant ; faire entrer quelqu'un dans un tenant, fixer les groupes de rôles qu'il y détient et les valeurs de ses champs de membre. La liste dit à quel membre il manque une valeur. |
| `get_field_model`, `save_field_model` | Les champs personnalisés que l'application définit pour tous les comptes et tous les tenants. |
| `list_groups`, `save_group`, `delete_group` | Les groupes de rôles d'un tenant et les rôles que chacun accorde. |
| `list_roles`, `save_role`, `delete_role` | Le catalogue des rôles. Un rôle encore nommé par une règle ne peut pas être retiré. |
| `list_role_references` | Toutes les règles qui nomment un rôle : routes, politiques par endpoint, correspondances de rôles, appels planifiés. |

### Appels planifiés

| Outil | Ce à quoi il répond |
|---|---|
| `list_schedules` | Les appels planifiés : ce qui s'exécute la nuit, à quelle fréquence, au nom de qui, et comment s'est terminée la dernière exécution. |
| `list_schedule_runs` | Ce qu'a fait chaque exécution d'un appel planifié, la plus récente d'abord. |
| `pause_schedule`, `run_schedule` | Suspendre un appel planifié, le laisser repartir, ou avancer sa prochaine exécution à maintenant. |
| `describe_schedule` | Écrire à quoi sert un appel planifié, quand le service ne l'a pas dit. |
| `cancel_schedule_run` | Arrêter l'exécution en cours d'un appel planifié : close tout de suite, le service prévenu à son compte rendu suivant. |

### Configuration

| Outil | Ce à quoi il répond |
|---|---|
| `export_configuration` | Toute la configuration, sous la forme d'un document lisible. |
| `import_configuration` | Appliquer un document de configuration à cette gateway. |
| `save_configuration`, `list_configurations`, `activate_configuration` | Des configurations nommées auxquelles revenir, et le passage à l'une d'elles ; `replace` en rafraîchit une depuis l'état courant, avant un push. |
| `compose_configuration` | Une configuration composée de deux, valeur par valeur : l'aperçu, l'application ou l'enregistrement. |
| `list_git_locations`, `save_git_location` | Les dépôts git d'où une configuration se lit et où elle s'écrit. |
| `push_configuration`, `pull_configuration` | Committer une configuration enregistrée dans son dépôt ; en lire une depuis un dépôt et la garder à côté de celle qui tourne, sans l'appliquer. |

### Connexion, identité et apparence

| Outil | Ce à quoi il répond |
|---|---|
| `list_oidc_clients`, `save_oidc_client`, `try_oidc_sign_in` | Les applications qui se connectent par la gateway, et ce qu'une personne donnée y recevrait. |
| `delete_oidc_client`, `regenerate_oidc_client_secret` | Retirer un client ; remplacer le secret d'un client confidentiel (l'ancien cesse de fonctionner aussitôt). |
| `get_signing_keys`, `set_issuer`, `renew_signing_keys`, `preview_identity` | L'émetteur et les clés publiques, et ce qu'enverrait une identité en brouillon. |
| `get_settings`, `save_portal` | Les réglages globaux, et le catalogue des applications (son mode `portal`, la barre, sur l'image Enterprise seulement). |
| `get_branding`, `save_branding` | L'identité que portent les pages intégrées. |
| `list_themes` | Les palettes de couleurs, et celle qui est active. |
| `list_languages`, `read_language`, `write_language` | Les langues des pages intégrées, toutes les chaînes de l'une à côté de l'anglais, et de nouvelles formulations. |

### Notifications

| Outil | Ce à quoi il répond |
|---|---|
| `list_notifications` | Ce que les services ont envoyé à leurs utilisateurs : à quel tenant, combien l'ont reçu et lu. |
| `withdraw_notification` | Reprendre une notification : elle apparaît comme retirée sur la page de chaque destinataire. |

## Tout ce que fait la console

Les outils ci-dessus répondent bien aux questions fréquentes. Pour tout le reste,
trois outils atteignent **tout le plan de contrôle** - l'API que la console
appelle elle-même :

| Outil | Ce qu'il fait |
|---|---|
| `list_admin_api` | Les sections, puis les endpoints de l'une d'elles, avec un résumé quand la documentation de l'API en a un. |
| `read_admin_api` | Un GET, comme le ferait la console. |
| `call_admin_api` | N'importe quelle requête : créer un tenant, annuler un changement depuis l'historique, modifier un thème ou un réglage. |

Ils passent par les mêmes endpoints que la console, avec le jeton de l'agent :
la garde de l'endpoint décide, un jeton en lecture seule le reste, et le journal
d'audit nomme le jeton. Rien n'est réimplémenté, donc rien ne se désynchronise.

Ce qui reste fermé est court, et chaque refus donne sa raison :

- les **certificats** et leurs clés privées, les comptes **ACME** (en ouvrir un,
  c'est accepter les conditions d'une autorité) et les **autorités de confiance** ;
- le **coffre** : un agent travaille avec des références `${nom}`, un secret est saisi par une
  personne ;
- la création de **jetons du plan de contrôle** ;
- les **sauvegardes** (un fichier à télécharger, une copie de base) ;
- les **portes et ports TLS** et l'interrupteur qui laisse entrer les agents : un
  changement là peut couper la console. Une configuration qu'un agent importe,
  active ou restaure est refusée si elle les modifie.

## Appeler les services derrière les routes

`list_operations` lit la spec OpenAPI d'une route : chaque opération avec le
**chemin public** à appeler - le préfixe de la route ajouté quand la route le
retire - et, pour une opération, ses paramètres, son corps et ses réponses, avec
les schémas qu'ils référencent.
Chaque opération dit aussi ce que l'**application** exige pour l'appeler, quand
sa spec le dit (public, une personne connectée, ou des rôles), et les rôles
déclarés de la route viennent avec les rôles du catalogue auxquels ils sont
rattachés (voir
[Sécurité par endpoint](/docs/access/endpoint-security#les-rles-que-lapplication-dclare)) :
l'agent sait quels rôles passer à `call_route` pour être admis, ou refusé.

`call_route` envoie une vraie requête à travers la route et renvoie le statut,
les en-têtes et le corps (coupé à 64 Kio). Elle est remise en interne au plan
applicatif : tout ce que rencontre un client s'applique - la règle d'accès de la
route, la sécurité par endpoint, les filtres, les quotas, et l'identité que la
route transmet au service.

- **En tant que qui.** Par défaut l'appelant est `agent`, et porte **tous les
  rôles** du catalogue - dans l'identité que reçoit le service aussi - pour que
  l'agent d'un administrateur ne bute pas sur des droits qu'il faudrait gérer.
  `as` et `roles` font appeler en tant que quelqu'un d'autre, et `tenant` sert
  pour une route réservée à des tenants.
- **Pourquoi un refus.** Un `403` dit pourquoi dans son corps : la gateway nomme
  le rôle ou le tenant qui manque, et la raison propre d'un service revient
  telle que le service l'a écrite.
- **Pour de vrai.** Un `POST`, un `PUT` ou un `DELETE` modifie les données du
  service. L'appel est proposé à un jeton complet, jamais à un jeton en lecture
  seule, et chaque appel est écrit au journal d'audit avec le jeton qui l'a fait.
  Le service reçoit les en-têtes qui marquent un appel simulé : son propre
  journal distingue un test du trafic réel.

## Les images sont décrites, jamais transmises

Un logo ou un fond de page est stocké sous forme de data URI, et un mégaoctet de base64
occuperait plus de place dans une conversation que tout le reste d'une réponse. Les outils
de lecture renvoient donc **une ligne décrivant l'image** à la place de ses octets :

```json
"background": { "image": "<png, 45 KiB>", "fit": "cover", "dim": 30 }
```

Cela compte au moment d'écrire. Un assistant lit, modifie un champ, puis renvoie l'objet
entier : un résumé dans un champ d'image signifie donc **conserver ce qui est stocké**.
Pour changer une image, passez une URL `https` et la gateway va la chercher elle-même,
sur internet seulement : une adresse de son propre réseau (boucle locale, plage privée,
service de métadonnées d'un cloud) est refusée. Pour en retirer une, passez `"none"`.

> [!TIP]
> Il en va de même pour l'icône d'un module du portail : elle est désignée par son nom,
> pas dessinée. Passez `"storefront"` et la gateway enregistre le dessin.
