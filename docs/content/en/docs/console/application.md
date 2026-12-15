---
title: General and Security
section: The console
order: 166
summary: What this installation is, which languages it speaks, and the policies every account lives under.
---

# General and Security

Two screens of the **Application** plane. They hold what is true of
the whole application, and writing to them takes the `app admin` capability (or
`root`).

## General

![The General screen: the tenants switch and the working hours, one track per day](img/console/general.webp)

The switch, then the working hours: a time zone and one track per day, from
midnight to midnight. Click a track to add a range, drag an end to set it or its
body to move it, by the quarter of an hour; drag a range off its line, or press
Delete, to remove it. A day with no range is closed. What is set is written in
text beside the track, with its equivalent in UTC.

A statement about what this installation **is**, and one access window.

**Several tenants.** Off, this gateway serves one tenant and never
names it: its groups and members are administered right here, under Application.
On, tenants get their own entry in the rail. Going **down** to a single
tenant asks first, and counts what stops being served: nothing is deleted,
and switching back brings the tenants and their access straight back.

> [!NOTE]
> Enterprise edition: several tenants.

**Working hours** are the application-wide access window every tenant
inherits unless it defines its own; an account, a member or a group (in exclusive
mode) can replace them in turn, the most precise winning - see
[working hours](/docs/access/tenants#working-hours).

> [!NOTE]
> Enterprise edition: working hours.

Languages are declared per route, under **Routes >** (a route) **> Locales**: the
sign-in pages offer the union of what the routes declare. Deploy a route that
speaks Polish and the sign-in page offers Polish; retire it and the offer shrinks
with it.

## Security

The policies every account lives under. A switch or a choice in a list is saved
the moment it changes; the password rules and the rate limits, numbers to type,
each have their own Save, enabled once something in them changed.

![The Security screen on the password policy: the kinds of characters, history, expiry and how long a temporary password works](img/console/security.webp)

- **Two-factor** - require a second factor for everyone; an account can
  override it on [Users](/docs/console/users). Beside it, **a one-time code by
  e-mail** as a fallback for an enrolled user who cannot reach their
  authenticator: it needs a
  [mail relay](/docs/console/mail-relay) and only shows for accounts that carry
  an address and have already set up an authenticator. And, in every edition,
  **approving sign-ins on a phone**, with whether the push relay it goes through
  answers: see [Two-factor](/docs/auth/mfa#approving-on-a-phone), including what
  turning it off does to the accounts that relied on it.
- **Session duration** (the session lifetime, or TTL) - how long a session lives before the user must sign in again.
- **Passwords** - what a new password must contain: length, and how many
  lowercase, uppercase, digits and special characters. **Zero means the rule is
  not asked for**, and a rule that is not asked for is not shown to users either.
  The screen previews exactly the list your users will read. If the kinds already
  need more characters than the length, it says the length will be raised on save.
  - **No reuse of the last N** - previous passwords are kept as hashes and
    compared when a new one is chosen, the one in use included.
  - **Expires after (days)** - checked at sign-in, not by a clock: an expired
    password sends the person to the change page rather than ending a session they
    are working in. A password whose age is unknown never expires.
  - **Temporary (hours)** - how long a password an administrator issued
    works before its owner replaces it. Past that, signing in with it is refused.
    The dialog that shows the password says how long it works.
  - **Force a change for everyone** makes every local account change at its next
    sign-in, yours excepted. The button is shown to root only; the admin API also
    accepts the call from an app admin. One account at a time is on
    [Users](/docs/console/users).
- **Rate limiting** - failed sign-ins per address and account within a window,
  and wrong two-factor codes per account. Zero disables a limiter.
- **Passkeys** - let users register passkeys and sign in with them instead of the
  password and second factor.
- **API tokens** - let users mint personal access tokens from their profile, to
  call the API routes behind the gateway without a browser session. A token acts
  with the user's context at creation. These are the users' tokens, not the
  [admin tokens](/docs/console/access-and-agents).
- **Trusted browsers** - let users skip the two-factor challenge on a browser
  they mark as trusted, for a duration you choose.

## Traps

- **Nothing on General waits for a button.** The tenant mode takes effect on
  the click, and the working hours are saved when a change is done: a range let
  go of, a time zone picked. The same holds wherever hours are set, on a tenant,
  a group, a member or an account.
- **Languages are the applications', not the console's.** The console is
  English only, and what the built-in pages offer comes from the routes.
- **An empty password policy accepts anything**, however short. The screen says
  so in as many words.
- **Session duration is on Security, not General**: how long one stays signed in is a
  security policy, next to the second factor that gates the same session.
