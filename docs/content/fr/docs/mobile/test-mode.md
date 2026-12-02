---
title: Mode test
section: Meerkat Companion
order: 189
summary: Essayer les menus de l'application Meerkat sur une gateway sans nom public, un portable ou un nom interne, par une adresse temporaire que Cloudflare ouvre et que seule l'application peut utiliser.
---

# Mode test

L'application s'appaire avec une gateway qu'elle joint en HTTPS, sous le nom
d'hôte de la gateway. Une gateway sur un portable
(`https://localhost:8443`) ou derrière un nom interne n'a ni l'un ni l'autre
pour un téléphone : le mode test lui en donne un pour un temps, sans
enregistrement DNS à vous et sans ouvrir de port.

Le mode test ne sert qu'à essayer les **menus** de l'application. L'approbation
des connexions sur un téléphone n'en a pas besoin : le téléphone passe par le
relais de push de Softwarity et ne joint jamais la gateway (voir
[Second facteur](/docs/auth/mfa#approuver-sur-un-tlphone)).

> [!NOTE] **Édition Enterprise.**
> Le mode test vient avec l'image Enterprise, comme le reste de l'application.

## Comment ça marche

Activer le mode test demande à **Cloudflare** une adresse temporaire, par un
[tunnel rapide](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/do-more-with-tunnels/trycloudflare/) :
la gateway lance `cloudflared`, livré dans l'image Enterprise, et obtient
une adresse aléatoire comme `https://shy-river-1234.trycloudflare.com`, couverte
par le certificat de Cloudflare. Il ne faut aucun compte Cloudflare, et rien
n'est écrit dans votre DNS.

Tant qu'elle est ouverte :

- **Le QR code du profil porte l'adresse de test**, quelle que soit l'adresse
  de votre navigateur : vous pouvez ouvrir votre profil sur `localhost` et
  scanner.
- **Seule l'application passe.** L'appairage (avec son jeton à usage unique),
  les appels que le téléphone signe de sa clé et les pages que l'application
  ouvre depuis une session à elle passent. Un navigateur qui trouve l'adresse
  n'obtient rien : la page de connexion et toute autre page répondent `404`.
- **L'adresse publique ne change pas.** L'émetteur des jetons et du
  fournisseur OpenID reste le même ; l'adresse de test n'est qu'une entrée de
  plus.

Elle se ferme d'elle-même à l'heure de fin choisie, quand vous coupez le mode,
ou quand la gateway s'arrête. **Les téléphones appairés par elle restent
dans les listes**, marqués **Adresse de test fermée** : ils ne joignent plus
la gateway, et l'adresse ne reviendra pas (la prochaine ouverture en
obtient une autre). Retirez-les, et appairez de nouveau, à la prochaine
ouverture.

> [!WARNING] **Un outil d'essai.**
> Cloudflare propose les tunnels rapides pour essayer, sans garantie de
> service. Donnez un vrai nom d'hôte à une gateway dont on dépend.

## Ouvrir l'adresse de test

::: steps
### Activer le mode test

Ouvrez **Application, Mobile** (`/application/mobile`), choisissez une
**durée** (de 15 minutes à 4 heures, 1 heure par défaut) et activez **Test
mode**. Après quelques secondes, l'écran montre l'adresse, l'heure de fermeture
et qui l'a ouverte. Un bandeau en haut de la console le signale, sur chaque
écran, jusqu'à la fermeture.

### Appairer le téléphone

Ouvrez votre profil, **Mobile**, comme d'habitude. La page dit qu'elle est en
mode test et jusqu'à quand ; scannez son QR code avec l'application et tapez
le code qu'elle affiche.

### Fermer

Coupez **Test mode**, ou laissez-le atteindre son heure de fin.
:::

![L'écran Mobile avec le mode test ouvert : l'adresse temporaire, l'heure de fermeture et l'interrupteur pour fermer](img/console/mobile-test-mode.webp)

![La page Appli mobile du profil en mode test : le QR code porte l'adresse temporaire, et la page dit jusqu'à quand](img/console/mobile-pair-test.webp)

## Qui peut, et comment l'interdire

L'interrupteur est au root et à l'administrateur d'applications, comme le reste
de l'écran Mobile. Ouverture et fermeture vont dans la
[piste d'audit](/docs/operations/audit), avec l'adresse et la raison de la
fermeture.

Une installation qui n'en veut pas l'interdit au déploiement : l'écran montre
alors l'interrupteur verrouillé, avec la raison.

| Déploiement | Réglage |
|---|---|
| Chart Helm | `mobile.testAddress: false` |
| Environnement | `MEERKAT_MOBILE_TEST_ADDRESS=off` |

La gateway a aussi besoin d'une sortie HTTPS vers Cloudflare tant que
l'adresse est ouverte.
