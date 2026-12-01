---
title: Identity
section: Concepts
order: 22
summary: The three ways the gateway knows who is calling - a session, an API token, or nothing at all - and where the accounts come from.
---

# Identity

Before deciding whether a request may pass, the gateway works out who is making
it. There are exactly two answers it can find, and a third case it handles as
such.

| | What it is | Who uses it |
|---|---|---|
| Session | an opaque token in an httpOnly cookie | a person in a browser |
| API token | `Authorization: Bearer mk_...` | a script, a service, an agent |
| Anonymous | neither | anything a route lets through without asking |

## Sessions

A session is a row in the database; the browser holds a token whose hash is
what is stored. Destroying a session destroys the row, so a signed-out cookie is
not merely forgotten - it no longer matches anything.

Each plane has its own cookie, `MEERKAT_SESSION` on the data plane and
`MEERKAT_ADMIN_SESSION` on the control plane, and every session is stamped with
its plane. A token from one is refused on the other.

The lifetime measures **inactivity**, not time since sign-in: any request
carrying a live session pushes its deadline. The default is 30 minutes, and it
resolves from the member, then the tenant, then the installation.

> [!NOTE]
> That resolution exists, and only the global value is editable in the console
> today. The per-tenant and per-member overrides are stored but have no
> editor yet.

A session also carries what the sign-in flow settled: the active tenant,
the active group, and the step still owed. A session stuck on a step is bounced
back to it on every navigation until it completes.

> [!WARNING]
> The session cookie carries no `Domain` attribute, so it is not shared between
> sub-domains. Applications served under different host names do not share a
> session today.

## API tokens

A token is minted once and its clear value is shown once. It is prefixed `mk_`,
and presented in the standard place:

```bash
curl -H 'Authorization: Bearer mk_...' https://apps.example.com/billing/invoices
```

A token belongs to one **plane**, and the two are isolated: a data-plane token
never opens the admin port, and an admin token never passes on the data plane.
An administrator (root, infra admin or app admin) mints their own admin tokens
in the console, under **Infra > Access tokens** or **Application > Access
tokens**, with **New console token**; a person mints their own data-plane token
on `/profile/tokens` ([API tokens](/docs/auth/api-tokens)).

![Infra > Access tokens: console and internal tokens with their plane and perimeter, application tokens listed beside them](img/console/access-tokens.webp)

A token can only ever hold **less** than its owner. Three axes narrow it: a
perimeter (**Full access**, **Read only**, **Scheduled calls only**, or
**Notifications only**, the last one in the Enterprise edition), a domain (the routing side, the
application side, or both), and a list of client networks - judged on the actual
peer address, never on a forwarding header.

> [!NOTE]
> Data-plane tokens carry no perimeter yet: they are minted with full scope, and
> they silently capture whichever group the session had. The console lists
> them and can revoke them (**Access tokens**), but never creates one: a token
> is issued only by its owner, from the self-service page.

## Where accounts come from

An account is recognised by an **authority**, and the local account table is one
authority among the others. One screen, **Infra > Authentication**, lists them
all and answers the question *by what may somebody sign in here*.

| Authority | State |
|---|---|
| Local accounts (password) | shipped |
| OIDC - any conforming provider: Keycloak, Entra ID, Okta | shipped |
| GitHub | shipped |
| LDAP / Active Directory | shipped, Enterprise edition |
| SAML 2.0 | shipped, Enterprise edition |
| Kerberos / SPNEGO | not built |

![Infra > Authentication: the local accounts, a directory and GitHub, each switched on or off](img/console/auth-providers.webp)

An external authority answers the **first factor only**. It says this is the
person; what they may do here is the gateway's, and it comes from roles, groups
and memberships - which an Enterprise group rule can derive from the
directory's own groups at each sign-in.

Several settings are per-authority, with a third state that inherits the global
one: whether a second factor is required, whether passkeys are allowed, and
whether an unknown person signing in gets an account created.

## The sign-in flow

The pages are served by the gateway, on the data plane, in the visitor's
language and the installation's theme ([The pages the gateway
serves](/docs/auth/flow-pages) shows each of them). The order is fixed:

1. **Password update**, if it is temporary or expired.
2. **Second factor**: a TOTP code if the account is enrolled, unless this browser has been marked trusted; forced enrolment if MFA is required and there is no factor yet.
3. **Tenant**, then **group** when the tenant works in single-group mode.

With no tenant at all, the person lands in a waiting room that explains
how to ask for access, rather than on a refusal.

The control plane skips step 3 entirely: the console has no tenant to
choose.

## Read more

The **Authentication** section covers each of these in detail - the password
policy and sign-in throttling in [Local
accounts](/docs/auth/local-accounts), then the second factor, passkeys and
each external authority.

Who may pass, once we know who they are: [Access
control](/docs/concepts/access-control).
