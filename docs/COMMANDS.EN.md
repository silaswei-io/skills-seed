# Skills Seed Command Reference

[简体中文](COMMANDS.md) | [English](COMMANDS.EN.md)

This is the complete command reference. Every command supports `--help` and `--no-color`. Commands that read `.skills-seed/config.yaml` normally require `skills-seed init` first (exception: running `skills-seed codegraph` inside an isolated Git worktree where `.skills-seed/` is gitignored automatically reads the main worktree configuration and index strictly read-only).

## Command Overview

| Stage | Command | Purpose | Common Entry |
|---|---|---|---|
| Basics | [`skills-seed`](#skills-seed) | View global help, version, and template hashes | `skills-seed --help` |
| Initialization | [`skills-seed init`](#skills-seed-init) | Initialize a single project or workspace root | `skills-seed init --mode project` |
| Credentials | [`skills-seed auth`](#skills-seed-auth) | Configure, inspect, or clear global LLM API credentials | `skills-seed auth status` |
| Workspace | [`skills-seed workspace`](#skills-seed-workspace) | Add or remove workspace child projects | `skills-seed workspace add .` |
| Sync | [`skills-seed sync`](#skills-seed-sync) | Incrementally learn and generate Skills (`--focus`, `--dry-run`, `--semantic`) | `skills-seed sync` |
| CodeGraph | [`skills-seed codegraph`](#skills-seed-codegraph) | Read-only local symbol, call graph, and impact queries (`--project` + worktree fallback) | `skills-seed codegraph query "Init"` |
| Rule | [`skills-seed rule`](#skills-seed-rule) | Add, update, inspect, or remove authoritative user rules | `skills-seed rule show` |
| Workflow | [`skills-seed workflow`](#skills-seed-workflow) | Add, update, inspect, or remove user task workflows | `skills-seed workflow show` |
| Status | [`skills-seed status`](#skills-seed-status) | Read-only overview of mode, children, index, baseline, and patterns | `skills-seed status` |
| Reset | [`skills-seed reset`](#skills-seed-reset) | Reinitialize, reset knowledge by scope, or clear runtime artifacts | `skills-seed reset --runtime` |
| CLI Update | [`skills-seed update`](#skills-seed-update) | Update the installed CLI from official release assets | `skills-seed update` |
| Help | [`skills-seed help`](#skills-seed-help) | Show help for any command path | `skills-seed help sync` |

## Common Workflows

| Scenario | Recommended Commands | Notes |
|---|---|---|
| Initialize one project | `skills-seed init --mode project` → `skills-seed sync` | Create config, build CodeGraph index, and render `SKILL.md` with module retrieval table + layered `references/` |
| Initialize a workspace | `skills-seed init --workspace` → `skills-seed workspace add .` → `skills-seed sync` | Root orchestrates child sync and generates child + root Skills (root `SKILL.md` inlines the child routing table) |
| Configure LLM credentials | `skills-seed auth` → `skills-seed auth status` | Stores credentials safely in local `~/.skills-seed/config.yaml`, never in the repository |
| Daily incremental sync | `skills-seed sync` | Fast zero-LLM local sync by default; refreshes Skills and safely cleans legacy flattened files |
| Preview sync scope | `skills-seed sync --dry-run` | Read-only preview of changed files and output readiness |
| Incremental semantic refinement | `skills-seed sync --semantic --focus internal/service` | Runs semantic refinement only on modules with exported signature changes in scope |
| Isolated worktree graph query | `skills-seed codegraph query "Login"` / `skills-seed codegraph --project api query "Login"` | Falls back read-only to main repo index when local `.codegraph/codegraph.db` is missing; pure JSON on `stdout`, fallback/staleness notice on `stderr` |
| Inspect repository status | `skills-seed status` | Read-only summary of mode, child projects, `.codegraph`, baseline, and learned patterns |
| Maintain rules & workflows | `skills-seed rule --name <name> --content "<Markdown>"` → `skills-seed sync` | User-maintained rules and workflows are projected into generated Skills |
| Clear runtime artifacts | `skills-seed reset --runtime` | Clears disposable logs and debug files under `.skills-seed/runtime` |
| Update installed CLI | `skills-seed update` | Downloads and verifies an official binary; does not need Go or project state |

<!-- COMMAND_TREE_START -->
## Generated Command Index

> This section mirrors the Cobra command tree so commands, subcommands, and flag defaults stay aligned with the CLI implementation. Detailed usage notes remain in the command sections below.

| Command | Summary | Subcommands | Flags |
|---|---|---|---|
| `skills-seed` | Growing project skills for AI agents | `auth`, `codegraph`, `init`, `reset [all\|patterns\|rules\|workflows\|runtime]...`, `rule`, `status`, `sync`, `update`, `workflow`, `workspace` | `--help, -h` = `false`<br>`--no-color` = `false`<br>`--version, -v` = `false` |
| `skills-seed auth` | Configure and manage local global LLM API credentials | `clear`, `set`, `status` | `--help, -h` = `false`<br>`--no-verify` = `false` |
| `skills-seed auth set` | Non-interactively write global LLM API credentials and defaults | - | `--api-key` = ``<br>`--base-url` = ``<br>`--help, -h` = `false`<br>`--model` = ``<br>`--parallelism` = `0`<br>`--provider` = ``<br>`--reasoning-effort` = ``<br>`--verify` = `false` |
| `skills-seed auth status` | Inspect effective LLM config sources and masked credential status | - | `--help, -h` = `false` |
| `skills-seed auth clear` | Clear local global LLM API credentials | - | `--help, -h` = `false` |
| `skills-seed codegraph` | Query local code structure and existing capabilities (no AI calls) | `callees <symbol-id>`, `callers <symbol-id>`, `impact <symbol-id>`, `node <symbol-id>`, `query <search-text>`, `trace <from-id> <to-id>` | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed codegraph callees <symbol-id>` | List downstream callees invoked by a target symbol | - | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed codegraph callers <symbol-id>` | List upstream callers of a target symbol | - | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed codegraph impact <symbol-id>` | Analyze transitive impact radius of changing a symbol | - | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed codegraph node <symbol-id>` | Inspect signature, source location, and metadata of a symbol node | - | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed codegraph query <search-text>` | Search symbol names, signatures, and definition locations by keyword | - | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed codegraph trace <from-id> <to-id>` | Trace static call paths between two symbols | - | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed init` | Initialize skills-seed project | - | `--base-url` = ``<br>`--help, -h` = `false`<br>`--link` = `[]`<br>`--locale, -l` = ``<br>`--mode` = `project`<br>`--model` = ``<br>`--provider` = ``<br>`--skills-dir` = ``<br>`--skills-locale` = ``<br>`--skills-name` = ``<br>`--workspace` = `false`<br>`--yes, -y` = `false` |
| `skills-seed reset [all\|patterns\|rules\|workflows\|runtime]...` | Back up and reset skills-seed initialization state | - | `--dry-run` = `false`<br>`--help, -h` = `false`<br>`--link` = `[]`<br>`--locale, -l` = ``<br>`--mode` = `project`<br>`--runtime` = `false`<br>`--skills-dir` = ``<br>`--skills-locale` = ``<br>`--workspace` = `false` |
| `skills-seed rule` | Manage authoritative user rules | `remove <rule-id>`, `show [rule-id]` | `--child` = ``<br>`--content` = ``<br>`--file` = ``<br>`--help, -h` = `false`<br>`--name` = ``<br>`--overwrite` = `false`<br>`--path` = `[]`<br>`--project` = `[]` |
| `skills-seed rule remove <rule-id>` | Remove a maintained user rule | - | `--child` = ``<br>`--help, -h` = `false` |
| `skills-seed rule show [rule-id]` | Show existing rule scopes or full text | - | `--child` = ``<br>`--format` = `table`<br>`--help, -h` = `false` |
| `skills-seed status` | Show project or workspace status overview | - | `--help, -h` = `false` |
| `skills-seed sync` | Sync skills | - | `--context-path` = `[]`<br>`--context` = ``<br>`--dry-run` = `false`<br>`--focus, -f` = `[]`<br>`--help, -h` = `false`<br>`--local-only` = `false`<br>`--project-parallelism` = `0`<br>`--restart` = `false`<br>`--resume` = `false`<br>`--semantic` = `false` |
| `skills-seed update` | Update Skills Seed from official release assets | - | `--help, -h` = `false`<br>`--version` = `latest` |
| `skills-seed workflow` | Manage user workflows | `remove <workflow-id>`, `show [workflow-id]` | `--child` = ``<br>`--content` = ``<br>`--file` = ``<br>`--help, -h` = `false`<br>`--name` = ``<br>`--overwrite` = `false` |
| `skills-seed workflow remove <workflow-id>` | Remove a maintained user workflow | - | `--child` = ``<br>`--help, -h` = `false` |
| `skills-seed workflow show [workflow-id]` | Show existing workflow summaries or full details | - | `--child` = ``<br>`--format` = `table`<br>`--help, -h` = `false` |
| `skills-seed workspace` | Manage workspace sub-projects | `add .\|project-id-or-path...`, `remove <project-id-or-path>...` | `--help, -h` = `false` |
| `skills-seed workspace add .\|project-id-or-path...` | Add sub-projects to workspace | - | `--help, -h` = `false` |
| `skills-seed workspace remove <project-id-or-path>...` | Remove child projects from workspace config | - | `--help, -h` = `false` |
<!-- COMMAND_TREE_END -->

## Top-Level Commands

### `skills-seed`

Root command supporting `--help` / `-h`, `--no-color`, and `--version` / `-v` (prints binary version and embedded template SHA-256 digests).

### `skills-seed init`

Initialize `.skills-seed/`, default configuration, and project context templates in a Git repository root; supports `--mode project|workspace`, `--workspace`, `--provider`, `--model`, `--base-url`, `--skills-dir`, `--link`, `--skills-name`, `--locale`, `--skills-locale`, and `--yes`.

```bash
skills-seed init --mode project --provider openai --skills-dir .agents/skills --link .claude/skills --locale en-US
skills-seed init --workspace --provider anthropic --locale en-US
```

### `skills-seed auth`

Manage local global LLM API credentials (stored in `~/.skills-seed/config.yaml`, never written into the repository):

- `skills-seed auth`: Interactive wizard for provider, model, base URL, and API key (verifies connectivity by default; skip with `--no-verify`).
- `skills-seed auth set`: Non-interactively write credentials and defaults (`--provider`, `--api-key`, `--base-url`, `--model`, `--parallelism`, `--reasoning-effort`, `--verify`).
- `skills-seed auth status`: Read-only view of effective config precedence (env / project override / global default) and masked credentials.
- `skills-seed auth clear`: Clear stored global credentials.

### `skills-seed workspace`

Manage child repository registrations in a workspace-mode root:

- `skills-seed workspace add .` or `skills-seed workspace add <project...>`: Discover and register child projects.
- `skills-seed workspace remove <project...>`: Unregister child projects from workspace configuration without deleting source directories.

### `skills-seed sync`

Unified sync command that handles local CodeGraph scanning, optional incremental semantic refinement, and layered Skills rendering (each project renders a lightweight outer `SKILL.md` with 3 conditional read rules, a direct module retrieval table, a compact reference shelf, and 2-line `codegraph` query hints, plus classic layered on-demand `references/` including `modules/<mod>.md`, `business-methods.md` and group pages, `patterns/*.md`, `modules.md`, `project-overview.md`, `project-spec.md`, `project-docs.md`, `idl-contracts.md`, `bindings-summary.md`, and `code-navigation.md`, safely cleaning up legacy flattened files on upgrade; workspace roots inline a child-project routing table in `SKILL.md` and optionally maintain managed relative symlinks when `workspace.expose_child_skills: true`):

- `--dry-run`: Read-only preview of changed files and output readiness without writing storage or output files.
- `--focus, -f`: Restrict sync to specified relative paths (repeatable).
- `--local-only` / `--semantic`: Override configured `semantic.mode` for this run (zero-LLM local sync vs signature-level semantic refinement).
- `--project-parallelism`: Override child-project concurrency in workspace mode (takes precedence over `SKILLS_SEED_WORKSPACE_PARALLELISM` and `workspace.parallelism`).
- `--resume` / `--restart`: Explicitly resume an unfinished checkpoint or discard checkpoints and rescan from scratch.
- `--context` / `--context-path`: Attach one-off context for this sync run.

### `skills-seed codegraph`

Deterministic read-only local code graph queries without invoking any external AI:

- `query <search-text>`: Search symbol names, signatures, and definition locations by keyword.
- `node <symbol-id>`: Inspect signature, source range, and export metadata of a symbol node.
- `callers <symbol-id>`: List upstream callers of a target symbol.
- `callees <symbol-id>`: List downstream callees invoked by a target symbol.
- `impact <symbol-id>`: Compute transitive impact radius of modifying a target symbol.
- `trace <from-id> <to-id>`: Trace static call chains between two symbols.
- `--project <id>`: Select a child project ID or relative path in workspace mode (rejected in single-project mode; omitting it in workspace mode prints available children).

**Automatic Read-Only Main-Index Fallback in Isolated Git Worktrees**:

- When `<targetRoot>/.codegraph/codegraph.db` does not exist inside an isolated Git linked worktree (supporting normal `git worktree`, direct submodule `git worktree add`, and submodules checked out inside a superproject worktree), `skills-seed codegraph` resolves and verifies the main worktree via `git worktree list --porcelain` / `git rev-parse --git-common-dir` / `core.worktree` / `--show-superproject-working-tree` and queries the main repository's `.codegraph/codegraph.db` **strictly read-only** (even when `.skills-seed/` is gitignored and absent in the worktree).
- **Security & read-only isolation**: Validates that the resolved main worktree is legitimate, distinct from the current directory, free of symlink escapes, and that `.codegraph` is a regular directory and `codegraph.db` (plus any `-wal`/`-shm`/`-journal` sidecars) are regular files. Neither Go nor `bridge.cjs` creates directories/lock files/`.gitignore`, runs `sync`/`compact`/schema upgrades, or deletes main DB files (locks, corruption, or outdated schemas fail read-only without touching main repo files). If the main worktree also lacks an index, an explicit error is returned instead of creating a DB inside the worktree.
- **Output contract**: `stdout` always remains pure JSON with zero contamination; `stderr` emits a localized fallback notice naming the main index path, plus a concise staleness warning and local refresh command (`skills-seed sync`) if HEAD diverged or uncommitted changes exist.

```bash
# Query directly in a repository or an isolated Git worktree
skills-seed codegraph query "HandleLogin"

# Query a workspace child (including workspace worktrees and submodule worktrees)
skills-seed codegraph --project api callers "ValidateCredentials"
```

### `skills-seed rule`

Add, update, inspect, or remove user-maintained authoritative rules; supports `--file` for reading content from disk, `skills-seed rule show [rule-id]` to list or read rules, and `skills-seed rule remove <rule-id>` to delete a rule.

### `skills-seed workflow`

Add, update, inspect, or remove user-maintained task workflows; supports `--file`, `skills-seed workflow show [workflow-id]`, and `skills-seed workflow remove <workflow-id>`.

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

Show detailed help for any command or subcommand, e.g. `skills-seed help sync` or `skills-seed help codegraph`.
