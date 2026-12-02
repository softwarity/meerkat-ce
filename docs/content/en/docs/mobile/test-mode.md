---
title: Test mode
section: Meerkat Companion
order: 189
summary: Try the Meerkat app's menus on a gateway that has no public name, a laptop or an internal host, through a temporary address that Cloudflare opens and that only the app can use.
---

# Test mode

The app pairs with a gateway it can reach over HTTPS, under the gateway's own
host name. A gateway on a laptop (`https://localhost:8443`) or behind an
internal name has neither for a phone: test mode gives it one for a while,
without a DNS record of yours and without opening a port.

Test mode is only useful to try the app's **menus**. Approving sign-ins on a
phone does not need it: the phone goes through Softwarity's push relay and never
reaches the gateway (see [Two-factor](/docs/auth/mfa#approving-on-a-phone)).

> [!NOTE] **Enterprise edition.**
> Test mode comes with the Enterprise image, like the rest of the app.

## How it works

Turning test mode on asks **Cloudflare** for a temporary address, through a
[quick tunnel](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/do-more-with-tunnels/trycloudflare/):
the gateway runs `cloudflared`, which ships in the Enterprise image, and gets a
random address such as `https://shy-river-1234.trycloudflare.com`, covered by
Cloudflare's own certificate. No Cloudflare account is needed, and nothing is
written in your DNS.

While it is open:

- **The profile's QR code carries the test address**, whatever address your
  browser uses: you can open your profile on `localhost` and scan.
- **Only the app gets through it.** The pairing (with its one-time token), the
  calls the phone signs with its key, and the pages the app opens from a
  session of its own pass. A browser that finds the address gets nothing: the
  sign-in page and every other page answer `404`.
- **The public address does not change.** The issuer of the tokens and of the
  OpenID provider stays the same; the test address is only one more way in.

It closes by itself at the end time you chose, when you turn it off, or when
the gateway stops. **The phones paired through it stay listed**, marked **Test
address closed**: they cannot reach the gateway any more, and the address will
not come back (the next opening gets a new one). Remove them, and pair again,
when you open test mode the next time.

> [!WARNING] **A test tool.**
> Cloudflare offers quick tunnels for trying things out, without any guarantee
> of service. Use a real host name for a gateway people depend on.

## Open the test address

::: steps
### Turn test mode on

Open **Application, Mobile** (`/application/mobile`), choose a **duration**
(15 minutes to 4 hours, 1 hour by default) and turn on **Test mode**. After a
few seconds the screen shows the address, the time it closes and who opened
it. A banner at the top of the console says so, on every screen, until it
closes.

### Pair the phone

Open your profile, **Mobile**, as usual. The page says it is in test mode and
until when; scan its QR code with the app and type the code it shows.

### Close it

Turn **Test mode** off, or let it reach its end time.
:::

![The Mobile screen with test mode open: the temporary address, the time it closes, and the switch to close it](img/console/mobile-test-mode.webp)

![The profile's Mobile app page in test mode: the QR code carries the temporary address, and the page says until when](img/console/mobile-pair-test.webp)

## Who can, and how to forbid it

The switch is root's and the application administrator's, like the rest of
the Mobile screen. Opening and closing go in the [audit trail](/docs/operations/audit),
with the address and the reason it closed.

An installation that wants none of it forbids it at deployment: the screen then
shows the switch locked, with the reason.

| Deployment | Setting |
|---|---|
| Helm chart | `mobile.testAddress: false` |
| Environment | `MEERKAT_MOBILE_TEST_ADDRESS=off` |

The gateway also needs outbound HTTPS to Cloudflare while the address is open.
