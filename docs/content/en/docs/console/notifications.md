---
title: Notifications
section: The console
order: 183
summary: Turning notifications on at three levels, who may publish them, where users read them, what was sent to a tenant and who acknowledged it - and a drawer to send one yourself.
---

# Notifications

The services behind the gateway tell their users something, and the users see
it in whichever application they have open. This page is the administrator's
side: turning it on, letting services publish, choosing where users read, and
following what was sent. What a service sends, and what its users see, is on
[Notifying your users](/docs/operations/notifications).

> [!NOTE] **Enterprise edition.**
> Notifications are part of the Enterprise edition.

## The first time: let a service notify its users

1. As root, open **Data plane > Notifications**, click **Settings**, and turn **Notifications on**. Every tenant is allowed unless a level turns it off.
2. Click **Access**: keep **Meerkat token**, and click **Create a token**. It leads to **Infra > Access tokens**, under **Internal**.
3. Click **New internal token**: the service's name as **Token name**, the **Perimeter** **Notifications only**, then **Create**. Copy the secret the dialog shows once.
4. Give the secret to the service, as an environment variable such as `MEERKAT_TOKEN`.
5. The service publishes on the internal plane. The smallest message is a tenant, a title and an id of its choice:

```bash
curl -i -X POST http://meerkat:7070/api/notifications \
  -H "Authorization: Bearer $MEERKAT_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"tenant": "Acme Logistics", "title": "Maintenance tonight at 22:00", "id": "maintenance-2026-12-01"}'
```

```http
HTTP/1.1 201 Created
Content-Type: application/json

{"id": "maintenance-2026-12-01", "recipients": 21, "devices": 0}
```

Check: the notification is at the top of **Data plane > Notifications**, with its
tenant and how many of its recipients read it; a member of the tenant sees the
badge in the application they have open. Every field of the message is on
[Notifying your users](/docs/operations/notifications#the-message), and a full
example on [A full example](/docs/operations/notifications#a-full-example).

## Turning them on

Three levels, and each one can only take away: a tenant receives notifications
when all three allow it.

| Level | Where | What it decides |
|---|---|---|
| root | **Data plane > Notifications > Settings** | the switch for the whole gateway, off at installation; then tenant by tenant; the audience cap |
| application admin | the same drawer | tenant by tenant |
| tenant admin (the owner, or an ADMIN member) | the tenant's **Notifications** section | their own tenant |

![The Settings drawer of Data plane > Notifications: the switch for the gateway, one checkbox per tenant, and the audience cap](img/console/notifications-settings.webp)

In the drawer, each tenant is a checkbox, read from your level:

- **ticked**: you allow it, and it receives them;
- **empty**: you turned it off;
- **a dash**: you allow it, and a level below turned it off - the tooltip says
  which. Clicking the dash turns it back on and clears what the levels below
  decided; they may turn it off again later;
- **greyed out**: a level above turned it off, and only that level turns it
  back on.

A new tenant is allowed at every level. On a gateway with a single tenant there
is no tenant level: root and the application admin decide.

A publication to a tenant that is off is refused, and the refusal names the
level that turned it off. A person gets the notifications page, its menu entry
and its badge as soon as one of their tenants receives notifications.

The **audience cap**, set by root, bounds how many people one notification may
reach: 5000 unless changed. Above it, publishing is refused.

## Data plane > Notifications

Root and the application admin follow here what every service sent, newest
first: the title and its level, the sender, the tenant, how many of its
recipients read it, and when it was sent. A withdrawn, replaced or expired
notification stays in the list, marked so; an exercise carries the label
EXERCISE before its title.

![Data plane > Notifications: the notifications sent, with their sender, tenant and read count, and the Settings, API and Access buttons](img/console/notifications.webp)

A click opens one: its text, its sender, its id (the one the sender knows it
by) and tenant, the address of its detail,
each action with its method and address, its metadata, when it was sent and
when it expires, and every recipient with the time they read it and, when it
was sent with mail, where their mail stands (to send, accepted by the relay,
refused with the relay's code, unknown, cancelled, no address). **Withdraw**
takes a live one back: every reader sees it turn into the placeholder *This
notification was withdrawn* at once, out of their count, and the list of who
read it is kept.

Three buttons sit in the header:

- **Settings** - the drawer above.
- **API** - *Publishing notifications*, for the developer of a service, in
  seven folds: the endpoints and the token, the message field by field, every
  tenant at once, the responses, finding and withdrawing, replacing and
  withdrawing by its id (calls arriving out of order included), and the
  acknowledgements with the call `onAck` makes.
- **Access** - [who may publish](#who-may-publish).

![The API panel, Publishing notifications: the endpoints and the token, then the message field by field](img/console/notifications-api.webp)

## Who may publish

Services publish on the internal plane, `POST :7070/api/notifications`. The
**Access** drawer decides what a caller must present, exactly as the
scheduler's does ([who may call it](/docs/operations/scheduler#who-may-call-it)):
no credential, a Meerkat token, or the pod's own ServiceAccount token on
Kubernetes, then everyone or only the callers listed. Each API has its own
setting: the services that notify are not always the ones that schedule.

A new installation asks for a **Meerkat token**: an internal token of perimeter
`notifications`, minted under **Infra > Access tokens > Internal** (**Create a
token** in the drawer leads there). It publishes notifications and opens
nothing else. Changing the access takes root or an infrastructure
administrator; the application admin reads it.

## Where users read them

Users read their notifications in a drawer, and on the notifications page,
`/meerkat/notifications`, served by the gateway in the theme of the sign-in
pages. The drawer's link, the snackbar and the mails lead to that page. An
application that wants them in its own screens too reads them with
[the reader's API](/docs/operations/notifications#the-readers-api).

**One bell, one badge.** In Portal mode the bar carries a **bell** at a fixed
place, beside the colour scheme switch, with the one badge of unread
notifications; it opens them in a drawer against the bar. In Links or None
mode, the account button wears the badge, and its Notifications entry opens
the same drawer, along the side of the page opposite the button. Nothing is
added to the catalogue for it, and the entries of the applications carry no
badge.

![The Portal screen, its preview's bar carrying the bell with its badge](img/console/portal-notifications.webp)

The notifications page is also among the
[built-in pages](/docs/console/built-in-pages) the theme editor previews, with
three snackbars stacked over it as the account button draws them.

## A tenant's Notifications section

**Tenants**, a tenant, **Notifications**: for root, the tenant's owner and its
ADMIN members, on a gateway with several tenants.

![A tenant's Notifications section: the tenant's switch, New notification, and what was sent with who read it and who acknowledged it, the pointer on one row showing Replace and Withdraw at its end](img/console/tenant-notifications.webp)

- **Notifications on for this tenant** is the tenant level. It is greyed out,
  with the reason, when root or the application admin turned the tenant off.
- The table lists what was sent to this tenant: the title, the sender, how many
  read it, and for one that asks to be acknowledged, where that stands - *by
  alice* or *Pending* when one reader is enough, *37 / 52* when every reader
  must. It follows live.
- A click opens one: its text, sender and times, who acknowledged it and who
  has not yet, every recipient with the time they read it, and **Withdraw**.
- Two row actions, at the end of each line: **Replace** opens the New
  notification drawer filled from that notification (audience, level,
  exercise, title, text, detail, actions, lifetime, metadata, mail,
  acknowledgement) under a new id, its title saying what it replaces; **Send**
  publishes the replacement, the earlier one ends as replaced, and its readers
  see only the replacement. You replace what any sender sent to this tenant,
  as you withdraw it. **Withdraw** asks first, as from the drawer. Both are
  greyed out, with the reason on hover, on a notification already withdrawn,
  replaced or expired.

![A notification every reader must acknowledge: who did, who has not yet, and every recipient with the time they read it](img/console/tenant-notification-detail.webp)

![Replace on the overdue invoice: the New notification drawer titled after what it replaces, filled from it, More unfolded on a new id and the metadata it carried](img/console/notification-replace.webp)

**Replace** on the overdue invoice: the drawer of
[Sending one yourself](#sending-one-yourself), its title naming the
notification it replaces, every field filled from it, a new id, and its
metadata kept.

### Sending one yourself

**New notification** opens a drawer to try a notification on this tenant, or
to send one by hand. It is offered while the tenant receives notifications,
and has two tabs.

**Edit** builds it:

- **Audience** - roles and members. Both empty: every member who may open its
  links.
- **Message** - the level, **An exercise** for a message sent to practise
  (its readers see it labelled EXERCISE), the title and the text.
- **Detail** - none, a route and a path under it, or an https address. The
  field shows the address the reader will open.
- **Actions** - one button at most: a label, a route and a path or an https
  address, and in front of them the **Method**: GET, or POST, PUT, PATCH or
  DELETE. Any method but GET opens **Body (JSON)**, a JSON editor; invalid JSON
  is shown on the field and holds Send back. The body reaches the reader's
  browser: never put a secret in it.
- **Acknowledgement** - None, One reader, or Every reader, and the route of
  your service to call at each acknowledgement.
- **More** - the lifetime, the id (required: a fresh UUID is filled in, and a
  new one after each send), the metadata, and Also send by mail (only
  when a mail relay is configured).

![The New notification drawer, Edit tab: a detail on the Billing route, and an action calling it with POST and a JSON body](img/console/notification-compose.webp)

**JSON** shows the exact message a service would send, coloured and ready to
copy: the quickest way to write the call your service will make.

![The JSON tab: the message as a service sends it, with its action's method and body](img/console/notification-compose-json.webp)

**Send**, from either tab, publishes it to this tenant at once, with you as the
sender. It goes through the same checks as a service's publication, and a
refusal comes back under the field it concerns, on the Edit tab.

## In the audit trail

What a notification goes through (published, replaced, withdrawn, mailed,
acknowledged) is listed on
[What the audit trail keeps](/docs/operations/notifications#what-the-audit-trail-keeps).
The settings of this page leave their own lines:

| Action | Written when |
|---|---|
| `settings.notifications` | the switch, a tenant's state or the cap changes, at root's or the application admin's level |
| `tenant.notifications` | the switch of a tenant's Notifications section changes |
| `settings.notifications-access` | who may publish changes |

Reading is not on the trail: it stays on each recipient's line, which the
drawer shows. The list follows live what a service publishes,
replaces or withdraws, as it follows the console's own sends.

An assistant connected to the gateway can list what was sent and withdraw a
notification, never publish one: a notification is a service telling its users
about its own work.
