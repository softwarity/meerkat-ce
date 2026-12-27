---
title: Rate limits
section: Operations
order: 221
summary: How a bound is written, what a refusal carries, and why the number on the screen means something else on a cluster.
---

# Rate limits

A rate limit protects a service from more calls than it can take, and stops one
caller from taking the share of everybody else. Past the bound, the gateway
answers `429` without calling the service - or, when the limit says so, holds the
request a moment, or only notes it (see [Over the limit](#over-the-limit)). Limits
are written in two places:

| Where | What it bounds |
|---|---|
| a route's **Rate limits** section (`/infra/routes/<id>/limits`), **Add a limit** and one of **and block**, **and throttle**, **and log** | every call through that route |
| **Infra, Endpoint rate limits** (`/infra/endpoint-limits`) | one operation of a route's OpenAPI contract (see [Per endpoint](#per-endpoint)) |

A rule never names a person: it says what the counter is **counted by**, and the
budgets make themselves, one per caller.

## The two halves of a rule

| Half | In the console | What it says |
|---|---|---|
| **per** | **Count by**: **The whole route**, **Each user**, **Each API token**, **Each tenant**, **Each address** | what the counter is keyed on |
| **only for** | **Everybody**, or **Only for some callers** | who the rule is about, with the same vocabulary as the access rules: roles, tenants, users. Everybody when left alone |

As stored in a route, *a hundred a minute per user*:

```json
{"per": "user", "requests": 100, "window": "PT1M"}
```

Which is what turns a role into a pricing tier without inventing a concept: *a
thousand a minute per user, for anyone holding `partner`* and *sixty a minute per
user, for anyone holding `trial`* are two rows, and neither names a person.

A window is an ISO-8601 duration (`PT1M`, `PT1H`), between one second and one day.
Below a second a sliding window is measuring jitter; past a day it is a quota that
has to survive a restart, and these counters do not.

## Several apply at once

This is where a bound differs from an access rule, where the first match wins. Limits
are bounds, and you want all of them:

- five thousand a minute for the whole route protects the service;
- a hundred a minute per user stops one caller taking it all;
- sixty a minute per address covers whoever has no account.

The **first bound that refuses** answers. A limit that only logs never does, and one
that throttles lets the request go on to the next limit once it has waited.

> [!WARNING]
> A rule narrowed with *only for* bounds the callers it describes and **nobody else**.
> Three narrow rules make a route that looks bounded and is wide open to everyone the
> three do not describe - exactly the case one believes is covered. The console says so
> when no bound applies to everybody.

## Over the limit

A limit says what happens to a request over it. The three buttons under the list
add a limit with one of these answers, and **Over the limit** on its line changes
it afterwards.

![A route's Rate limits section: a limit that blocks, one that throttles with its longest wait, one that only logs, and the three buttons that add one](img/console/route-editor-limits.webp)

| Over the limit | What the caller gets | What it is for |
|---|---|---|
| **Block** | `429` at once, with when to come back | quotas and abuse. What a limit does when it says nothing |
| **Throttle** | the answer, later: the request is held until the window has room | short bursts from a legitimate caller - a batch, a page that fires twenty calls on opening |
| **Log only** | the answer, at once | choosing the number before it applies |

As stored in a route:

```json
{"per": "user", "requests": 10, "window": "PT1S", "policy": "throttle", "maxWait": "PT5S"}
```

`policy` is `block`, `throttle` or `log`; a limit without it blocks, so a limit written
before the field existed means what it meant.

**Throttle** keeps the service at the limit and the caller without errors: thirty
requests at once on *ten a second* are all served, over three seconds, where a block
would have refused twenty. It is not free for the gateway: a held request is a
connection kept open. So it is bounded twice:

- **Longest wait** (`maxWait`, one to thirty seconds, five by default): a request that
  would wait longer is refused at once with the `429` a block gives, not held first.
- at most **a thousand requests held** by one limit: past that, the next one is refused.
  How many are kept waiting is not left to whoever sends them.

A caller who gives up while held costs nothing more: the service is not called. An
answer that was held says so, in seconds, so a slow response has a reason one can read:

```http
RateLimit-Waited: 1.250
```

**Log only** refuses nobody and **protects nothing**: the service receives all the
traffic. It is how a limit is tried on a route in service - write the number, leave it a
few days, read who would have been refused, then turn the same line to Block or Throttle.

### What a limit did

Under each limit of a route, the console says what it did since the route was last
loaded: how many requests it refused, slowed, or served over the limit. The figures
follow the traffic without reloading the page, are those of the gateway that answered,
and start again when the route is saved. They are shown while the limits on screen are
the saved ones.

Each caller over a limit is also written once per window in the gateway's journal
(`rate limit passed`, with the route, the limit, its policy and the outcome): once,
because a flood must not become a flood of lines.

## Where a bound is checked

Bounds that need no identity - one for the whole route, one per address - are checked
**outermost**: before a session is looked up, before a body is read, before an upstream
is dialled. Refusing early is the whole point of a bound.

Bounds keyed on a user, a token or a tenant cannot be, so they cost a session
resolve - paid only by the routes that ask for one. A rule *narrowed* to some callers
needs an identity too, whatever it counts by.

## What a refusal carries

```http
HTTP/1.1 429 Too Many Requests
RateLimit-Limit: 100
RateLimit-Remaining: 0
RateLimit-Reset: 23
Retry-After: 23
Content-Type: text/plain; charset=utf-8
Cache-Control: no-store

too many requests: this route allows 100 per user every 1m0s, try again in 23s
```

A `429`, with `RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset` and
`Retry-After`. A refusal without them is a door with no sign on it: a client that
cannot read when to come back either gives up or hammers, and both are worse for the
service the bound was installed to protect. `Retry-After` is never zero - that would
be an invitation.

A refused request is **not counted**. A refusal that still increments turns a burst
into a lockout that outlives it: the caller backs off, and the counter they are backing
off from is still being fed by their own refusals.

## The window slides

A bucket that resets answers "a hundred in the last minute" wrongly at every boundary:
two hundred requests land in two seconds, a hundred on each side of the reset. That is not an
approximation, it is a fault. So the shape is the standard two-window estimate - the
current window's count plus the previous one's, weighted by how far into the current one
we are - which costs two integers per key and is off by less than a percent.

## The keys are capped

A limit keyed per address makes one counter per address, and the set of addresses is
chosen by whoever sends the requests: a flood would grow the gateway's memory through the
very mechanism installed to survive a flood.

So each rule tracks at most ten thousand distinct callers, expired keys are swept first,
and the long tail **shares one counter**. Refusing the untracked outright would let
anybody deny service by rotating addresses; letting them through unbounded would let
anybody bypass the bound the same way.

An IPv4 client is counted by its address, an **IPv6 client by its /64**: that prefix is
what one subscriber or one machine is given, and it draws new addresses inside it at
will. Counted address by address, one IPv6 client would have a fresh budget on every
request.

## What a reload does

Counters are built when a route is compiled, so **saving a route resets them** and a
caller mid-window starts again. That is the honest trade for a design with no
persistence: carrying counters across a reload would mean keying them by rule identity,
and a rule has no identity - editing *a hundred a minute* into *two hundred a minute*
would inherit the count of a bound that no longer exists.

## Per endpoint

An operation of a route's OpenAPI inventory can carry its own bounds, on top of whatever
the route carries. Chosen operation by operation and never as a default over
the whole inventory: a bound is a counter per operation **and** per caller, so a spec with
two hundred operations and ten thousand keys would be two million counters - the
cardinality lesson, one level down.

The screen is **Infra, Endpoint rate limits** (`/infra/endpoint-limits`).

![Endpoint rate limits: three operations with bounds of their own, per user or per address](img/console/endpoint-limits.webp)

## In a cluster: read the number twice

> [!WARNING]
> These counters live **in memory, on each node**. A bound of a hundred a minute on four
> nodes lets up to four hundred a minute through the installation. The console says so
> where the number is typed, because a figure that means something else on a cluster than
> it does alone has to say it at the place where it is written.

That is a decision rather than an omission: an exact shared counter costs a round trip to
the database on every request, which is not a price a gateway can pay on the path of all
traffic. This is the **protective** half - approximate, free, and enough against abuse.

One counter *is* in the database and is exact: the **brute-force counter** on sign-ins.
Five attempts means five for the installation, not five per node, and a restart no longer
lets a throttled attacker back in.

## What is missing

- **Billable counters.** The half that gets invoiced or shown to a customer is a
 different mechanism, written in batches, and it does not exist yet - with it,
 the consumption screen and its alert thresholds.
- **Shared counters.** Correct counting across a cluster waits on the billable counters.
 The path is traced: the sign-in counter is exactly that shape.
