---
title: Éditions : Community et Enterprise
section: Le produit
order: 5
summary: Ce que fait l'édition gratuite, ce qu'ajoute Enterprise, comment tout essayer, et les trois questions qui disent laquelle il vous faut.
---

# Éditions

Un produit, quatre éditions. **Community** n'est ni une démonstration ni une
version d'essai : c'est toute la gateway pour le cas courant - un
tenant, une instance, vos propres comptes ou un fournisseur OpenID
Connect - gratuite, production comprise. **Enterprise** sert quand vous grandissez
dans l'une de trois directions : plusieurs tenants, plusieurs instances
en cluster, ou l'annuaire de votre entreprise. **Team**, c'est Enterprise pour un
tenant sur une instance : l'annuaire, sans la montée en charge horizontale ni les
tenants multiples. Et **Évaluation**, c'est Enterprise avec une mention
affichée, gratuite, pour tout essayer d'abord.

| Édition | Ce qu'elle est | Comment l'obtenir |
| --- | --- | --- |
| **Community** (CE) | Toute la gateway gratuite, production comprise | `softwarity/meerkat-ce` sur Docker Hub |
| **Évaluation** (Eval) | Tout Enterprise, avec une mention d'évaluation ; pas pour la production | `softwarity/meerkat` sur Docker Hub, sans licence |
| **Team** (TE) | Tout ce qu'ajoute Enterprise, pour un tenant sur une instance | `softwarity/meerkat` et une licence - [parlons-en](/pricing/index) |
| **Enterprise** (EE) | Tout ce qu'ajoute Enterprise, sans plafond | `softwarity/meerkat` et une licence - [parlons-en](/pricing/index) |

::: lead
La ligne que nous tenons, et celle qui compte au moment de comparer : **la
sécurité ne se vend jamais**. TLS et ses certificats, le coffre, le second
facteur, les passkeys, la politique de mots de passe, la protection contre les
attaques par force brute, le journal d'audit, les règles d'accès par route et
par endpoint : tout cela est dans l'image gratuite, et y restera. Vendre la
sécurité à ceux qui ont le moins les moyens de la payer n'est pas un modèle
économique qui nous intéresse.
:::

La règle tient en une phrase : **ce dont une entreprise qui grandit a besoin
se paie ; ce qui protège l'utilisateur ne se paie pas.** Là où les produits
d'identité mettent l'authentification unique et le second facteur dans une
offre supérieure, Meerkat n'oblige jamais personne à choisir entre payer moins
et être protégé.

## Ce que l'édition gratuite fait déjà

Tout ce que décrit la [page des fonctionnalités](/product/features), sauf les
lignes du tableau ci-dessous : le routage avec ses onze prédicats et ses
trente-quatre filtres, les pages de connexion à vos couleurs, les comptes
locaux, OpenID Connect et GitHub, le second facteur avec l'approbation des
connexions sur un téléphone, les rôles et les groupes de rôles, le menu des
applications dans le bouton utilisateur, le coffre, TLS (certificats générés, importés ou signés sur
demande), les limites de débit, le journal d'audit, les écrans de trafic et de
métriques, toute la console et le point d'entrée des agents IA. En production,
en entreprise, pour un usage commercial, gratuitement.

## Ce qu'ajoute Enterprise

| | Community | Enterprise |
| --- | --- | --- |
| **Tenants** | Un seul, que la console ne vous demande jamais de nommer. | Plusieurs, chacun avec ses membres, ses groupes et son propriétaire, choisi à la connexion. |
| **Annuaire d'entreprise** | OpenID Connect, GitHub | SAML 2.0, LDAP et Active Directory en plus. |
| **Le fournisseur OpenID de vos outils** | - | Les applications qui ne savent se connecter qu'à un fournisseur OpenID connectent leurs utilisateurs par la gateway, la route décidant qui et avec quels rôles. Voir [le fournisseur OpenID](/docs/auth/oidc-provider). |
| **Rôles issus de l'annuaire** | Accordés dans Meerkat | Règles de groupe : un groupe LDAP, une équipe GitHub ou un claim OIDC devient une appartenance et ses rôles, à chaque connexion. |
| **Certificats** | Générés, importés ou signés sur demande, placés à la main sur la console et sur l'application | ACME en plus : Let's Encrypt, ZeroSSL, Google ou votre propre step-ca les émettent et les renouvellent sans intervention, avec plusieurs autorités côte à côte. |
| **Heures ouvrées** | - | Fenêtres d'accès : plages horaires, jours de la semaine, dates, fuseau horaire ; pour toute la gateway, un tenant, un compte, un membre, ou un groupe en mode exclusif (équipe de jour, équipe de nuit). Une session se termine à la fermeture de sa plage. Voir [les heures ouvrées](/docs/access/tenants#heures-ouvres). |
| **Montée en charge horizontale** | Une instance sur son stockage embarqué | Plusieurs instances de la même gateway, en actif/actif sur un PostgreSQL partagé : une modification atteint tous les nœuds en moins d'une seconde, les certificats sont partagés, n'importe quel nœud sert n'importe quelle session. Voir [la page sur le cluster](/docs/deploy/kubernetes). |
| **Supervision** | Écrans de trafic et de métriques intégrés, rien à installer. Journaux écrits en JSON OpenTelemetry pour un agent installé sur le nœud. | Les mêmes écrans, plus l'export vers votre collecteur OpenTelemetry : traces, métriques et journaux envoyés en OTLP. |
| **Audit** | Le journal d'audit, dans la console | Le journal envoyé à votre collecteur, l'audit des endpoints (Endpoint audit) opération par opération, et l'export CSV. |
| **Configurations enregistrées** | Trois à la fois, et la console vous dit où vous en êtes avant que vous n'atteigniez le plafond | Autant que vous voulez : une par client, une par environnement. |
| **Configurations dans git** | Export et import d'un fichier | Chaque plateforme dans son répertoire d'un dépôt git : pull, comparaison, activation, push - committé au nom de l'exploitant. Voir [Configuration](/docs/console/configuration). |
| **Navigation entre applications** | Le menu des applications dans le bouton utilisateur, regroupé par conteneur | Une barre de navigation sur chaque page d'application, en en-tête ou en rail. Voir [le catalogue d'applications](/docs/customise/portal). |
| **Pages intégrées** | Vos couleurs, votre logo, votre nom, la disposition centrée (*Centered*) | Les dispositions *Split*, *Drawer*, *Banner* et *Bare* en plus, et la marque Meerkat retirée des pages que vous servez. |
| **Notifier vos utilisateurs** | - | Un service dit quelque chose à ses utilisateurs, qui le voient dans l'application qu'ils ont ouverte, sur leur bureau ou par mail, avec acquittement quand il le faut. Voir [Notifier vos utilisateurs](/docs/operations/notifications). |
| **Téléphones et tablettes** | L'approbation des connexions sur un téléphone, dans Meerkat Companion, l'application gratuite que Softwarity publie sur l'App Store et Google Play | Les menus de l'application en plus : les pages de vos applications sur téléphone et tablette, connectées, avec les notifications natives, et la page ouverte dans le navigateur ouverte sur le téléphone en un scan. Voir [Meerkat Companion](/product/companion). |
| **Tunnel développeur** | plug, gratuit, tourne seul à côté de la gateway ; Meerkat n'en sait rien | plug intégré à la gateway : chaque développeur se connecte avec sa propre clé, et chaque substitution est nommée et annoncée aux utilisateurs. Voir [Mode développement](/product/dev-mode). |
| **Support** | Le dépôt : un ticket est lu, et la réponse reste là où elle servira au suivant | Compris dans l'accord : vous joignez ceux qui ont écrit la gateway, pas un premier niveau de support. |

**Team** porte toutes ces lignes sauf deux : un seul tenant, et une
seule instance sur son stockage, comme Community. Le support y est standard ;
celui d'Enterprise est étendu.

Annoncés mais pas encore construits : Kerberos, et l'export du journal d'audit
au format Parquet. La [feuille de route](/project/roadmap) dit où en
est chacun.

## Essayer Enterprise d'abord

L'édition d'évaluation est l'image `softwarity/meerkat` sans licence, à laquelle rien n'a été retiré :
aucune limite de durée, aucun compteur, aucune capacité désactivée. Elle
ajoute en revanche une mention - *Meerkat evaluation version. Not licensed for
production use.* - sur les pages que sert la gateway, dans le bouton
utilisateur, dans les e-mails qu'elle envoie, et en filigrane sur toute la
console. Aucun réglage ne la retire : seule une licence Team ou Enterprise,
[posée dans la console](#poser-une-licence), la fait disparaître.

```bash
docker run -p 8080:8080 -p 9090:9090 \
  -e MEERKAT_ADMIN_PASSWORD=choose-one softwarity/meerkat
```

Passer plus tard à une édition sous licence conserve tout : même image, même
base de données, même configuration. Seule la licence s'ajoute.

## Laquelle il vous faut

Quatre questions, et un seul oui suffit :

1. Plusieurs clients, filiales ou services doivent-ils rester **séparés au sein
   d'une même installation** ?
2. Vos comptes sont-ils dans **LDAP ou Active Directory**, ou derrière **SAML** ?
3. La gateway doit-elle **survivre à la perte d'une machine** ?
4. Vous faut-il **une autre ligne du tableau ci-dessus** : certificats ACME,
   configurations dans git, export OpenTelemetry, notifications, vos
   applications dans l'application mobile, fournisseur OpenID, plages horaires
   d'accès ?

Si c'est non quatre fois, Community est tout le produit et il n'y a rien à
acheter. Si seule la deuxième ou la quatrième est oui, Team suffit. Si la
première ou la troisième l'est, c'est Enterprise. Dans tous les cas, essayez l'édition
d'évaluation sur votre cas avant d'en parler à qui que ce soit.

## Une licence, rien d'autre à activer

L'essentiel du code Enterprise est tout simplement absent de l'image
Community. Team et Enterprise, elles, sont l'image d'évaluation à laquelle vous
donnez une licence : collée dans la console, vérifiée sur place par sa
signature, elle retire la mention d'évaluation sans redémarrage. Pas de serveur
d'activation à joindre, rien qui expire au milieu de la nuit : la gateway ne
nous appelle jamais et n'envoie aucun rapport d'usage. La
[vérification des mises à jour](/docs/operations/updates), coupée tant que vous ne
l'activez pas, lit un fichier public et n'envoie rien sur vous.

Une licence ne coupe jamais le trafic. Ce qui dépasse ses plafonds est refusé
à la création, par une phrase qui le dit. La même licence vaut pour toutes
les installations de votre entreprise, sans surcoût, et elle est perpétuelle : le prix annuel
inclut les mises à jour et le support ; le droit d'utilisation, lui, est
acquis une fois pour toutes.

Quand l'image Community rencontre ce qu'elle ne contient pas, elle dit
clairement ce qu'elle ne peut pas faire, et ne vous laisse jamais en panne :
tout ce qui est déjà en place continue d'être servi.

## Poser une licence

Il vous faut l'image `softwarity/meerkat` (celle de l'évaluation), un compte
qui a la capacité root, et le fichier de licence envoyé par Softwarity.

1. Dans la console, ouvrez **Meerkat**, puis **License** (`/system/license`).
2. Cliquez sur **Change license**.
3. Collez la licence, déposez le fichier sur la zone ou cliquez sur **Choose a
   file**, puis sur **Save**. La licence est vérifiée avant d'être gardée : une
   licence abîmée ou étrangère est refusée, avec la raison.
4. Vérifiez le résultat : l'écran indique désormais **Team edition** ou
   **Enterprise edition**, avec le titulaire (**Licensee**) et ce que couvre la
   licence, et la mention d'évaluation a quitté les pages et la console, sans
   redémarrage.

![Meerkat, License dans la console : l'édition, le titulaire et le bouton Change license, puis chaque fonctionnalité Enterprise avec son état et l'écran où elle se règle](img/console/license.webp)

Un déploiement peut plutôt monter la licence depuis un secret :
`MEERKAT_LICENSE_FILE`, ou `license.existingSecret` dans le chart Helm. Chaque
instance la lit là, un secret mis à jour sur place ne demande aucun
redémarrage, et l'écran License l'affiche sans proposer de la changer. Voir
[Une gateway](/docs/deploy/one-gateway) et [Installation](/docs/start/install).

## Les licences

Le tronc est sous
[FSL-1.1-Apache-2.0](https://github.com/softwarity/meerkat-ce/blob/main/LICENSE.md),
la Functional Source License. Lisez le code, modifiez-le, faites-le tourner en
production, livrez-le dans votre propre produit. La licence n'interdit qu'une
chose : s'en servir pour construire une gateway concurrente. **Deux ans
après sa publication, chaque version passe sous licence Apache 2.0**, sans plus
aucune condition.

Les sources Enterprise ne sont pas dans l'arbre public. Les clients peuvent les
lire, et elles ne s'utilisent que dans le cadre d'un accord commercial avec
Softwarity.

Voir [les tarifs](/pricing/index).
