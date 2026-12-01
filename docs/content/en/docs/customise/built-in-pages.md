---
title: The built-in pages
section: Customising
order: 249
summary: Which pages the gateway serves itself, how they are arranged, and in how many languages.
---

# The built-in pages

These are the pages Meerkat answers with itself, in front of your applications. They are plain
server-rendered HTML - no framework, no bundle, nothing fetched from a CDN - and they read the
theme's tokens, so they follow your palette without a rebuild.

| Page | Where it appears |
|---|---|
| `/login` | the sign-in form, and the buttons of the external authorities |
| `/totp` and `/totp-enroll` | verifying and enrolling a second factor |
| `/update-password` | a password the gateway requires you to change |
| `/forgot-password`, `/reset-password` | the reset flow |
| `/register`, `/confirm`, `/account-pending` | self-registration and its confirmation |
| `/select-tenant`, `/select-group` | picking the tenant or the group to act in |
| `/refused` | why a caller may not pass |
| `/profile` and its sub-pages | the account's own pages: password, second factor, passkeys, authorities, history, tokens |
| the unavailable page | a route whose service is down, or the global switch |
| the not-found page | a browser asking for a page no route serves: it names the path, with the portal bar in portal mode, the visitor's applications otherwise (status 404) |
| `/meerkat/notifications` | the person's notifications, newest first (Enterprise): see [Notifications](/docs/operations/notifications) |

## The not-found page

A browser that asks for a page no route serves, or for the path of a disabled
route, gets this page instead of a bare line of text, still with the status
404. It names the path asked for and says where to go from there. Its shape
follows the installation, not a setting of its own:

- **Behind the portal**, it stands where an application would, under the bar
  this visitor sees on every application, and points to that bar's menu. When
  the bar has nothing to offer this visitor, the page takes the other shape.
- **Without the portal**, it wears the sign-in pages' layout and brand, and
  lists the applications open to the visitor, with their profile when they are
  signed in and **Sign in** when they are not.

When the visitor followed a dead link from a page of this site, a link leads
back to that page.

![The not-found page behind the portal: the visitor's bar at the top, and under it the path asked for, with the way on through the bar's menu](img/console/not-found-portal.webp)

![The not-found page without the portal, for a visitor who has not signed in: the brand, the path asked for, the two applications open to anybody, and Sign in](img/console/not-found.webp)

Only a browser asking for a page gets it (a `GET` or a `HEAD` that accepts
`text/html`): an API client, a script fetching an asset or a form posted gets
the plain `404 page not found`. A catch-all route (`/**`) answers first: the
page only answers what no route serves. The theme editor's preview shows it as
**Not found**, so a palette or an arrangement is judged on it too.

## One screen, four tabs, one preview

Everything the visitor sees is set on **Application, Built-in pages**: four tabs on the left, one
preview on the right that never moves, with the theme carousel between its two panes on every
tab. Trying a colour while judging an arrangement is the normal way round.

| Tab | Route | What it sets |
|---|---|---|
| **Theme** | `/application/built-in-pages/theme` | the palette, the typefaces and the **Schemes offered**: see [The theme](/docs/customise/theme) |
| **Layout** | `/application/built-in-pages/layout` | the arrangement, the side, the logo's size: see [below](#the-arrangement) |
| **Branding** | `/application/built-in-pages/branding` | the name, the logo, the background, the contact: see [Branding](/docs/customise/branding) |
| **Locale** | `/application/built-in-pages/locale` | every text of every page, language by language: see [Languages](#languages) |

The tabs are real URLs, so a bookmark on the layout gallery comes back to the layout gallery.

## The arrangement

A closed catalogue of layouts, each a block of CSS shipped with the product. Pick one under
**Arrangement** on the **Layout** tab; it is applied at once.

![The Layout tab: the arrangement gallery, the logo size and the side, beside the preview](img/console/built-in-pages-layout.webp)

| Layout | What it looks like |
|---|---|
| `centered` | the brand above, the card in the middle, the background behind everything. The default |
| `split` | the image takes a full-height half of the screen with the brand on it, the form takes the other |
| `drawer` | the image stays whole and an opaque panel is laid against one edge, carrying brand and form |
| `banner` | the brand in a band across the top, the card under it |
| `bare` | no card at all: the fields sit on the background |

Each of them, worn by an invented brand: [six brands, the same pages](/docs/customise/overview).

`split` and `drawer` are built of two halves, so they carry a **side**: left or right. The others
ignore it, and the field is cleared rather than kept and silently unused.

> [!NOTE] **Enterprise edition.**
> Changing the arrangement is part of white-label, the same purchase as removing the mark: making
> these pages look like your product rather than ours.

- Only the **change** is gated: saving any other setting on a community gateway is never refused
  because of the layout in place.
- An arrangement in place **keeps being served** if the licence lapses.
- Going back to `centered` is **always** allowed.

## Light, dark, or the visitor's choice

The integrator decides first, with the **Schemes offered** checkboxes under the theme's name on
the **Theme** tab: untick **Dark** or **Light**.

| Setting | What the pages do |
|---|---|
| both ticked: the visitor decides | their system to begin with, then a switch that remembers |
| **Light** only | light only, and the switch disappears |
| **Dark** only | dark only, and the switch disappears |

Imposing one is not a whim. These pages sit in **front** of an application that may only know one
look: a sign-in page following the visitor's dark system, handing over to a portal that is
light-only, reads as two products - and you cannot fix that from your side.

When the visitor does choose, the choice lives in a cookie for a year **and** on their account, so
it is put back on a browser that has never seen them - exactly like their language. See
[light and dark](/docs/customise/color-scheme) for what a proxied application does with it.

## Languages

![The Locale tab: the texts of the sign-in page in English, each one editable, beside the preview](img/console/built-in-pages-locale.webp)

Twenty-two catalogues are embedded in the binary, one JSON file per language: Arabic, German, English,
Spanish, French, Hebrew, Hindi, Indonesian, Italian, Japanese, Korean, Dutch, Polish, Portuguese,
Romanian, Russian, Swedish, Thai, Turkish, Ukrainian, Vietnamese and simplified Chinese.

English is the reference: every other catalogue is compared to it at startup, and a key a
catalogue does not carry falls back to English rather than showing a blank. Backend error messages
are localised the same way.

The language comes from the visitor's choice - a cookie and their account - and otherwise from what
their browser asks for. Which languages are *offered* is the union of what the UI routes
declare they are written in (**Infra, Routes**, a route, **Locales** section): there is no
reserve to widen, a route brings its own.

### Change a text

1. Open **Application, Built-in pages**, **Locale** tab.
2. Above the preview, pick the page whose text you want to change, for example the sign-in page.
3. In the language picker of the preview, pick the language with its arrows.
4. The tab lists every text of that page in that language, each under its key, with its default
   below it. Change the one you want: the preview follows.
5. Click **Save**. The round arrow beside a text, **Restore the default text**, puts it back.

### Add a language

1. On the **Locale** tab, click **Add a language** (the plus beside the language picker).
2. Type its **BCP 47 language tag**, such as `ca` or `pt-BR`.
3. In **Start from**, pick a language to copy, or **Empty (pages show English)**.
4. Translate the texts page by page, as above, and **Save**. The count of **missing** texts says
   how many still show in English.
5. Offer it: open **Infra, Routes**, each UI route written in that language, **Locales**
   section, **Add a locale**, and **Save** the route.

### Move translations

The **More** menu of the Locale tab holds the rest:

| Entry | What it does |
|---|---|
| **Export this screen** | a file with the texts of the page shown, in this language |
| **Export the whole language** | a file with every text of this language |
| **Import a file** | reads such a file back (JSON) and saves it, after a confirmation that says how many texts it carries |
| **Reset this language** | a shipped language: restores every default text |
| **Delete this language** | a language added here: removes it |

> [!WARNING]
> The console itself is **English only**, and that is a decision rather than a gap: it is
> an operator's tool. The pages above are the ones your users see, and those are translated.

## What is missing

- **Your own HTML.** The arrangement is a catalogue; replacing a page's markup with your own
 template is not built.
