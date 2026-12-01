---
title: Une seule connexion pour vos autres outils
section: Le produit
order: 6.1
summary: Grafana, Argo CD, la console d'un broker - les outils que vous n'avez pas écrits connectent leurs utilisateurs par la passerelle, comme fournisseur OpenID ou en se fiant à l'identité qu'elle transmet.
---

# Une seule connexion pour vos autres outils

Vos propres services font confiance à la passerelle. Les outils autour d'eux,
non : Grafana, Argo CD, la console d'administration d'un broker de messages,
une interface de base de données arrivent chacun avec leurs comptes, leur
formulaire de connexion, et un administrateur qui crée les utilisateurs à la
main et oublie de les retirer. On se connecte cinq fois par jour, et à un
départ, un accès sur cinq est fermé.

Meerkat connecte les gens une fois, à la passerelle, et dit à chaque outil qui
ils sont, sous la forme que cet outil comprend déjà. Ni plugin ni fork : un
réglage côté outil, une route côté Meerkat.

> [!NOTE] **Édition Enterprise.**
> Meerkat fournisseur OpenID relève de l'édition Enterprise. Les en-têtes,
> `REMOTE_USER`, le JWT signé, les réponses par gabarit et la publication d'un
> outil sous un chemin sont dans l'édition Community.

## Meerkat, fournisseur OpenID de vos outils

Beaucoup d'outils ne savent déléguer la connexion que d'une façon : envoyer la
personne vers un fournisseur OpenID Connect et lire les jetons qu'il rend.
Meerkat est ce fournisseur pour les applications derrière ses routes. La
personne est déjà connectée à la passerelle : elle passe sans voir de page, et
l'outil reçoit des jetons standards, un ID token, un access token et un refresh
token, signés avec les clés de la passerelle.

- **Un client déclaré une fois**, dans la console : son identifiant, et un
  secret tiré par Meerkat, fourni par l'application, ou aucun pour du code de
  navigateur avec PKCE. Sur Kubernetes, le secret de l'application peut être lu
  dans la Secret qu'écrit son propre déploiement : une rotation de son côté
  suffit.
- **Aucune adresse de retour à taper** : le code ne repart que sous le chemin
  d'une route liée à ce client.
- **Qui peut se connecter, c'est la règle d'accès de la route**, celle qui
  garde déjà l'outil. Deux niveaux, administrateurs et lecteurs, sont deux
  routes sur les mêmes chemins avec le même client, chacune envoyant ses
  propres claims ; la première route qui laisse entrer la personne décide.
- **Les droits suivent à chaque refresh** : un rôle retiré, un tenant quitté ou
  une route coupée s'appliquent aux jetons suivants, pas à la prochaine
  déconnexion, et les jetons s'éteignent avec la session de la passerelle.
- **Un outil dans le cluster** échange ses codes et lit les clés sur l'adresse
  interne de la passerelle : il ne dépend pas du nom public.

![Une route liée à un client, les claims que portent ses jetons et ce que chacun dit pour la personne qui édite](img/console/route-editor-oidc.webp)

Avant que quiconque s'en serve, une connexion peut être **essayée pour
n'importe qui** depuis la console : la route qui laisse entrer la personne,
celles qui l'écartent, et les claims de chaque jeton, sans rien émettre.

![Une connexion essayée pour une personne : la route qui la laisse entrer, et les claims de l'ID token](img/console/oidc-try.webp)

## Les autres contrats

Tous les outils ne parlent pas OpenID Connect, et beaucoup en demandent moins.
Une route dit au service derrière elle qui appelle, sous la forme que ce
service lit :

| L'outil attend | La route envoie |
|---|---|
| un en-tête de confiance envers le proxy, comme Grafana ou GeoServer | un en-tête par information, sous les noms que l'outil lit |
| `REMOTE_USER`, le nom que lisent les applications plus anciennes | `REMOTE_USER` et `X-Remote-User`, le second pour les proxies qui suppriment les underscores |
| un jeton porteur qu'il vérifie | un JWT signé court à chaque requête, ES256, EdDSA ou RS256, avec des clés publiées et tournées sans interruption |
| son propre endpoint "qui est connecté" | une réponse que la route construit depuis un gabarit sur l'identité de l'appelant, au format que l'outil attend |

![Une route qui transmet la personne en JWT signé : l'Identity preview montre l'en-tête Authorization que reçoit le service, signé en ES256 par la clé de la gateway, et ses claims décodés](img/console/route-editor-signed-jwt.webp)

Les informations envoyées se choisissent et se renomment par route : nom
d'utilisateur, identifiant, nom complet, e-mail, tenant, fuseau horaire,
locale, rôles. Les mêmes valeurs venues de l'extérieur sont d'abord retirées :
un appelant ne peut jamais se faire passer pour un autre.

![La section Identity d'une route Grafana : les informations cochées, chacune renommée vers l'en-tête que lit Grafana, les rôles réduits par une expression à la seule valeur qu'il attend](img/console/route-editor-identity.webp)

Le gabarit, c'est le contrat d'identité d'un outil configuré plutôt que codé.
Un outil qui demande `/user` et attend un nom et une liste d'autorités les
reçoit d'une route qui répond elle-même :

```yaml
filters:
  - type: respond
    args:
      body: '{"name": {{json .Username}}, "authorities": {{json (wrap "authority" .Roles)}}}'
      contentType: application/json; charset=utf-8
```

> [!WARNING]
> Un outil qui fait confiance à un en-tête ne doit être joignable **que** par
> la passerelle : ni port publié, ni ingress à lui. Qui l'atteint autrement
> reçoit la même confiance.

## Sous un chemin, sans le reconstruire

Un outil sur étagère s'attend rarement à vivre sous `/grafana/`. Une route le
publie sous un chemin tel qu'il est : l'adresse de base de ses pages et les
redirections qu'il envoie sont réécrites au retour, ce qui suffit à un outil
aux liens relatifs, la console de RabbitMQ par exemple. Pour un outil écrit
pour la racine, un interrupteur réécrit aussi les adresses de ses pages, de ses
feuilles de style et des appels de ses scripts, et la route liste les requêtes
qui sortent encore de son chemin.

Un outil qui charge une police ou un script depuis un CDN qu'il ne peut pas
joindre, hors ligne surtout, les reçoit d'une route qui sert des fichiers que
vous téléversez.

## Pour aller plus loin

- [Meerkat fournisseur OpenID](/docs/auth/oidc-provider) : le client, la route,
  les claims, deux niveaux d'accès, la déconnexion.
- [Brancher une application](/docs/auth/connect-an-application) : Grafana et
  GeoServer par en-têtes, RabbitMQ et DbGate par le fournisseur OpenID.
- [Le JWT d'identité](/docs/auth/service-jwt) : ce que reçoit un service et
  comment il le vérifie.
- [Adapter une application](/docs/concepts/fit-an-application) : le chemin,
  l'adresse, l'identité, les rôles.
- [respond](/docs/filters/respond) et [files](/docs/filters/files), dans la
  référence des filtres.
- [Remplacer un proxy d'authentification](/product/replace-an-auth-proxy).
