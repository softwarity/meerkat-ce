---
title: Rate limits
section: Exploitation
order: 221
summary: Comment s'écrit une borne, ce qu'un refus contient, et pourquoi le chiffre affiché à l'écran change de sens en cluster.
---

# Rate limits

Une rate limit protège un service de plus d'appels qu'il ne peut en prendre, et empêche
un appelant de prendre la part de tous les autres. Au-delà de la borne, la gateway répond
`429` sans appeler le service - ou, quand la limite le dit, retient la requête un
instant, ou se contente de la noter (voir [Au-delà de la limite](#au-dela-de-la-limite)).
Les limites s'écrivent à deux endroits :

| Où | Ce qu'elle borne |
|---|---|
| la section **Rate limits** d'une route (`/infra/routes/<id>/limits`), **Add a limit** puis **and block**, **and throttle** ou **and log** | tous les appels passant par cette route |
| **Infra, Endpoint rate limits** (`/infra/endpoint-limits`) | une opération du contrat OpenAPI d'une route (voir [Par endpoint](#par-endpoint)) |

Une règle ne nomme jamais une personne : elle dit **par quoi** le compteur compte, et les
budgets se créent tout seuls, un par appelant.

## Les deux moitiés d'une règle

| Moitié | Dans la console | Ce qu'elle dit |
|---|---|---|
| **par** | **Count by** : **The whole route**, **Each user**, **Each API token**, **Each tenant**, **Each address** | sur quoi le compteur est indexé |
| **seulement pour** | **Everybody**, ou **Only for some callers** | qui la règle concerne, avec le vocabulaire des règles d'accès : rôles, tenants, utilisateurs. Tout le monde si l'on n'y touche pas |

Telle qu'elle est enregistrée dans une route, *cent par minute et par utilisateur* :

```json
{"per": "user", "requests": 100, "window": "PT1M"}
```

C'est ce qui fait d'un rôle un palier tarifaire sans inventer de nouveau concept :
*mille par minute et par utilisateur, pour quiconque détient `partner`* et *soixante par
minute et par utilisateur, pour quiconque détient `trial`* sont deux lignes, et aucune ne
nomme qui que ce soit.

Une fenêtre est une durée ISO-8601 (`PT1M`, `PT1H`), comprise entre une seconde et un
jour. En dessous d'une seconde, une fenêtre glissante ne mesure plus que de la gigue ;
au-delà d'un jour, il s'agit d'un quota, qui doit survivre à un redémarrage, et ces
compteurs n'y survivent pas.

## Plusieurs bornes s'appliquent à la fois

C'est ici qu'une borne se distingue d'une règle d'accès, où la première règle qui
correspond l'emporte. Les limites sont des bornes, et vous les voulez toutes :

- cinq mille par minute pour la route entière protègent le service ;
- cent par minute et par utilisateur empêchent un appelant de tout accaparer ;
- soixante par minute et par adresse couvrent ceux qui n'ont pas de compte.

La **première borne qui refuse** répond. Une limite qui ne fait que noter ne refuse
jamais, et une limite qui ralentit laisse la requête passer à la suivante une fois
l'attente faite.

> [!WARNING]
> Une règle restreinte avec *only for* borne les appelants qu'elle décrit et **personne
> d'autre**. Trois règles étroites donnent une route qui paraît bornée et qui reste grande
> ouverte à tous ceux qu'aucune des trois ne décrit - précisément le cas que l'on croit
> couvert. La console le signale quand aucune borne ne s'applique à tout le monde.

## Au-delà de la limite

Une limite dit ce qui arrive à une requête qui la dépasse. Les trois boutons sous la
liste ajoutent une limite avec l'une de ces réponses, et **Over the limit** sur sa
ligne la change ensuite.

![La section Rate limits d'une route : une limite qui bloque, une qui ralentit avec son attente la plus longue, une qui ne fait que noter, et les trois boutons qui en ajoutent une](img/console/route-editor-limits.webp)

| Over the limit | Ce que reçoit l'appelant | À quoi cela sert |
|---|---|---|
| **Block** | un `429` tout de suite, avec le moment où revenir | les quotas et les abus. Ce que fait une limite qui ne dit rien |
| **Throttle** | la réponse, plus tard : la requête est retenue jusqu'à ce que la fenêtre ait de la place | les pics courts d'un appelant légitime - un traitement par lots, une page qui lance vingt appels à l'ouverture |
| **Log only** | la réponse, tout de suite | choisir le chiffre avant qu'il ne s'applique |

Telle qu'elle est stockée dans une route :

```json
{"per": "user", "requests": 10, "window": "PT1S", "policy": "throttle", "maxWait": "PT5S"}
```

`policy` vaut `block`, `throttle` ou `log` ; une limite qui ne le porte pas bloque, donc
une limite écrite avant que le champ existe veut dire ce qu'elle voulait dire.

**Throttle** garde le service à la limite et l'appelant sans erreur : trente requêtes
d'un coup sur *dix par seconde* sont toutes servies, en trois secondes, là où un blocage
en aurait refusé vingt. Ce n'est pas gratuit pour la gateway : une requête retenue est
une connexion gardée ouverte. Elle est donc bornée deux fois :

- **Longest wait** (`maxWait`, d'une à trente secondes, cinq par défaut) : une requête
  qui attendrait plus longtemps est refusée tout de suite, avec le `429` d'un blocage,
  au lieu d'être retenue d'abord.
- au plus **mille requêtes retenues** par une limite : au-delà, la suivante est refusée.
  Combien attendent n'est pas laissé au choix de celui qui les envoie.

Un appelant qui abandonne pendant l'attente ne coûte rien de plus : le service n'est pas
appelé. Une réponse qui a été retenue le dit, en secondes, pour qu'une réponse lente ait
une raison lisible :

```http
RateLimit-Waited: 1.250
```

**Log only** ne refuse personne et **ne protège rien** : le service reçoit tout le
trafic. C'est la façon d'essayer une limite sur une route en service - écrire le chiffre,
le laisser quelques jours, lire qui aurait été refusé, puis passer la même ligne sur
Block ou Throttle.

### Ce qu'une limite a fait

Sous chaque limite d'une route, la console dit ce qu'elle a fait depuis le dernier
chargement de la route : combien de requêtes elle a refusées, ralenties, ou servies
au-delà de la limite. Les chiffres suivent le trafic sans recharger la page, sont ceux
de la gateway qui a répondu, et repartent de zéro quand la route est enregistrée. Ils
s'affichent tant que les limites à l'écran sont celles qui sont enregistrées.

Chaque appelant au-delà d'une limite est aussi écrit une fois par fenêtre dans le journal
de la gateway (`rate limit passed`, avec la route, la limite, sa politique et l'issue) :
une fois, parce qu'une avalanche de requêtes ne doit pas devenir une avalanche de lignes.

## Où une borne est vérifiée

Les bornes qui se passent d'identité - une pour la route entière, une par adresse - sont
vérifiées **en tout premier** : avant de chercher une session, avant de lire un corps,
avant de contacter un upstream. Refuser tôt, c'est toute la raison d'être d'une borne.

Les bornes indexées sur un utilisateur, un jeton ou un tenant ne peuvent pas
l'être : elles coûtent une résolution de session, que seules paient les routes qui en
demandent une. Une règle *restreinte* à certains appelants a elle aussi besoin d'une
identité, quel que soit son critère de comptage.

## Ce que contient un refus

```http
HTTP/1.1 429 Too Many Requests
RateLimit-Limit: 100
RateLimit-Remaining: 0
RateLimit-Reset: 23
Retry-After: 23
Content-Type: text/plain; charset=utf-8
Cache-Control: no-store

too many requests: this route allows 100 per user every 1m0s, try again in 23s
```

Un `429`, accompagné de `RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset` et
`Retry-After`. Sans ces en-têtes, un refus est une porte sans écriteau : un client qui ne
peut pas lire quand revenir abandonne ou s'acharne, et dans les deux cas le service que
la borne devait protéger y perd. `Retry-After` ne vaut jamais zéro - ce serait une
invitation.

Une requête refusée n'est **pas comptée**. Un refus qui incrémenterait quand même le
compteur transformerait une rafale en un blocage qui lui survit : l'appelant temporise,
et le compteur qui l'y oblige continue de se remplir de ses propres refus.

## La fenêtre glisse

Un compteur qui repart de zéro à intervalle fixe répond mal à la question "cent sur la
dernière minute" à chaque changement de fenêtre : deux cents requêtes passent en deux
secondes, cent de chaque côté de la remise à zéro. Ce n'est pas une approximation, c'est
une erreur. Le calcul retenu est donc l'estimation classique à deux fenêtres - le compte
de la fenêtre courante, plus celui de la précédente pondéré par l'avancement dans la
fenêtre courante. Elle coûte deux entiers par clé et l'écart reste inférieur à un pour
cent.

## Le nombre de clés est plafonné

Une limite indexée par adresse crée un compteur par adresse, et l'ensemble des adresses
est choisi par celui qui envoie les requêtes : une inondation ferait grossir la mémoire
de la gateway par le mécanisme même qui doit lui permettre d'y résister.

Chaque règle suit donc au plus dix mille appelants distincts, les clés expirées sont
purgées en premier, et tous les appelants restants **partagent un seul compteur**.
Refuser d'emblée ceux qui ne sont pas suivis permettrait à n'importe qui de provoquer un
déni de service en changeant d'adresse ; les laisser passer sans borne permettrait à
n'importe qui de contourner la borne de la même manière.

Un client IPv4 est compté par son adresse, un **client IPv6 par son /64** : ce préfixe est
ce qu'on attribue à un abonné ou à une machine, qui y tire de nouvelles adresses à
volonté. Compté adresse par adresse, un client IPv6 aurait un budget neuf à chaque
requête.

## L'effet d'un rechargement

Les compteurs sont créés à la compilation d'une route : **enregistrer une route les
remet donc à zéro**, et un appelant en milieu de fenêtre repart de zéro. C'est le
compromis assumé d'une conception sans persistance : conserver les compteurs d'un
rechargement à l'autre obligerait à les indexer sur l'identité de la règle, et une règle
n'a pas d'identité - en passant de *cent par minute* à *deux cents par minute*, elle
hériterait du compte d'une borne qui n'existe plus.

## Par endpoint

Une opération de l'inventaire OpenAPI d'une route peut porter ses propres bornes, qui
s'ajoutent à celles de la route. Elles se choisissent opération par
opération, jamais comme valeur par défaut pour tout l'inventaire : une borne, c'est un
compteur par opération **et** par appelant, si bien qu'une spécification de deux cents
opérations avec dix mille clés représenterait deux millions de compteurs - la leçon sur
la cardinalité, un niveau plus bas.

L'écran se trouve dans **Infra, Endpoint rate limits** (`/infra/endpoint-limits`).

![Endpoint rate limits : trois opérations dotées de leurs propres bornes, par utilisateur ou par adresse](img/console/endpoint-limits.webp)

## En cluster : lisez le chiffre deux fois

> [!WARNING]
> Ces compteurs vivent **en mémoire, sur chaque nœud**. Avec une borne de cent par minute
> sur quatre nœuds, l'installation laisse passer jusqu'à quatre cents requêtes par
> minute. La console le rappelle à l'endroit où vous saisissez le nombre : un chiffre qui
> n'a pas le même sens en cluster que sur une instance seule doit le dire là où il
> s'écrit.

C'est un choix, pas un oubli : un compteur partagé exact coûte un aller-retour vers la
base de données à chaque requête, un prix qu'une gateway ne peut pas payer sur le
chemin de tout le trafic. Cette moitié est la moitié **protectrice** - approximative,
sans coût, et suffisante contre les abus.

Un compteur se trouve *bel et bien* en base, et il est exact : le **compteur
anti-force brute** des connexions. Cinq tentatives, c'est cinq pour toute l'installation
et non cinq par nœud, et un redémarrage ne rouvre plus la porte à un attaquant en cours
de limitation.

## Ce qui manque

- **Les compteurs facturables.** La moitié que l'on facture ou que l'on montre à un
 client relève d'un autre mécanisme, écrit par lots, qui n'existe pas encore -
 et avec lui l'écran de consommation et ses seuils d'alerte.
- **Les compteurs partagés.** Le comptage exact à l'échelle d'un cluster attend les
 compteurs facturables. La voie est tracée : le compteur des connexions a
 exactement cette forme.
