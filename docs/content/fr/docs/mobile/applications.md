---
title: Vos pages dans l'application
section: Meerkat Companion
order: 188
summary: Ce qu'une application placée derrière la gateway rencontre dans l'application Meerkat - la session qui l'ouvre, les pages et les liens que montre l'application, les groupes exclusifs - et ce que doit être la gateway.
---

# Vos pages dans l'application

L'application Meerkat montre les pages de vos
applications telles que la gateway les sert, dans sa vue web. Il n'y a rien à
construire pour elle : une page qui fonctionne dans le navigateur d'un
téléphone fonctionne dans l'application. Cette page dit ce qui change, pour le
développeur d'une application placée derrière la gateway. Les pages que
propose l'application sont le choix de l'administrateur, sur
[Proposer l'application](/docs/mobile/offering).

> [!NOTE] **Édition Enterprise.**
> L'application s'appaire à une gateway qui tourne avec l'image Enterprise.

## Une page pour le téléphone

Une entrée du menu de l'application est une page d'une route d'interface : la
page de la route elle-même, ou un chemin dans celle-ci, comme `m/dashboard`. Un
écran de téléphone est souvent une page d'une application plutôt que son
accueil, et le menu de la tablette peut nommer d'autres pages que celui du
téléphone. Écrivez la page pour un écran étroit ; l'application lui donne tout
l'écran sous son en-tête.

![Sur une tablette, la page d'une application se place sous l'en-tête de l'application, à côté du menu construit sur l'écran Mobile](img/console/mobile-tablet.webp)

## La session

L'application ouvre une session pour chaque appairage dans sa propre vue web.
C'est une session comme une connexion : le compte, dans le tenant où le
téléphone a été appairé, avec la durée et les horaires d'une connexion dans ce
tenant, la langue du compte et son choix clair ou sombre. Votre application
reçoit la même identité que depuis un navigateur, sur les mêmes routes, sous les
mêmes règles d'accès.

- **Seulement dans l'application.** L'adresse qui ouvre une telle session sert
  une fois, pendant une minute, et seulement dans la vue web de l'application.
  Chargée dans n'importe quel autre navigateur, elle n'ouvre rien et répond une
  page aux couleurs de la gateway qui dit d'ouvrir l'application depuis
  l'application Meerkat.
- **Quand elle se termine**, une page renvoyée vers la page de connexion fait
  ouvrir une autre session à l'application, qui arrive là où la page allait :
  la personne ne tape rien.
- **Refusée** quand le compte, son appartenance ou le tenant ne laissent plus
  entrer la personne, ou hors de ses horaires : l'application en montre la
  raison.

## Ce que montre l'application, et ce qu'elle ne montre pas

- **Ni barre de la gateway, ni bouton de compte.** La barre de portail et le
  bouton de compte restent hors d'une page dans l'application : son en-tête et
  son menu les remplacent, et l'en-tête porte le réglage clair ou sombre et la
  langue quand vos applications les proposent. La vue web s'annonce avec
  `MeerkatCompanion/` dans son user agent, pour une page qui veut le savoir
  (exemple ci-dessous).
- **Les pages de la gateway** s'ouvrent dans l'application ; **les liens vers
  un autre site** s'ouvrent dans le navigateur du téléphone, jamais dans
  l'application.
- **Un double appui ne zoome pas** ; le pincement zoome toujours.
- **Ouvrir, sur une notification**, ne mène dans l'application qu'à une page du
  menu de l'application pour le format de l'appareil : la page d'une entrée, ou
  une page en dessous. Un lien hors de la gateway s'ouvre dans le navigateur du
  téléphone, et une page du poste ne s'ouvre jamais dans l'application. Donnez
  au téléphone son propre lien avec `mobile.detail` quand celui du web mène à
  une page du poste (voir
  [le message](/docs/operations/notifications#le-message)).

Une page qui masque son propre en-tête ou son menu dans l'application teste le user
agent :

```js
if (navigator.userAgent.includes('MeerkatCompanion/')) {
  document.body.classList.add('in-companion');
}
```

Une notification dont le lien web mène à une page du poste donne au téléphone son
propre lien, une page du menu de l'application, avec `mobile.detail` :

```json
{
  "tenant": "Acme Logistics",
  "title": "Invoice INV-2026-0142 is overdue",
  "channels": ["web", "mobile"],
  "detail": { "service": "billing", "path": "/invoices/INV-2026-0142" },
  "mobile": { "detail": { "service": "billing", "path": "/m/invoices/INV-2026-0142" } }
}
```

## Les groupes exclusifs

Dans un tenant dont les groupes sont exclusifs (un groupe à la fois, voir
[Rôles et groupes](/docs/access/roles#un-groupe-la-fois-ou-tous)), le
téléphone agit dans le groupe de la session web qui a confirmé son appairage :
le menu est ce que ce groupe ouvre, et les pages aussi. Quand le compte n'est
plus dans ce groupe et en a plusieurs, la session de l'application arrive
d'abord sur la page du choix du groupe, et le groupe choisi là devient celui du
téléphone.

## Ce que doit être la gateway

- **Atteinte en HTTPS.** L'application ne s'appaire avec rien d'autre.
- **À la racine de son nom d'hôte** : `https://apps.example.com`, pas
  `https://example.com/gateway/`. Un chemin devant la gateway n'est pas pris en
  charge. Les applications derrière elle gardent leurs propres chemins, comme
  routes.
