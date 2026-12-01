---
title: Operations
section: Operations
order: 200
summary: Where to look when something is wrong, what the gateway records, and what a backup actually holds.
---

# Operations

Meerkat sits on the path of every request, so the questions an operator brings to
it are always the same few: is traffic arriving, is it getting through, and who
changed something. Each has one screen, and this page says which.

## Where to look

| The question | Where it is answered | In the console |
|---|---|---|
| Is traffic arriving, and how fast | [The traffic screen](/docs/operations/traffic) | **Data plane, Metrics** (`/data-plane/metrics`) |
| Is a service still answering | [Upstream health](/docs/operations/upstream-health) | the heart on **Infra, Routes** (`/infra/routes`) |
| Why was that call refused with `429` | [Rate limits](/docs/operations/rate-limits) | a route's **Rate limits**, or **Infra, Endpoint rate limits** (`/infra/endpoint-limits`) |
| Who changed this, and when | [The audit trail](/docs/operations/audit), which can also be sent to a collector | **Meerkat, Audit** (`/system/audit`) |
| Who signed in to an application, and what was refused | [The audit trail](/docs/operations/audit) | **Data plane, Audit** (`/data-plane/audit`) |
| Who called what, and how it went | [Logs](/docs/operations/logs) | **Meerkat, Logs** (`/system/logs`) |
| Where the seconds of THAT request went | [Traces](/docs/operations/tracing) | your trace backend, fed from **Infra, OpenTelemetry** |
| Did the scheduled call run, and how | [Scheduled calls](/docs/operations/scheduler) | **Data plane, Scheduler** (`/data-plane/scheduler`) |
| What did a service tell its users, and who read it | [Notifications](/docs/console/notifications) | **Data plane, Notifications** (`/data-plane/notifications`) |
| How traces, metrics, audit and logs reach my collector | [OpenTelemetry export](/docs/operations/tracing#exporting-to-your-collector) | **Infra, OpenTelemetry** (`/infra/opentelemetry`) |
| Is this node ready for traffic | [Health probes](/docs/operations/health) | no screen: `/readyz` on the application port |
| When does that certificate expire | [TLS and certificates](/docs/operations/tls) | **Infra, Domains & TLS** (`/infra/tls`) |
| What is actually in a backup | [Backup and restore](/docs/operations/backup-restore) | **Meerkat, Configuration, Database** (`/system/configuration/database`) |
| Is a newer version out, and what would it do | [Update check](/docs/operations/updates), off until root turns it on | **Meerkat, Release notes** (`/system/release-notes`) |
| Where does this password live | [The vault](/docs/operations/vault) | **Vault** (`/vault`) |

## What the gateway records, and for how long

| What | Where it lives | For how long |
|---|---|---|
| Traffic counters | memory, on each node | one hour, lost on restart |
| Endpoint history | memory, on each node | seventy minutes, one point a minute |
| Audit trail | the database | a year by default, chosen by root (three months to five years), then purged |
| Restore points | the database, seen on **Meerkat, Configuration, History** | kept, never pruned |
| Operational log | standard error, structured | whatever collects it |
| Access log | standard output, structured, off by default | whatever collects it |
| Traces | nothing here: exported over OTLP | the collector, a few days |

Nothing about traffic is written to disk, and that is deliberate: an app gateway
is not a time-series database, and an installation that wants a year of curves
pushes the counters over OTLP to a collector that writes them into the one it
already runs ([metrics](/docs/operations/metrics)).

[Logs](/docs/operations/logs) are structured. The level is set at startup, and
the console can change it live. An access log - one line per request crossing
the front door - turns on when asked. It carries the same identifier as
[traces](/docs/operations/tracing), which is the join between a line of the
gateway's and a service's own business audit.

## A backup and a configuration export are not the same thing

A **snapshot** is the whole database: accounts, sessions, the vault, the audit
trail, the certificates. It is what restores *this* installation.

A **configuration export** is routes, roles, authorities, themes and settings, as
a file a person can read and diff. It reproduces a gateway *elsewhere*. It
carries no account, no certificate and no secret value, so it is not a backup.

## What is per node and what is shared

| Kept by each node | Shared through the database |
|---|---|
| traffic counters (summed for the screen) | the audit trail and the restore points |
| the circuit breaker's verdict on an upstream | routes, certificates, settings, the vault |
| rate-limit counters | the brute-force counter on sign-ins |
| the live channel's own subscribers (messages are relayed) | sessions and API tokens |

> [!NOTE] **Enterprise edition.**
> Running several gateway instances against one PostgreSQL database is the Enterprise
> image: the driver that opens the connection and waits on notifications lives
> there. The community image tells you what it can do instead of failing on a
> driver.

> [!WARNING]
> The vault's master key is a **file** in the data directory, and it stays one
> even with an external database. Every node must carry the same key, or one node
> cannot open what another sealed - certificates included. See
> [the vault](/docs/operations/vault).
