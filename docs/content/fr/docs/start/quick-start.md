---
title: Démarrage rapide
section: Démarrer
order: 2
summary: Lancez la gateway, connectez-vous à la console et regardez passer le trafic - en cinq minutes environ.
---

# Démarrage rapide

Deux ports, un conteneur, aucune base de données à installer. À la fin de cette
page, vous disposez d'une gateway en marche, d'un compte administrateur et
d'une requête qui l'a traversée.

## Lancer la gateway

Choisissez votre édition et votre plateforme : les commandes et les fichiers
ci-dessous s'y adaptent.

::: widget install
:::

Les deux ports publiés remplissent deux fonctions distinctes :

| Port | Plan | Qui s'y connecte |
|---|---|---|
| 8080 | plan de données | vos utilisateurs - c'est le port exposé au réseau |
| 9090 | plan de contrôle | la console d'administration - gardez-le en interne |

Un troisième port, **7070**, est le plan interne : ce qu'appellent vos services
(le JWKS, l'API du scheduler). Il n'est pas publié, et un service du même réseau
l'atteint par son nom.

`/data` contient tout ce que la gateway sait : les routes, les comptes, le
coffre, les certificats. Sauvegarder ce volume, c'est sauvegarder la gateway.

> [!WARNING]
> N'exposez jamais le plan de contrôle sur Internet. Il porte la console et
> l'API d'administration ; rien de tout cela n'a vocation à être public.

## Vérifier qu'elle répond

Avant d'ouvrir la console, demandez à la gateway si elle est prête :

```bash
curl -i http://localhost:8080/readyz
```

Une gateway prête répond `200` avec `{"status":"UP","version":"..."}`. Un `503`
nomme ce qui manque encore. Une connexion refusée signifie que le conteneur ne
tourne pas : `docker ps` dit s'il est lancé, et son journal, lu comme
ci-dessous, dit pourquoi.

## Le premier administrateur

À son tout premier démarrage - et uniquement si la table des comptes est
vide - la gateway crée un compte, `admin`, doté des droits globaux.

- Si `MEERKAT_ADMIN_PASSWORD` est définie, sa valeur devient le mot de passe de ce compte. Les deux commandes de l'encadré d'installation ci-dessus la définissent.
- Sinon, un mot de passe est généré et écrit **une seule fois** dans le journal, sur une ligne d'avertissement. Le compte devra alors changer de mot de passe à sa première connexion.

Le journal ne sert que dans le second cas. Lisez-le avec la commande qui
correspond à la façon dont vous avez lancé la gateway :

```bash
# lancée avec docker run --name meerkat
docker logs meerkat | grep 'admin account created'

# lancée avec Docker Compose, depuis le répertoire du fichier compose
docker compose logs meerkat | grep 'admin account created'
```

> [!NOTE]
> La variable n'est lue que tant qu'il n'existe aucun compte. La définir plus
> tard ne change rien : elle ne permet pas de réinitialiser un mot de passe
> oublié.

## Se connecter à la console

Ouvrez **http://localhost:9090** et connectez-vous avec le compte `admin`. Si le
mot de passe a été généré, la console vous en demande un nouveau avant de vous
laisser aller plus loin.

## Faire passer une première requête

Une gateway neuve est **vide** : elle n'a aucune route, donc toutes les adresses
du port 8080 répondent 404 - dans un navigateur, une page qui nomme l'adresse et
propose la connexion. Donnez-lui en une, qui pointe vers un service de test
public :

1. Dans la console, ouvrez **Infra > Routes** et cliquez sur le bouton rond **+** en bas à droite (son infobulle dit **New route**). L'éditeur de route s'ouvre dans un tiroir ; saisissez `demo` dans le champ **Name**, en haut.
2. Dans **Target**, gardez le mode **Proxy**. Dans **Upstream**, choisissez **https** dans la petite liste devant le champ et saisissez `httpbin.org` (coller `https://httpbin.org` en entier revient au même).
3. Ouvrez **Predicates**, cliquez sur **Add**, choisissez **Path** et saisissez le motif `/demo/**`.
4. Ouvrez **Incoming**, cliquez sur **Add**, choisissez **Strip prefix** et laissez **Segments to strip** à `1` : le service de test connaît `/get`, pas `/demo/get`.
5. Cliquez sur **Save**. La route sert aussitôt, sans rien redémarrer.

La liste qui s'ouvre sous **Add** nomme chaque brique en toutes lettres
(**Path**, **Strip prefix**) ; les pages de référence donnent la même brique
sous son type, `path` ou `strip-prefix`.

![L'éditeur de route ouvert sur Target : le mode, l'upstream et son port, les sections de la route à gauche](img/console/route-editor-target.webp)

Ouvrez ensuite **[http://localhost:8080/demo/get](http://localhost:8080/demo/get)**
dans votre navigateur, ou appelez-la depuis un terminal :

```bash
curl http://localhost:8080/demo/get
```

Ce que vous voyez est la réponse de httpbin : la requête telle que le service
l'a reçue, avec les en-têtes que la gateway a ajoutés au passage. Un extrait :

```json
{
  "headers": {
    "Host": "httpbin.org",
    "X-Forwarded-Host": "localhost:8080",
    "X-Forwarded-Prefix": "/demo",
    ...
  },
  "url": "https://httpbin.org/get"
}
```

Le service a reçu `/get`, et `X-Forwarded-Prefix: /demo` lui dit quel préfixe
la gateway a retiré. L'appel est entré par la gateway et ressorti vers le
service.

Ouvrez **Data plane > Metrics** dans la console pour le voir compté, sur la
route `demo`.

![Data plane > Metrics : requêtes par seconde, refus et temps de réponse sur la dernière minute, puis les routes](img/console/traffic.webp)

## Ensuite

Cette route est ouverte à tous et pointe vers le service de quelqu'un d'autre.
[Votre première route](/docs/start/first-route) place un de vos services
derrière la gateway, dit qui peut l'atteindre, et la vérifie avant vos
utilisateurs.
