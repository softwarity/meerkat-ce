---
title: Appels planifiés
section: Le produit
order: 7.3
summary: La passerelle appelle vos services à l'heure dite - un calendrier cron, un intervalle ou une date - par sa porte d'entrée avec les rôles demandés, au moins une fois, les longs travaux rendant compte de leur avancement, repris après une panne, arrêtés ou relancés.
---

# Appels planifiés

Chaque service a du travail qui tourne la nuit : clôturer la journée, purger ce
qui a expiré, récupérer le fichier d'un partenaire, relancer un client trois
jours après un panier abandonné. Chaque équipe installe alors les mêmes choses :
un conteneur cron par service, un compte de service dont le mot de passe ne
change jamais, un verrou pour que deux réplicas ne le lancent pas deux fois, et
des journaux qui ne disent ce qui s'est passé qu'à qui les retrouve.

Avec Meerkat, le service **demande qu'on l'appelle plus tard** : une route, un
chemin, et quand. À l'heure dite, la passerelle fait l'appel par sa propre porte
d'entrée, avec une identité, et garde ce qui a répondu. Le service expose un
endpoint, comme il le fait déjà ; ni bibliothèque, ni broker, rien à installer.

> [!NOTE] **Toutes les éditions.**
> Les appels planifiés sont dans l'édition Community, sans rien de réservé à
> l'édition Enterprise.

## Quand : un calendrier, un intervalle, ou une date

```json
{
  "name": "monday report",
  "routeId": "orders-api",
  "method": "POST",
  "path": "/jobs/report",
  "cron": "0 3 * * MON",
  "timezone": "Europe/Paris",
  "role": "orders-report"
}
```

- **Un calendrier cron**, lu dans un fuseau horaire : "tous les lundis à trois
  heures" reste à trois heures, y compris les deux nuits de changement d'heure.
- **Un intervalle**, compté depuis la fin du tour précédent : un travail lent
  ne repart jamais à l'instant où il revient.
- **Une date unique**, pour une action différée : le déclencheur est un
  événement, un panier abandonné ou une réservation prise. Le service pose la
  date à laquelle il veut être rappelé, et n'y pense plus.

## Aucun compte derrière l'appel

L'appel porte **les rôles que la planification demande**, et atteint
exactement ce que ces rôles atteignent. Tout ce qui se trouve devant le service
s'y applique comme à une personne : les règles de la route, la sécurité par
endpoint, les horaires du tenant. Aucun compte de service à créer, aucun à tenir
à jour. Une planification qui demande le mauvais rôle n'est pas une faille :
c'est un appel refusé chaque nuit, avec la phrase qui dit pourquoi dans la
console.

Les en-têtes que le service attend peuvent s'ajouter, un secret compris, écrit
comme une référence au coffre : il est lu au moment de l'appel, et ni la base,
ni l'API, ni la console ne le montrent jamais.

## Au moins une fois, et repris après une panne

Chaque appel porte un identifiant d'exécution, le même à chaque tentative, pour
que le service ignore celui qu'il a déjà vu. Une passerelle qui s'arrête au
milieu d'un appel n'y met pas fin : une autre renvoie la même exécution. Un
appel qui tombe sur un service encore en démarrage, un rôle pas encore chargé
ou aucune réponse est retenté trente secondes plus tard, puis deux minutes plus
tard. Et un service qui dépend de quelque chose qui n'est pas encore là le dit,
avec l'heure à laquelle revenir.

## Les longs travaux rendent compte

Un travail d'une heure ne tient pas une requête ouverte pendant une heure. Le
service répond qu'il a pris le travail, puis rend compte en chemin : où il en
est, une ligne en clair ("7 233 / 9 882 enregistrements"), puis comment il a
fini. La console le montre en direct, en barre le long de la ligne. Une
exécution qui ne donne plus de nouvelles est déclarée perdue, ou renvoyée à
l'identique si le service a dit que c'était sans danger pour lui.

![Close the quarter en cours : la barre le long de sa ligne et dans son tiroir, les mots du service, 1 204 / 3 310 invoices locked, Cancel run, et l'exécution d'avant, refusée par le service, gardée dans Runs](img/console/scheduler-run.webp)

## Arrêtés, suspendus, relancés

Un opérateur annule l'exécution en cours, ou suspend une planification : le
service l'apprend dans la réponse à son compte rendu suivant, et s'arrête. Une
planification peut être avancée à maintenant, et une exécution passée relancée,
avec la charge du jour. Un service peut suspendre ou reprendre toutes ses
planifications d'un coup, par les étiquettes qu'il y a posées.

## Ce que voit l'opérateur

Un écran en direct liste tout ce qui est planifié, filtré par tenant et par
service, avec à quoi sert chaque planification, son prochain tour et le
dernier. Son tiroir garde l'historique de chaque exécution : quand, comment
elle s'est terminée, ce qui a répondu, quelle tentative c'était. Le journal
d'audit note quand une planification **se met à échouer** et quand elle
**revient**, et rien entre les deux : il dit quand ça a cassé sans se noyer dans
chaque tour de la nuit.

Il n'y a pas de bouton pour en créer une, par choix : une planification
appartient au service qui en a besoin, qui l'écrit par l'API, depuis
l'intérieur du cluster. Qui peut le faire se décide dans le tiroir **Access** de
l'écran.

![L'écran Scheduler : une cadence, une ligne cron et une date, chacune avec à quoi elle sert sous son nom, son prochain tour et le dernier](img/console/scheduler.webp)

![Le tiroir Access du Scheduler : les trois modes avec Meerkat token choisi, son bouton Mint a token, et Only these services avec le jeton orders-api listé](img/console/scheduler-access.webp)

## Ce que ce n'est pas

Une file de messages : ni diffusion à plusieurs consommateurs, ni lettres
mortes. Une planification, un appel, au moins une fois. S'il vous faut l'autre
chose, il vous faut un broker.

## Pour aller plus loin

- [Appels planifiés](/docs/operations/scheduler) : l'API, le contrat des longs
  travaux, qui peut l'appeler, et l'écran de la console.
- [Pilotée par un agent IA](/product/ai-agent) : un assistant lit, suspend et
  lance aussi les planifications.
