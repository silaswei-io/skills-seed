<div align="center">

# Skills Seed

**Make AI Agents understand project rules before changing code.**

[![CI](https://img.shields.io/github/actions/workflow/status/silaswei-io/skills-seed/ci.yml?branch=main&label=ci&logo=github&style=flat-square)](https://github.com/silaswei-io/skills-seed/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/silaswei-io/skills-seed?style=flat-square)](https://github.com/silaswei-io/skills-seed/releases/latest)
[![Go Version](https://img.shields.io/github/go-mod/go-version/silaswei-io/skills-seed?style=flat-square)](go.mod)
[![License](https://img.shields.io/github/license/silaswei-io/skills-seed?style=flat-square)](LICENSE)

[简体中文](README.md) · [English](README.en.md)

[Wiki](docs/wiki/en/Home.md) · [Getting Started](docs/wiki/en/Getting-Started.md) · [Command Reference](docs/COMMANDS.EN.md) · [Configuration Reference](docs/CONFIGURATION.EN.md)

</div>

By default, `sync` scans locally with CodeGraph (external first, bundled 1.6.7 fallback) for fast zero-LLM synchronization and renders a compact one-hop `SKILL.md` plus single-topic on-demand `references/` (`entries.md`, `constraints.md`, `architecture.md`, emitted only when substantial; automatically cleaning up legacy fragmented files and transitional `reference.md` on upgrade). Use `skills-seed sync --semantic` or `skills-seed sync --semantic --focus <path>` for signature-level incremental semantic refinement. `skills-seed codegraph` provides live read-only structural queries and automatically falls back read-only to the main repository index inside isolated Git worktrees (including submodule worktrees). Use `skills-seed sync --dry-run` for a read-only preview and `skills-seed status` to inspect index, semantic baseline, and learned pattern status. See [Learning and Sync](docs/wiki/en/Learning-and-Sync.md).

Skills Seed is for existing repositories. It turns user-maintained project constraints, current source, and verifiable project knowledge into local Skills, so Claude Code, Codex, and similar Agents understand rules, ownership, reusable capabilities, and impact boundaries before editing.

It is not a remote knowledge base, and it does not replace code review, tests, or owner judgment. Learned results, user rules, runtime archives, and generated output stay local to the project by default, where they can be reviewed, refreshed, and committed.

## Quick Start

Run this at a Git project root:

```bash
cd your-project
skills-seed init
skills-seed sync
```

Use `skills-seed init --skills-name team-guide` to choose a custom Skill name during initialization; omit it to derive the name from the project.

First download the binary for the current system and architecture from the [latest release](https://github.com/silaswei-io/skills-seed/releases/latest) and place it on `PATH`. `init` configures project mode, LLM provider, and Skills output directory/symlinks. `sync` learns current code and refreshes generated Skills. Later, `skills-seed update` downloads and verifies an official release without requiring Go. See the [Getting Started Wiki page](docs/wiki/en/Getting-Started.md) for prerequisites, verification, and choosing between project and workspace mode.

## What It Provides

- **Explicit rules first**: Teams keep constraints and command boundaries that source code cannot derive as Rules.
- **Evidence-backed project knowledge**: Current source, structure, and change evidence produce module maps, capability entries, and reusable patterns.
- **One-hop high-density, two-hop topic Skills**: Each project `SKILL.md` inlines positioning, directory overview, top reusable entries, high-risk boundaries, and `codegraph` query hints, while splitting deeper details into focused on-demand files `references/entries.md`, `references/constraints.md`, and `references/architecture.md` (plus optional `idl-contracts.md`, `bindings-summary.md`, `rules/`, and `workflows/`), inlining tiny topics automatically to keep micro-files at 0.0%.
- **Isolated worktree read-only graph queries**: When a local `.codegraph` is absent in a normal or submodule Git worktree, `skills-seed codegraph` falls back read-only to the main worktree index, keeping `stdout` pure JSON and emitting staleness notices on `stderr`.
- **Continuous sync & clean upgrades**: Incremental learning, focus refinement, and automatic legacy fragment cleanup keep knowledge current as the repository evolves.
- **Workspace routing**: The root `SKILL.md` inlines a child-project routing table while children keep independent knowledge and output; optional `workspace.expose_child_skills` exposes child skills in the root skills directory via managed relative symlinks.

## Documentation

| Need | Read |
|---|---|
| First setup, daily sync, recovery, and troubleshooting | [Wiki](docs/wiki/en/Home.md) |
| All commands and flags | [Command Reference](docs/COMMANDS.EN.md) |
| Configuration fields, defaults, and runtime directories | [Configuration Reference](docs/CONFIGURATION.EN.md) |
| A real generated result | [Medusa Demo Case Study](docs/MEDUSA_DEMO_CASE.EN.md) |
| Product acceptance boundary and maintainer constraints | [Ultimate Goal](docs/ULTIMATE_GOAL.md) |
| Version changes | [Changelog](CHANGELOG.en.md) |
| Contributing | [Contributing Guide](CONTRIBUTING.en.md) |

See the [Wiki source guide](docs/wiki/README.md) for the ownership and maintenance contract of each document type.

## Development

```bash
make build
go test ./...
go vet ./...
staticcheck ./...
```

---

<div align="center">

Released under the [MIT License](LICENSE).

</div>
