# Skills Seed Command Reference

[简体中文](COMMANDS.md) | [English](COMMANDS.EN.md)

This is the complete command reference. Every command supports `--help`. Commands that read `.skills-seed/config.yaml` require `skills-seed init` first.

## Command Overview

| Stage | Command | Purpose | Common Entry |
|---|---|---|---|
| Basics | [`skills-seed`](#skills-seed) | View global help, version, and template hashes | `skills-seed --help` |
| Initialization | [`skills-seed init`](#skills-seed-init) | Initialize a single project or workspace root | `skills-seed init --mode project` |
| Workspace | [`skills-seed workspace`](#skills-seed-workspace) | Add or manage workspace child projects | `skills-seed workspace add .` |
| Reset | [`skills-seed reset`](#skills-seed-reset) | Reinitialize or reset project knowledge by scope | `skills-seed reset all` |
| Learning | [`skills-seed learn`](#skills-seed-learn) | Learn patterns from current code | `skills-seed learn current` |
| Generation | [`skills-seed generate`](#skills-seed-generate) | Generate skills from verified knowledge and user resources | `skills-seed generate skills` |
| Preview | [`skills-seed preview`](#skills-seed-preview) | Preview files selected for full or incremental analysis | `skills-seed preview files` |
| Pattern Management | [`skills-seed patterns`](#skills-seed-patterns) | Add, delete, compact, and inspect patterns | `skills-seed patterns show` |
| Workflow | [`skills-seed workflow`](#skills-seed-workflow) | Add or update user task workflows | `skills-seed workflow --name <name> --content "<Markdown>"` |
| Rule | [`skills-seed rule`](#skills-seed-rule) | Add or update authoritative user rules | `skills-seed rule --name <name> --content "<Markdown>"` |
| Project Profile | [`skills-seed profile`](#skills-seed-profile) | Show the project profile | `skills-seed profile show` |
| One-Step Sync | [`skills-seed sync`](#skills-seed-sync) | Learn current code and generate skills | `skills-seed sync` |
| CLI Update | [`skills-seed update`](#skills-seed-update) | Update the installed CLI from official release assets | `skills-seed update` |
| Change History | [`skills-seed log`](#skills-seed-log) | Show learned change history | `skills-seed log` |
| Git Hook | [`skills-seed hook`](#skills-seed-hook) | Install, remove, or manually run the pre-commit hook | `skills-seed hook install` |
| Help | [`skills-seed help`](#skills-seed-help) | Show help for any command path | `skills-seed help learn current` |

## Common Workflows

| Scenario | Recommended Commands | Notes |
|---|---|---|
| Initialize one project | `skills-seed init --mode project` → `skills-seed sync` | Create config, learn current code, and generate skills |
| Initialize a workspace | `skills-seed init --workspace` → `skills-seed workspace add .` → `skills-seed sync` | The root coordinates child learning, then generates child and root skills |
| Daily incremental update | `skills-seed sync` | Learns current changes and generates skills only when learning changed output |
| Update installed CLI | `skills-seed update` | Downloads and verifies an official binary; does not need Go or project state |
| Add one missed rule | `skills-seed patterns add --content "<content>"` → `skills-seed generate skills` | Adds a natural-language pattern, then regenerates |
| Inspect task workflows | `skills-seed workflow show --format json` | Returns lightweight summaries; read details with `workflow show <id> --format json` as needed |
| Update task workflow | `skills-seed workflow --name <name> --content "<Markdown>"` → `skills-seed generate skills` | Same-name content is merged and optimized by default; use `--overwrite` only for complete replacement |
| Update a long-lived rule | `skills-seed rule --name <name> --content "<Markdown>"` → `skills-seed generate skills` | Existing authority is preserved and optimized with same-name additions by default; use `--overwrite` only to replace content and scope completely |
| Pre-commit updates | `skills-seed hook install` | Install the pre-commit hook and choose sync, learn only, or skip before commit |
| Inspect learned changes | `skills-seed log` | Show recent learned and generated changes in a git-log-like format |
| Inspect learned output | `skills-seed patterns show` → `skills-seed profile show` | Verify learned patterns and the current project profile |

<!-- COMMAND_TREE_START -->
## Generated Command Index

> This section is generated from the Cobra command tree to keep commands, subcommands, and flag defaults aligned with the CLI implementation. Detailed usage notes remain in the command sections below.

| Command | Summary | Subcommands | Flags |
|---|---|---|---|
| `skills-seed` | Growing project skills for AI agents | `clear`, `cli-skills`, `codegraph`, `generate`, `hook`, `init`, `learn`, `log`, `patterns`, `preview`, `profile`, `reset [all\|patterns\|rules\|workflows]...`, `rule`, `sync`, `update`, `workflow`, `workspace` | `--help, -h` = `false`<br>`--version, -v` = `false` |
| `skills-seed clear` | Clear rebuildable runtime data | `runtime` | `--help, -h` = `false` |
| `skills-seed clear runtime` | Clear the runtime directory | - | `--dry-run` = `false`<br>`--force` = `false`<br>`--help, -h` = `false` |
| `skills-seed cli-skills` | Manage global skills-seed CLI Skills | `install`, `uninstall` | `--help, -h` = `false` |
| `skills-seed cli-skills install` | Install/update global CLI Skills | - | `--help, -h` = `false`<br>`--target, -t` = `auto` |
| `skills-seed cli-skills uninstall` | Uninstall global CLI Skills | - | `--help, -h` = `false`<br>`--target, -t` = `auto` |
| `skills-seed codegraph` | Query local code structure and existing capabilities (no AI calls) | `callees <symbol-id>`, `callers <symbol-id>`, `impact <symbol-id>`, `node <symbol-id>`, `query <search-text>`, `trace <from-id> <to-id>` | `--help, -h` = `false` |
| `skills-seed codegraph callees <symbol-id>` | Query local code structure and existing capabilities (no AI calls) | - | `--help, -h` = `false` |
| `skills-seed codegraph callers <symbol-id>` | Query local code structure and existing capabilities (no AI calls) | - | `--help, -h` = `false` |
| `skills-seed codegraph impact <symbol-id>` | Query local code structure and existing capabilities (no AI calls) | - | `--help, -h` = `false` |
| `skills-seed codegraph node <symbol-id>` | Query local code structure and existing capabilities (no AI calls) | - | `--help, -h` = `false` |
| `skills-seed codegraph query <search-text>` | Query local code structure and existing capabilities (no AI calls) | - | `--help, -h` = `false` |
| `skills-seed codegraph trace <from-id> <to-id>` | Query local code structure and existing capabilities (no AI calls) | - | `--help, -h` = `false` |
| `skills-seed generate` | Generate AI Agent outputs | `skills` | `--help, -h` = `false` |
| `skills-seed generate skills` | Generate AI Agent skills | - | `--help, -h` = `false`<br>`--output, -o` = `` |
| `skills-seed hook` | Manage Git hooks | `install`, `run`, `uninstall` | `--help, -h` = `false` |
| `skills-seed hook install` | Install Git pre-commit hook | - | `--help, -h` = `false` |
| `skills-seed hook run` | Run the pre-commit hook manually | - | `--help, -h` = `false` |
| `skills-seed hook uninstall` | Uninstall Git pre-commit hook | - | `--help, -h` = `false` |
| `skills-seed init` | Initialize skills-seed project | - | `--agent-model` = ``<br>`--agent` = ``<br>`--help, -h` = `false`<br>`--locale, -l` = ``<br>`--mode` = `project`<br>`--no-interactive` = `false`<br>`--skills-locale` = ``<br>`--skills-name` = ``<br>`--skills` = ``<br>`--workspace` = `false` |
| `skills-seed learn` | Learn from current code | `current` | `--help, -h` = `false` |
| `skills-seed learn current` | Learn from current codebase | - | `--context-path` = `[]`<br>`--context` = ``<br>`--focus, -f` = `[]`<br>`--force` = `false`<br>`--help, -h` = `false`<br>`--language, -l` = ``<br>`--local-only` = `false`<br>`--semantic` = `false` |
| `skills-seed log` | Show learned change history | - | `--help, -h` = `false` |
| `skills-seed patterns` | Manage learned patterns | `add (--content <description> \| --content-path <path>)`, `compact`, `delete <pattern-id>`, `show [pattern-id]`, `stats`, `update <pattern-id> (--content <description> \| --content-path <path>)` | `--help, -h` = `false` |
| `skills-seed patterns add (--content <description> \| --content-path <path>)` | Add a user-defined pattern using natural language | - | `--category, -c` = ``<br>`--content-path` = `[]`<br>`--content` = ``<br>`--help, -h` = `false` |
| `skills-seed patterns compact` | Compact similar patterns | - | `--category, -c` = ``<br>`--dry-run` = `false`<br>`--help, -h` = `false` |
| `skills-seed patterns delete <pattern-id>` | Delete a pattern | - | `--help, -h` = `false` |
| `skills-seed patterns show [pattern-id]` | Show learned pattern overview or full details | - | `--format` = `table`<br>`--help, -h` = `false`<br>`--sort` = `updated` |
| `skills-seed patterns stats` | Show learned pattern quality metrics | - | `--help, -h` = `false` |
| `skills-seed patterns update <pattern-id> (--content <description> \| --content-path <path>)` | Update a pattern | - | `--category, -c` = ``<br>`--content-path` = `[]`<br>`--content` = ``<br>`--help, -h` = `false` |
| `skills-seed preview` | Preview analysis inputs | `files` | `--help, -h` = `false` |
| `skills-seed preview files` | Preview files selected for analysis | - | `--focus, -f` = `[]`<br>`--help, -h` = `false`<br>`--mode` = `full` |
| `skills-seed profile` | Show the project profile | `show` | `--help, -h` = `false` |
| `skills-seed profile show` | Show the current project profile summary | - | `--help, -h` = `false` |
| `skills-seed reset [all\|patterns\|rules\|workflows]...` | Back up and reset skills-seed initialization state | - | `--help, -h` = `false`<br>`--locale, -l` = ``<br>`--mode` = `project`<br>`--skills-locale` = ``<br>`--workspace` = `false` |
| `skills-seed rule` | Manage authoritative user rules | `show [rule-id]` | `--child` = ``<br>`--content` = ``<br>`--help, -h` = `false`<br>`--name` = ``<br>`--overwrite` = `false`<br>`--path` = `[]`<br>`--project` = `[]` |
| `skills-seed rule show [rule-id]` | Show existing rule scopes or full text | - | `--child` = ``<br>`--format` = `table`<br>`--help, -h` = `false` |
| `skills-seed sync` | Sync skills | - | `--context-path` = `[]`<br>`--context` = ``<br>`--help, -h` = `false`<br>`--local-only` = `false`<br>`--no-interactive` = `false`<br>`--restart` = `false`<br>`--resume` = `false`<br>`--semantic` = `false` |
| `skills-seed update` | Update Skills Seed from official release assets | - | `--help, -h` = `false`<br>`--version` = `latest` |
| `skills-seed workflow` | Manage user workflows | `show [workflow-id]` | `--child` = ``<br>`--content` = ``<br>`--help, -h` = `false`<br>`--name` = ``<br>`--overwrite` = `false` |
| `skills-seed workflow show [workflow-id]` | Show existing workflow summaries or full details | - | `--child` = ``<br>`--format` = `table`<br>`--help, -h` = `false` |
| `skills-seed workspace` | Manage workspace sub-projects | `add .\|project-id-or-path...` | `--help, -h` = `false` |
| `skills-seed workspace add .\|project-id-or-path...` | Add sub-projects to workspace | - | `--help, -h` = `false` |
<!-- COMMAND_TREE_END -->

## Usage Conventions

### `skills-seed`

#### Command Overview

`skills-seed` is the root command. Use it to view global help, print version details, and enter each functional command.

#### Global Flags

| Flag | Default | Description |
|---|---:|---|
| `--help`, `-h` | `false` | Show help for the current command |
| `--version`, `-v` | `false` | Print version and embedded template hashes |

#### Common Examples

```bash
skills-seed --help
skills-seed --version
skills-seed <command> --help
```

#### Version Output

```text
skills-seed version <version>
prompt-templates-sha256: <hash>
skills-templates-sha256: <hash>
```

#### Notes

1. Use `skills-seed <command> --help` to view detailed flags for any command.
2. `--version` prints the current binary version. Runtime documentation links point to the matching tag instead of `main`.

### `skills-seed cli-skills`

#### Command Overview

Manage the global `skills-seed-cli` operation Skill so Claude/Codex-style agents know how to use `skills-seed`. This does not manage project-generated business Skills.

#### Command Forms

| Command Form | Description | Common Example |
|---|---|---|
| `skills-seed cli-skills install` | Install or update the global CLI operation Skill | `skills-seed cli-skills install` |
| `skills-seed cli-skills uninstall` | Uninstall the generated global CLI operation Skill | `skills-seed cli-skills uninstall --target codex` |

#### Flags

| Flag | Default | Description |
|---|---:|---|
| `--target`, `-t` | `auto` | Target: `auto`, `claude`, `codex`, or `all`. `auto` handles only agent global directories detected as available on the current machine. |
| `--help`, `-h` | `false` | Show help |

#### Notes

1. Interactive `init` asks about global CLI Skill installation only when the detected environment is missing it or has stale version/fingerprint metadata.
2. Use `cli-skills install|uninstall --target ...` when you need to choose Claude, Codex, or both explicitly.
3. Install fully rebuilds the selected `skills-seed-cli` directory; uninstall removes that fixed target directory. `generated-by` is informational source metadata only.

## Top-Level Commands

### `skills-seed init`

#### Command Overview

Initialize `.skills-seed/`, default config, database, project context, and skills templates in a Git repository. Supports both single-project and workspace modes.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed init` | Initialize the current repository | `skills-seed init --mode project --agent codex --skills codex --locale en-US` | Must run from a Git repository root; existing `.skills-seed` is not overwritten |

#### `init` Flags

| Flag | Default | Description |
|---|---:|---|
| `--mode` | `project` | Initialization mode: `project` for a single project, `workspace` for a multi-project root |
| `--agent` | empty | Execution Agent engine to write during initialization, for example `claude` or `codex`; empty uses the built-in default |
| `--agent-model` | empty | Model name passed to the Agent CLI for skills-seed calls; empty inherits the local Agent CLI default |
| `--skills` | empty | Skills output type to write during initialization, for example `claude` or `codex`; empty uses the built-in default |
| `--skills-name` | empty | Generated Skill name, used unchanged for the entry name and output directory; empty derives it from the project name |
| `--workspace` | `false` | Shortcut for `--mode workspace` |
| `--locale`, `-l` | empty | Tool output, config-template, and seed-context template language: `zh-CN` or `en-US`; empty uses the built-in default `zh-CN` |
| `--skills-locale` | empty | Language for AI output, persisted learned content, and generated Skills: `zh-CN` or `en-US`; empty uses the built-in default `en-US` |
| `--help`, `-h` | `false` | Show `init` help |

#### Common Examples

```bash
skills-seed init --mode project --locale en-US
skills-seed init --mode project --agent claude --skills codex --locale en-US
skills-seed init --mode project --agent codex --agent-model gpt-5-mini --skills codex --locale en-US
skills-seed init --mode workspace --locale en-US
skills-seed init --workspace
skills-seed init --workspace --agent codex --skills codex
```

#### Notes

1. `--agent` sets `agent.engine` and ensures the engine exists in `agent.commands`.
2. `--skills` sets `skills.target` and ensures `skills.paths` contains the target's default output directory.
3. `--workspace` initializes the root and the child repositories detected at that time.
4. Newly initialized child repositories inherit root `agent.engine`, `agent.commands`, `agent.model`, and `skills.target`; their Skill names and directories derive from each child, without inheriting root `skills.name`.
5. Already initialized children are skipped. If a child agent differs from the root, it is reported and preserved.
6. A successful init prints the relative `.skills-seed` location and the README URL for the current version tag.
7. Workspace child discovery only treats first-level independent Git repositories as children; marker files classify type and language only.

### `skills-seed workspace`

#### Command Overview

Manage sub-projects in workspace mode.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed workspace add .` | Detect and add all child repositories | `skills-seed workspace add .` | Only works from a workspace-mode root repository |
| `skills-seed workspace add <child...>` | Add only selected child repositories | `skills-seed workspace add backend frontend` | Arguments may be detected child ids or paths |

#### `workspace` Flags

| Flag | Default | Description |
|---|---:|---|
| `--help`, `-h` | `false` | Show `workspace` help |

#### Notes

1. `workspace add` uses the same discovery rule as `init --workspace`: only first-level directories with their own `.git` are treated as child repositories.
2. Files such as `go.mod`, `package.json`, install scripts, Helm charts, and Terraform files only classify child `type` and `language`.
3. Workspace config no longer exposes `shared`, `contracts`, or `infra`; cross-project impact is analyzed and persisted into workspace profile/spec during `learn current`, and generation only consumes learned artifacts.
4. If a child has no `.skills-seed`, it is initialized in project mode.
5. If a child already has `.skills-seed/config.yaml`, it is skipped and preserved.
6. If a child has a `.skills-seed` directory but no `config.yaml`, the command fails instead of overwriting partial state.

### `skills-seed reset`

#### Command Overview

`reset` has two explicit uses: without a scope, it backs up the whole `.skills-seed` directory and reinitializes it; with scope positionals, it resets only selected active knowledge.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed reset` | Back up and reinitialize the current repository | `skills-seed reset --mode workspace` | Moves the complete `.skills-seed` state to a backup, then recreates config |
| `skills-seed reset all` | Reset all resettable knowledge | `skills-seed reset all` | Keeps config, Context, and generated output; run `sync` afterward |
| `skills-seed reset patterns rules workflows` | Reset only selected knowledge | `skills-seed reset patterns rules` | Multiple scopes can be combined |

#### Flags

| Flag | Default | Description |
|---|---:|---|
| `--mode` | `project` | Mode after reset: `project` or `workspace` |
| `--workspace` | `false` | Shortcut for `--mode workspace` |
| `--locale`, `-l` | empty | Tool output and config template language after reset: `zh-CN` or `en-US`; empty uses the built-in default `zh-CN` |
| `--skills-locale` | empty | Language for AI output, persisted learned content, and generated Skills after reset: `zh-CN` or `en-US`; empty uses the built-in default `en-US` |
| `--help`, `-h` | `false` | Show `reset` help |

#### Common Examples

```bash
skills-seed reset --mode project
skills-seed reset --mode workspace
skills-seed reset --workspace
skills-seed reset all
skills-seed reset patterns rules workflows
```

#### Notes

1. Selective reset moves removed resources into `.skills-seed.backup/<timestamp>/knowledge/`; config, `.skills-seed/context/`, and generated Skills remain unchanged.
2. After a selective reset, run `skills-seed sync` to relearn and replace stale generated output.
3. `all`, `patterns`, `rules`, and `workflows` are composable except that `all` must stand alone; a scope cannot be combined with `--mode`, `--workspace`, `--locale`, or `--skills-locale`.
4. `profile.mode` is locked after learning or skill generation starts and should not be changed directly in config. Use a full reset without a scope to switch modes.

### `skills-seed learn`

#### Command Overview

Learn coding patterns, capability entries, and best practices from the current codebase, then store them in the `.skills-seed` database.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed learn current` | Incrementally learn from the current codebase | `skills-seed learn current --focus internal/service` | Compares file md5 values and learns only added, modified, or deleted files; add `--force` after prompt or template upgrades to relearn the current scan scope |

#### `learn` Flags

| Flag | Default | Description |
|---|---:|---|
| `--help`, `-h` | `false` | Show `learn` help |

#### `learn current` Flags

| Flag | Default | Description |
|---|---:|---|
| `--language`, `-l` | config or auto-detect | Primary project language |
| `--focus`, `-f` | empty | Learn only a directory or file; may be repeated, and paths must stay under the project root |
| `--context` | empty | One-time guidance for this learn run, passed to the AI agent and not written to `.skills-seed/context/` |
| `--context-path` | empty | Read one-time guidance for this learn run from files or directories; may be repeated and is not written to `.skills-seed/context/` |
| `--help`, `-h` | `false` | Show `learn current` help |

#### Common Examples

```bash
skills-seed learn current
skills-seed learn current --focus internal/service
skills-seed learn current -f internal/agent -f internal/service
skills-seed learn current --context "Focus on compatibility boundaries"
skills-seed learn current --context-path .skills-seed/context.md
```

#### Notes

1. Local scanning covers every selected file. Changed files without an automatic supplement are recorded as `selection_skipped`; candidate files are marked semantically confirmed only after AI analysis, review, and admission. Unchanged inputs skip repeat analysis. Generic structure and implementation details are not retained as durable knowledge.
2. Generated skill directories are excluded by default, including configured `skills.paths`, `.claude/skills/**`, and `.agents/skills/**`.
3. The workspace root coordinates learning and does not store child patterns in root storage.
4. Local analysis continues through normal candidates; workspace children share Agent concurrency, while each Agent call retains its own timeout and retry protection.
5. Each semantic supplement can contain any number of related questions; it splits only when evidence exceeds the byte budget or the relationships are unrelated.
6. Workspace relationship artifacts are derived from explicit project configuration and saved local knowledge, so they do not require a separate AI profile call.
7. Generated Skills keep concise business knowledge and a CodeGraph navigation entry point; the complete symbol graph remains local.
8. Persistent project context belongs in `.skills-seed/context/`; `--context` and `--context-path` affect only the current command.
9. `learn current` detects added, modified, and deleted files through persistent fingerprints. It commits fingerprints for the current scope after analysis without storing full source snapshots; semantic review uses current source evidence and stored knowledge.
10. Local CodeGraph supplies files, symbols, call relationships, and impact scope. Automatic semantic candidates come from changed accepted business evidence and cross-file behavior entries. Complete relevant symbols and call paths are batched by evidence capacity without a fixed question count; `--semantic --focus` can revisit files already scanned.
11. When an agent hits retryable errors such as 429 / 529 / overloaded, Skills Seed retries according to `agent.retry`; the active progress line shows the agent error, failed call duration, and backoff wait, the terminal also prints a stable notice with the wait duration and API reason, then switches to `attempt N` when the next call starts.

### `skills-seed generate`

#### Command Overview

Generate AI Agent related outputs. Currently supports the `skills` subcommand.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed generate skills` | Generate skills from reviewed patterns, authority rules, and the project map | `skills-seed generate skills --output .agents/skills/my-project` | Defaults to `skills.paths` for the current `skills.target` |

#### `generate` Flags

| Flag | Default | Description |
|---|---:|---|
| `--help`, `-h` | `false` | Show `generate` help |

#### `generate skills` Flags

| Flag | Default | Description |
|---|---:|---|
| `--output`, `-o` | current `skills.target`'s `skills.paths` | Temporarily override the skills output directory |
| `--help`, `-h` | `false` | Show `generate skills` help |

#### Common Examples

```bash
skills-seed generate skills
skills-seed generate skills --output .agents/skills/my-project
```

One-shot guidance is only accepted during learning, for example `skills-seed learn current --context-path .skills-seed/run-context.md`. `generate skills` consumes the learned project map and reviewed patterns, extracted authoritative rules, user Rules/Workflows, and long-lived background under `.skills-seed/context/`. The generated project spec is a deterministic projection, not a persisted input fact store.

#### Project Context Notes

Files under `.skills-seed/context/` are merged with built-in prompts; they do not replace built-in prompts. Common persistent guidance locations:

- `.skills-seed/context/background.md`: business background, external systems, and production facts not visible in code.
- `.skills-seed/context/terminology.md`: terms, aliases, state names, and mappings from business language to code terms.
- `.skills-seed/context/workspace.md`: workspace-level context, generated only in workspace mode.

The merge order is built-in prompt, `context/background.md`, `context/terminology.md`, `context/workspace.md`, then a built-in final output contract. Maintain authoritative long-lived rules with `skills-seed rule` under `.skills-seed/rules/`; generation projects them into the Skill.

#### Generated Content

```text
SKILL.md
agents/
references/
  project-overview.md
  project-spec.md
  modules.md
  business-methods.md
  business-methods/*.md
  patterns/*.md
  patterns/business/*.md
  patterns/business/items/*.md
rules/*.md
workflows/*.md
scripts/workflows/
```

Before loading the body, an Agent uses only the `name` and `description` fields in `SKILL.md` frontmatter to decide whether the Skill applies. Generation keeps the project name in `description` and covers general project tasks such as requirements, debugging, business flows, API and data contracts, configuration, module boundaries, Rules/Workflows, generated artifacts, and verification. The body only routes a matched task to the smallest necessary references. `SKILL.md` also includes summary-stage key insights when the Agent returns them, giving the entry skill additional project-specific judgment context.

#### Notes

1. Workspace mode regenerates each child skill using that child's own config first, then regenerates the workspace root skill.
2. The configured output directory is exclusively managed by skills-seed and fully rebuilt on every generation; store durable custom guidance in `.skills-seed/context/`, patterns, or workflows.
3. Generation ranking is based primarily on pattern quality score and confidence. Hit statistics no longer affect generation order.
4. `generate skills` does not check a generation-input fingerprint. When run explicitly, it deletes the old skills-seed generated output directory and fully rebuilds from the current profile, patterns, and workflows.

### `skills-seed preview`

#### Command Overview

Preview files that would enter full or incremental analysis under the current configuration without calling an AI agent. Use it to debug `exclude.paths`, `exclude.gitignore`, focus paths, and file-filtering behavior.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed preview files` | Preview files that would be analyzed | `skills-seed preview files --mode incremental --focus internal/service` | Writes the result to the runtime directory and prints only the report directory and file name; does not learn patterns |

#### `preview` Flags

| Flag | Default | Description |
|---|---:|---|
| `--help`, `-h` | `false` | Show `preview` help |

#### `preview files` Flags

| Flag | Default | Description |
|---|---:|---|
| `--mode` | `full` | Preview mode: `full`/`first` for full selection, `incremental`/`current` for fingerprint changes |
| `--focus`, `-f` | empty | Preview only files under these paths; may be repeated |
| `--help`, `-h` | `false` | Show `preview files` help |

#### Common Examples

```bash
skills-seed preview files
skills-seed preview files --mode full
skills-seed preview files --mode incremental
skills-seed preview files --mode incremental --focus internal/service
```

#### Notes

1. `preview files` shares the file-filtering policy used by `learn current`, so it shows which files would enter learning analysis.
2. `--mode incremental` shows added, modified, and deleted candidates from saved file fingerprints. On the first run, the result is close to the full learning scope.
3. The preview result is written to `.skills-seed/runtime/preview/files/`, and the terminal prints only the report directory and file name. You can delete the report after inspection.

### `skills-seed patterns`

#### Command Overview

Manage learned patterns. Supports adding user-defined patterns, compacting semantically similar patterns, and inspecting DB fields and pattern quality metrics.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed patterns add --content <content>` | Define a pattern in natural language; AI generates a structured pattern | `skills-seed patterns add --content "Keep external contract fields backward-compatible" --category api` | Calls the AI agent |
| `skills-seed patterns update <pattern-id> --content <content>` | Update one pattern while preserving its original ID and ownership | `skills-seed patterns update resp-extra-update-logging --content "Require audit logging"` | Calls the AI agent |
| `skills-seed patterns delete <pattern-id>` | Delete a pattern by ID | `skills-seed patterns delete plugin-source-editing-rule` | Workspace root also deletes the linked child project pattern |
| `skills-seed patterns compact` | Compact similar patterns with local rules | `skills-seed patterns compact --category api --dry-run` | Use `--dry-run` to preview without writing to the database |
| `skills-seed patterns stats` | Show pattern quality metrics | `skills-seed patterns stats` | Does not call the AI agent or modify the database |
| `skills-seed patterns show [pattern-id]` | Show the overview without arguments, or full details for one ID | `skills-seed patterns show business-create-order --format json` | Does not call the AI agent or modify the database |

#### `patterns` Flags

| Flag | Default | Description |
|---|---:|---|
| `--help`, `-h` | `false` | Show `patterns` help |

#### `patterns add` Flags

| Flag | Default | Description |
|---|---:|---|
| `--category`, `-c` | empty | Specify a category, such as `business`, `api`, or `testing`; leave empty for AI auto-detection |
| `--content` | empty | User-provided natural-language pattern content; required |
| `--content-path` | empty | Read natural-language pattern content or one-shot reference material from files or directories; may be repeated |
| `--help`, `-h` | `false` | Show `patterns add` help |

When run from a workspace root, `patterns add` writes the root pattern first. If the description mentions a child project id or path, it also writes the child project's pattern database. Skills are regenerated by `sync` or an explicit `generate skills` run.

#### `patterns update` Flags

| Flag | Default | Description |
|---|---:|---|
| `--category`, `-c` | empty | Specify the revised category; empty keeps the existing category |
| `--content` | empty | User-provided natural-language update content; required |
| `--content-path` | empty | Read natural-language update content or one-shot reference material from files or directories; may be repeated |
| `--help`, `-h` | `false` | Show `patterns update` help |

#### `patterns delete` Flags

| Flag | Default | Description |
|---|---:|---|
| `--help`, `-h` | `false` | Show `patterns delete` help |

#### `patterns compact` Flags

| Flag | Default | Description |
|---|---:|---|
| `--category`, `-c` | empty | Compact only one category, such as `business`, `api`, or `testing`; empty means all |
| `--dry-run` | `false` | Preview compact results without writing to the database |
| `--help`, `-h` | `false` | Show `patterns compact` help |

#### `patterns stats` Flags

| Flag | Default | Description |
|---|---:|---|
| `--help`, `-h` | `false` | Show `patterns stats` help |

#### `patterns show` Flags

| Flag | Default | Description |
|---|---:|---|
| `--format` | `table` | Output format: `table` or `json` |
| `--help`, `-h` | `false` | Show `patterns show` help |
| `--sort` | `updated` | Overview sort: `updated`, `score`, or `category` |

#### Common Examples

```bash
skills-seed patterns add --content "Keep external contract fields backward-compatible"
skills-seed patterns add --content "Errors must wrap context" --category error
skills-seed patterns add --content-path docs/pattern-notes.md --category database
skills-seed patterns update resp-extra-update-logging --content "Require audit logging for response extra field updates"
skills-seed patterns update resp-extra-update-logging --content-path docs/pattern-update.md
skills-seed patterns delete plugin-source-editing-rule
skills-seed patterns compact
skills-seed patterns compact --category api
skills-seed patterns compact --category business --dry-run
skills-seed patterns stats
skills-seed patterns show
skills-seed patterns show --sort score
skills-seed patterns show business-create-order
skills-seed patterns show business-create-order --format json
```

#### Notes

1. `patterns compact` uses local deterministic merging and does not call the Agent.
2. Use `--dry-run` first when you want to inspect the normalization result.
3. `patterns stats` shows quality metrics such as specificity, confidence, and effective score so you can judge which patterns are ready for generated Skills.
4. `patterns show` without arguments prints the pattern overview list, sorted by latest update by default. Use `--sort score` for high-value rules and `--sort category` for category grouping. The location column prefers capability/helper-entry `code_location`; when a pattern has no capability entry, it falls back to the first pattern-level `evidence_locations` entry. Passing a `pattern-id` prints the full detail view for one pattern, including good/bad examples, quality metrics, workspace ownership, evidence locations, capability-entry fields, code-location history, and language-agnostic symbol snapshots.
5. `patterns stats` and `patterns show` do not call AI and do not modify data, but they still need to open `.skills-seed/store/project.db`. If another `skills-seed` command is holding the database, the CLI asks you to wait for that command to finish or check for a stale process.

### `skills-seed profile`

#### Command Overview

Show the compatibility profile file that stores the project map. It lives at `.skills-seed/store/documents/project-profile.json` and generates `references/project-overview.md`. Project profiles are produced deterministically from saved knowledge and workspace relationships; `profile show` only reads the saved profile.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed profile show` | Print the current project profile summary | `skills-seed profile show` | Does not call the AI agent or modify the database |

#### `profile` Flags

| Flag | Default | Description |
|---|---:|---|
| `--help`, `-h` | `false` | Show `profile` help |

#### Common Examples

```bash
skills-seed profile show
```

#### Notes

1. `profile show` is useful for quickly checking the current profile.
2. Project profiles are generated from saved local knowledge and workspace relationships without an extra AI call.
3. Business-semantic supplements retain source evidence and review decisions; build scripts, CI, and automation declarations may provide context but cannot independently grant command-execution permission to an Agent.

### `skills-seed rule`

Rules are authoritative user-maintained constraints. The current Agent uses target-project context to organize `--content` without changing its authority or scope, stores it at `.skills-seed/rules/<id>/RULE.md`, and `generate skills` projects it to `rules/<id>.md`. Without scope flags, a rule belongs only to the current project or workspace root. Use `--child`, `--project`, or `--path` for other explicit scopes. The Agent does not infer ownership or paths from rule prose.

```bash
skills-seed rule --name foundation-code --content "Do not modify foundation code without explicit authorization." --path "internal/platform/**"
skills-seed rule --name shared-contract --content "Confirm consumers before changing the shared contract." --project backend,frontend
skills-seed rule show foundation-code --format json
```

A rule with the same name sends both the existing text and the new content to the Agent for merging, deduplication, and optimization. Existing scope is preserved, while explicitly supplied `--project` and `--path` values are added uniquely. Use `--overwrite` to replace both the full text and explicit scope.

### `skills-seed workflow`

#### Command Overview

Manage reusable task workflows. The root command uses the current Agent and target-project context to organize `--content`, then saves the complete Markdown body. The `show` subcommand only reads existing workflows and does not modify files.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed workflow --name <name> --content <Markdown>` | Create a workflow or merge new content into a named workflow | `skills-seed workflow --name release --content "Add a post-release smoke test"` | The Agent preserves valid existing steps while organizing the addition and must not invent steps; both name and content are required |
| `skills-seed workflow show` | List lightweight summaries in the current scope | `skills-seed workflow show --format json` | The list omits full content |
| `skills-seed workflow show <id>` | Show the complete workflow | `skills-seed workflow show release --format json` | Returns full details for the specified workflow |
| `skills-seed workflow show --child <id>` | Inspect workflows in a workspace child | `skills-seed workflow show --child backend --format json` | `--child` is valid only from a workspace root |

#### Flags

| Command | Flag | Default | Description |
|---|---|---:|---|
| `workflow` | `--name` | empty | Workflow name; provide it explicitly when updating an existing workflow |
| `workflow` | `--content` | empty | Workflow text or draft; the Agent organizes it as executable Markdown |
| `workflow` | `--overwrite` | `false` | Replace a same-name workflow completely; never enable without user confirmation |
| `workflow` | `--child` | empty | Write the workflow to a workspace child |
| `workflow show` | `--format` | `table` | Output `table` or `json` |
| `workflow show` | `--child` | empty | Inspect a workspace child |

#### Notes

1. Before updating an existing workflow, use `workflow show --format json` and read matching details as needed.
2. Workflow bodies do not require fixed sections; validation and rollback sections are kept only when the task needs them.
3. Default merging preserves conflicting requirements and marks them `To confirm`; only `--overwrite` ignores the old body.
4. After a write, run `skills-seed generate skills`.

### `skills-seed sync`

#### Command Overview

One-step sync: learn current code, then generate skills. `--context` and `--context-path` are passed only as background for this learning run. Use `patterns add/update` to add or revise user-defined patterns from natural language.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed sync` | learn current → generate skills | `skills-seed sync` | Resumes unfinished sync state first; generates skills when learning changed output |
| `skills-seed sync --context <background>` | learn current with context → generate skills | `skills-seed sync --context "On-prem deployment, not SaaS"` | Provides one-shot analysis background and does not write a user pattern |

#### Flags

| Flag | Default | Description |
|---|---:|---|
| `--context` | empty | Extra background for this learning run; only affects learn current prompts |
| `--context-path` | empty | Read extra background for this learning run from files or directories; may be repeated |
| `--resume` | `false` | Resume the previous incomplete sync state |
| `--restart` | `false` | Clear this sync recovery state and start again |
| `--help`, `-h` | `false` | Show `sync` help |

#### Common Examples

```bash
skills-seed sync
skills-seed sync --context "On-prem deployment, not SaaS"
skills-seed sync --context-path docs/plan.md --context-path docs/specs
skills-seed sync --restart
skills-seed sync --resume
```

#### Notes

1. `sync` runs `learn current` first by default; it continues to `generate skills` only when this run writes new/updated patterns or changes workspace relationship artifacts.
2. `sync --context` does not add a user pattern; it only affects this learning analysis. Use `patterns add` or `patterns update` to add user-defined patterns.
3. Normalization decisions are checkpointed immediately. If local validation or storage later fails, `sync --resume` reuses the saved candidates and agenda, replays only unfinished focuses, and does not rerun candidate selection, agenda planning, or completed evidence packs.
4. If resumption only has post-analysis commit stages left, the learning summary uses the checkpointed pattern counts and original change scope instead of reporting zeros or skipping required generation.

### `skills-seed update`

Update the installed Skills Seed CLI without touching any project learning state.

```bash
skills-seed update
skills-seed update --version v0.20.7
```

The command downloads the archive for the current operating system and architecture from the official GitHub Release, verifies it with that Release's `checksums.txt`, then replaces the current executable. It does not require Go, does not run `go install`, and does not read or modify project `.skills-seed` state.

It requires GitHub Releases access and write permission for the current executable's directory. Requests inherit the `HTTPS_PROXY`, `HTTP_PROXY`, and `NO_PROXY` environment variables, and each request waits for at most two minutes. The command animates four stages: release lookup, download, verification, and installation; the download stage shows bytes downloaded, total size, and percentage when the server provides a total. On Windows, replacement completes after the current process exits; restart the CLI before the next command.

### `skills-seed hook`

#### Command Overview

Manage Git pre-commit hooks. After installation, commits open an interactive menu where the user can sync and generate skills, learn only, or skip this time.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed hook install` | Write `.git/hooks/pre-commit` | `skills-seed hook install` | Opens a selection menu before commit |
| `skills-seed hook uninstall` | Remove `.git/hooks/pre-commit` | `skills-seed hook uninstall` | Does not remove `.skills-seed` data |
| `skills-seed hook run` | Open the hook menu manually | `skills-seed hook run` | Non-interactive environments skip directly |

#### `hook` Flags

| Flag | Default | Description |
|---|---:|---|
| `--help`, `-h` | `false` | Show `hook` help |

#### Subcommand Flags

| Subcommand | Flag | Default | Description |
|---|---|---:|---|
| `hook install` | `--help`, `-h` | `false` | Show `hook install` help |
| `hook uninstall` | `--help`, `-h` | `false` | Show `hook uninstall` help |
| `hook run` | `--help`, `-h` | `false` | Show `hook run` help |

#### Common Examples

```bash
skills-seed hook install
skills-seed hook uninstall
skills-seed hook run
```

#### Notes

1. `hook run` defaults to skip, avoiding high-cost AI learning as the default commit action.
2. Non-interactive terminals skip directly, so scripts, IDEs, and Git automation are not blocked.
3. `hook uninstall` only removes the hook file; learned data is preserved.

### `skills-seed log`

#### Command Overview

Show recent changes recorded into project skills. This command reads runtime records under `.skills-seed/store/journal/`. It prints a git-log-like history and does not print diagnostic logs.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed log` | Show recent learned changes | `skills-seed log` | Prints all change records in reverse chronological order |

#### Flags

| Flag | Default | Description |
|---|---:|---|
| `--help`, `-h` | `false` | Show `log` help |

#### Common Examples

```bash
skills-seed log
```

#### Notes

1. `sync`, `learn current`, and `generate skills` write runtime records.
2. Workspace roots merge child-project runtime records before display.
3. File diagnostics are disabled by default. Set `logging.enabled: true` for troubleshooting logs under `.skills-seed/runtime/logs/`; terminal messages and run records remain available.

### `skills-seed help`

#### Command Overview

Show help for any command path. This command is provided by Cobra.

#### Command Forms

| Command Form | Description | Common Example | Notes |
|---|---|---|---|
| `skills-seed help [command]` | Show help for a command path | `skills-seed help learn current` | Equivalent to that command's `--help` |

#### Flags

| Flag | Default | Description |
|---|---:|---|
| `--help`, `-h` | `false` | Show help for the `help` command |

#### Common Examples

```bash
skills-seed help init
skills-seed help learn current
```

#### Notes

1. `skills-seed help <command>` is convenient for multi-level subcommands.
2. `skills-seed <command> --help` prints the same command help.
