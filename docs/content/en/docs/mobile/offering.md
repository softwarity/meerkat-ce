---
title: Offering the app
section: Meerkat Companion
order: 186
summary: Turning the Meerkat app on, the phone and tablet menus and their preview, notifications and sign-in approval on the phone, paired phones, and what an administrator's act does to them.
---

# Offering the app

Softwarity publishes one app, **Meerkat** (Meerkat
Companion on the App Store and Google Play), that any Meerkat gateway fills. A
person pairs it with their account from their profile. The app then opens the
applications of the gateway in its own web view, under its own header and menu,
receives their notifications natively, app closed, and can approve the
account's sign-ins. What it gives, in short, is on
[The Meerkat app](/docs/mobile/overview).

> [!NOTE] **Enterprise edition.**
> The Mobile screen and everything the app asks of the gateway come with the
> Enterprise image. Approving sign-ins on a phone does not: it is in every
> edition and needs no app offered here (see [Approving sign-ins](#approving-sign-ins)).

You publish nothing, hold no Apple or Google account and write no mobile code:
you choose, in the console, which pages the app offers.

This page is the administrator's. What a person does with the app is on
[Using the Meerkat app](/docs/mobile/using); what an application behind the
gateway should know is on [Applications in the app](/docs/mobile/applications).

## What the gateway needs

- **The Enterprise edition.** The community image shows the screen locked and
  answers `404` to everything the app asks.
- **HTTPS.** The app pairs with nothing else. Reached over plain HTTP, the
  profile's page says so instead of pairing.
- **Its own host name.** The gateway is served at the root of its host,
  `https://apps.example.com`, never under a path such as
  `https://example.com/gateway/`: the app is given the scheme and the host, and
  nothing else.
  A gateway with no public name, on a laptop or an internal host, can still try
  the app's menus with a phone: see [Test mode](/docs/mobile/test-mode).
  Approving sign-ins does not need it.
- **A way out to the push relay**, for the notifications and the sign-in
  requests that reach a phone with the app closed: outbound HTTPS to
  `https://push.softwarity.io`, nothing coming in. It is fixed: only
  Softwarity's relay holds the keys that reach the app. Without it, the app
  still shows the notifications and a pending sign-in request when it is
  opened, since it reads them from the gateway.

## Turning it on

**Application, Mobile** (`/application/mobile`). Two formats, **Phone** and **Tablet**, chosen at the
top of the screen. Each has its own switch and its own menu:

- **Offer the app on phones** - on, phones can be paired and get this menu;
  off, phones cannot be paired.
- **A menu of its own on tablets** - on, tablets get this menu; off, tablets get
  the phone's.

The app is offered as soon as one of them is on. With both off, the profile has
no Mobile app page and the app is told the gateway no longer offers it.

| Phone | Tablet | A phone gets | A tablet gets |
|---|---|---|---|
| on | off | the phone's menu | the phone's menu |
| off | on | nothing: refused when it scans | the tablet's menu |
| on | on | the phone's menu | the tablet's menu |
| off | off | the app is off | the app is off |

The format a device declared when it was paired decides whether it is still
offered the app. Turn the phone format off and the phones already paired say
the application is no longer offered on phones; their pairing stays, and works
again when the format comes back.

The screen is root's and the application administrator's. Each change is saved
at once.

## Offer the app

::: steps
### Check the prerequisites

The Enterprise image, HTTPS, the gateway at the root of its own host name, and
outbound HTTPS to `https://push.softwarity.io` (see
[What the gateway needs](#what-the-gateway-needs)).

### Switch the phone format on

Open **Application, Mobile** (`/application/mobile`), keep the **Phone** format
selected at the top, and turn on **Offer the app on phones**.

### Add the entries of the menu

Press **Add an entry**. In the drawer, pick the **Application (route)**, an
optional **Page (path)** such as `m/dashboard`, a **Label** and an **Icon**, then
**Save**. Add as many entries as the menu needs and drag them into order.

### Check the preview

Beside the list, the phone shows the menu as somebody who may open every page
sees it, with your application's name, logo and colours.

### Pair your own phone

Install the app and pair it from your profile, as any person does: see
[Pair it](/docs/mobile/using#pair-it).

![The profile's Mobile app page once the phone has scanned: the QR code, the tenant named under it, and the boxes for the phone's six-digit code](img/console/mobile-pair.webp)

### Send a test

Back on **Application, Mobile**, press **Test on my phones**. A message at the
bottom of the screen says how many of your devices were sent the test and how
many the push relay accepted, for example *Test sent to 2 devices, 2 accepted
by the push relay.*, and the notification shows on your phone. If you have no
paired device with notifications on, the test is refused with *you have no
paired device with notifications on: pair one from your profile (Mobile app),
and allow notifications on it*. A device the relay did not accept is named with
the relay's answer.
:::

For tablets, select **Tablet** at the top and turn on **A menu of its own on
tablets**; leave it off and tablets get the phone's menu.

## The menus

An **entry** is a page: an application (a UI route), a page inside it (a path
such as `m/dashboard`; empty, the route's own page), a label (empty, the route's
name) and an icon. Drag the entries to order them; a click opens one in the
drawer, with its switch and **Remove**.

What each person sees is computed from their access:

- an entry whose route their roles in the tenant do not open is left out;
- an entry whose route is **turned off** stays, greyed and not opened, until the
  route is back on;
- an entry you turn off here, or whose route was removed, is left out. The list
  flags both.

**Notifications is always in the menu**, under the entries, and is not an entry
you add: a person with no page here still gets their notifications, and the app
opens on them.

![Application, Mobile on the Phone format: four entries, one on a page inside Billing, the Notifications row always in the menu, and beside them the app's menu previewed in light](img/console/mobile-phone.webp)

## The preview

Beside the list, a phone (or a tablet) shows the app's menu as somebody who may
open every page sees it, with the application's name, logo and colour from the
[branding](/docs/customise/branding) and the [theme](/docs/customise/theme), in
light or in dark. Each person sees only their own entries.

![The Tablet format: a menu of its own with seven entries, previewed in dark on a tablet, the light or dark switch in its header](img/console/mobile-tablet.webp)

The header of the preview shows the two switches the app offers when the
applications of the menu offer them:

- **light or dark**, when one of them lets its pages be switched (its route
  offers the switch, see [Light and dark](/docs/customise/color-scheme));
- **the language**, when they speak two languages or more between them (each
  route's **Locales**).

On the web, the gateway's bar or account button carries these switches. In the
app they stand down, and the app's header carries them instead. The choice is
kept on the account, as on the web, and the pages wear it.

The menu also shows **Approve sign-ins** when the gateway allows it (see
[below](#approving-sign-ins)).

## Notifications on the phone

[Notifications](/docs/console/notifications) reach the phone when they are
published to the mobile channel: `channels` set to `["mobile"]` or
`["web", "mobile"]`, and optionally `mobile.detail`, the phone's own link (see
[the message](/docs/operations/notifications#the-message)). Without `channels`,
a notification is a web one only. A tenant's notification builder in the console
sends to both channels whenever the app is offered, and says so under the
message.

- **Who receives it on the phone**: the same rule as on the web, applied to the
  phone's link, then only the accounts with a paired device in that tenant.
- **Sealed end to end.** Each push is encrypted for one device, with a key only
  the gateway and that device hold. The relay, Apple and Google see a neutral
  "New notification" in the reader's language; the app opens the real title and
  text on the phone. A message that does not come from the gateway is not shown
  as one.
- **Withdrawn or replaced**, a notification is taken off the phone.
- **Open** on the phone leads only to a page of the app's menu for that format
  (the entry's page or a page under it), or to an https address outside the
  gateway, opened in the phone's browser. A desktop page never opens in the app.
  Without such a link, the tap opens the notifications screen.
- **Acknowledge and the actions** work from the phone. An action pressed there
  is made by the gateway, through its route, as the reader: the service gets
  the request it would get from the web.

**Test on my phones**, on the Mobile screen, sends a test notification to your
own paired devices and says what the relay answered for each. It needs a
device of your own, paired with notifications allowed (see
[Send a test](#send-a-test) for what success and failure look like).

## Approving sign-ins

A phone can be a second factor: the sign-in page shows two digits, the app asks
for them, and the phone's biometrics sign the answer. It is in every edition,
and it does not need the app to be offered here. You allow it on
**Application, Security** (`/application/security`) with the switch **Allow
approving sign-ins on a phone**; then each person adds a phone from their
profile, **Security**, through Softwarity's push relay, with no address of the
gateway for the phone to reach. A phone already paired here can approve too:
the person turns it on in the app's menu. See
[Two-factor](/docs/auth/mfa#approving-on-a-phone) for the rules, and what
turning it off does to the accounts that relied on it.

## Paired phones

A device is paired by its person, from their profile, never by an
administrator. You see and remove them:

- **Application, Users** (`/application/users`), an account's drawer, **Paired phones**: every tenant
  (see [Users](/docs/console/users));
- a member's drawer, **Paired phones**: that tenant's only, which is what a
  tenant administrator sees (see [Members](/docs/console/organisation)).

**Remove** forgets the device and ends the web session its app had opened. The
person pairs it again if they still want it.

## What an administrator's act does to a phone

| Act | The phone |
|---|---|
| **Remove**, in an account's or a member's drawer | forgotten, its app's session ended; the app says it is no longer paired |
| The account **disabled** or **deleted** | all its devices forgotten: enabling it again means pairing again |
| The member **removed** from a tenant | the devices paired in that tenant forgotten |
| The tenant **deleted** | every device paired in it forgotten |
| A **password reset** through the mailed link | every device of the account forgotten, with its pending sign-in requests |
| The account outside its validity dates or its working hours, its membership or the tenant turned off, or the account no longer recognised by its authority | refused, with a sentence the person reads in the app; the pairing stays and works again once allowed |
| The phone format turned off | refused, as above; the pairing stays |

A forgotten device receives nothing more, and the app tells the person to
remove it from its list and pair again.

The audit trail keeps each pairing asked for, confirmed or failed, each device
removed (and by whom), and each approval turned on or off.

## A shortcut on the Home Screen

The app is the same for every gateway and every tenant: what tells them apart is
the shortcut a person may add. Its icon is the application's logo with a band in
the tenant's initials and a colour the person picks; its label is the tenant's
name, which they may change. The gateway draws the icon.

The quickest way in needs no shortcut: touching and holding the Meerkat icon
lists the person's applications.

- **Android**: the app pins the shortcut on the home screen.
- **iPhone and iPad**: the shortcut is a configuration profile that Safari
  downloads and Settings installs. When the gateway holds the certificate of its
  public name (see [Domains & TLS](/docs/console/tls)), the profile is signed
  with it and Settings shows it **Verified**; otherwise it is installed unsigned,
  shown as **Not Verified**. A proxy in front that holds the certificate
  instead leaves it unsigned.
