---
title: Connexion par code reçu par e-mail
section: Authentification
order: 108
summary: Se connecter avec un code à usage unique envoyé à son adresse, à la place d'un mot de passe, et le cadre qui rend cette porte défendable.
---

# Connexion par code reçu par e-mail

Se connecter sans mot de passe : la personne saisit son adresse, reçoit un code à six
chiffres, le saisit à son tour, et la session s'ouvre.

Elle est désactivée par défaut. Pour l'activer :

1. Configurez un relais de messagerie dans **Infra > Mail relay**, et envoyez son e-mail de test.
2. Dans **Application > Security**, carte **Sign in by e-mail**, activez **Allow signing in with an e-mailed code**.
3. Ouvrez `https://<plan-de-données>/login` dans une fenêtre privée : **Se connecter avec un code par e-mail** figure maintenant sous le formulaire.

Désactivée, le lien n'apparaît pas sur la page de connexion et ses adresses répondent 404.

Elle est réservée aux **comptes locaux** : le code tient lieu du mot de passe local. Elle
se ferme avec eux - l'autorité *Local accounts* désactivée dans **Infra >
Authentication**, le lien disparaît et les adresses répondent 404 - et un compte qui
n'existe que par une autorité externe (un fournisseur d'identité, un annuaire, GitHub) ne
reçoit jamais de code. La page qu'il voit est la même que pour une adresse inconnue.

## Ce que cela change

Avec cette porte, **la boîte aux lettres devient le moyen d'authentification**. Le compte
vaut alors ce que vaut la boîte aux lettres, pas davantage. L'argument est moins tranché
qu'il n'y paraît : si "mot de passe oublié" est ouvert, la boîte aux lettres est déjà un
moyen d'entrer, et le code ne fait que rendre explicite ce que la réinitialisation suppose
sans le dire. Mais c'est une décision et non un simple réglage, ce qui explique que
l'interrupteur soit désactivé par défaut.

## Le cadre

| Règle | Ce qu'elle empêche |
|---|---|
| **Plan de données uniquement** | La console ne s'ouvre jamais avec une boîte aux lettres : les pages ne sont pas montées sur le port d'administration, quel que soit le titulaire du compte |
| **Lié au navigateur** | Le code est scellé avec un identifiant de demande aléatoire, conservé dans un cookie. Un code dicté au téléphone n'ouvre rien sur la machine de celui qui appelle |
| **Premier facteur uniquement** | Le second facteur s'applique ensuite, comme après un mot de passe. Le code et un lien de réinitialisation passent par le même canal : dispenser du second facteur reviendrait à donner les deux moitiés à celui qui tient la boîte aux lettres |
| **Dix minutes, usage unique** | Un code resté dans une boîte de réception ne peut pas être rejoué, et une boîte ouverte la semaine suivante n'ouvre rien |
| **Un seul code valide** | Demander un nouveau code invalide le précédent |
| **Pas d'énumération** | La même page, le même statut et le même cookie, que l'adresse existe ou non |
| **Double limitation** | L'envoi est limité par adresse, les essais de code par navigateur |

> [!NOTE]
> Une autorité ne peut pas prendre l'identifiant `code`.

## Ce que voit la personne

1. Sur la page de connexion, **Se connecter avec un code par e-mail**.
2. Elle saisit son adresse. La page suivante indique qu'un code est en route, sans dire
   s'il existe un compte derrière cette adresse.
3. Elle saisit le code reçu. Si son compte est soumis à un second facteur, il lui est
   demandé ensuite, exactement comme après un mot de passe.

L'historique des connexions nomme la porte empruntée : *code par e-mail*, ou *code par
e-mail + code* quand un second facteur a suivi.

## Ce qui n'existe pas

Le **lien magique** - un clic dans l'e-mail au lieu d'un code - n'est pas développé. C'est
un choix : n'importe quel outil qui analyse le courrier peut cliquer sur un lien, et un
lien se transfère d'un seul geste.

Interdire cette porte **par compte ou par rôle** n'est pas développé non plus :
l'interrupteur est global. Pour un compte d'administration, la protection actuelle tient à
la structure même du produit : la console ne s'ouvre jamais de cette façon.
