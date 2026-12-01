---
title: Notifier vos utilisateurs
section: Le produit
order: 6.7
summary: Une seule requête d'un service, et les personnes qui peuvent agir la voient là où elles sont - dans l'application qu'elles ont ouverte, sur leur bureau, par mail ou sur leur téléphone - avec acquittements et actions.
---

# Notifier vos utilisateurs

Un service sait qu'il s'est passé quelque chose : une facture est en retard,
une chambre froide est trop chaude, un export est prêt. Il ne sait pas qui doit
l'apprendre, ni où ces personnes se trouvent. Alors chaque équipe construit le
sien : une table de messages, une cloche dans ses propres écrans, un mail à une
liste tenue à la main, et des gens qui ne voient l'alerte que s'ils ont ouvert
justement cette application-là.

Avec Meerkat, le service envoie **une seule requête** à la passerelle. La
passerelle sait qui est connecté, dans quel tenant, avec quels rôles, et quelle
page est sous ses yeux, puisqu'elle l'a servie. Elle trouve les personnes qui
peuvent agir, et le leur montre là où elles sont. Pas de service de push à
faire tourner, pas de liste d'appareils à tenir, pas de page à écrire.

> [!NOTE] **Édition Enterprise.**
> Les notifications relèvent de l'édition Enterprise. Sur le téléphone, elles
> arrivent par [Meerkat Companion](/product/companion).

## Une seule requête

Le service dit quoi, pour qui, et vers où cela mène. Il nomme le lien par son
propre nom de service et le chemin qu'il connaît déjà ; la passerelle retrouve
l'adresse publique.

```bash
curl -X POST http://meerkat:7070/api/notifications \
  -H "Authorization: Bearer $MEERKAT_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "id": "overdue-INV-2026-0142",
    "tenant": "Acme Logistics",
    "roles": ["BILLING"],
    "level": "warning",
    "title": "Invoice INV-2026-0142 is overdue",
    "body": "Northwind Traders has not paid the 4820.00 EUR due on 2026-10-20.",
    "detail": { "service": "billing", "path": "/invoices/INV-2026-0142" },
    "actions": [
      { "label": "Send a reminder", "service": "billing",
        "path": "/invoices/INV-2026-0142/remind", "method": "POST" }
    ],
    "channels": ["web", "mobile"]
  }'
```

L'identifiant est celui du service : renvoyer le même ne crée rien, et c'est
par lui que le service remplace plus tard le message, le retire, ou suit qui
l'a acquitté. Un message peut partir vers **tous les tenants** à la fois : une
personne membre de plusieurs d'entre eux ne le voit qu'une fois.

## Seulement à ceux qui peuvent agir

L'audience part des membres du tenant, restreints aux rôles ou aux personnes
nommés, et ne garde que ceux qui peuvent **ouvrir ce vers quoi le message
mène** : l'équipe de facturation ne reçoit la facture en retard que si la route
de facturation la laisse entrer. Les droits sont revérifiés à chaque affichage :
quelqu'un qui a quitté le tenant ne le voit plus. Quelqu'un qui rejoint le
tenant ou reçoit le rôle ensuite reçoit les messages encore en cours, et en est
prévenu une fois, pas une fois par message.

## Vu là où l'on travaille

- **Un compteur** sur la cloche de la barre de navigation, ou sur le bouton de
  compte sans la barre, dans chaque application ouverte.
- **Un tiroir** par-dessus la page, avec le niveau, le titre, le texte,
  l'émetteur et l'heure de chaque message.
- **Un snackbar** sur la page sous les yeux de la personne, au moment où un
  message arrive.
- **Une notification du bureau** quand l'onglet est en arrière-plan, une fois
  qu'elle l'a activée.
- **Une page** qui les liste toutes, avec recherche et filtres, servie par la
  passerelle à vos couleurs.
- **Un mail**, quand le service en demande un.
- **Son téléphone** : une notification native, même application fermée,
  scellée de bout en bout pour l'appareil.

![Le tiroir ouvert depuis la cloche de la barre du portail : chaque notification avec son niveau, son titre, deux lignes de texte, qui l'a envoyée et quand, la croix qui la ferme, et dessous l'action, Ouvrir et Acquitter](img/console/notifications-drawer.webp)

## Actions et acquittements

Un message **propose des actions** ou **demande un acquittement**.

Une action est un bouton, deux au plus, qui appelle votre service au nom de la
personne qui l'a pressé, par la passerelle, avec sa session : "Relancer le
client", "Approuver", "Ouvrir le ticket". Le service authentifie l'appel comme
n'importe quel autre, et le lecteur voit sa réponse sous le message, depuis le
tiroir, la page, la notification du bureau ou le téléphone.

L'acquittement, c'est pour ce qui doit être vu : par **un seul lecteur** pour
tous (le premier qui acquitte le clôt pour tout le monde) ou par **chaque
lecteur**. Tant qu'il n'est pas donné, le message ne peut pas être rangé. Votre
service est rappelé à chaque acquittement, la console montre en direct qui l'a
fait et qui ne l'a pas encore fait, et le journal d'audit garde qui et quand.

## Tenu à jour par le service

Le service garde la main sur ce qu'il a envoyé. Il **remplace** un message par
un plus récent, qui prend sa place ; il **retire** celui qui ne tient plus, qui
quitte toutes les listes sans rien laisser à sa place ; et quand le travail est
fait, il marque le message lu ou fermé pour tous, ou pour la seule personne qui
l'a fait. Un message peut aussi partir en **exercice**, étiqueté comme tel
partout où il paraît, pour s'entraîner à une procédure avec une audience
réaliste.

## Sous contrôle

Les notifications s'activent à trois endroits, chacun ne pouvant que les couper
pour sa part : l'administrateur de la passerelle, celui de l'application et
celui de chaque tenant. L'administrateur d'un tenant voit ce qui a été envoyé à
son tenant, qui l'a lu et qui l'a acquitté, retire un message, et peut en
envoyer un depuis la console. Chaque publication, remplacement, retrait et
acquittement s'inscrit au journal d'audit. Les services autorisés à publier se
décident aussi dans la console, comme les appelants du planificateur.

![Who may publish notifications : comment sont identifiés les services qui appellent l'API, sans justificatif ou avec un jeton Meerkat, et s'ils entrent tous ou seulement ceux de la liste](img/console/notifications-access.webp)

![La section Notifications d'un tenant : l'interrupteur du tenant, New notification, et ce qui a été envoyé avec qui l'a lu et qui l'a acquitté, le pointeur sur une ligne montrant Replace et Withdraw à son bout](img/console/tenant-notifications.webp)

## Pour aller plus loin

- [Notifier vos utilisateurs](/docs/operations/notifications) : pour le
  développeur du service, le message champ par champ.
- [Les notifications dans la console](/docs/console/notifications) : pour les
  administrateurs.
- [Meerkat Companion](/product/companion) : les notifications sur le
  téléphone.
- [Dans vos applications](/product/inside-your-applications) : la cloche et le
  reste de ce que la passerelle ajoute à vos pages.
