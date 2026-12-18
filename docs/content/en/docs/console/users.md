---
title: Users and account fields
section: The console
order: 170
summary: Accounts, the capabilities they carry, their security, and the extra fields this installation records about a person.
---

# Users and account fields

**Application > Users** is the accounts: who exists on this gateway, what they may
do across it, and how they get in. **Infra > Model** is the other half: the shape
of an account, decided once.

The two are apart on purpose. Defining a field and filling it are two acts by two
people: one says *this installation records a cost centre*, the other says
*Alice's is B200*. That separation is also what makes a custom field safe to
forward, since nobody can grant themselves an attribute a service trusts.

![The Users screen: six accounts, each with its five capability badges](img/console/users.webp)

Six accounts. The badges are buttons: `admin` is root, and so holds everything;
`alice` carries `dev`, `carla` app admin, `dmitri` infra admin, `erin` tenant
creator, and `bob` nothing. **Remove developer mode (1)** above the table counts
the one account besides root that carries `dev`.

## The users list

One row per account: the enabled dot, the username, the full name and the address,
and the **capability badges**. A badge is a button: clicking it grants or revokes
the power without opening the drawer.

| Capability | What it opens |
|---|---|
| `root` | The whole gateway: routes, users, tenants, settings |
| `infra admin` | The routing plane: routes, endpoints, authorities, TLS, the mail relay |
| `app admin` | The application identity: users, roles, settings, the built-in pages |
| `dev` | The developer tooling on the served applications |
| `tenant creator` | Creating tenants (several-tenants mode only) |

The table sums up; what each capability opens, screen by screen, is on
[Administration capabilities](/docs/access/capabilities).

Row actions enable and disable an account. You cannot disable or delete
yourself, nor drop your own `root`, and nobody but root changes their own
capabilities: an administrator grants or revokes only a capability they hold
themselves, on somebody else. A root account is root's alone to edit, reset,
disable or delete: an app admin reads it but cannot change it.

`dev` alone decides who gets the developer tooling, and `root` always has it: on a
root account the `dev` badge is drawn on and cannot be clicked. To close the developer
surface of a production gateway, **Remove developer mode** (above the table, disabled
while no account but root carries `dev`) takes the capability from every account but
root's, after saying how many it reaches.

The search matches the account. The **+** button creates one, and asks how its
owner gets in the first time - one or the other, never both:

- **Show a temporary password** - generated, shown once to hand over, to be
  changed at the first sign-in.
- **Send an invitation** - a link mailed to the account's address, valid 48
  hours, opening the page where the person chooses their password; no password
  is shown. Offered when a mail relay is configured, local passwords are allowed
  and the application has a public name the gateway vouches for; otherwise the
  form says which is missing. If the mail cannot be sent, the account is not
  created.

### Create an account and give it access

You need the app admin capability; placing the account in a tenant also takes
administering that tenant.

1. On **Application > Users**, click the round **+** at the bottom right (*New user*).
2. Type the **Username**, the **Full name** and the **Email**.
3. Under **First sign-in**, choose **Show a temporary password** or **Send an invitation**, then **Create**.
4. With a temporary password, copy it from the dialog and hand it over: it is shown once. With an invitation, the person receives the link by mail.
5. Place the account in a tenant: on **Application > Members** (with several tenants, **Tenants**, the tenant, **Members**), tick its membership and the groups that carry its roles. An account in no tenant signs in and reaches nothing.
6. Check: the person signs in, in a private window, and lands on the applications their roles open.

## The account drawer

Three pages in one drawer, and the first is the only one you **fill**.

**The account page**

- Username, full name, e-mail.
- **Access from** and **Access until** - the validity window, in **days, not
  instants**: *until the 31st* means the whole of the 31st. Outside the window
  sign-in is refused, naming the date, and a session already open is re-checked
  rather than cut mid-work.
- **This installation's own fields** - whatever the Model screen defines.

**Security** (one tap away, and it comes back)

- **Two-factor** - required, optional, or inherited from the application policy;
  the label says what inherited currently resolves to.
- **Working hours** (Enterprise) - the account's own: set, they replace the
  installation's and its tenants' for this person, unless a membership
  sets its own. Not offered on a root account, which is never held to hours.
- **Password** - *Reset password* asks how: a temporary password to hand over, or
  a link mailed to the account to choose a new one (the current password keeps
  working until it is followed). Only root may hand out a temporary password: an
  app admin's reset is the mailed link, and without a mail relay or an address on
  the account the reset is refused - the button is greyed out, with the reason.
  Creating an account is not a reset: an app admin still gets the temporary
  password to hand over there. *Force a change
  at next sign-in* keeps the password the person already knows and refuses to go
  further with it, which saves a phone call per person. An account born at an
  authority holds no local password, so the button reads *Set a password*: doing
  it opens a second way in, deliberately.
- **External authorities** - which authorities are linked to this account.
- **Paired phones** (Enterprise) - the phones and tablets paired with the account
  through the Meerkat app, in every tenant, with when each was paired and last
  seen. **Remove** unpairs one and ends the web session its app had opened: the
  device has to be paired again. What else takes a phone away is on
  [Offering the app](/docs/mobile/offering#what-an-administrators-act-does-to-a-phone).

**Sign-in history** - every sign-in, where from and how. It is a door rather than
a section, because a list as long as the account is old would push everything
under it out of reach.

**Danger zone** - deletion takes the account, its memberships, its sessions and
its tokens. The audit trail keeps an anonymised trace.

## An account's other addresses

![The form of an account: its address, and two other addresses under it](img/console/user-other-addresses.webp)

A person is rarely known by one address. The account holds the one their mail
goes to; GitHub knows a private one, the company directory a third. Without help,
a first sign-in through such an authority finds no account behind the address it
vouches for, and either opens a second account or is refused.

The other addresses sit on the account's form, under **Email**. The **+** at the
end of Email opens a line: type an address and press Enter. The cross at the end
of a line removes it. Each change is saved at once, and an account holds five of
them at most.

The person adds and removes their own from their profile, with the **+** beside
their address: the current password is asked, a code or a link goes to the new
address, and the address counts once that comes back. Until then it shows in the
profile as awaiting confirmation, where the confirmation can be sent again and the
address taken back, a typing mistake for instance. Their own address is told
of every addition asked for and every removal. This needs a mail relay; without
one, only an administrator adds addresses.

![A person's profile: their address with its + and its pencil, and under it two other addresses awaiting confirmation, each with its cross and its Send the confirmation button](img/console/profile-other-addresses.webp)

- **They recognise, and nothing else.** A sign-in through an authority that
  vouches for one of them names this account.
- **Confirmed or not.** An address the person confirmed, signed in, enters the
  account with no further code: the proof was given. One an administrator typed
  is confirmed by nobody, and the form says so: it is mailed a link the person
  answers signed in to their account, and until then the account still
  [proves it is theirs](/docs/auth/overview#joining-an-authority-to-an-existing-account)
  on a first arrival, with a code sent to its own address. That proof confirms
  the address too.
- **No other mail is ever sent to them.** A password reset, a sign-in link, a
  code for the second factor or an invitation only follows the account's own
  address, which is also told each time a sign-in is joined to the account.
- **An address belongs to one account.** One that another account holds, as its
  own or as one of its others, is refused, and so is taking it at sign-up or as
  a new address in the profile. Asked from a profile, the answer is the same
  whether the address is free or taken.
- **Only a verified address counts.** An authority that does not say the address
  is verified recognises nobody by it.

A confirmed address is a way into the account through any authority that vouches
for it: a mailbox given up or taken over opens the account to whoever holds it,
short of the account's second factor. Remove the addresses that are no longer
the person's.

## Infra > Model: the fields an account carries

![The Model screen, where the fields an account carries are declared](img/console/model.webp)

What this installation knows about a person that the product could not have
guessed: an employee number, a cost centre, a contract reference.

Each definition has a **Name** (the key a route forwards), a **Label** (what the
account screen shows) and a **Type**: text, number, date, choice, multiple choice, list or yes/no. A
**choice** field also takes its list, comma separated - and the list is what earns
the type: it turns a cost centre into data rather than three spellings of the same
thing. A **multiple choice** picks several values from its list, and a **list**
holds several free values: both travel as an array in a JWT and as one line
separated by commas in a header.

Under each definition, a line says how a service finds it: only through a route
that picks it, under its own name unless the route renames it. On the account
screen, the same name is written under each value.

From then on a field travels like any other fact about the caller: tick it in a
route's Identity: its Auth forward sends it to a service, and its Page section
stamps it on a page, under the same name.

> [!NOTE]
> **No field is ever mandatory.** A field defined today is empty on every account
> that already exists, and demanding it would stop the next person who opens one
> of them to change something else.

Add a field, remove a field, then **Save** - this screen has one button for the
whole list.

## Traps

- **A capability is not a role.** Capabilities administer *this console*; roles
  are what your applications read. Granting `app admin` grants nothing inside a
  proxied application.
- **A value outside a choice list is refused**, by a sentence that names what is
  allowed - as is a route that forwards a field the model does not define.
- **Removing a field from the model stops it travelling.** It does not sit
  dormant in the route.
- **The validity window is checked at sign-in and re-checked afterwards**: nobody
  is thrown out mid-work by a clock, but nothing new opens either.
