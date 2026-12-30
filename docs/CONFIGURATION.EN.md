# Skills Seed Configuration Reference

[简体中文](CONFIGURATION.md) | [English](CONFIGURATION.EN.md)

The config file lives at `.skills-seed/config.yaml`. `skills-seed init` generates it from the project context. Most paths resolve relative to the project root or `.skills-seed`; each section below states the exact base.

## Local CodeGraph Scanning, Isolated Worktree Fallback, and On-Demand Semantic Refinement

By default, `skills-seed sync` performs fast zero-LLM local CodeGraph structural scanning. `codegraph.runtime: auto` prefers a version- and schema-compatible external CodeGraph platform package and falls back to bundled 1.6.7; `external` and `embedded` force one source. Source builds must run `make bundle` first. `SKILLS_SEED_CODEGRAPH_HOME` selects an official platform package and takes precedence over config. The bundled component extracts into the user cache on first use without runtime downloads.

```bash
skills-seed sync
skills-seed codegraph query "HTTP"
# Query a workspace child (auto read-only fallback to main repo inside isolated worktrees/submodule worktrees):
skills-seed codegraph --project api callers "ValidateCredentials"
# Optionally request signature-level semantic refinement for a focused scope:
skills-seed sync --semantic --focus internal/order --context "Check order cancellation state boundaries"
```

Single-project generation produces a lightweight outer `SKILL.md` (~3–5KB, combining concise project positioning, front-loaded command boundaries and user rules/workflows, 3 executable conditional read rules, a direct module retrieval table jumping straight to individual `references/modules/<mod>.md` chunks, a compact layered reference shelf, and 2-line live `codegraph` query hints) alongside classic layered on-demand `references/`: `modules/<mod>.md` (per-module business patterns), `business-methods.md` and `business-methods/*.md` (reusable capability entries and full contracts), `patterns/*.md` (categorized source patterns), `modules.md`, `project-overview.md`, `project-spec.md`, `project-docs.md`, `code-navigation.md`, plus optional `idl-contracts.md` and `bindings-summary.md`. Upgrading from legacy flattened outputs via `skills-seed sync` automatically and safely removes obsolete flattened files (`references/entries.md`, `constraints.md`, `architecture.md`, and transitional `reference.md`) via manifest and strict fingerprint verification while protecting user custom files and symlink boundaries.

The index lives in standard `.codegraph/` and is shared with other CodeGraph tools. Skills Seed adds only `navigation.json` and `skills-seed.lock`; narrower scans update incrementally without recreating the shared database. Schema versions newer than the selected runtime stop with an explicit error instead of implicit migration.

When running `skills-seed codegraph` inside an isolated Git linked worktree (supporting normal `git worktree`, direct submodule `git worktree add`, and submodules checked out inside a superproject worktree) without a local `.codegraph/codegraph.db`, the CLI validates and falls back **strictly read-only** to the main worktree's `.codegraph/codegraph.db`: neither Go nor `bridge.cjs` writes lock files, `.gitignore`, `-wal`/`-shm`, schema upgrades, compactions, or deletes main DB files. `stdout` stays pure JSON, while `stderr` prints a localized fallback notice plus a staleness warning and `skills-seed sync` refresh hint whenever HEAD diverged or uncommitted changes exist.

## Config Example

### Default Structure

```yaml
profile:
  name: "your-project"
  mode: "project"
  language: ""
  locale: "en-US"
  git_remote: ""
  root_path: ""
  initialized_at: ""

workspace:
  parallelism: 0
  expose_child_skills: false
  projects: []

codegraph:
  runtime: "auto"

semantic:
  mode: "off"
  min_exported_delta: 1

llm:
  provider: ""
  base_url: ""
  model: ""
  api_key_env: ""
  timeout: 1800
  parallelism: 0
  max_tokens: 0
  reasoning_effort: ""
  retry:
    max_retries: 5
    initial_interval: 2
    max_interval: 40

learning:
  current:
    mode: "normal"

skills:
  name: ""
  dir: ".agents/skills"
  links: []
  locale: "en-US"

logging:
  enabled: false
  level: "DEBUG"
  logs_path: "runtime/logs"
  max_log_files: 30

exclude:
  gitignore: true
  paths:
    - ".*"
    - "vendor/**"
    - "node_modules/**"
    - "dist/**"
    - "build/**"
    - "out/**"
    - "target/**"
    - "coverage/**"
    - ".cache/**"
    - "tmp/**"
    - "temp/**"
    - "*.log"
    - "*.tmp"
    - "*.bak"
    - "*.swp"
    - "*.zip"
    - "*.tar"
    - "*.tar.gz"
    - "*.tgz"
    - "*.rar"
    - "*.7z"
    - "*.png"
    - "*.jpg"
    - "*.jpeg"
    - "*.gif"
    - "*.webp"
    - "*.ico"
    - "*.pdf"
    - "*.mp4"
    - "*.mov"
```

## Config Sections

### `profile`

`profile` describes the project or workspace that owns this config file; it is not the `project` run mode.

#### Fields

| Field | Default | Description |
|---|---:|---|
| `name` | current directory name | Project name, auto-filled during init |
| `mode` | `project` | Init mode: `project` for a single repository, `workspace` for a multi-project workspace |
| `language` | auto-detected or empty | Primary project language; empty by default at a workspace root |
| `locale` | `zh-CN` | Language for CLI output, config templates, and seed-context templates (`zh-CN` or `en-US`) |
| `git_remote` | auto-filled or empty | Git remote URL (plaintext credentials stripped automatically) |
| `root_path` | current absolute path or empty | Runtime always derives the authoritative root from the `.skills-seed` directory |
| `initialized_at` | init time | Initialization timestamp |

#### Notes

1. `mode` is locked after learning or skill generation starts.
2. To switch modes, run `skills-seed reset --mode project` or `skills-seed reset --mode workspace`.

### `workspace`

Effective only in `workspace` mode; normal single-project repositories usually omit this section.

#### Fields

| Field | Default | Description |
|---|---:|---|
| `parallelism` | `0` | Concurrent child projects scanned/learned in workspace mode (decoupled from `llm.parallelism`); `0` uses default `4`, `1` runs serially; overridable via `SKILLS_SEED_WORKSPACE_PARALLELISM` or `--project-parallelism` |
| `expose_child_skills` | `false` | Maintain managed relative symlinks for child project skills under the workspace root `skills.dir` (and `skills.links`). Default `false` (root `SKILL.md` already inlines the child quick-routing table with zero symlinks and default Windows/Git compatibility). When enabled, agents that only scan the workspace root skills directory can discover child skills directly; disabling or removing a child safely cleans up managed symlinks without touching real child directories or user files |
| `projects` | `[]` | Registered child projects; `workspace init` discovers first-level Git child repositories |

#### `projects` Fields

| Field | Default | Description |
|---|---:|---|
| `id` | normalized directory name | Unique child project identifier |
| `path` | discovered relative path | Child project path relative to workspace root |
| `type` | auto-detected | Child type such as `backend`, `frontend`, `library`, `contracts`, or `infra` |
| `language` | auto-detected | Primary child project language |

#### Behavior & Safety Boundaries

1. `skills-seed init --workspace` initializes the root and detected child projects.
2. Add later child projects with `skills-seed workspace add .` or `skills-seed workspace add <child>`; unregister children with `skills-seed workspace remove <child>`.
3. Only first-level directories with their own `.git` are auto-discovered as child projects; markers like `go.mod`, `package.json`, and Helm/Terraform only classify `type` and `language`.
4. With `workspace.expose_child_skills: true`, only `filepath.Rel` relative symlinks within the workspace root are created, never overwriting real directories or unmanaged symlinks. On Windows without Developer Mode, symlink creation degrades gracefully with warnings; avoid committing symlinks to a root Git repository shared with Windows collaborators where `core.symlinks=false`.

### `codegraph`

| Field | Default | Description |
|---|---:|---|
| `runtime` | `auto` | `auto` prefers a compatible external platform package and falls back to bundled 1.6.7; `external` / `embedded` force one source (`SKILLS_SEED_CODEGRAPH_HOME` overrides config) |

### `semantic`

| Field | Default | Description |
|---|---:|---|
| `mode` | `off` | `off`: fast zero-LLM local sync (default); `signature`: incremental semantic refinement on exported signature/structural diffs; `full`: analyze all changed candidates (overridable via `sync --local-only` / `sync --semantic`) |
| `min_exported_delta` | `1` | Minimum exported symbol delta required to trigger semantic refinement in `signature` mode |

### `llm`

Project-level LLM settings. Manage API credentials via `skills-seed auth` (stored in `~/.skills-seed/config.yaml`) or environment variables; never put plaintext `api_key` values in project `config.yaml`.

#### Fields

| Field | Default | Description |
|---|---:|---|
| `provider` | empty | `openai` (also OpenAI-compatible gateways), `anthropic`, or `gemini`; empty inherits env or global config |
| `base_url` | empty | Optional custom API Base URL (non-loopback plaintext `http://` is rejected by default; cross-origin redirect auth headers are stripped) |
| `model` | empty | Optional model override; empty inherits env, global config, or provider default |
| `api_key_env` | empty | Custom environment variable name holding the API key (never a plaintext secret) |
| `timeout` | `1800` | Total stage budget in seconds (queueing, execution, backoff, and structural repair) |
| `parallelism` | `0` | Process-wide LLM concurrency semaphore (decoupled from `workspace.parallelism`); `0` inherits global config or defaults to `2` |
| `max_tokens` | `0` | Per-call output token cap; `0` inherits global config or defaults to `16384` |
| `reasoning_effort` | empty (defaults to `off`) | `off`, `low`, `medium`, `high`, or `auto`; automatically strips unsupported parameters on 400/422 |
| `retry.max_retries` | `5` | Max retries for retryable errors such as 429 / 529 / overloaded |
| `retry.initial_interval` | `2` | Initial retry wait in seconds |
| `retry.max_interval` | `40` | Maximum exponential-backoff wait in seconds |

#### Example

```yaml
llm:
  provider: "openai"
  base_url: ""
  model: ""
  reasoning_effort: "off"

skills:
  name: ""
  dir: ".agents/skills"
  links:
    - ".claude/skills"
  locale: "en-US"
```

You can also set provider and skills directories during initialization:

```bash
skills-seed init --mode project --provider openai --skills-dir .agents/skills --link .claude/skills
skills-seed init --workspace --provider anthropic --skills-dir .agents/skills --link .claude/skills
```

### `learning.current`

Controls evidence exploration depth during `skills-seed sync --semantic`.

| Field | Default | Description |
|---|---:|---|
| `mode` | `normal` | All modes keep strict admission: `fast` narrows exploration; `normal` is default; `deep` broadens exploration without lowering admission standards |

### `skills`

Controls the single-source-of-truth Skills directory, optional relative symlink mirrors, and content language (decoupled from the LLM provider).

#### Fields

| Field | Default | Description |
|---|---:|---|
| `name` | empty | Explicit Skill name; empty uses `<project-name>-dev` (or `<workspace-name>-workspace-dev` for a workspace root) |
| `dir` | `.agents/skills` | Primary output base directory; full output path is `<skills.dir>/<skill-name>` |
| `links` | `[]` | Optional relative symlink mirror base directories (e.g., `[".claude/skills", ".cursor/skills"]`) |
| `locale` | `en-US` | Language for AI output, persisted knowledge, and generated Skills (`zh-CN` or `en-US`) |

#### Notes

1. `skills-seed sync` writes artifacts to `<skills.dir>/<skill-name>` and maintains managed relative symlinks for each entry in `skills.links`.
2. Explicit `skills.name` is used as-is without a `-dev` suffix (1–64 lowercase letters, digits, or hyphens; no leading, trailing, or consecutive hyphens).
3. Both `skills.dir` and `skills.links` resolve relative to the current project root and must stay inside that root after symlink resolution.
4. Runtime AI prompt templates are maintained as English-only source templates whose output contract follows `skills.locale`; `profile.locale` controls CLI output, config templates, and seed-context templates.

### Rules & Workflows Resources

User rules and workflows live outside `config.yaml` under `.skills-seed/rules/<id>/RULE.md` and `.skills-seed/workflows/<id>/WORKFLOW.md` (with optional scripts under `.skills-seed/workflows/<id>/scripts/`). `skills-seed sync` projects them deterministically into `rules/`, `workflows/`, and `scripts/workflows/<id>/`.

### `.skills-seed` Layout

`.skills-seed/store/` holds persistent data and should not be edited manually; `.skills-seed/cache/` holds resumable checkpoints; `.skills-seed/runtime/` holds optional logs, rendered prompts, and LLM archives (clear anytime with `skills-seed reset --runtime`).

| Path | Purpose |
|---|---|
| `.skills-seed/config.yaml` | Project or workspace configuration |
| `.skills-seed/context/` | Non-authoritative background layer (`background.md`, `terminology.md`, `workspace.md`) |
| `.skills-seed/rules/<id>/RULE.md` | Authoritative user rules source of truth |
| `.skills-seed/workflows/<id>/WORKFLOW.md` | User task workflow source of truth (plus optional `scripts/`) |
| `.skills-seed/store/project.db` | Persisted patterns, metrics, and file fingerprints |
| `.skills-seed/store/documents/` | Profiles, specs, semantic baseline (`semantic-baseline.json`), and changelog |
| `.skills-seed/cache/commands/<command>/state.json` | Resumable checkpoint for interrupted commands |
| `.skills-seed/cache/generated-skills/<target>/manifest.json` | Generated-Skills version, template/knowledge hashes, and managed symlink manifest (preserved by `reset --runtime`) |
| `.skills-seed/runtime/logs/` | File logs written only when `logging.enabled: true` |
| `.skills-seed/runtime/rendered-prompts/` | Rendered prompts and manifests |
| `.skills-seed/runtime/agent-outputs/` | Archived LLM outputs |

### `logging`

| Field | Default | Description |
|---|---:|---|
| `enabled` | `false` | Write runtime log files; read-only commands (`status`, `codegraph`, `sync --dry-run`) never write file logs |
| `level` | `DEBUG` | Log level: `DEBUG`, `INFO`, `WARN`, or `ERROR` |
| `logs_path` | `runtime/logs` | Must be a safe relative subdirectory inside `.skills-seed` |
| `max_log_files` | `30` | Maximum retained log files before automatic cleanup |

### `exclude`

Controls global file boundaries shared by scanning, learning, preview, and structural analysis.

| Field | Default | Description |
|---|---:|---|
| `gitignore` | `true` | Apply Git ignore rules (`.gitignore`, `.git/info/exclude`, and global Git ignore) |
| `paths` | See example above | Glob-style relative exclusion patterns; patterns without `/` match both basename and full path |

Generated skill directories (`skills.dir`, `skills.links`, `.claude/skills/**`, `.agents/skills/**`), `.skills-seed/**`, and `.codegraph/**` are always excluded from reverse learning.
