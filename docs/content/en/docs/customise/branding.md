---
title: Branding
section: Customising
order: 246
summary: Name, logo, favicon and the page background - including a different picture in light and in dark.
---

# Branding

The branding is the application's identity on the pages the gateway serves: the name a visitor
reads above the sign-in card, the mark in the browser tab, the picture behind it all.

It is **global** - one identity per gateway, whatever theme is active. Themes are colour trials;
the identity does not fork with them. It is edited on the **Branding** tab of
**Application > Built-in pages**.

## Set your brand

1. Open **Application, Built-in pages**, **Branding** tab.
2. Type the **Application name** and the **Tagline**.
3. Drop your logo on the logo area, or click it to choose a file.
4. Optionally, drop a picture in **Page background**, and a second one for the dark scheme (see
   [below](#a-different-background-in-light-and-in-dark)).
5. Look at the preview on the right: every change is saved on its own a moment after you make
   it. There is no Save button on this tab.
6. To change the logo's size, go to the **Layout** tab, **Logo size**.

![The Branding tab: the application name, the tagline, the logo, the browser tab icon and the page background, beside the preview](img/console/built-in-pages-branding.webp)

## Application name and tagline

The **Application name** is read above the sign-in card, and the **Tagline** is one line under
it. A fresh installation ships with obvious placeholders - `MY APP` and
`My application description` - so it is clear that both are yours to set rather than something
to work around.

## The logo

An uploaded image, stored as a data URI. Accepted formats: PNG, JPEG, WebP, SVG and ICO. Past
about `195 KiB` the save is refused by name rather than silently truncated.

Its **size** is chosen, not guessed: **Normal**, **Large** or **Extra large**, under **Logo size**
on the **Layout** tab. A logo is not a fixed shape - a square mark and a wide wordmark do not fill
the same box, and the wordmark laid into the square one comes out a third of its height. The
**Banner** layout does not use this size, and the control needs a logo to be set.

## The browser tab icon

The **Browser tab icon** (the favicon) is optional, and deliberately so: left empty, **the logo serves as the tab icon**. A logo is nearly
always usable as one, and asking for a second image to see your own mark in the tab is a step most
people skip - after which the sign-in page of their application wears Meerkat's sentinel, which is
the one place it must not.

A favicon is a small square: past about `41 KiB` it is a full image somebody dropped in by mistake,
and it would ride on every page.

## The background

The picture behind the built-in pages belongs to the **branding** and not to a theme, on purpose: a
photograph of a building or a product shot is the application's identity, and it must survive the
colour trials a theme is.

| Field | What it does |
|---|---|
| Image | the picture, up to about `911 KiB` |
| Fit | `cover` fills the screen and crops, `contain` shows all of it, `tile` repeats it |
| Dim | how much of the surface colour is laid over the picture, from none to opaque |

**Dim earns its place.** Without it, any picture with a bright corner makes the sign-in card
unreadable in one scheme or the other, and the only fix left would be to edit the image.

The background is referenced by URL and never inlined into the page: it is the one asset here that
can weigh a megabyte, and a data URI would put it in every page of the flow instead of once in the
browser's cache.

It is drawn behind the sign-in flow and the pages that share its frame. A page that stands where
an application would is not dressed in it: the notifications page (`/meerkat/notifications`),
and the not-found page behind the portal, would only show it through the gaps of a list.

## A different background in light and in dark

A photograph often reads in one scheme and not the other. So the dark scheme gets its **own**
image, its own fit and its own dim.

The **Same picture in light and dark** checkbox decides which way it works. It appears once a
background is set:

- **ticked** - one picture for both: the light image is used in dark too;
- **unticked** - one picture each: a **Light scheme** and a **Dark scheme** block, two images,
 two fits, two dims.

Uploading a light image and no dark one means "use it in both", which is the intuitive reading of a
single picture. Removing both puts the background back to *off*, one shape rather than "off with
settings still in it".

::: details How the picture follows the scheme
CSS cannot switch a `url()` through `light-dark()`, so the image follows the scheme two ways: the
system preference, and a class the server stamps when a scheme is imposed - which outranks the
preference, so the visitor's own choice holds even against their system's.
:::

## The administrator contact

**Administrator contact**, on the same tab, takes an e-mail address or a web address. The pages
that tell somebody to ask an administrator - a page refused to them (`/refused`), the waiting
room of an account not yet let in (`/account-pending`), an application's refused sign-in - then
offer **Contact your administrator**, linking to it. Empty, the pages offer nothing.

| You type | The link becomes |
|---|---|
| `it-support@acme.example` | `mailto:it-support@acme.example` |
| `help.acme.example` | `https://help.acme.example` |
| `https://help.acme.example/ticket` | kept as it is |

Any other scheme is refused, since the link is drawn on pages served to anyone.

## The "powered by" mark

The served pages carry a discreet `powered by softwarity/meerkat` line. Removing it is the
**Remove the mark** switch, under **Meerkat mark** on this tab.

> [!NOTE] **Enterprise edition.**
> Hiding the mark is what the white-label feature grants. It is a **choice** rather than a side
> effect of holding a licence: an installation that never asked keeps the mark. Without the
> Enterprise image the switch is refused on save, naming why - a switch that saves and does nothing
> is worse than one that says it cannot.

Arranging the pages is sold with the same key - see
[the built-in pages](/docs/customise/built-in-pages).
