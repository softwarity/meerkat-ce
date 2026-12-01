---
title: Driven by an AI agent
section: The product
order: 7.6
summary: A built-in MCP server lets an assistant read and run the gateway, and call your own APIs as any role, with a scoped token it never copies, and every action audited under its name with a restore point.
---

# Driven by an AI agent

Putting a tool behind the gateway for one team is a route, a client, a role, a
group and a test, spread over five screens. An assistant could do it from one
sentence, but the usual way to let it is the wrong one: an administrator's key
pasted in a file, every right the administrator has, and an audit trail that
says "admin" for whatever the assistant did.

Meerkat speaks the **Model Context Protocol** itself. An assistant connects to
the gateway, gets tools that speak the product rather than raw REST, and works
inside a perimeter you chose, with every change it makes recorded under its own
name.

> [!NOTE] **Every edition.**
> The agent endpoint is in the Community edition. Only the tools that pull and
> push configurations to a git repository need Enterprise, like the repository
> itself.

## Connected in one command, with no secret copied

The endpoint is on the console's port, where your console already is: no port
to open. It ships off; one switch turns it on, and the console gives the
command to paste for Claude Code, Gemini CLI, Kimi CLI or Codex CLI, or a
generic block for any other client.

The first call opens your browser on the console. You sign in, you choose what
the agent may do, and the agent leaves with a token nobody typed:

- **How far**: schedules only, read-only, or full.
- **From where**: the network ranges it may call from.
- **Revoked in one click**, from the list of connected agents, which shows each
  one's perimeter and when it was last used.

![The MCP screen: the endpoint switch, the client picker with the command to paste, and an empty list of connected agents](img/console/mcp.webp)

## The whole control plane

Some sixty tools answer the frequent questions in the product's own words:
describe the gateway and its edition, list and change routes, test where a
request lands, manage roles, groups and members, read the traffic, the logs and
the audit trail, run or pause a schedule, declare an OpenID client and try a
sign-in, export or import a whole configuration. Renaming a role rewrites the
rules that name it, and deleting one says what still points to it.

For everything else, three tools reach **every endpoint the console uses**,
through the same guards: a read-only token stays read-only, and an
administrator gets nothing more by asking an assistant instead of clicking.
What stays closed is short and says why: certificates and private keys, the
vault, minting console tokens, backups, and the TLS ports that could cut the
console off.

## Your own APIs, as any role

The agent reads the OpenAPI description of the service behind a route: its
operations, their parameters and bodies, and the roles the application
requires. Then it calls the service **for real, through the gateway**, its
rules and the identity it forwards, as any user or role. Ask in words:

- "Create a test order for the Acme tenant."
- "Fix the address on customer 4471."
- "Prove that a reader cannot delete an invoice."

The agent finds the operation and makes the call. A refusal says why: the
gateway names the role or the tenant that was missing. The service receives the
headers of a simulated call, so its own log tells a test from real traffic.

## Every action on the record

Each change the agent makes is written in the audit trail with the token's name
beside the account's, *admin, via claude-code* rather than *admin*, and the
calls it makes to your services too. A **restore point** is written after each
change, like any other, so a mistake is one step back; and before a large change
the agent can save the current state under a name, when you ask it in words.

![The Access tokens screen: two console tokens and two internal ones, with their owner, plane, perimeter and last use](img/console/access-tokens.webp)

## Go further

- [The agent endpoint](/docs/agent/overview): the tools, what a token may do,
  what stays closed, calling your services.
- [Access tokens, MCP and API](/docs/console/access-and-agents): connecting an
  agent from the console.
- [The audit trail](/docs/operations/audit).
- [Configuration](/docs/console/configuration): versioned configurations and the restore points.
