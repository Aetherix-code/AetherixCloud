<div align="center">
  <h1>AetherixCloud</h1>
  <p><strong>Self-hosted, peer-to-peer platform-as-a-service in Go.</strong><br>
  Deploy containers to your own machines — no control plane, no middleman, no per-seat pricing.</p>
  <p><a href="https://demo.aetherix-cloud.io"><strong>▶ Open the live demo</strong></a></p>
  <p>
    <a href="https://github.com/Aetherix-code/AetherixCloud/releases"><img src="https://img.shields.io/github/v/release/Aetherix-code/AetherixCloud?style=flat-square&color=007aff&label=release" alt="Release"></a>
    <img src="https://img.shields.io/badge/Go-1.26-007aff?style=flat-square&logo=go&logoColor=white" alt="Go 1.26">
    <img src="https://img.shields.io/badge/mesh-WireGuard-24292f?style=flat-square&logo=wireguard&logoColor=white" alt="WireGuard mesh">
    <img src="https://img.shields.io/badge/MCP-ready-24292f?style=flat-square" alt="MCP ready">
    <img src="https://img.shields.io/badge/self--hosted-no%20control%20plane-24292f?style=flat-square" alt="Self-hosted, no control plane">
    <a href="https://demo.aetherix-cloud.io"><img src="https://img.shields.io/badge/live%20demo-aetherix--cloud.io-007aff?style=flat-square" alt="Live demo"></a>
  </p>
  <p>
    <a href="https://buymeacoffee.com/jerryvdp"><img src="https://cdn.buymeacoffee.com/buttons/v2/default-yellow.png" alt="Buy Me a Coffee" width="160" height="45"></a>
  </p>
  <img src="docs/assets/dashboard-light.png" alt="AetherixCloud dashboard" width="760">
</div>

## Why AetherixCloud?

Every machine in your fleet runs the same daemon, `aetherixd`. The cluster is just those machines — bonded by a WireGuard mesh, kept consistent by CRDT replication, and operated through a dashboard, a CLI, or AI agents. There is no separate control plane to install, pay for, or babysit.

| | |
| --- | --- |
| 🕸️ **WireGuard mesh** | Nodes connect directly to each other — no reverse proxy in the critical path |
| 🧠 **CRDT state** | Corrosion (or SQLite) replicates projects, services, and config to every node |
| 🐳 **Docker everywhere** | Images build and run on any machine, backed by an embedded registry |
| 🚀 **Rolling deploys** | Health-gated rollouts across replicas, with one-command rollback |
| ⚡ **Deploy on push** | A GitHub App turns `git push` into build → deploy → live |
| 🌐 **Built-in ingress** | Caddy terminates TLS and routes traffic to healthy replicas |
| 🖥️ **Embedded dashboard** | The React SPA ships inside the daemon binary — one process, zero external services |
| 📊 **Fleet monitor** | Live CPU, memory, network and disk I/O per app, project and node |
| 🪵 **Retained logs** | 30-day per-node log archive with previous-deployment history and search |
| 😴 **Sleeping apps** | Opt-in scale-to-zero for idle HTTP services, with automatic wake on request |
| 🤖 **MCP server** | ChatGPT, Claude, and Cursor can operate your cluster over OAuth 2.1 |

## Architecture

Modeled on Uncloud-style architecture — **no separate control plane**. Every node runs an identical `aetherixd` daemon:

```mermaid
flowchart LR
    GH["GitHub App"] -->|"git push → deploy"| A
    U["You & your AI agents"] --> B

    subgraph MESH["WireGuard mesh — every node equal, no control plane"]
        A["Machine A<br/>aetherixd · Docker · Caddy"]
        B["Machine B<br/>aetherixd · Docker · Caddy"]
        C["Machine C<br/>aetherixd · Docker · Caddy"]
        A <-->|"CRDT replication"| B
        B <--> C
        A <--> C
    end
```

- **Membership** — SWIM gossip marks machines up / suspect / down; services keep rolling on the healthy ones.
- **State** — a Corrosion CRDT store (SQLite fallback) replicates every write to all nodes; any node can accept traffic.
- **Runtime** — Docker with an embedded registry; deploys roll replica-by-replica behind health gates.
- **Ingress** — Caddy on every node terminates TLS and proxies to local replicas.
- **API** — Connect-RPC between nodes; the dashboard, CLI, and MCP server all speak the same services.

## Dashboard

Light and dark themes, shared canvas layouts, live cluster health and fleet monitoring, timestamped service logs with 30-day history and search, build output, deploy and rollback controls — all served by the daemon itself, embedded in the binary.

<table>
  <tr>
    <td><img src="docs/assets/dashboard-dark.png" alt="Dashboard, dark theme" width="49%"></td>
    <td><img src="docs/assets/project.png" alt="Project view with services" width="49%"></td>
  </tr>
</table>

## Quick start

Want to look around first? **[Open the hosted demo](https://demo.aetherix-cloud.io)**.

### 3-node playground on your laptop

Requires Docker. Spins up a three-node cluster (Docker-in-Docker) and prints the dashboard URL — `https://127.0.0.1:8443` — saving a `dev` context for the CLI:

```sh
make build
./bin/ax dev up --nodes 3
```

### A real server

One command on a fresh VPS installs Docker, `aetherixd`, `ax`, Corrosion, Caddy, and a systemd unit:

```sh
curl -fsSL https://raw.githubusercontent.com/Aetherix-code/AetherixCloud/main/deploy/install.sh \
  | sudo sh -s -- --init --advertise YOUR_PUBLIC_IP
```

Grow the cluster with the one-line join command from `ax machine add --print` — or click it in the dashboard.

## Let AI agents run your cluster

Every node serves a Model Context Protocol server at `/mcp`, behind the same listeners as the dashboard and protected by OAuth 2.1 (PKCE, dynamic client registration, scoped tokens).

- **Remote agents** — add `https://your-node.example/mcp` as a custom connector in ChatGPT, Claude, or Cursor.
- **Local agents** — `ax mcp config cursor` prints a ready-to-paste snippet for Claude, Cursor, VS Code, and friends.

Tokens are scoped (`read` / `deploy` / `admin`), enforced by RBAC, and revocable under **Settings → AI agents**.

## Docs

| Guide | What's inside |
| --- | --- |
| [Quickstart](docs/quickstart.md) | Local playground with `ax dev` |
| [Cluster bootstrap](docs/bootstrap.md) | VPS install, init / join, disaster recovery |
| [GitHub App](docs/github-app.md) | Deploy-on-push setup |
| [MCP & AI agents](docs/mcp.md) | Connectors, `ax mcp`, tool surface |
| [Logging & retention](docs/logging.md) | History for retired deployments, retention and search |
| [Sleeping apps](docs/sleeping-apps.md) | Scale idle HTTP services to zero and wake on request |
| [Architecture](docs/architecture.md) | Node layout, mesh, store, API |
| [Testing](docs/testing.md) | Unit, DinD integration harness, Playwright |

<details>
<summary><b>Repository layout &amp; development</b></summary>
<br>

```
cmd/aetherixd/     node daemon
cmd/ax/            CLI
proto/aetherix/v1/ Connect-RPC services
internal/          mesh, store, runtime, deploy, ingress, build, github, mcp, …
web/               React dashboard (embedded via make web → internal/web/dist)
deploy/            install.sh, systemd unit, Caddy module, DinD playground
docs/              operator guides
```

```sh
make build              # bin/ax, bin/aetherixd (CGO_ENABLED=0)
make web                # build the SPA into internal/web/dist for go:embed
make test               # fast unit tests
make test-integration   # DinD multi-node harness (-tags=integration)
make test-e2e           # Playwright dashboard flows (mock mode)
make proto              # regenerate Go Connect stubs (needs .bin/buf)
```

Multi-arch release archives are cut with [GoReleaser](.goreleaser.yaml): `goreleaser release --clean`.

</details>

## Status

**v0.7.6** — monitor now reports sleeping apps correctly; more reliable sleeping-app wake requests; shared canvas layouts persisted across browsers; stopped apps handled correctly; unified dropdown styling and searchable branch pickers; sleeping apps (opt-in scale-to-zero with automatic wake), the floating glass service panel, and the 0.6.1 security hardening (public API hook authorization, host bind-mount restrictions, mesh listener isolation, dashboard hostname reservation, OAuth token restrictions, fail-closed upgrade checksums), plus daemon, mesh, CRDT store, Docker runtime, rolling deploys, dashboard with fleet monitoring and project resource widgets, timestamped log history and search, GitHub deploy-on-push with inline repo search and branch pickers, MCP/OAuth, the `ax dev` playground, and the release install path, covered by unit, DinD integration, and Playwright tests.

## License

Copyright (C) 2026 Jerry VDP

AetherixCloud is free software: you can redistribute it and/or modify it under the terms of the GNU Affero General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.

See [LICENSE](LICENSE) for the full license text.

---

<p align="center"><sub>Built in Go. Runs on your hardware.</sub></p>