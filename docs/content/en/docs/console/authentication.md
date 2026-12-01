---
title: Authentication
section: The console
order: 156
summary: The authorities people may sign in through, the accounts held here included.
---

# Authentication

**Infra > Authentication.** Every door into the data plane: the passwords this
gateway holds, and the identity providers and directories it delegates to.

An authority proves who someone is. It never decides what they may do: a first
sign-in creates an account that reaches nothing until an administrator places it
in a tenant and grants roles. Switch every authority off and nobody signs
in to the data plane, which is what a gateway serving only public routes may
want.

![The Authentication screen: the self-registration switch and a row per authority - the local accounts, a directory and GitHub](img/console/auth-providers.webp)

Self-registration off, and three authorities: the local accounts and a
corporate directory, both switched on, and GitHub, set up but switched off. The
round **+** at the bottom right adds one.

## The list

One row per authority: its name and identifier, its kind, the server it reaches,
and a switch. Turning one on or off is a click on the row - it is a decision, not
an edit.

An **Invite only** pill means this authority refuses to create accounts: only
people already linked to one may come in.

Above the table, **Self-registration** is the application-wide answer. Each
authority may say otherwise; with this off, none of them may.

## Local accounts

The first row is the accounts Meerkat holds itself. It has no server to reach,
but it owns two questions, and opening it asks them:

- **Self-registration** - inherited, allowed or refused. Allowed puts a sign-up
  form on the sign-in page, with the address confirmed by e-mail, so it needs a
  [mail relay](/docs/console/mail-relay).
- **Anti-robot check** - guards that form, and nothing else. Someone arriving
  through a directory was already made to prove themselves there.

> [!NOTE]
> Turning local accounts off closes password sign-in on the **data plane**. This
> console always keeps its own password sign-in, so you cannot lock yourself out
> of it here.

## Adding an authority

![A directory open in its editor: the kind, the server, the search base, the service account read from the vault](img/console/auth-provider-editor.webp)

The kind is chosen first, and cannot be changed afterwards.

| Kind | What it is |
|---|---|
| **OpenID Connect** | An identity provider the browser is sent to. Its token is verified against its published keys |
| **Directory** | An LDAP directory or an Active Directory, asked directly with what the person typed. No button on the login page |
| **GitHub** | GitHub proves the account but signs nothing: the trust rests on the exchange and on TLS |
| **SAML** | An identity provider that speaks SAML 2.0: ADFS, Entra ID, Okta, Shibboleth. Its signed answer is posted back to the gateway |

> [!NOTE]
> Enterprise edition: **Directory** (LDAP and Active Directory) and **SAML**.

At the top of the editor, **Register these on the authority** hands you the
values to paste into the vendor's form, under the vendor's own labels, each with
a copy button. For GitHub there is a direct link to the form that creates an
OAuth app. If you reached this console by a local address, the block warns you:
a vendor handed a `localhost` callback sends everyone back to a machine that is
not yours.

### Fields worth a word

- **Identifier** - derived from the name, and the segment a sign-in URL travels
  through. It is frozen after creation, because changing it would break the
  callback already registered with the vendor.
- **Issuer** (OIDC) - the discovery document is read from there, so the rest of
  the endpoints need not be typed.
- **Allowed e-mail domains** (OIDC) - empty accepts every address the authority
  knows. Fill it when the provider is shared with people who are not yours.
- **Allowed organisations** (GitHub) - **empty lets in any GitHub account**.
  These organisations and teams also come back as groups, named `org` and
  `org/team`, which a [group rule](/docs/console/organisation) can turn into
  roles.
- **Service account** (Directory) - used to search the directory, never to sign
  anyone in.
- **User filter** (Directory) - `%s` is what the person typed; empty uses the
  dialect's default.
- **Skip the certificate check** - for a directory with a self-signed
  certificate. It is the one field here that removes a protection.
- **An address that travels in clear** is not refused, but the line under it
  says so: an `ldap://` directory without StartTLS (passwords travel in clear),
  SAML metadata read over plain `http` (it can be altered on the way).

### Policies

Two questions every authority answers for itself:

- **Self-registration** - inherited from the application, allowed, refused.
- **Exempt from Meerkat's two-factor** - ticked, people arriving through this
  authority are not asked for Meerkat's second factor: the authority asks for its
  own. Ticked on a new authority. Unticked, Meerkat's rules apply: the account's
  setting, then the installation's. See [Two-factor](/docs/auth/mfa#who-has-to-use-a-second-factor).

## Before you leave the editor

![The foot of the editor: the policies, and the Test section that asks the directory about someone and lists who came in through it](img/console/auth-provider-test.webp)

**Test the connection** actually reaches the server and says what came back.
Do it before telling anyone the authority is ready. Deletion is in the danger
zone at the bottom.

## Add an OpenID Connect provider

Google, Entra ID, Okta, Keycloak and the others that speak OpenID Connect are
added the same way. You need the infra admin capability, an administrator account
at the provider, and a public name for the application plane (see
[Domains & TLS](/docs/console/tls)): the provider sends people back to it.

![The editor of a new OpenID Connect authority: Register these on the authority at the top with the Redirect URI to copy, then the Name, the Issuer, the Client ID, the Client secret read from the vault and the allowed e-mail domains](img/console/auth-provider-oidc.webp)

1. On **Infra > Authentication**, click the round **+** at the bottom right (*New authority*).
2. Choose the kind **OpenID Connect**. It cannot be changed afterwards.
3. Type the **Name** people will see on the sign-in button, `Google` for instance. The **Identifier** follows from it.
4. Type the **Issuer**, the address the provider's discovery document is read from: `https://accounts.google.com` for Google, `https://login.microsoftonline.com/<tenant id>/v2.0` for Entra ID.
5. In the provider's console, create an OAuth client of type *web application*. Copy the **Redirect URI** that **Register these on the authority** shows at the top of the editor, `https://<public name>/login/google/callback`, into the provider's form.
6. Back in Meerkat, paste the **Client ID** the provider gave. Paste the **Client secret**, then **Move into the vault**: the secret cannot be saved in clear.
7. Fill **Allowed e-mail domains** when the provider is shared with people who are not yours: `acme.example` lets in only those addresses.
8. Click **Save**, then **Test the connection**: it reads the discovery document and says what came back.
9. Check: open the application's sign-in page in a private window. A **Google** button is there; signing in with it comes back signed in, and the account appears on **Application > Users**.

The new account reaches nothing yet. Place it in a tenant, by hand on
[Members](/docs/console/organisation#members) or with a
[group rule](/docs/console/organisation#group-rules), then grant it roles. See
[OpenID Connect](/docs/auth/oidc) for each provider's details.

## Traps

- **A first sign-in grants nothing.** It creates an account with no tenant
  and no role. Either place people by hand on
  [Members](/docs/console/organisation), or write group rules.
- **Empty allow-lists are open doors.** GitHub with no organisation named lets
  in the whole of GitHub.
- **Secrets are not typed twice.** A client secret goes into the
  [vault](/docs/console/vault) and cannot be saved as a literal.
