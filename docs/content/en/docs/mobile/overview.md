---
title: The Meerkat app
section: Meerkat Companion
order: 185
summary: Your applications on your users' phones and tablets, signed in, with native notifications and sign-in approval, without publishing anything on the stores.
---

# The Meerkat app

One app, **Meerkat** (Meerkat Companion on the App
Store and Google Play), published by Softwarity and filled by your gateway. Your
users install it, pair it with their account from their profile, and find on
their phone what the gateway already does for them on the web.

> [!NOTE] **Enterprise edition.**
> The app's menus and notifications need a gateway running the Enterprise
> image. Sign-in approval works with every edition, Community included.

## What it gives

**Your own applications on the phone, without publishing an app.** You declare a
phone menu and a tablet menu in the console: the pages of your applications,
in the order you choose. Your users get those pages in the Meerkat app, signed
in, under the app's header (your application's name, logo and colours) and its
menu, each person seeing only the pages their access opens. No Apple or Google
account, no store review, no mobile code: a page changed on your side is
changed in the app.

**Notifications on the phone.** What your services already publish reaches the
phone as native notifications, even with the app closed, when they ask for the
mobile channel. Each one is sealed end to end for its device: the push relay,
Apple and Google see a neutral "New notification", never the title or the text.
Acknowledge and the actions a notification offers work from the phone; a tap
opens the page it leads to, in the app.

**Sign-in approval on the phone.** A second factor beside the authenticator
code: the sign-in page shows two digits, the person types them on the phone,
and the phone's biometrics sign the answer. It works for a sign-in in any
browser, a shared computer or one an automated test drives. It is in every
edition and needs no app offered by the administrator: each person adds a
phone from their profile, **Security**, and the phone and the gateway only
need to reach Softwarity's push relay, so a gateway with no public name offers
it too (see [Two-factor](/docs/auth/mfa#approving-on-a-phone)).

And around them:

- **several accounts and tenants on one phone**, each pairing named by its
  tenant and its account, with its own notifications screen;
- **unread counts** on the Meerkat icon, on each pairing and in the menu;
- **light or dark, and the language**, in the app's header when your
  applications offer them, kept on the account as on the web;
- **a Home Screen shortcut** per application and tenant, its icon your logo
  with the tenant's initials;
- **Open on my phone**: a phone icon in the portal bar, or an entry in the
  account button, leads to a QR code that opens the current page in the app (see
  [Open on my phone](/docs/mobile/using#open-on-my-phone));
- **paired phones in the console**: an administrator sees an account's or a
  member's phones and removes one, a lost phone included; a disabled account,
  a member removed or a password reset take the phones with them.

::: gallery
![The pairings of the app](img/companion/iphone-1-list.webp) One app for every gateway: each pairing shows its application, its tenant and the gateway.
![An application in the app](img/companion/iphone-2-dashboard.webp) Your application's page, signed in, under the app's header in your application's name.
![The app's menu](img/companion/iphone-3-menu.webp) The menu the gateway gives this person: only the pages their access opens, and the notifications.
![A notification on the phone](img/companion/iphone-4-notification.webp) A native notification, app closed, named by its application and its tenant.
:::

## How it holds

- **A pairing is a key in the phone.** The person shows a QR code in their
  profile, after confirming it is them, and types back the code the phone
  displays. The phone then signs what it asks with a key that never leaves its
  secure hardware. No password is typed in the app.
- **Every act of the phone goes through the same checks as a sign-in**: the
  account, its membership, the tenant and the working hours. Removed from the
  profile or the console, a phone opens nothing more and receives nothing more.
- **A relay, said plainly.** Notifications and sign-in approvals reach the
  phone through a relay Softwarity runs on Cloudflare, `push.softwarity.io`: it
  hands them to Apple and Google, the only ones that can wake a phone. What it
  carries is sealed end to end, for the phone or for the gateway: it reads
  none of it, keeps a pairing or an answer a few minutes and a phone's message
  to its gateway seven days at most, and logs only counts.
- **The gateway needs** the Enterprise edition, HTTPS, its own host name, and an
  outbound HTTPS way to Softwarity's push relay for the notifications that reach
  a closed app. Sign-in approval alone needs only that way out to the relay.

## Where to go next

| You are | Read |
|---|---|
| the administrator who turns it on and builds the menus | [Offering the app](/docs/mobile/offering) |
| a person who uses it | [Using the Meerkat app](/docs/mobile/using) |
| the developer of an application behind the gateway | [Applications in the app](/docs/mobile/applications) |
| the developer of a service that notifies | [Notifying your users](/docs/operations/notifications) |

## To get started

1. An administrator turns it on and builds the menus: **Application, Mobile** (`/application/mobile`), see [Offering the app](/docs/mobile/offering#offer-the-app).
2. Each person installs the app and pairs it from their profile: see [Pair it](/docs/mobile/using#pair-it).
3. A service sends to the phones by adding the mobile channel to a notification, `"channels": ["web", "mobile"]`: see [Notifying your users](/docs/operations/notifications).

For sign-in approval alone, none of this: the administrator turns on **Allow
approving sign-ins on a phone** in **Application, Security**, and each person
adds a phone from their profile, **Security**: see
[Approving your sign-ins](/docs/mobile/using#approving-your-sign-ins).
