---
title: Feuille de route
section: Le projet
order: 10
summary: Ce qui est construit, ce qui reste à finir, et ce qui est volontairement absent de la liste.
---

# Feuille de route

Sur l'état du produit, c'est
[FEATURES.md](https://github.com/softwarity/meerkat-ce/blob/main/FEATURES.md), dans
le dépôt (en français), qui fait foi : une ligne par fonctionnalité, un état lu dans le code, et
une case cochée dans le commit qui livre la fonctionnalité. Cette page se contente
de lire ce tableau à voix haute.

## Construit et utilisé

Le chemin critique est complet. Une requête arrive, une route la reconnaît, des
filtres la transforment, une règle d'accès tranche, et ce qui s'est passé reste
visible après coup.

- **Le routage** : le catalogue de prédicats et de filtres, modifiable à chaud et
  appliqué dès la requête suivante. Voir les [prédicats](/docs/predicates/overview)
  et les [filtres](/docs/filters/overview).
- **Des fichiers servis par une route** : une police, une feuille de style, un
  script ou une image téléversés dans la console et servis sous le chemin de la
  route.
- **La découverte des services** : à la création d'une route, l'éditeur
  propose les services que connaissent Docker, Swarm ou Kubernetes, avec leurs
  ports.
- **L'identité** : comptes locaux, OpenID Connect, GitHub, et SAML 2.0, LDAP et
  Active Directory (Enterprise), tous testés face à de vrais serveurs. Sessions,
  jetons d'API, jetons signés transmis aux upstreams.
- **Le fournisseur OpenID de vos autres outils** (Enterprise) : une
  application qui se connecte à un fournisseur OpenID connecte ses utilisateurs
  par la gateway, la route décidant qui et avec quels rôles. Voir
  [le fournisseur OpenID](/docs/auth/oidc-provider).
- **L'accès** : un catalogue hiérarchique de rôles, des groupes par tenant,
  les tenants eux-mêmes, une règle par route, et une sécurité par endpoint
  lue dans la description OpenAPI d'un service.
- **Les plages horaires d'accès** (Enterprise) : jours, heures, dates et fuseau
  horaire, pour toute la gateway, un tenant, un compte, un membre ou un groupe ;
  une session se termine à la fermeture de sa plage.
- **Le second facteur** : TOTP avec navigateurs de confiance, et passkeys.
- **Le coffre** : des secrets scellés au repos et des valeurs en clair, tous
  référencés par leur nom. La même clé maîtresse scelle les clés TLS et les
  secrets TOTP, et un redémarrage suffit à la renouveler.
- **TLS** : les certificats générés, importés ou signés sur demande, et
  l'émission ACME (Enterprise), sérialisée pour qu'un cluster ne fasse la
  demande qu'une fois.
- **L'audit** : chaque changement d'administration, avec son auteur et le détail
  champ par champ, ainsi que la sécurité des comptes - chaque connexion, chaque
  refus avec son motif et son adresse, chaque moyen d'accès modifié par son
  titulaire.
- **La console** : toute l'administration, sur son propre port, avec le découpage
  par capacités qui décide qui en voit quelle moitié.
- **Le point d'entrée des agents** : MCP sur le plan de contrôle, soumis aux mêmes règles
  qu'un humain.
- **Le portail de navigation** (Enterprise) : une barre commune à toutes les applications que
  sert la gateway, injectée dans des pages qui n'embarquent aucune bibliothèque
  pour cela.
- **Le cluster** (Enterprise) : plusieurs instances de la gateway derrière un même PostgreSQL, qui se
  coordonnent par la base plutôt qu'entre elles.
- **Les configurations versionnées** : plusieurs coexistent, une seule est active,
  l'export et l'import bouclent la boucle, chaque changement crée un point de
  reprise, et deux configurations enregistrées se comparent.
- **Les sessions ouvertes** : sur votre profil, la liste de vos appareils
  connectés, avec *Sign out everywhere else*. Les administrateurs voient les
  sessions et y mettent fin depuis la console.
- **L'export OpenTelemetry** (Enterprise) : une seule adresse de collecteur pour
  les traces, les métriques, le journal d'audit et les journaux. Voir
  [les traces](/docs/operations/tracing).
- **Les appels planifiés** : la gateway appelle un service à intervalle
  régulier, selon un calendrier cron ou une seule fois, avec des reprises et un
  historique des exécutions. Le service les crée par l'API, depuis ses propres
  écrans ; la console les surveille et intervient au besoin. Voir
  [les appels planifiés](/docs/operations/scheduler).
- **Le journal de la gateway**, en direct dans la console, d'où son niveau se
  relève pour une demi-heure. Voir [les journaux](/docs/operations/logs).
- **Le mode développeur** (Enterprise) : le tunnel, la connexion qui s'arrête sur
  une page disant ce qui est substitué et par qui, un bandeau qui le rappelle
  pendant le travail, qui est branché et la fin d'une session, chaque run et
  chaque nom servi dans le journal d'audit. Voir [le mode
  développeur](/product/dev-mode).
- **Meerkat Companion** (Enterprise) : l'application que Softwarity publie sur
  l'App Store et Google Play, remplie par votre gateway. Une personne l'appaire
  depuis son profil, et y retrouve le menu téléphone ou tablette de vos
  applications, connectée, avec les notifications natives. L'intégrateur
  n'écrit aucun code mobile et ne passe par aucune revue de store. Voir
  [Meerkat Companion](/product/companion).
- **Approbation des connexions sur un téléphone** (toutes les éditions) : la
  même application approuve les connexions d'une personne, appairée depuis son
  profil par le relais de push, sans que le téléphone ait jamais à joindre la
  gateway. Voir [Second facteur](/docs/auth/mfa#approuver-sur-un-tlphone).

## En cours d'achèvement

Ces fonctionnalités marchent, mais ne sont pas terminées. Le tableau du dépôt
indique, ligne par ligne, ce qui manque à chacune.

- **L'audit des endpoints** (Enterprise) - un interrupteur par opération envoie
  ses appels au journal d'audit. Il reste à pouvoir choisir les champs du corps à
  conserver, et à auditer un refus prononcé avant que l'opération soit connue.
- **Les traces** - le contexte traverse la gateway et les traces partent vers
  votre collecteur. Il reste à ce que la gateway se déclare dans `tracestate`
  et `baggage`, et à relier une ligne d'audit à sa trace.
- **Les quotas** - ils se définissent par route, par endpoint et par
  consommateur - utilisateur, jeton, tenant, adresse - et un dépassement
  reçoit un 429 avec les en-têtes standard. Il manque l'écran qui montre la
  consommation, la possibilité de ralentir plutôt que de refuser, et des compteurs
  qui restent justes en cluster.
- **Notifier vos utilisateurs** (Enterprise) - un service publie, ses
  utilisateurs l'apprennent dans l'application qu'ils ont ouverte, sur leur
  bureau et par mail, et peuvent être invités à l'acquitter. Voir
  [Notifier vos utilisateurs](/docs/operations/notifications). Il manque une
  file de mails qui survive à un redémarrage, la liste de la console qui suive en
  direct une publication d'un service, des messages en plusieurs langues, et le
  désabonnement des mails.
- **Les mails** - le relais SMTP est livré, avec un gabarit unique aux couleurs
  du thème, et le récapitulatif quotidien des accès qui arrivent à échéance part
  tout seul. Il manque un gabarit par événement, chacun traduit.
- **L'identité transmise aux upstreams** - le jeton signé est émis, avec son JWKS
  publié et la rotation des clés. Il manque un endpoint d'échange qui rende un
  couple jeton d'accès / jeton de rafraîchissement, et les modes qui portent un
  secret jusqu'à l'upstream : BASIC, FORM, JWT tiers.
- **Les passkeys** - utilisables comme facteur. La récupération d'un compte dont
  l'unique passkey est perdue n'est pas encore écrite.
- **Les codes à usage unique par e-mail** - se connecter avec un code à la place
  du mot de passe est livré : désactivé par défaut, lié au navigateur qui a fait
  la demande, et jamais ouvert sur la console. Il manque le lien magique, et le
  moyen de fermer cette porte compte par compte.

## Ensuite

- **Déverrouiller Meerkat Companion par la biométrie du téléphone**
  (Enterprise) : l'application demande un visage ou une empreinte avant de
  montrer vos applications.
- **Un assistant de découverte** : la gateway sait déjà lire le socket Docker
  et un namespace Kubernetes. Il manque l'écran qui en fait "analyser, choisir un
  conteneur, obtenir une route".
- **Se connecter en tant que** : ce qu'un support fait tous les jours, et qui
  passe aujourd'hui par demander son mot de passe à quelqu'un.
- **Un cache de réponses**, puisque la gateway est déjà le seul endroit qui
  voit passer deux fois la même requête.
- **Servir une application sous un sous-chemin sans la reconstruire** : le préfixe
  est retiré à l'aller ; il reste à réécrire ce que l'application renvoie.
- **gRPC pour de bon** : la sécurité par méthode, et gRPC-Web. Les compteurs
  lisent déjà `grpc-status`.
- **HTTP/3**, le jour où le gain se mesurera au lieu de se raconter.
- **Un coffre externe** : HashiCorp Vault, les secrets Kubernetes et les secrets
  Docker, pour les installations qui en ont déjà un et n'en veulent pas un second.
- **Les signalements poussés vers GitHub, GitLab ou Jira**, plutôt que lus dans
  un écran de plus.
- **Le Web Push**, pour qu'une notification du bureau atteigne une personne, un
  exploitant d'abord, même quand aucune application n'est ouverte.

## Pas sur la liste

Kerberos et SPNEGO sont inscrits comme fonctionnalités Enterprise, et rien n'est
commencé. Aucun système de plugins n'est prévu : le catalogue de filtres est
volontairement restreint, et chaque filtre qui y figure est un filtre que nous
savons expliquer et tester.

> [!TIP]
> Ce que la suite d'intégration vérifie réellement se trouve sur la page
> [couverture de tests](/project/tests) - c'est le fichier que la suite exécute,
> pas une description de ce fichier.
