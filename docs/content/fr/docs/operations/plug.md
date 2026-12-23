---
title: Plug
section: Exploitation
order: 228
summary: Ouvrir le tunnel développeur, indiquer son adresse aux développeurs, et ce qu'ils exécutent sous macOS, Linux et Windows.
---

# Plug

[plug](https://github.com/softwarity/plug) fait tourner le processus local d'un développeur
comme s'il était membre du cluster. Son service répond sous son vrai nom et joint les autres
par le leur : pas de port-forward, pas de modification du code. Si un service du même nom est
déjà déployé, il est mis de côté le temps de la session, puis rétabli. À quoi cela sert, et
comment tous ceux qui regardent l'application apprennent qui la sert, est expliqué sur la
page [Mode développement](/product/dev-mode). Cette page-ci explique comment ouvrir le
tunnel et comment installer plug ; tout ce que plug fait par ailleurs - les profils,
plusieurs clusters à la fois, les volumes, les environnements - se trouve dans
[la documentation de plug](https://plug.softwarity.dev/).

> [!NOTE] **Édition Enterprise.**
> Le tunnel est intégré à l'image Enterprise, de même que le client plug qu'il distribue :
> plug **{{plug.version}}**.

## Deux conditions, deux responsables

Le tunnel fonctionne quand il est ouvert, et sert les comptes autorisés à développer :

| quoi | où | qui en décide | ce qu'il détermine |
|---|---|---|---|
| Open the developer tunnel | **Infra, Plug** | l'administrateur de l'infrastructure | un port ouvert sur le cluster, et les droits du déploiement sur celui-ci (socket Docker, rôle Kubernetes) |
| La capacité `dev` | **Application, Users** | l'administrateur de l'application | qui peut se brancher, avec le reste de l'outillage développeur ; root le peut toujours |

L'interrupteur du tunnel est **désactivé à la livraison**. Ces deux interrupteurs décident,
sur une gateway de production comme ailleurs.

Tant que le tunnel est fermé, on ne propose pas au développeur de déposer une clé : la page
n'existe pas, et le menu utilisateur ne l'affiche pas. Une clé pour une porte qui n'existe
pas est une clé dont personne ne peut se servir.

La page Infra, Plug dit ce que le tunnel **fait**, et non ce qui a été coché : il écoute sur
son port, il est fermé et par quel interrupteur, ou bien il est activé mais ne peut pas
fonctionner ici, et pourquoi - une gateway qui ne tourne pas dans un conteneur, par
exemple, ne peut pas créer de nom dans le cluster.

## L'adresse qu'utilisent les développeurs

La gateway ne voit pas ce qui la sépare d'un ordinateur portable : un NodePort, un
LoadBalancer, un port Docker publié. La page Infra, Plug enregistre donc l'hôte et le port
**publiés**, et toutes les commandes de cette page, comme celles de la page de profil du
développeur, les contiennent déjà : il ne reste qu'à les copier.

![L'écran Plug : l'interrupteur du tunnel, l'hôte et le port publiés, et qui détient la capacité développeur](img/console/plug.webp)

Dans le conteneur, le tunnel écoute sur le port **22222** (`MEERKAT_PLUG_ADDR`).

- **Docker Compose** : publiez-le, `22222:22222`.
- **Kubernetes** : le chart Helm crée un Service `-plug`, de type ClusterIP par défaut.
  Passez `plug.service.type` à `NodePort` ou à `LoadBalancer` pour les machines situées hors
  du cluster, puis enregistrez cette adresse sur la page.
- **Docker Swarm** : non fourni (voir [Une gateway](/docs/deploy/one-gateway)).

## Sur la machine d'un développeur

Sur la page Infra, Plug, le bouton **On a developer's machine** ouvre ces étapes dans un
tiroir, pour macOS, Linux ou Windows, avec des commandes qui contiennent déjà
l'adresse de cette gateway. C'est une aide, pas de la configuration : rien n'y est
enregistré.

![Le panneau des étapes pour la machine d'un développeur : installer, nommer le profil, générer la paire de clés, la déposer, brancher un service](img/console/plug-machine.webp)

Le compte du développeur doit avoir la **capacité développeur** (Application, Users) ; un compte root se branche sans elle.
Ensuite, une seule fois :

**1. Installez plug.** Il s'installe depuis la gateway elle-même, et non depuis un
gestionnaire de paquets. Il prépare la machine une fois pour toutes, si bien que les
exécutions suivantes ne demandent plus aucun privilège.

Sous macOS et Linux, dans un terminal (votre mot de passe peut vous être demandé une fois) :

```sh
ssh -p 22222 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null get@<gateway-host> install | sh
```

Sous Windows, dans **Git Bash** (fourni avec Git for Windows ; l'installation demande une
fois à s'exécuter en tant qu'administrateur) :

```bash
ssh -n -p 22222 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null get@<gateway-host> install-windows | bash -s -- <gateway-host> 22222
```

Le programme d'installation crée un profil qui porte le nom de l'hôte : c'est ce profil que
désigne `-p` ci-dessous. Un nom de votre choix est plus lisible dès qu'un deuxième cluster
est installé, et la paire de clés suit le profil :

```sh
plug rn <gateway-host> my-cluster
```

Ci-dessous, `<profile>` désigne ce nom : `my-cluster` si vous l'avez renommé,
`<gateway-host>` sinon.

Les commandes de la page Infra, Plug reprennent l'adresse et le nom de profil que vous y
avez saisis.

**2. Générez la paire de clés.** plug la conserve dans `~/.plug/keys`, à raison d'une paire
par cluster : vous pouvez ainsi retirer une clé d'un cluster sans toucher aux autres.

```sh
plug keygen -p <profile>
plug pubkey -p <profile> | pbcopy                        # macOS
plug pubkey -p <profile> | xclip -selection clipboard    # Linux
plug pubkey -p <profile> | clip                          # Windows, Git Bash
```

**3. Déposez la clé publique** sur votre profil, en étant connecté aux applications :
`/profile/dev/key`, ou, depuis n'importe quelle application, le menu utilisateur, Developer,
plug key. La page affiche l'empreinte SHA256, à comparer avec celle que `plug pubkey` a
affichée. Elle accepte une clé publique, jamais un certificat.

![La page de clé plug d'un développeur : une clé de poste déposée, montrée par son empreinte et son commentaire, à côté des commandes qui installent plug et créent la paire de clés](img/console/dev-key.webp)

Une clé par poste de travail : plug conserve une paire par profil. Sur une deuxième machine,
il faut donc lancer `plug keygen` sur place et déposer une deuxième clé à côté de la
première. Chaque clé est listée avec son empreinte et le commentaire qu'elle porte, et en
retirer une ne ferme l'accès qu'à la machine correspondante. Une clé appartient à un seul
compte : la même clé déposée deux fois, ou par quelqu'un d'autre, est refusée.

**4. Branchez un service**, en préfixant la commande qui le lance :

```sh
plug -p <profile> -s my-service:8080:3000 npm run start
```

Le cluster le joint à l'adresse `my-service:8080`, redirigée vers votre port local `3000`,
aussi longtemps que la commande tourne.

**5. Vérifiez que cela fonctionne.** Ouvrez une application qui appelle `my-service` : le
bandeau développeur, en bas de ses pages, dit quels services sont servis depuis un poste,
et par qui. Dans la console, l'exécution figure sur **Application, Plug** avec le nom
qu'elle sert (voir [Qui est branché](#qui-est-branch)).

![Une page d'application avec le bandeau développeur ouvert en bas : chaque service servi depuis la machine d'un développeur, et par qui](img/console/dev-strip.webp)

## À côté d'Argo CD, de Flux et des autres contrôleurs GitOps

Un cluster piloté par un contrôleur de déploiement continu - Argo CD, Flux, Rancher
Fleet, Crossplane - garde chaque objet identique à ce qu'un dépôt déclare, et défait
tout ce qui s'en écarte. Le temps d'une session, `-s` modifie un seul objet : le
Deployment ou le StatefulSet derrière le nom, dont il remplace les pods par un
remplaçant qui porte le nom, les labels, les fichiers et les volumes du workload. Le
workload déployé est réellement arrêté : il ne répond plus et ne consomme plus aucune
file jusqu'à la fin de la session. Le Service n'est pas touché. Consommer les services
du cluster n'est pas concerné : seul `-s` sur un nom déjà déployé l'est.

Dans le workload, plug ajoute un conteneur d'initialisation, un volume et une
annotation, qu'un contrôleur laisse en place puisque le dépôt ne les déclare pas, et il
fixe la `command` du conteneur. Tout se ramène donc à une question : le chart
déclare-t-il `command` ?

| Le chart | Ce qui se passe | Ce qu'il faut régler |
|---|---|---|
| ne déclare pas `command` (celle de l'image s'exécute) | la session tient à travers chaque synchronisation, self-heal actif, et l'application reste Synced | rien |
| déclare `command` | le contrôleur la remet en quelques secondes, et plug le dit, avec la raison | la règle ci-dessous |

Un chart qui ne déclare que `args` relève de la première ligne. Une nouvelle image
déployée pendant une session est prise en compte : le remplaçant reste, et c'est la
nouvelle version qui revient à la fin.

Quand le contrôleur a repris le workload, la session avertit que *the deployed
workload is back and runs beside this session*. Le workload est alors exactement ce
que dit le dépôt, et il tourne : il consomme ses files et répond à son nom.

Qui gère un workload se lit dans ses métadonnées (`kubectl describe deploy <nom>`) :

| Contrôleur | Ce qu'il faut chercher |
|---|---|
| Argo CD | l'annotation `argocd.argoproj.io/tracking-id` |
| Flux | `kustomize.toolkit.fluxcd.io/name`, `helm.toolkit.fluxcd.io/name` |
| Rancher Fleet | `fleet.cattle.io/bundle-name` |
| Crossplane, opérateurs | `crossplane.io/composite`, ou une entrée `ownerReferences` avec `controller: true` |

`app.kubernetes.io/managed-by: Helm` seul ne veut rien dire ici : Helm agit lors d'un
upgrade et ne réconcilie pas, un workload déployé par un chart n'a donc besoin
d'aucune règle.

**Argo CD** : dites à l'Application de laisser en place ce que plug écrit. Le serveur
d'API retient qui a écrit chaque champ, et plug écrit sous le nom `plug`. Cela se
règle dans l'Application, pas dans le chart :

```yaml
spec:
  ignoreDifferences:
    - group: apps
      kind: Deployment
      managedFieldsManagers: [plug]
  syncPolicy:
    syncOptions:
      - RespectIgnoreDifferences=true
```

Les deux parties sont nécessaires. La première empêche self-heal de défaire la
session ; sans la seconde, toute autre synchronisation de l'application réécrit la
commande. Ajoutez une seconde entrée pour `StatefulSet` s'il y en a. La règle ne coûte
rien entre deux sessions : quand une session se termine, plus rien n'appartient à
plug, et le prochain changement de `command` dans git est déployé comme toujours.

Sur un cluster où plug sert couramment, la première partie se règle une fois pour
toutes les applications dans la ConfigMap `argocd-cm` ; l'option de synchronisation
reste par Application :

```yaml
data:
  resource.customizations.ignoreDifferences.apps_Deployment: |
    managedFieldsManagers: [plug]
  resource.customizations.ignoreDifferences.apps_StatefulSet: |
    managedFieldsManagers: [plug]
```

> [!NOTE] **En venant de plug 2.x.**
> La règle portait sur le Service (`/spec/selector`, `/spec/ports`), que plug ne
> modifie plus pour un Deployment ou un StatefulSet. Retirez-la, ou gardez-la pour
> les noms dont le workload est autre chose (un DaemonSet, un pod seul), que plug
> sert toujours en redirigeant leur Service.

**Flux** prend la consigne sur la ressource elle-même, le chart est donc le bon
endroit : l'annotation `kustomize.toolkit.fluxcd.io/reconcile: disabled` sur le
workload. Elle arrête la réconciliation de tout l'objet, image comprise, jusqu'à son
retrait.

**Rancher Fleet** ne remet un objet qui a dérivé que si le bundle le demande
(`correctDrift.enabled: true`) ; pour qu'il reste silencieux, comparez avec
`diff.comparePatches` dans le `fleet.yaml` du bundle, en retirant
`/spec/template/spec/containers/0/command`. **Crossplane** : un Object passé en
`managementPolicies: ["Observe"]` n'est plus réappliqué. Un opérateur maison offre
rarement un équivalent : suspendez-le le temps de la session, ou branchez un nom
qu'il ne possède pas.

> [!WARNING] **Les pods redémarrent au début et à la fin d'une session.**
> Les pods du workload sont remplacés quand une session commence et reviennent quand
> elle se termine, ce qui se voit dans la supervision comme deux redémarrages. Le
> workload est remis champ par champ depuis un reçu que plug a laissé dessus : par la
> session quand elle se termine, ou par le balayage de l'agent, en une minute environ,
> quand la session disparaît sans prévenir (un portable refermé, un `kill -9`). Le
> chart Helm accorde les droits `deployments` et `statefulsets` que cela demande. Ce
> que le contrôleur a déployé entre-temps est conservé.

Ce que le processus local écrit est aussi écrit dans les logs du remplaçant : un
collecteur qui lit les logs du workload lit ceux du processus du développeur.
`--no-logs` les garde sur la machine du développeur. Un workload qui doit continuer à
tourner à côté du processus local se sert sous un autre nom, avec sa configuration
reprise par `--env-of <nom>`.

Les détails, et les autres symptômes, sont dans la documentation de plug :
[Continuous deployment & GitOps](https://plug.softwarity.dev/continuous-deployment/).

## Qui est branché

La page **Application, Plug** liste qui est branché sur le cluster en ce moment : une ligne par run
plug (`plug -s`, ou `plug -c` pour un client qui consomme sans rien remplacer), avec le
développeur, l'adresse
d'origine, la version de plug, l'heure de début et les noms servis. Chaque nom servi porte une
petite grille, le cluster, où la case du run est colorée. Dans la grille : le run a parqué
le service déployé, celui du cluster est mis de côté et le poste répond à sa place.
Tournée et posée à côté : un nom que le cluster n'avait pas, et que le run ajoute. Le journal d'audit dit la même chose de chaque nom
servi. À partir de plug 2.30.0, un run dit aussi ce qu'il est : un `plug -s` qui n'a pas
encore servi son nom affiche *nothing served yet* plutôt que *client only*, et un
`--dockerrun` porte le logo Docker à côté de sa version de plug. Un plug plus ancien ne dit
ni l'un ni l'autre, et un run sans nom se lit comme un client. Un run dont les connexions sont arrivées sur plusieurs réplicas de la passerelle
reste une seule ligne.

**Terminer la session** arrête la commande du développeur comme un Ctrl-C, avec la raison
affichée dans son terminal, et ce que le run avait mis de côté dans le cluster revient
aussitôt, sur tous les réplicas. Ce n'est pas un bannissement : un nouveau run est accepté
tant que la clé l'est.

## Retirer un accès

Retirer la clé du profil, retirer la capacité développeur du compte, désactiver ou
supprimer le compte ferme aussitôt ce que cette clé tient ouvert, quel que soit l'écran qui
l'a fait, et le développeur lit pourquoi. Désactiver l'un des deux interrupteurs ferme le
tunnel. Rien n'a été émis qui puisse survivre à ce retrait. La page Application, Plug liste
ceux qui détiennent la capacité, avec l'empreinte de leur clé, ou la mention qu'ils n'en ont
pas encore.

Les personnes relèvent de l'application, le tunnel de l'infrastructure. **Application, Plug**
(qui détient la capacité, qui est branché, terminer un run) appartient à l'administrateur
de l'application, celui qui accorde la capacité dans Application, Users ; son entrée existe
dans l'image Enterprise tant que le tunnel est ouvert. **Infra, Plug** garde
l'interrupteur, l'adresse et les commandes.

## Dans le journal d'audit

Le [journal d'audit](/docs/operations/audit), sous **plug**, dit une seule fois chaque run
ouvert et comment il s'est terminé (le développeur a dit au revoir, la connexion est tombée,
quelqu'un l'a terminé et pourquoi, la passerelle s'est arrêtée), sa durée, et chaque nom
servi puis rendu : qui servait checkout mardi à 15 h se retrouve par une recherche. Le dépôt
et le retrait d'une clé y figurent déjà, avec son empreinte.
