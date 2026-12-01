---
title: Pilotée par un agent IA
section: Le produit
order: 7.6
summary: Un serveur MCP intégré permet à un assistant de lire et de conduire la passerelle, et d'appeler vos propres API sous n'importe quel rôle, avec un jeton limité qu'il ne copie jamais, et chaque action auditée à son nom avec un point de restauration.
---

# Pilotée par un agent IA

Mettre un outil derrière la passerelle pour une équipe, c'est une route, un
client, un rôle, un groupe et un essai, répartis sur cinq écrans. Un assistant
pourrait le faire à partir d'une phrase, mais la façon habituelle de le lui
permettre est la mauvaise : la clé d'un administrateur collée dans un fichier,
tous les droits de cet administrateur, et un journal d'audit qui écrit "admin"
pour tout ce que l'assistant a fait.

Meerkat parle lui-même le **Model Context Protocol**. Un assistant se branche
sur la passerelle, reçoit des outils qui parlent le produit plutôt que du REST
brut, et travaille dans un périmètre que vous avez choisi, chaque changement
qu'il fait étant inscrit à son propre nom.

> [!NOTE] **Toutes les éditions.**
> Le point d'entrée des agents est dans l'édition Community. Seuls les outils
> qui tirent et poussent les configurations vers un dépôt git demandent
> l'édition Enterprise, comme le dépôt lui-même.

## Branché en une commande, sans secret copié

Le point d'entrée est sur le port de la console, là où elle se trouve déjà :
aucun port à ouvrir. Il est livré éteint ; un interrupteur l'allume, et la
console donne la commande à coller pour Claude Code, Gemini CLI, Kimi CLI ou
Codex CLI, ou un bloc générique pour tout autre client.

Le premier appel ouvre votre navigateur sur la console. Vous vous connectez,
vous choisissez ce que l'agent peut faire, et l'agent repart avec un jeton que
personne n'a tapé :

- **Jusqu'où** : les planifications seulement, la lecture seule, ou tout.
- **D'où** : les plages réseau depuis lesquelles il peut appeler.
- **Révoqué en un clic**, depuis la liste des agents branchés, qui montre le
  périmètre de chacun et sa dernière utilisation.

![L'écran MCP : l'interrupteur du point d'entrée, le choix du client avec la commande à coller, et une liste d'agents branchés encore vide](img/console/mcp.webp)

## Tout le plan de contrôle

Une soixantaine d'outils répondent aux questions fréquentes avec les mots du
produit : décrire la passerelle et son édition, lister et modifier les routes,
tester où tombe une requête, gérer rôles, groupes et membres, lire le trafic,
les journaux et l'audit, lancer ou suspendre une planification, déclarer un
client OpenID et essayer une connexion, exporter ou importer une configuration
entière. Renommer un rôle réécrit les règles qui le nomment, et en supprimer un
dit ce qui pointe encore vers lui.

Pour tout le reste, trois outils atteignent **chaque endpoint qu'utilise la
console**, avec les mêmes gardes : un jeton en lecture seule le reste, et un
administrateur n'obtient rien de plus en demandant à un assistant plutôt qu'en
cliquant. Ce qui reste fermé est court et dit pourquoi : les certificats et les
clés privées, le coffre, la création de jetons de la console, les sauvegardes,
et les ports TLS qui pourraient couper l'accès à la console.

## Vos propres API, sous n'importe quel rôle

L'agent lit la description OpenAPI du service derrière une route : ses
opérations, leurs paramètres et leurs corps, et les rôles que l'application
exige. Puis il appelle le service **pour de vrai, par la passerelle**, ses
règles et l'identité qu'elle transmet, sous n'importe quel utilisateur ou rôle.
Demandez-le avec des mots :

- "Crée une commande de test pour le tenant Acme."
- "Corrige l'adresse du client 4471."
- "Prouve qu'un lecteur ne peut pas supprimer une facture."

L'agent trouve l'opération et fait l'appel. Un refus dit pourquoi : la
passerelle nomme le rôle ou le tenant qui manquait. Le service reçoit les
en-têtes d'un appel simulé : son propre journal distingue un essai du vrai
trafic.

## Chaque action au dossier

Chaque changement de l'agent s'inscrit au journal d'audit avec le nom du jeton à
côté de celui du compte, *admin, via claude-code* et non *admin*, et les appels
qu'il fait à vos services aussi. Un **point de restauration** est écrit après
chaque changement, comme pour tout autre : une erreur se défait d'un pas en
arrière ; et avant un gros changement, l'agent peut enregistrer l'état courant
sous un nom, quand vous le lui demandez.

![L'écran Access tokens : deux jetons de la console et deux jetons internes, avec leur propriétaire, leur plan, leur périmètre et leur dernière utilisation](img/console/access-tokens.webp)

## Pour aller plus loin

- [Le point d'entrée des agents](/docs/agent/overview) : les outils, ce qu'un
  jeton permet, ce qui reste fermé, appeler vos services.
- [Jetons d'accès, MCP et API](/docs/console/access-and-agents) : brancher un
  agent depuis la console.
- [Le journal d'audit](/docs/operations/audit).
- [Configuration](/docs/console/configuration) : les configurations versionnées et les points
  de restauration.
