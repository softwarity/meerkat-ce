---
title: Ce qu'elle fait
section: Le produit
order: 3
summary: Toutes les capacités de la gateway, domaine par domaine, avec leur état lu dans le code.
---

# Ce qu'elle fait

Meerkat se charge de ce dont toute application a besoin et qu'aucune équipe ne
devrait écrire deux fois. Voici tout le produit, domaine par domaine.

**Enterprise** signale ce que l'image gratuite Community ne contient pas.
*en partie* signale une capacité utilisable dès aujourd'hui, dont une part,
nommée, reste à venir : ce qui manque à chacune est sur la
[feuille de route](/project/roadmap). Ce que coûte la même liste quand on l'assemble soi-même
est dans [le dossier Meerkat](/product/the-case), et ce que demande chaque
capacité sans Meerkat, ligne par ligne, dans [Ce que fait Meerkat](/docs/capabilities).

## Connexion et identité

Les pages que voient vos utilisateurs, servies par la gateway, à vos
couleurs : une quarantaine de pages qu'une gateway d'API laisse à chaque
application, écrites une fois ici. Voir [les pages intégrées](/docs/customise/built-in-pages).

**Pourquoi la gateway ?** Chaque requête traverse la gateway avant d'atteindre une application : c'est le seul endroit où l'on peut arrêter une personne, lui demander qui elle est, et la laisser passer une fois pour toutes. Connecté à la porte, un utilisateur l'est partout derrière, et aucun service ne garde de mot de passe, de second facteur ni de session à lui sur lesquels se tromper.

Pour en savoir plus : [Comment on se connecte](/docs/auth/overview), et [une seule connexion pour vos autres outils](/product/single-sign-on).

![Application, Built-in pages, Theme : six couleurs sources, le niveau de contraste et les polices, avec la page de connexion prévisualisée en sombre et en clair à côté](img/console/built-in-pages-theme.webp)

- **Entrer** : connexion par mot de passe, passkey, code par e-mail ou autorité externe ; inscription avec confirmation de l'adresse ; mot de passe oublié ; un lien expiré qui dit quoi faire ensuite.
- **Sécuriser le compte** : mise en place et vérification de l'application d'authentification, codes de secours, passkeys, navigateurs de confiance, approbation des connexions sur un téléphone.
- **Gérer son compte** : profil, mot de passe, adresse, sessions actives, historique des connexions, jetons d'API.
- **Être admis, ou non, clairement** : le choix d'un tenant et d'un groupe, une salle d'attente pour un compte sans accès, des refus qui disent pourquoi et qui contacter, une page de maintenance qui se recharge d'elle-même quand elle prend fin.
- **Sur chacune de ces pages** : 22 langues, chaque traduction corrigée ou une langue ajoutée depuis la console ; votre thème, en clair et en sombre, le contraste de chaque texte mesuré par la suite de tests ; votre logo et votre image de fond ; l'aperçu de chaque page dans la console ; des e-mails aux mêmes couleurs.
- **D'autres dispositions de page** - split, drawer, banner, bare - et la marque Meerkat retirée des pages que vous servez. **Enterprise**
- **Des thèmes faits comme dans Material Theme Builder** : six couleurs sources, trois niveaux de contraste, son fichier JSON en entrée comme en sortie, et des polices servies par la gateway elle-même, sans rien chercher sur un CDN.
- **Mots de passe** avec une politique et un historique configurables, une protection contre la force brute commune à tous les nœuds, et des messages qui ne révèlent jamais si un compte existe.
- **Second facteur TOTP** avec QR code et codes de secours, code par e-mail en solution de repli, navigateurs de confiance.
- **Second facteur imposé** globalement, par autorité ou par utilisateur. *en partie*
- **Passkeys WebAuthn** : clé de sécurité, empreinte digitale, Windows Hello, comme premier facteur. Reste à venir : récupérer un compte dont l'unique passkey est perdue. *en partie*
- **Fédération OIDC et GitHub** : Entra ID, Okta, Google, Keycloak ou tout fournisseur d'identité conforme, pour le premier facteur.
- **SAML 2.0** pour les annuaires qui n'offrent rien d'autre (ADFS, Entra ID, Okta, Shibboleth) : assertions signées, et une assertion rejouée refusée sur tous les nœuds. **Enterprise**
- **LDAP et Active Directory**, et règles de groupe : un groupe de l'annuaire, une équipe GitHub ou un claim OIDC devient une appartenance et des rôles. **Enterprise**
- **Le fournisseur OpenID de vos autres outils** : une application qui ne sait se connecter qu'à un fournisseur OpenID - la console d'un broker, une interface de base de données - connecte ses utilisateurs par la gateway. La route décide qui et avec quels rôles, le secret d'un client est tiré, fourni par l'application ou absent, et une connexion s'essaie pour n'importe qui depuis la console. [En savoir plus](/docs/auth/oidc-provider) **Enterprise**
- **Connexion par code reçu par e-mail** : un code à usage unique à la place du mot de passe, valable dix minutes dans le navigateur qui l'a demandé, et le second facteur s'applique toujours. Désactivée tant que vous ne l'activez pas. *en partie*
- **Jetons d'API**, personnels ou de machine à machine, dont le secret n'est affiché qu'une fois.
- **Comptes** avec une durée de validité en jours, des champs personnalisés propres à votre métier et transmis aux applications, et des e-mails de sécurité au titulaire du compte : après des échecs de connexion répétés, et quand le mot de passe ou l'adresse change.

## Accès et tenants

Qui accède à quoi se décide à la porte, jamais dans chaque application.

**Pourquoi la gateway ?** C'est le seul composant qui voit chaque requête et sait déjà qui l'envoie. En décidant là, une règle écrite une fois vaut pour tous les services, y compris celui écrit l'an dernier dans un autre langage ; et une requête refusée à la porte n'atteint jamais le code qui aurait pu oublier de vérifier.

Pour en savoir plus : [Authentifier et autoriser](/docs/access/overview).

![Endpoint security dans la console : chaque opération de la description OpenAPI d'une route, avec la règle qui la protège](img/console/endpoint-security.webp)

- **Rôles hiérarchiques** et groupes de rôles par tenant, cumulés ou choisis à la connexion.
- **Tenants clients** isolés par la gateway, membres administrateurs ou utilisateurs, tenant choisi à la connexion. Un tenant est gratuit ; plusieurs tenants relèvent d'**Enterprise**.
- **Accès par route** selon le tenant, le rôle et le compte ; un refus aboutit à une page qui explique, jamais à une ligne de texte.
- **Sécurité par endpoint** déduite de la spécification OpenAPI du service, et modifiée dans une console à la manière de Swagger.
- **Les rôles que l'application déclare**, lus dans sa propre spec, affichés par opération, importés au catalogue en un clic et transmis sous les noms de l'application, à ceux seulement qui les détiennent.
- **Administration déléguée, aux frontières nettes** : super-administrateur, administrateur de l'infrastructure, administrateur des applications, administrateur de tenant, et libre-service pour chaque utilisateur.
- **Plages horaires d'accès** pour toute la gateway, un tenant, un compte, un membre ou un groupe, selon le jour, la date et le fuseau horaire ; une session se termine à la fermeture de sa plage. **Enterprise**
- **Identité transmise à vos services** sous forme d'en-têtes, de `REMOTE_USER` (l'en-tête où les applications Spring et CGI lisent l'utilisateur connecté) ou d'un JWT signé (ES256, EdDSA, RS256), avec des clés publiées qui changent sans interruption ; vous choisissez les rôles que reçoit chaque service.

## Appels planifiés

La gateway appelle vos services à l'heure que vous indiquez, sans serveur de
messages à installer.

**Pourquoi la gateway ?** Un appel planifié est une requête comme une autre : il lui faut une adresse, une identité et les règles placées devant le service. La gateway a déjà les trois et tourne sur chaque nœud : elle passe l'appel sans conteneur cron, sans compte de service ni serveur de messages à côté, et garde l'historique là où se trouve le reste du trafic.

Pour en savoir plus : [Appels planifiés](/product/scheduled-calls), puis [la documentation](/docs/operations/scheduler).

![L'écran Scheduler : chaque planification avec sa cadence, sa prochaine exécution et l'issue de la dernière](img/console/scheduler.webp)

- **Une planification, c'est une route, un chemin et une cadence** : un intervalle, un calendrier cron dans un fuseau horaire, ou une date unique pour une action différée. L'appel passe par la porte d'entrée : toutes les règles placées devant le service s'y appliquent.
- **Aucun compte de service à créer** : l'appel porte les rôles que demande la planification, et atteint exactement ce qu'atteignent ces rôles. Un service peut créer et gérer ses propres planifications par l'API.
- **Fiable** : chaque appel est passé au moins une fois, avec un identifiant pour repérer les doublons, même si une gateway s'arrête en plein appel. Un long traitement rend compte de son avancement au lieu de garder une requête ouverte pendant des heures.
- **Patient avec un service qui n'est pas prêt** : les réponses qui signifient d'habitude "un peu trop tôt" sont retentées, et un service peut indiquer quand le rappeler.
- **Rien à installer** : ni serveur de messages, ni verrou ; en cluster, les appels se répartissent entre les nœuds.
- **Un écran en direct dans la console** : suspendre, lancer tout de suite, supprimer, et l'historique de chaque exécution - quand, comment elle s'est terminée, ce qui a répondu - avec une exécution en échec relancée en un clic.

## Notifier vos utilisateurs

Un service prévient ses utilisateurs, qui l'apprennent dans l'application qu'ils ont ouverte. **Enterprise** *en partie*

**Pourquoi la gateway ?** Un service sait ce qui s'est passé, mais pas qui regarde ni où. La gateway sait les deux : qui est connecté, dans quel tenant, avec quels rôles, et quelle page est ouverte devant lui, puisque c'est elle qui l'a servie. Le service dit quoi, la gateway trouve qui et où.

En savoir plus : [Notifier vos utilisateurs](/product/notifications), puis [la documentation](/docs/operations/notifications).

![Une page d'application avec le tiroir des notifications ouvert depuis la cloche de la barre de navigation : chaque message avec sa source, son heure et son action](img/console/notifications-drawer.webp)

- **Une requête du service** : un titre, un texte, un lien vers le détail et une action, désignés par le service et le chemin qu'il connaît déjà ; la gateway trouve l'adresse publique.
- **Vue là où l'on travaille** : un compteur sur le bouton de compte ou la barre de portail, un snackbar sur la page ouverte, une notification du bureau quand l'onglet est en arrière-plan, un mail si demandé, et une page qui les liste toutes.
- **Seulement à qui peut agir** : l'audience, ce sont les membres du tenant, réduits à des rôles ou à des noms, et aux personnes qui peuvent ouvrir ce vers quoi elle mène.
- **Acquittée quand il le faut** : par un lecteur pour tous, ou par chacun ; le service est rappelé à chaque acquittement, et la piste d'audit garde qui et quand.
- **Tous les tenants d'un coup** : un message, un exemplaire par tenant, et une personne membre de plusieurs ne le voit qu'une fois.
- **Activées à trois endroits** : root, l'administrateur de l'application et l'administrateur de chaque tenant, chacun pouvant les couper pour sa part.

## Vos applications sur le téléphone

L'application Meerkat met vos applications et leurs notifications sur les téléphones et les tablettes de vos utilisateurs, sans publier d'application. **Enterprise**

**Pourquoi la gateway ?** La gateway connecte déjà vos utilisateurs, sait ce que leurs accès ouvrent, sert vos pages et achemine vos notifications. Une seule application qui s'appaire avec elle, publiée par Softwarity, porte tout cela jusqu'au téléphone, et vous n'avez jamais affaire aux stores.

En savoir plus : [Meerkat Companion](/product/companion), puis [la documentation](/docs/mobile/overview).

![Application, Mobile dans la console : les pages offertes sur téléphone, dans l'ordre du menu, et le menu de l'application prévisualisé à côté](img/console/mobile-phone.webp)

- **Vos pages, connectées, sans rien publier** : un menu téléphone et un menu tablette déclarés dans la console, prévisualisés là, chacun ne voyant que ce que ses accès ouvrent, sous l'en-tête de l'application au nom et aux couleurs de la vôtre.
- **Des notifications natives** : ce que publient vos services atteint le téléphone même application fermée, scellé de bout en bout pour chaque appareil ; l'acquittement et les actions se font depuis le téléphone.
- **L'approbation des connexions** : un second facteur, deux chiffres affichés par la page de connexion, tapés sur le téléphone, signés par sa biométrie. Dans toutes les éditions, Community comprise : le téléphone passe par le relais de push de Softwarity et n'a jamais besoin de joindre la gateway.
- **Ouvrir sur mon téléphone** : la page ouverte dans le navigateur s'ouvre dans l'application, depuis une icône de téléphone dans la barre du portail ou une entrée du bouton du compte.
- **Plusieurs comptes et tenants sur un téléphone**, les compteurs de non lues, clair ou sombre et la langue dans l'en-tête de l'application, un raccourci sur l'écran d'accueil par application.
- **Appairée depuis le profil** : un QR code, puis le code affiché par le téléphone, après que la personne a confirmé que c'est bien elle ; un administrateur voit et retire les téléphones appairés.

## Routage et protection du trafic

Une API gateway complète, pilotée depuis la console.

**Pourquoi la gateway ?** Router est son premier métier, et le faire là où l'identité est connue rend les règles précises : une limite par utilisateur ou par tenant, un canari pour un rôle, une page de maintenance avec une porte pour les administrateurs, tout cela demande de savoir qui demande, ce qu'un simple proxy ignore.

Pour en savoir plus : [Les routes](/docs/concepts/routes), et ce que coûte une
requête dans [Performance](/product/performance).

![L'écran Routes : chaque route dans l'ordre, ce qu'elle reconnaît, où elle mène et si elle est active](img/console/routes-list.webp)

- **Routes modifiées à chaud**, sans redémarrage, et propagées à tous les nœuds en moins d'une seconde.
- **11 prédicats et 34 filtres** : chemin, hôte, en-tête, cookie, méthode, poids pour les déploiements canari, fenêtre horaire ; réécriture de la requête et de la réponse.
- **Limites de débit** par route, utilisateur, jeton, tenant ou adresse, avec plusieurs limites à la fois ; **quotas par endpoint** ; réponse 429 standard. En cluster, chaque nœud compte encore de son côté. *en partie*
- **Disjoncteur, timeouts** à trois niveaux, et santé des services dans la console : un cœur par route, d'après la découverte ou un test TCP, et d'après le trafic réel.
- **WebSocket, gRPC et diffusion des corps en flux** de bout en bout ; un appel gRPC est compté d'après son `grpc-status`, et non d'après le 200 qui le transporte. *en partie*
- **Découverte des services** pour Docker, Swarm et Kubernetes, à la création d'une route : l'éditeur propose les services qu'il trouve, avec leurs ports, et sur Kubernetes les namespaces qu'il peut lire.
- **Testeur de routage** : composez une requête d'exemple et voyez quelle route la prend, et pourquoi.
- **Page de maintenance** par route, ou pour toute la plateforme en un seul geste, traduite, avec une porte réservée aux administrateurs.
- **Réponse depuis un gabarit** : une route peut répondre elle-même un contenu construit à partir de l'utilisateur connecté, au format qu'attend une application - son contrat d'identité se configure au lieu de se coder.
- **Des fichiers servis par une route** : téléversez une police, une feuille de style, un script ou une image, et la route y répond sous son chemin, avec son type, un validateur pour que le navigateur ne la retélécharge que si elle change (ETag), et les en-têtes qui permettent à d'autres origines de la charger (CORS) - pour l'interface qui a besoin d'une ressource que rien derrière la gateway ne sert, hors ligne avant tout.

## Dans vos applications, sans y toucher

Ce que la gateway ajoute aux pages qu'elle sert.

**Pourquoi la gateway ?** Elle sert chaque page, elle peut donc ajouter la même chose à toutes au passage : un bouton utilisateur, un menu, une même idée de qui est connecté, sur des applications écrites par des équipes différentes dans des frameworks différents. Fait dans chaque application, c'est à refaire dans chacune, et à garder en phase pour toujours.

Pour en savoir plus : [Dans vos applications](/product/inside-your-applications), puis [ce que la gateway injecte](/docs/concepts/data-plane-chrome).

![Application, Portal dans la console : le mode Portal choisi, les réglages de la barre, et un aperçu en direct de la barre de navigation avec ses modules (Enterprise)](img/console/portal.webp)

- **Bouton utilisateur injecté** : profil, déconnexion, changement de tenant, langue, mode clair ou sombre.
- **Menu des applications** dans le bouton utilisateur, regroupé par conteneur, qui ne montre que ce qu'autorisent les droits d'accès.
- **Portail de navigation** entre vos applications, en barre ou en rail. **Enterprise**
- **Masquage de l'interface selon le rôle**, en CSS pur : la gateway écrit les rôles de l'appelant dans la page qu'elle sert, en noms de classe ou en attribut, si bien qu'une règle de feuille de style cache un bouton à qui n'a pas le rôle, dès le premier affichage.
- **Votre propre CSS et JavaScript, route par route**, écrits dans la console ou téléversés en fichiers, placés en début ou en fin de head ou en fin de body, dans l'ordre que vous choisissez.
- **Signalement d'un problème** : capture d'écran, console du navigateur, contexte technique, avec un suivi dans la console d'administration.
- **Canal temps réel** en WebSocket vers les applications, sans intégration préalable.
- **Rien de personnel dans les caches** : toute page qui porte une identité est rendue impossible à mettre en cache, quoi qu'en dise l'application.

## Sécurité de la plateforme

Les briques que l'on installe d'habitude à côté.

**Pourquoi la gateway ?** Elle tient la bordure : la connexion TLS s'y termine, les secrets dont les routes ont besoin y sont lus, les en-têtes qui protègent le navigateur y sont écrits. Intégrées, ces briques partagent une clé, une console et un journal d'audit, au lieu de trois produits à installer, mettre à jour et raccorder.

Pour en savoir plus : [Le coffre](/docs/operations/vault).

![Le coffre dans la console : secrets scellés au repos et valeurs en clair, chacun référencé par son nom](img/console/vault.webp)

- **Certificats TLS** plan par plan - générés, importés ou signés sur demande, chacun avec ses noms, un joker ou une IP - ajoutés sur la console, les applications ou le plan interne, avec des ports HTTPS ouverts à chaud.
- **Certificats automatiques** par ACME : Let's Encrypt, ZeroSSL, Google ou votre propre step-ca les émettent et les renouvellent, avec plusieurs autorités côte à côte. **Enterprise**
- **Coffre intégré** : secrets chiffrés en AES-256-GCM, référencés par leur nom dans la configuration, export chiffré, rappel avant expiration. La même clé scelle les clés TLS et les secrets TOTP, et se renouvelle par un redémarrage.
- **Redirection HTTPS et en-têtes de sécurité** : le HTTP en clair renvoyé vers HTTPS, HSTS, CSP, X-Frame-Options, Referrer-Policy, et protection CSRF pour la console.
- **Console sur un port distinct** de celui du trafic applicatif : l'administration n'est jamais exposée avec l'application.
- **Fonctionne sans accès à internet** : aucune ressource n'est chargée depuis l'extérieur, ce qui convient aux environnements isolés du réseau. La [vérification des mises à jour](/docs/operations/updates) reste coupée tant que vous ne l'activez pas.

## Exploitation

Une console qui remplace les fichiers YAML et les pipelines de configuration.

**Pourquoi la gateway ?** Chaque requête, chaque refus et chaque modification passe par elle : elle peut les compter, les journaliser et les tracer sans que chaque service le fasse de son côté. Et une moitié de l'audit ne peut s'écrire que là : les appels refusés avant d'atteindre le moindre service.

Pour en savoir plus : [Exploitation](/docs/operations/overview).

![L'écran de trafic : requêtes par seconde, latence, refus distingués des échecs, et le classement des routes](img/console/traffic.webp)

- **Configurations versionnées** : versions nommées, deux côte à côte et une troisième composée valeur par valeur, jusqu'à un champ ou un rôle d'une liste, export et import en YAML, point de reprise automatique à chaque changement. Trois à la fois en Community, autant que vous voulez en **Enterprise**.
- **Aucune modification perdue** : deux administrateurs qui modifient la même chose en même temps en sont avertis, au lieu que l'un efface l'autre sans le savoir.
- **Console vivante** : une modification faite par un administrateur apparaît sur les écrans des autres sans rechargement. *en partie*
- **Configurations dans un dépôt git** : un répertoire par plateforme dans un dépôt partagé ; un emplacement se lit à côté de ce qui tourne sans rien appliquer tant que vous ne décidez pas, un push committe le résultat vers l'emplacement que vous venez de lire, au nom de l'exploitant qui a cliqué. GitHub, GitLab, Bitbucket, Azure DevOps, Gitea ou votre propre serveur, avec un jeton rangé dans le coffre. **Enterprise**
- **Journal d'audit** de chaque action d'administration, avec les différences champ par champ, et de la sécurité des comptes - chaque connexion, chaque connexion refusée avec sa raison réelle et son adresse, chaque facteur, passkey, mot de passe ou jeton modifié par son propriétaire. En ajout seul, consultable dans la console, conservé de trois mois à cinq ans selon votre choix. *en partie*
- **Audit envoyé au collecteur** en OTLP : les événements de sécurité du plan de données, ainsi que les changements faits dans la console. **Enterprise**
- **Audit des endpoints** : un interrupteur par opération de la spécification OpenAPI d'une route, et chaque appel devient un événement d'audit. **Enterprise** *en partie*
- **Export CSV** du journal d'audit. Le format Parquet reste à livrer. **Enterprise** *en partie*
- **Tableaux de bord intégrés** : trafic, latence et échecs par route et par endpoint, sans rien installer.
- **Métriques envoyées en OTLP** au collecteur qui reçoit déjà les traces, et qui les écrit dans Prometheus - avec un tableau de bord Grafana prêt à l'emploi. **Enterprise**
- **Journaux structurés**, en JSON ou en texte, et un **journal d'accès** : une ligne par requête, refus compris, avec le compte que la gateway a authentifié et le jeton d'API quand l'appel vient d'une machine. C'est la moitié d'un audit qu'aucun service ne peut écrire, puisqu'un service ne voit jamais les appels refusés avant lui. Les deux journaux sont écrits en JSON OpenTelemetry pour votre agent, ou envoyés au collecteur (**Enterprise**). La console les affiche en direct et règle le niveau de journalisation sur tous les nœuds.
- **Traces distribuées** (W3C Trace Context) : dans toutes les éditions, chaque requête reçoit un identifiant - renvoyé à l'appelant, écrit dans le journal, affiché au pied des pages intégrées - qui **relie une ligne du journal de la gateway aux propres enregistrements de votre service**. En Enterprise, la gateway apparaît aussi dans la trace, avec son propre temps mesuré, exporte en **OTLP** vers tout collecteur OpenTelemetry, et peut faire commencer la trace dans le navigateur, au clic. **Enterprise** *en partie*
- **Cluster actif/actif** sur PostgreSQL, sans affinité de session ni nœud primaire. **Enterprise**
- **E-mails transactionnels** aux couleurs de votre thème, et récapitulatif quotidien des comptes qui arrivent à expiration.
- **Déploiement** : une seule image, un stockage embarqué par défaut, Docker, Swarm ou Kubernetes avec un chart Helm, des sondes de vie et de disponibilité, une initialisation à partir d'un fichier.
- **Images signées** : chaque image est signée avec cosign à sa construction, pour que vous puissiez vérifier d'où elle vient. *en partie*
- **Copie et déplacement de la base** : une copie cohérente de la base, téléchargée depuis la console ; la déplacer dans un serveur PostgreSQL, pour passer en cluster, relève d'**Enterprise**.

## Pour vos développeurs

Tester sur le vrai cluster sans rien déployer.

**Pourquoi la gateway ?** Elle décide déjà quel service répond à chaque requête : pour un développeur, elle peut donc envoyer cette requête vers sa machine, avec la même identité et les mêmes règles, puis la rendre au cluster quand il a fini. Le cluster ne change pas, seul le choix de la gateway change.

Pour en savoir plus : [Mode développement](/product/dev-mode).

![Une page d'application avec le bandeau développeur ouvert en bas : quels services sont servis depuis la machine de quel développeur](img/console/dev-strip.webp)

- **Du poste de travail au cluster** avec **softwarity/plug** : le service qui tourne sur la machine d'un développeur prend la place du service déployé le temps de la session, puis le cluster retrouve exactement son état d'origine. Dans n'importe quel langage, sans modifier le code, depuis Linux, macOS ou Windows. `plug`
- **plug autonome, avec Community** : plug est gratuit (licence FSL) et tourne seul, comme conteneur agent dans votre déploiement Docker, Swarm ou Kubernetes, à côté de la gateway. Meerkat n'en sait rien : ni clés de développeur, ni noms, ni annonce. `plug`
- **plug intégré à Meerkat, avec Enterprise** : le tunnel vit dans la gateway, sans rien à déployer à côté ; chaque développeur s'authentifie avec sa clé SSH, et chaque page signale qu'un service est servi depuis un poste de travail. **Enterprise** *en partie*
- **Mode de test de l'interface** : naviguez sous une identité simulée pour voir exactement ce que voit un rôle.
- **Swagger UI intégré** pour l'API de **chaque** route : les appels passent par la gateway et ses règles, et *Try it out* peut agir sous n'importe quel utilisateur, groupe ou rôle, pour voir ce que l'API répond à chacun.

## Pilotée par un agent IA

L'exploitant demande avec des mots, la gateway exécute et enregistre.

**Pourquoi la gateway ?** Un agent a besoin d'un seul endroit pour lire toute la plateforme et y agir, avec des droits que l'on peut restreindre et des actions qui sont enregistrées. La gateway est cet endroit : elle connaît chaque route, chaque rôle et chaque API, vérifie chaque appel de l'agent, et son journal d'audit garde ce qu'il a fait, sous son nom.

Pour en savoir plus : [Pilotée par un agent IA](/product/ai-agent), puis [le point d'entrée des agents](/docs/agent/overview).

![Infra, MCP dans la console : l'interrupteur qui répond aux agents, la commande qui en connecte un, et les agents connectés](img/console/mcp.webp)

- **Serveur MCP intégré** : Claude Code, Gemini CLI, Kimi CLI et Codex CLI se connectent à la gateway pour lire, tester ou modifier les routes, les rôles et les planifications, et importer une configuration entière.
- **Vos API, pilotées par l'agent** : il lit l'OpenAPI du service derrière une route - opérations, paramètres, corps, et les rôles que l'application exige - puis l'appelle pour de vrai à travers la gateway, ses règles et l'identité qu'elle transmet, sous n'importe quel utilisateur ou rôle. Demandez avec des mots de créer une commande, corriger un enregistrement ou prouver un refus : l'agent trouve l'opération et fait l'appel, et la piste d'audit le garde.
- **Connexion OAuth sans secret à recopier**, jeton à périmètre restreint (planifications seules, lecture seule ou complet, et les plages réseau d'où il peut venir), révocable en un clic.
- **Chaque action d'un agent est auditée** sous son nom, avec un point de reprise automatique pour revenir en arrière.

## Une app-gateway, et ce qui en découle

Meerkat sert **une** application composée de nombreux services : des
utilisateurs qui ont un nom, des rôles, un tenant, et une seule porte
devant l'ensemble. Cette décision explique tout le reste - pourquoi l'identité,
les rôles, les tenants et les pages de connexion sont dans le produit
plutôt qu'à côté, et pourquoi la console est un outil d'exploitant plutôt qu'un
éditeur de YAML.

Si votre besoin est d'exposer des API à des tiers - un portail pour
développeurs, une clé par partenaire, une facturation à l'appel - c'est le
travail d'une API gateway, et le dire ici vous fait gagner du temps.

> [!NOTE]
> L'anti-modèle avec lequel elle veut rompre : installer la gateway, puis
> Prometheus, puis Grafana, puis écrire du YAML pour tout. Ici, vous lancez un
> binaire, vous le configurez dans la console, vous exportez, et vous rejouez
> l'export où vous voulez.

## Quatre éditions

Community, la gratuite, est toute la gateway pour un tenant sur une
instance. Enterprise est ce dont une installation a besoin dès qu'elle
grandit : plusieurs tenants, votre annuaire d'entreprise, plusieurs
instances de la gateway derrière un même point d'entrée. Team, c'est
Enterprise pour un tenant sur une instance, et l'édition d'évaluation, c'est Enterprise avec une
mention affichée, gratuite, pour tout essayer d'abord.

La règle qui dit ce qui va de chaque côté tient en une ligne, et c'est elle
qu'il faut vérifier quand vous comparez : **jamais une brique de sécurité**.
TLS, le coffre, le second facteur, les passkeys, le journal d'audit et la
sécurité par endpoint sont dans l'image gratuite, et y resteront.

[Comparez les éditions](/product/editions), ou allez directement aux
[tarifs](/pricing/index).
