---
title: Using the Meerkat app
section: Meerkat Companion
order: 187
summary: Install the app, pair it from your profile, open your applications and read your notifications on the phone, approve your sign-ins, and what to do when the phone is lost.
---

# Using the Meerkat app

The Meerkat app puts the applications of a gateway on
your phone or tablet: the pages your access opens, their notifications, and the
approval of your sign-ins. This page is for the person who uses it; the
administrator's side is on [Offering the app](/docs/mobile/offering).

> [!NOTE] **Enterprise edition.**
> The app pairs with a gateway running the Enterprise image. Approving your
> sign-ins is the exception: it works with every edition, Community included
> (see [Approving your sign-ins](#approving-your-sign-ins)).

The app is offered when your administrator turned it on. You then find a
**Mobile app** link in your profile, which the account menu opens.

## Install it

Search for **Meerkat Companion** on the App Store or Google Play, or use the
store buttons of the profile's Mobile app page. The app is the same for every
gateway: it shows nothing before a pairing.

## Pair it

On a computer, signed in to the gateway:

1. Open your **profile** from the account menu, then **Mobile app**.
2. **Confirm it is you.** Pairing a device adds a way into your account, so the
   page first asks for a fresh proof: a code from your authenticator app, a
   passkey, a code sent by mail, your password, or a new sign-in at an authority
   already linked to your account (see
   [Confirm it is you](/docs/auth/flow-pages#confirm-it-is-you)). An account with
   none of these cannot pair a device: the page says so. Right after signing in
   with your second factor (in the last five minutes), that sign-in is the proof:
   the page shows the QR code at once.
3. **Scan the QR code** the page then shows, with the app (**Scan**) or with the
   phone's camera, which opens the app, or offers the stores when it is not
   installed. The code is valid for two minutes and renews itself.
4. The phone shows **a six-digit code**. Type it on the profile's page: the
   boxes appear once the phone has scanned. Five wrong codes cancel the pairing,
   and a new QR code starts again.

![The profile's Mobile app page after Confirm it is you, once the phone has scanned: the QR code with the tenant it pairs in, Acme Logistics, the phone waiting in Your devices, and the six boxes for its code](img/console/mobile-pair.webp)

The phone shows the application, the tenant and the gateway it is paired with.
It then offers to allow notifications: say no and the pairing works without
them; you can allow them later in the phone's settings.

A proof is used once: pairing a second device asks for a new one.

A pairing is made **in a tenant**: the one your web session is in, which the
page names under the QR code when there are several. To pair the same phone
with another tenant, switch your session to it and show the QR code again. A
session in no tenant has no Mobile app page.

## Open on my phone

A page you have open in the browser opens on your phone in one scan: the phone
icon in the portal bar, beside the bell, or **Open on my phone** in the account
button when there is no portal bar. It leads to your profile's **Mobile app**
page, with that page named. Its QR code pairs the phone in your session's tenant
and opens the page in the app; on a phone already paired with this gateway, it
opens the page at once.

Unlike the approval of your sign-ins, this needs the phone to reach the
gateway: its public name, the company network or a VPN.

## Several accounts and tenants on one phone

One phone holds as many pairings as you make: several tenants, several
gateways, even several accounts. The app's list (the Meerkat icon) shows each
one with its application, its tenant and account, and its gateway; its unread
notifications are counted on its line. A tap opens it.

Touching and holding the Meerkat icon lists your applications too, so you open
one straight away.

::: gallery compact
![The app's list of pairings: each line shows its application, its tenant and account, and its gateway](img/companion/iphone-1-list.webp) The list of pairings: one line per application, tenant and gateway, with its unread count.
:::

You may also add one to the Home Screen with its own icon: the application's
logo, with a band in the tenant's initials and the colour you pick. On Android,
the app places the shortcut itself. On iPhone and iPad:

1. In the list, swipe the pairing (or touch and hold it), then **Add to Home Screen**. Safari opens and downloads a profile.
2. Allow the download in Safari.
3. Open **Settings**: **Profile Downloaded** is at the top. Open it.
4. Press **Install**.
5. Enter the phone's passcode. The icon appears on the Home Screen.

## The app

A pairing opens on the first page of its menu, under the app's header: the
application's name, then the tenant and your account.

- **The menu** (top left) lists the pages your access opens, in the order your
  administrator chose. A greyed entry is an application turned off for now.
  Under them, **Notifications** with its count of unread, **Approve sign-ins**
  when the gateway allows it, and **My applications**, back to the list of
  pairings.
- **Light or dark**: an icon in the header, when the applications of the menu
  can switch. Each press moves to the next choice: automatic (the phone's),
  light, dark.
- **The language**: a globe in the header, when they speak two languages or
  more. The phone's language, or one of theirs.

Both choices are kept on your account, as on the web, so the browser follows
them at your next sign-in.

A link to another site opens in the phone's browser, never in the app.

::: gallery compact
![An application's page in the app, signed in, under the app's header](img/companion/iphone-2-dashboard.webp) A page of your application, under the app's header.
![The app's menu: the pages your access opens, then Notifications and My applications](img/companion/iphone-3-menu.webp) The menu: your pages, then Notifications, Approve sign-ins and My applications.
:::

## Notifications

Allowed on the phone, notifications arrive with the app closed: the
application, the tenant, the title and the text. A tap opens the page it leads
to, when that page is in the app's menu; otherwise the notifications screen.
Acknowledge, and the actions a notification offers, are on it too (touch and
hold on iPhone).

**Each pairing has its notifications screen**, from **Notifications** in its
menu: your notifications in that tenant, newest first, under the same header,
the page you were on kept underneath. **Received** and **Closed** split them.

- pressing one marks it read;
- **Open** goes where it leads, when the app can show that page, or to the
  phone's browser for an address outside the gateway;
- **Acknowledge**, when it asks for it;
- its actions, two at most, each with its result: sending, done, refused by the
  service;
- **Close** puts it under **Closed**, where **Reopen** gives it back;
- older ones load at the end of the list.

The unread count is on the Meerkat icon (all pairings together), on each pairing
of the list, and on **Notifications** in the menu.

::: gallery compact
![A native notification on the lock screen, named by its application and its tenant](img/companion/iphone-4-notification.webp) A notification with the app closed: its application, its tenant, the title and the text.
:::

## Approving your sign-ins

When the gateway allows it, your phone can approve your sign-ins in any browser,
instead of a code (see [Two-factor](/docs/auth/mfa#approving-on-a-phone)). It
works in every edition, and the phone only needs Internet: it talks to
Softwarity's push relay, never to the gateway, so a gateway on a laptop or
inside a company network offers it too.

**Add a phone** from your profile, **Security**, **Approve sign-ins on a
phone**:

1. Install **Meerkat Companion**, free: the page links to the stores.
2. The page shows a QR code. When your account already has a second factor (an
   authenticator app, a passkey, a phone that approves), it first asks for it:
   a phone added there is a way around that factor.
3. Scan it with the app. The page names the phone that scanned, its name and
   model.
4. Type on the page the six-digit code the app shows.

That phone is your account's, not a tenant's: in the app it shows *Approves
your sign-ins*, with no menu. The same profile page lists the phones that
approve your account, each with **Remove**.

**With the app already paired** (Enterprise edition), turn it on with **Approve
sign-ins** in a pairing's menu instead. The phone needs a screen lock: turning
it on asks for its biometrics or its code. It is your account's, on that
gateway: one pairing is enough, whatever its tenant.

**Then, at a sign-in:**

1. After your password, the page says **Approve on your phone** and shows two
   digits.
2. The phone receives **Sign-in to approve**. No notification? Open the Meerkat
   app: the request waits there.
3. The app shows the application, the gateway, the account, the browser, its
   address and the time. Type the two digits the page shows, then **Approve**:
   the phone asks for your biometrics, and the page goes on by itself.

![The sign-in page waiting for the phone: Approve on your phone, and the two digits to type on it](img/console/phone-approval.webp)

A request lives two minutes; a new sign-in replaces the one waiting. With
several phones, the first to answer wins. **Use a code instead**, on the page,
stays open all along.

**It was not me** refuses the sign-in and mails you: whoever tried knows your
password, change it. A wrong number refuses too. Three refusals in a row pause
the approval for a quarter of an hour; the code still works. A browser you
trust skips the phone, as it skips the code.

If the push relay cannot be reached, the page offers a code from your
authenticator app or a backup code instead. Keep your backup codes, all the
more when the phone is your only second factor.

If the phone's biometrics change, turn the approval off and on again.

## Removing a pairing

- **From the app**: in the list, swipe the pairing (or touch and hold it), then
  **Remove this device**. The gateway forgets it and its notifications stop.
- **From your profile**: **Mobile app**, **Your devices**, **Remove**. It ends
  the session its app opened.
- **A phone that only approves your sign-ins**: profile, **Security**,
  **Approve sign-ins on a phone**, **Remove**. Removed in the app instead, it leaves
  the gateway within a few minutes.

A pairing removed elsewhere, by you or by an administrator, or that your
account lost (a tenant you left, a password reset), says on the phone that it
is no longer paired: remove it from the list, and pair again if you still want
it.

## A lost phone

From a computer, at once:

1. Your **profile**, **Mobile app**, **Your devices**: **Remove** each pairing of
   that phone, one per tenant. Its sessions end, and it neither receives your
   notifications nor approves your sign-ins any more. A phone that only
   approves your sign-ins is removed from **Security**, **Approve sign-ins on a
   phone**.
2. If the phone was how you approve your sign-ins, sign in with a code from your
   authenticator app, or a backup code.
3. If you cannot sign in, an administrator removes it from your account.

Think somebody knows your password as well? Reset it: a password reset by the
mailed link forgets every phone of the account.

## When something is refused

| The app says | What to do |
|---|---|
| The camera is not allowed | allow it in the phone's settings, or scan the QR code with the camera app |
| The QR code has expired or was already used | show a new one on the profile's page and scan it again |
| The address is not https | the gateway must be reached over HTTPS: ask your administrator |
| The gateway does not offer the app on this kind of device | the application is offered on the other format only |
| The phone's clock is off | set the date and time to automatic |
| The account, the tenant or the hours refuse | the sentence says which; the pairing comes back once allowed |
| This device is no longer paired | remove it from the list, and pair again from your profile |
