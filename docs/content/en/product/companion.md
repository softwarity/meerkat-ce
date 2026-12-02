---
title: Meerkat Companion
section: The product
order: 6.8
summary: Your applications on your users' phones, signed in, with native notifications and sign-in approval, without publishing an app on the stores.
---

# Meerkat Companion

Putting an internal application on a phone usually means a mobile project: a
store account, a review, an app to build and maintain, and a way to sign in on
it. **Meerkat Companion** removes all of it. It is one app, published by
Softwarity on the App Store and Google Play, and **filled by your gateway**:
your users install it, pair it with their account, and find your applications
in it, already signed in.

> [!NOTE] **Enterprise edition.**
> The mobile portal and the notifications on the phone need a gateway in the
> Enterprise edition. The sign-in approval works with every edition,
> Community included.

::: gallery
![The pairings of the app](img/companion/iphone-1-list.webp) One app for every gateway: each pairing shows its application, its tenant and the gateway.
![An application in the app](img/companion/iphone-2-dashboard.webp) Your application's page, signed in, under the app's header in your application's name.
![The app's menu](img/companion/iphone-3-menu.webp) The menu the gateway gives this person: only the pages their access opens, and the notifications.
![A notification on the phone](img/companion/iphone-4-notification.webp) A native notification, app closed, named by its application and its tenant.
:::

## Your applications on the phone, without publishing an app

You choose, in the console, the pages your applications offer on a phone and
on a tablet. Your users get them in Meerkat Companion, under your application's
name, logo and colours, each person seeing only the pages their access opens.
No Apple or Google account, no store review, no mobile code: a page you change
on your side is changed in the app. The gateway already knows who your users
are and what they may open; the app carries that to their pocket.

![Application > Mobile in the console: the pages offered on phones, in the order of the menu, and the app's menu previewed beside them](img/console/mobile-phone.webp)

## Notifications on the phone

What your services already publish reaches the phone as **native
notifications**, even with the app closed, when they ask for the mobile
channel. Each one is **sealed end to end** for its device: the push relay,
Apple and Google only see a neutral "New notification". The person
acknowledges it, or presses one of its actions, from the phone; a tap opens
the page it leads to, in the app. Unread counts sit on the app's icon and in
its menu. How a service publishes one, and what your users see on the web, is
on [Notifying your users](/product/notifications).

## Sign-in approval

A second factor beside the authenticator code: the sign-in page shows two
digits, the person types them on the phone, and the phone's biometrics sign
the answer. It works for a sign-in from any browser, a shared computer or one
an automated test drives, and a push accepted out of habit approves nothing.

It is in every edition. A person adds a phone from their profile, **Security**:
the pairing and the answers go through Softwarity's push relay, sealed end to
end, so the phone never needs to reach the gateway, and a gateway on a laptop
or inside a company network offers it too.

## And around it

- **Several accounts and tenants on one phone**, each pairing showing its
  tenant and its account, with its own notifications.
- **Light or dark, and the language**, offered in the app when your
  applications offer them, kept on the account as on the web.
- **A Home Screen shortcut** per application and tenant.
- **Open on my phone**: a phone icon in the portal bar, or an entry in the
  account button, leads to a QR code that opens the current page in the app.
- **Administrators keep the hand**: they see an account's paired phones in
  the console and remove one, a lost phone included; a disabled account, a
  member removed or a password reset take the phones with them.
- **Built for security**: pairing needs a fresh proof that it is the person,
  the phone signs every request with a key that never leaves its secure
  hardware, and every act of the phone goes through the same checks as a
  sign-in (the account, the tenant, the working hours).

## Getting started

Three steps, one per person involved. The gateway must be in the Enterprise
edition and reachable from the phones at its public address.

1. **The administrator offers the app.** In the console, **Application,
   Mobile** (`/application/mobile`): turn on **Offer the app on phones**, then
   **Add an entry** for each page the phone menu offers. The preview beside the
   list shows the app's menu as a person will see it. Tablets get the same menu,
   or their own with **A menu of its own on tablets**. See
   [Offering the app](/docs/mobile/offering).
2. **Each user pairs their phone.** They install **Meerkat Companion** from the
   App Store or Google Play, then on a computer open their profile, **Mobile
   app** (`/profile/mobile`), confirm it is them, scan the QR code with the
   phone, and type on the page the six-digit code the phone shows. See
   [Using the Meerkat app](/docs/mobile/using).
3. **Your services publish to the phone.** A notification reaches it when it is
   published with the mobile channel, `"channels": ["web", "mobile"]`. See
   [Notifying your users](/docs/operations/notifications).

Only approving sign-ins? None of the above: turn on **Allow approving sign-ins
on a phone** in **Application, Security**, and each person adds a phone from
their profile, **Security**. See [Two-factor](/docs/auth/mfa#approving-on-a-phone).

![A user's Mobile app page, step 2: the QR code to scan with the phone, the tenant it pairs in, and once scanned, the boxes for the six-digit code the phone shows](img/console/mobile-pair.webp)

To check it worked: the phone lists the pairing with your application's name,
the tenant and the gateway, and opens the menu you declared; in the console,
**Application, Users**, the person's drawer lists it under **Paired phones**; and **Test on my
phones**, on Application, Mobile, sends a test notification to your own paired
phones.

## Go further

- [The Meerkat app](/docs/mobile/overview): what it gives and how it holds.
- [Offering the app](/docs/mobile/offering): for the administrator.
- [Using the Meerkat app](/docs/mobile/using): for your users.
- [Applications in the app](/docs/mobile/applications): for the teams whose
  pages it shows.
- [The showcase](/showcase/index): the console's mobile screens.
