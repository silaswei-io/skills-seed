# Skills Seed Command Reference

[简体中文](COMMANDS.md) | [English](COMMANDS.EN.md)

This is the complete command reference. Every command supports `--help`. Commands that read `.skills-seed/config.yaml` require `skills-seed init` first.

## Command Overview

| Stage | Command | Purpose | Common Entry |
|---|---|---|---|
| Basics | [`skills-seed`](#skills-seed) | View global help, version, and template hashes | `skills-seed --help` |
| Initialization | [`skills-seed init`](#skills-seed-init) | Initialize a single project or workspace root | `skills-seed init --mode project` |
| Workspace | [`skills-seed workspace`](#skills-seed-workspace) | Add or manage workspace child projects | `skills-seed workspace add .` |
| Sync | [`skills-seed sync`](#skills-seed-sync) | Incrementally learn and generate skills (`--focus`, `--dry-run`, `--semantic`) | `skills-seed sync` |
| CodeGraph | [`skills-seed codegraph`](#skills-seed-codegraph) | Read-only local symbol, call graph, and impact queries | `skills-seed codegraph query "Init"` |
| Rule | [`skills-seed rule`](#skills-seed-rule) | Add, update, or inspect authoritative user rules | `skills-seed rule show` |
| Workflow | [`skills-seed workflow`](#skills-seed-workflow) | Add, update, or inspect user task workflows | `skills-seed workflow show` |
| Status | [`skills-seed status`](#skills-seed-status) | Read-only overview of mode, children, index, baseline, and patterns | `skills-seed status` |
| Reset | [`skills-seed reset`](#skills-seed-reset) | Reinitialize, reset knowledge by scope, or clear runtime artifacts | `skills-seed reset --runtime` |
| CLI Update | [`skills-seed update`](#skills-seed-update) | Update the installed CLI from official release assets | `skills-seed update` |
| Help | [`skills-seed help`](#skills-seed-help) | Show help for any command path | `skills-seed help sync` |

## Common Workflows

| Scenario | Recommended Commands | Notes |
|---|---|---|
| Initialize one project | `skills-seed init --mode project` → `skills-seed sync` | Create config, build CodeGraph index, and generate skills |
| Initialize a workspace | `skills-seed init --workspace` → `skills-seed workspace add .` → `skills-seed sync` | Root orchestrates child sync and generates child + root skills |
| Daily incremental sync | `skills-seed sync` | Fast zero-Agent local sync by default; regenerates skills when needed |
| Preview sync scope | `skills-seed sync --dry-run` | Read-only preview of changed files and output readiness |
| Incremental semantic refinement | `skills-seed sync --semantic --focus internal/service` | Runs semantic refinement only on modules with exported signature changes in scope |
| Inspect repository status | `skills-seed status` | Read-only summary of mode, child projects, `.codegraph`, baseline, and learned patterns |
| Maintain rules & workflows | `skills-seed rule --name <name> --content "<Markdown>"` → `skills-seed sync` | User-maintained rules and workflows are projected into generated skills |
| Clear runtime artifacts | `skills-seed reset --runtime` | Clears disposable logs and debug files under `.skills-seed/runtime` |
| Update installed CLI | `skills-seed update` | Downloads and verifies an official binary; does not need Go or project state |

<!-- COMMAND_TREE_START -->
## Generated Command Index

> This section is generated from the Cobra command tree to keep commands, subcommands, and flag defaults aligned with the CLI implementation. Detailed usage notes remain in the command sections below.

| Command | Summary | Subcommands | Flags |
|---|---|---|---|
| `skills-seed` | Growing project skills for AI agents | `codegraph`, `init`, `reset [all\|patterns\|rules\|workflows\|runtime]...`, `rule`, `status`, `sync`, `update`, `workflow`, `workspace` | `--help, -h` = `false`<br>`--version, -v` = `false` |
| `skills-seed codegraph` | Query local code structure and existing capabilities (no AI calls) | `callees <symbol-id>`, `callers <symbol-id>`, `impact <symbol-id>`, `node <symbol-id>`, `query <search-text>`, `trace <from-id> <to-id>` | `--help, -h` = `false` |
| `skills-seed codegraph callees <symbol-id>` | Query local code structure and existing capabilities (no AI calls) | - | `--help, -h` = `false` |
| `skills-seed codegraph callers <symbol-id>` | Query local code structure and existing capabilities (no AI calls) | - | `--help, -h` = `false` |
| `skills-seed codegraph impact <symbol-id>` | Query local code structure and existing capabilities (no AI calls) | - | `--help, -h` = `false` |
| `skills-seed codegraph node <symbol-id>` | Query local code structure and existing capabilities (no AI calls) | - | `--help, -h` = `false` |
| `skills-seed codegraph query <search-text>` | Query local code structure and existing capabilities (no AI calls) | - | `--help, -h` = `false` |
| `skills-seed codegraph trace <from-id> <to-id>` | Query local code structure and existing capabilities (no AI calls) | - | `--help, -h` = `false` |
| `skills-seed init` | Initialize skills-seed project | - | `--base-url` = ``<br>`--help, -h` = `false`<br>`--link` = `[]`<br>`--locale, -l` = ``<br>`--mode` = `project`<br>`--model` = ``<br>`--provider` = ``<br>`--skills-dir` = ``<br>`--skills-locale` = ``<br>`--skills-name` = ``<br>`--workspace` = `false`<br>`--yes, -y` = `false` |
| `skills-seed reset [all\|patterns\|rules\|workflows\|runtime]...` | Back up and reset skills-seed initialization state | - | `--dry-run` = `false`<br>`--help, -h` = `false`<br>`--locale, -l` = ``<br>`--mode` = `project`<br>`--runtime` = `false`<br>`--skills-locale` = ``<br>`--workspace` = `false` |
| `skills-seed rule` | Manage authoritative user rules | `show [rule-id]` | `--child` = ``<br>`--content` = ``<br>`--help, -h` = `false`<br>`--name` = ``<br>`--overwrite` = `false`<br>`--path` = `[]`<br>`--project` = `[]` |
| `skills-seed rule show [rule-id]` | Show existing rule scopes or full text | - | `--child` = ``<br>`--format` = `table`<br>`--help, -h` = `false` |
| `skills-seed status` | Show project or workspace status overview | - | `--help, -h` = `false` |
| `skills-seed sync` | Sync skills | - | `--context-path` = `[]`<br>`--context` = ``<br>`--dry-run` = `false`<br>`--focus, -f` = `[]`<br>`--help, -h` = `false`<br>`--local-only` = `false`<br>`--restart` = `false`<br>`--resume` = `false`<br>`--semantic` = `false` |
| `skills-seed update` | Update Skills Seed from official release assets | - | `--help, -h` = `false`<br>`--version` = `latest` |
| `skills-seed workflow` | Manage user workflows | `show [workflow-id]` | `--child` = ``<br>`--content` = ``<br>`--help, -h` = `false`<br>`--name` = ``<br>`--overwrite` = `false` |
| `skills-seed workflow show [workflow-id]` | Show existing workflow summaries or full details | - | `--child` = ``<br>`--format` = `table`<br>`--help, -h` = `false` |
| `skills-seed workspace` | Manage workspace sub-projects | `add .\|project-id-or-path...` | `--help, -h` = `false` |
| `skills-seed workspace add .\|project-id-or-path...` | Add sub-projects to workspace | - | `--help, -h` = `false` |
<!-- COMMAND_TREE_END -->

## Top-Level Commands

### `skills-seed`

Root command supporting `--help` / `-h` and `--version` / `-v` (prints binary version and embedded template SHA-256 digests).

### `skills-seed init`

Initialize `.skills-seed/`, default configuration, and project context templates in a Git repository root; supports `--mode project|workspace`, `--workspace`, `--provider`, `--model`, `--base-url`, `--skills-dir`, `--link`, `--skills-name`, `--locale`, `--skills-locale`, and `--yes`.

```bash
skills-seed init --mode project --provider openai --skills-dir .agents/skills --link .claude/skills --locale en-US
skills-seed init --workspace --provider anthropic --locale en-US
```

### `skills-seed workspace`

Discover and register child repositories in a workspace-mode root via `skills-seed workspace add .` or `skills-seed workspace add <project...>`.

### `skills-seed sync`

Unified sync command that handles local CodeGraph scanning, optional incremental semantic refinement, and Skills rendering:

- `--dry-run`: Read-only preview of changed files and output readiness without writing storage or output files.
- `--focus, -f`: Restrict sync to specified relative paths (repeatable).
- `--local-only` / `--semantic`: Override configured `semantic.mode` for this run (local zero-Agent sync vs signature-level semantic refinement).
- `--resume` / `--restart`: Explicitly resume an unfinished checkpoint or discard checkpoints and rescan from scratch.
- `--context` / `--context-path`: Attach one-off context for this sync run.

### `skills-seed codegraph`

Read-only local code graph queries: `query <search-text>`, `node <symbol-id>`, `callers <symbol-id>`, `callees <symbol-id>`, `impact <symbol-id>`, and `trace <from-id> <to-id>`.

### `skills-seed rule`

Add, update, or inspect user-maintained authoritative rules; use `skills-seed rule show [rule-id]` to list or read rules.

### `skills-seed workflow`

Add, update, or inspect user-maintained task workflows; use `skills-seed workflow show [workflow-id]` to list or read workflows.

### `skills-seed status`

Read-only status overview showing current mode, root & skills output configuration, maintained rules/workflows counts, `.codegraph` index status, `semantic-baseline.json` status, learned pattern counts, and workspace child summaries.

### `skills-seed reset`

Supports three reset modes:

- `skills-seed reset --runtime` or `skills-seed reset runtime` (with optional `--dry-run`): Clear disposable files under `.skills-seed/runtime`.
- `skills-seed reset all|patterns|rules|workflows`: Back up and reset selected resettable knowledge while preserving configuration and Context.
- `skills-seed reset` (no scope): Back up `.skills-seed` to `.skills-seed.backup/<timestamp>` and reinitialize.

### `skills-seed update`

Download, verify, and replace the installed `skills-seed` binary from official GitHub Releases (defaults to `--version latest`).

### `skills-seed help`

Show detailed help for any command or subcommand, e.g. `skills-seed help sync`.
