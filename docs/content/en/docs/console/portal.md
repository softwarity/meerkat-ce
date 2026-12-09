---
title: Portal
section: The console
order: 176
summary: The catalogue of applications the gateway offers, and the three-state control that decides how it offers them.
---

# Portal

**Application > Portal**, a screen titled *Applications*. The list of applications this gateway offers, in the
order you choose, and how it is offered. Each visitor sees only the entries
their access allows.

It is a **global** setting, like the theme: one catalogue for the installation,
edited here.

![The Portal screen: the three-state control, the arrangement controls, and the real bar in edit mode below](img/console/portal.webp)

## The three-state control

| | What is drawn |
|---|---|
| **None** | nothing. The user button and the built-in pages carry your brand's name, with nothing to click |
| **Links** | the list, in the user button's *Applications* submenu and on the data-plane pages, a container as a heading over its modules |
| **Portal** | a navigation bar on every page of every application listed here; the built-in pages then offer one way back in. **Enterprise** |

**Changing mode does not cost the list.** You can build a menu, promote it to a
bar, come back: the entries stay.

![The Portal screen in Links mode: the list with a container's modules under it, and beside it the account button's Applications menu as a visitor sees it](img/console/portal-links.webp)

## What you do here

1. **Pick the mode.** Nothing below shows in *None*.
2. **Add a module** for each UI the list should offer, and **Add a container** to
   group modules under one heading. In *Links* they
   stack in a numbered list with two arrows for the order, a container's
   modules indented under it, and the real account button beside the list shows
   its *Applications* menu as a visitor will see it. The button appears on the
   applications whose route turns it on. In *Portal* they are
   built on the canvas, which is **the real bar in edit mode**: clicking an
   entry opens it in the drawer.
3. **Choose the arrangement** (*Portal* mode): *header mode* or *rail mode*,
   which side the rail takes, whether header entries show the icon, the label or
   both, and whether the application name sits beside the logo.
4. **Check it narrow** (*Portal* mode). The three width buttons put the preview
   in tablet and phone, to watch the overflow chevrons and the waffle launcher
   appear when the tabs no longer fit. In the rail layout, a container's modules
   fold into one button that names the module you are on and opens them as a
   menu - on a phone, or as soon as they do not fit on one line. Only full width
   is editable, and the width is never saved.
5. **Check it as a visitor.** Open a UI route in a private window and sign in as an
   ordinary user: the account button's *Applications* menu (*Links*) or the bar
   (*Portal*) lists the entries that user may open, and no other.

## Notifications

Once root has turned [notifications](/docs/console/notifications) on
(Enterprise), the bar of Portal mode carries a **bell**, beside the colour
scheme switch, with the one badge of unread notifications: it is part of the
bar, not an entry to add. Without the bar, the account button carries the
badge and the entry.

## An entry

![A module's drawer: its route and label on one line, and under them whether the bar makes room for the page](img/console/portal-module.webp)

**Add a module** for an application, **Add a container** to group modules.

- **Application (route)** - a module's UI route. Only **UI routes** are
  offered, those turned off included, marked *(turned off)*. The module inherits the route's access, and that is what makes the
  list differ per visitor: the payload carries no access rule. A container has
  no route.
- **Label** - required on a container; on a module, empty takes the route's
  name.
- **Description** - the tooltip.
- **Icon** (*Portal* mode) - search the embedded icon set, or give an SVG: paste it, drop its file, or choose the file.
- **Make room for the bar** (*Portal* mode, a module) - on by default: the
  application's page is moved below and beside the bar. Off, the bar draws over
  the page and the application makes the room itself; the info icon beside it
  names the CSS variables it reads. See
  [the page under the bar](/docs/customise/portal#the-page-under-the-bar).

A container opens its first sub-module the visitor may open, and is not shown to
a visitor who may open none of them.

The quick actions at the top of the drawer move an entry up or down, disable it
without removing it, or take it out. For a module, *Move under* puts it **in a
container** or back at the **top level**: its list is the top level first, then
the containers. On a container, **+** adds a module
inside it.

## Pitfalls

- **A new UI route does not show up on its own.** It is offered only once it is
  in this list, and until then its pages wear no bar: the route keeps its own
  user button, or nothing if it has none.
- **No UI route, no catalogue.** An entry needs a route marked UI in
  [Routes](/docs/console/routes).
- **A route turned off keeps its entry.** The bar shows it in its place, greyed
  out and leading nowhere, until the route is back on; a container whose modules
  are all turned off is greyed out too. To take an entry out of the bar
  whatever its route does, disable the entry itself. A route deleted, or no
  longer UI, is skipped by the bar, and the list names it so the entry can be
  removed.
- **A visitor sees fewer entries than you do**, deliberately: the list is
  filtered by each entry's route access.
- **The bar never shows in an iframe.** A page embedded in another is not the
  place for a navigation bar.
- **Switching to *Portal* changes every listed UI route at once.** The per-route user
  buttons lose their Applications submenu to the bar.
