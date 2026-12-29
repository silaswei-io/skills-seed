# Skills Seed Configuration Reference

## Local scanning and focused semantic enrichment

`sync` update a local structure index. `codegraph.runtime: auto` prefers an installed external CodeGraph platform package and falls back to bundled 1.6.2; `external` and `embedded` force one source. Structural scanning uses no AI, while important semantic gaps still trigger analysis and independent review. Source builds must run `make bundle` first. `SKILLS_SEED_CODEGRAPH_HOME` selects an official platform package and takes precedence over config. The bundled component extracts into the user cache on first use without a runtime download.

```bash
skills-seed sync
skills-seed codegraph query "HTTP"
# Optionally request deeper analysis of a concrete scope:
skills-seed sync --semantic --focus internal/order --context "Check order cancellation state boundaries"
skills-seed sync
```

Generated `references/code-navigation.md` links directories to source symbols and instructs development agents to search existing capabilities, inspect signatures and usage examples, then reuse, extend or justify a new component. Directories are structural navigation, not inferred business domains. `codegraph callers/callees/impact` take returned symbol IDs; `codegraph trace <from-id> <to-id>` finds static call paths. Dynamic and cross-service relationships may be incomplete; an empty result does not prove that no reusable capability exists.

The index lives in the standard `.codegraph/` directory and is shared with other CodeGraph tools. Skills-seed adds its own `navigation.json` and lock file; a narrower scan does not recreate the shared database. Before opening the shared database, the selected runtime checks its schema version and refuses an incompatible index instead of migrating it implicitly. Source selection follows repository exclusions and excludes generated Skills and caches. Files not indexed by the SDK are listed explicitly. Extraction failures return errors rather than claiming success.

Structural scans alone never advance semantic fingerprints. Only successfully analyzed, reviewed and stored supplements commit their scoped fingerprints; unfinished checkpoints remain available. Generation omits old Patterns whose source evidence fingerprints changed, retaining the original knowledge in storage. Project navigation is generated deterministically from the local index and saved knowledge; when source evidence changes, generation only stops projecting invalidated business patterns. Rule/Workflow maintenance is unchanged. Consuming agents must read applicable authority files directly.

Workspace routing comes from explicit configuration without AI inference of cross-project semantics. Children use the same automatic supplementation policy. Run `--semantic --focus` inside a child for deeper analysis. `--context` is passed to automatic supplements; `--focus` only limits the local scan scope. `--force` rechecks the index and requests output refresh.

Automatic supplementation first revisits changed evidence of accepted knowledge, then selects semantic entries from the local CodeGraph call graph. Downstream capabilities on the same call chain remain in navigation instead of triggering repeated per-file AI questions; independent entries that the graph cannot explain still need analysis. Only when several complete evidence batches remain does a compact structural pre-screen run concurrently; failures and uncertain cases retain their candidates. Deleted source evidence suppresses old knowledge during generation. Each run dynamically batches candidates by complete evidence capacity while retaining related evidence for existing knowledge. The evidence bundle is capped at 64 KiB and the final prompt at 96 KiB. Oversized evidence is deferred as an abnormal batch, never truncated or marked complete. Normal `sync` continues until all normal candidates are processed; individual Agent calls remain protected by `agent.timeout`, retry limits, and input-size checks. Unavailable AI, errors, timeouts and unresolved evidence keep their batches pending while independent batches continue, with diagnostics in `.skills-seed/runtime/local-supplement.json`. `mode` and `structural` only affect explicit semantic supplementation; the default flow has no AI agenda configuration.

[简体中文](CONFIGURATION.md) | [English](CONFIGURATION.EN.md)

The config file lives at `.skills-seed/config.yaml`. `skills-seed init` creates it from the project context. Most paths are relative to the project root or `.skills-seed`; each field below states the relevant base.

## 0.8.x Config Structure

0.8.x keeps the 0.7.x config shape and continues to avoid compatibility with old fields:

- Top-level `project` was renamed to `profile`. It describes the project or workspace that owns the config file; it is not the `project` run mode.
- `workspace` now keeps only `projects`; user-written `shared`, `contracts`, and `infra` fields were removed.
- Workspace shared libraries, contracts, and infrastructure routing come from explicit project configuration and local CodeGraph facts; no extra AI profile call guesses them, and generation only consumes saved artifacts.
- Workspace root `profile.language` is empty by default because a workspace can contain child projects in multiple languages.
- `analysis.codegraph` was removed. Structural context and symbol verification are now configured through `learning.current.structural`; the default `provider: auto` prefers CodeGraph and falls back to embedded tree-sitter when CodeGraph is unavailable.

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
  projects: []

agent:
  engine: "claude"
  commands:
    claude: "claude"
    codex: "codex"
  timeout: 1800
  max_turns: 80
  allow_user_plugins: false
  parallelism: 0
  model: ""
  retry:
    max_retries: 3
    initial_interval: 15
    max_interval: 120

learning:
  current:
    mode: "normal"
    pattern_admission:
      min_confidence: 0.75
      min_single_evidence_confidence: 0.85
    agenda:
    structural:
      enabled: true
      provider: "auto"
      max_symbols: 30
      max_file_size: 512
skills:
  target: "claude"
  locale: "en-US"
  paths:
    claude: ".claude/skills/<project-name>-dev"
    codex: ".agents/skills/<project-name>-dev"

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

`profile` describes the project or workspace that owns this config file; it is not the `project` run mode

#### Fields

| Field | Default | Description |
|---|---:|---|
| `name` | current directory name | Project name, filled during init |
| `mode` | `project` | Init mode: `project` for a single project, `workspace` for a multi-project workspace |
| `language` | auto-detected or empty | Primary project language; left empty when init cannot detect it |
| `locale` | `zh-CN` | Language for tool output, config templates, and seed context templates |
| `git_remote` | auto-filled or empty | Git remote URL |
| `root_path` | current project absolute path or empty | Init normally writes the absolute path; when empty, the runtime derives the project root from the current `.skills-seed` directory |
| `initialized_at` | init time | Initialization time |

#### Notes

1. `mode` is locked after learning or skill generation starts.
2. To choose another mode, run `skills-seed reset --mode project` or `skills-seed reset --mode workspace`.
3. `locale` supports `zh-CN` and `en-US`.

### `workspace`

#### Fields

| Field | Default | Description |
|---|---:|---|
| `projects` | `[]` | Child project list; workspace init tries to discover first-level project folders |

#### `projects` Fields

| Field | Default | Description |
|---|---:|---|
| `id` | normalized directory name | Unique child project id |
| `path` | discovered relative path | Child project path relative to the workspace root |
| `type` | auto-detected | Child project type, such as application, library, shared component, infrastructure, or contract project |
| `language` | auto-detected | Primary child project language |

#### Behavior

1. `skills-seed init --workspace` initializes the root and the child projects detected at that time.
2. For child projects added or copied into the workspace later, run `skills-seed workspace add .` to detect all children or `skills-seed workspace add <child>` for specific children.
3. Existing child `.skills-seed/config.yaml` files are not overwritten. If a child agent differs from the root, it is reported and preserved.
4. If a child has a `.skills-seed` directory but no `config.yaml`, the command fails instead of overwriting partial state.
5. Only first-level directories under the workspace root that have their own `.git` are recognized as child projects.
6. Markers such as `go.mod`, `package.json`, install scripts, Helm charts, and Terraform files classify `type` and `language`; they no longer decide whether a directory is a project.

### `learning.current`

`learning.current` controls exploration scope during `skills-seed sync --semantic`.

#### Fields

| Field | Default | Description |
|---|---:|---|
| `mode` | `normal` | All learning strategies use high-precision admission: `fast` narrows evidence exploration; `normal` is the default; `deep` broadens evidence exploration without lowering the pattern admission standard |

File filtering is controlled centrally by `exclude` and `exclude.gitignore`: source files, build config, and dependency manifests are included by default, while docs, build outputs, excluded paths, and generated Skills directories are skipped. Incremental state is tracked by persistent file fingerprints and the CodeGraph signature baseline without storing source snapshots.

### Prompt Runtime Debugging

The project background layer is read from `.skills-seed/context/`, filtering default metadata, empty scaffolding, and unfilled placeholder text. It cannot create or override Rules, command permissions, Workflow procedures, or source evidence.

Rendered prompts and LLM output archives are saved under `.skills-seed/runtime/` (`rendered-prompts/`, `agent-outputs/`) when enabled, alongside `.manifest.json` metadata. All structured LLM calls (via official OpenAI, Anthropic, and Gemini Go SDKs) embed strict JSON Schemas on the first call with resilient code-fence stripping; the parser repairs minor JSON syntax issues via `jsonrepair-go` and still enforces strict DTO decoding.

By default, `skills-seed sync` runs a fast zero-LLM local sync and renders modular Skills; use `skills-seed sync --semantic` for semantic refinement, and `skills-seed status` to inspect index, semantic baseline, and learned patterns.

### `llm`

#### Fields

| Field | Default | Description |
|---|---:|---|
| `provider` | empty | LLM provider: `openai`, `anthropic`, or `gemini`; empty inherits global config (`~/.skills-seed/config.yaml`) or environment variables |
| `base_url` | empty | Optional custom API base URL (for DeepSeek, Qwen, Ollama, OpenRouter, or compatible gateways) |
| `model` | empty | Model name; empty inherits global config or provider default |
| `api_key_env` | empty | Custom environment variable name for the API key; manage three-tier credentials via `skills-seed auth` |
| `timeout` | `1800` | Total budget in seconds for one LLM stage, including queueing, execution, backoff, and repair |
| `parallelism` | `0` | Concurrency limit; `0` uses automatic two-tier process semaphores |
| `max_tokens` | `0` | Output token cap per LLM call; `0` uses the adaptive default (`16384`) |
| `reasoning_effort` | `off` | Reasoning/thinking effort: `off`, `low`, `medium`, `high`, or `auto`; automatically downgrades on 400/422 |
| `retry.max_retries` | `3` | Maximum retry attempts for retryable errors (e.g., 429 / 529 / overloaded) |
| `retry.initial_interval` | `15` | Initial retry wait in seconds |
| `retry.max_interval` | `120` | Maximum exponential-backoff wait in seconds |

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
    claude: ".claude/skills/<project-name>-dev"
    codex: ".agents/skills/<project-name>-dev"
```

You can also set the agent during initialization:

```bash
skills-seed init --mode project --agent codex
skills-seed init --mode project --agent codex --agent-model gpt-5-mini
skills-seed init --workspace --agent codex
```

### Workflow Resources

User workflows are not stored in `config.yaml` and are not part of `profile.mode`. Users provide complete Markdown content directly; it is saved to `.skills-seed/workflows/<id>/WORKFLOW.md`, where `<id>` is derived from `--name`:

```bash
skills-seed workflow --name release --content "# Release\n\n- Check environment variables and build artifacts"
```

Both `--name` and `--content` are required. The body does not require fixed sections, so users can maintain task-specific steps, checks, and constraints. Same-name workflows never merge automatically; use `--overwrite` to replace one completely.

When skills are generated, workflows are written to output `workflows/`, and matching script directories are copied to `scripts/workflows/<id>/`.

### `.skills-seed` Layout

`.skills-seed/store/` is persistent data and should not be deleted. `.skills-seed/cache/` holds resumable command state. `.skills-seed/runtime/` contains optional file logs, rendered prompts, Agent outputs, and temporary inputs; it can be deleted when you do not need troubleshooting artifacts. Initialization does not pre-create `runtime/`. Prompt input directories are created only when input files are written, so inline inputs leave no empty directories. Disabling file logging affects `runtime/logs/`; other runtime artifacts are still written when needed.

| Path | Purpose |
|---|---|
| `.skills-seed/store/project.db` | Indexed data such as patterns, quality metrics, and file fingerprints |
| `.skills-seed/store/documents/` | Readable JSON documents such as profiles, specs, state, and changelog |
| `.skills-seed/cache/commands/<command>/state.json` | Resumable state for unfinished commands, including evidence-focus results not yet stored; cleared after persistence and safe to delete for a fresh detection and agenda |
| `.skills-seed/runtime/logs/` | File logs written only with `logging.enabled: true` |
| `.skills-seed/runtime/rendered-prompts/` | Rendered prompts and manifests |
| `.skills-seed/runtime/agent-outputs/` | Archived Agent outputs |

### `.skills-seed/context/`

`.skills-seed/context/` is not a `config.yaml` field, but it is created by `skills-seed init` as an editable, non-authoritative project background layer. Use it only for project background, terminology, and workspace background. Mandatory long-lived rules are maintained separately under `.skills-seed/rules/`; task procedures are maintained under `.skills-seed/workflows/`.

Common paths:

| Path | Purpose |
|---|---|
| `.skills-seed/context/background.md` | Business background, external systems, and production facts not visible in code |
| `.skills-seed/context/terminology.md` | Domain terms, aliases, state names, and mappings from business language to code terms |
| `.skills-seed/context/workspace.md` | Workspace-level context, generated only in workspace mode |

These files are merged with built-in prompts; they do not replace built-in prompts. Skills Seed appends a built-in final output contract after the merged fragments to protect the JSON / Markdown format expected by parsers.

`--context` and `--context-path` are one-time background inputs for a single `skills-seed sync` run and are not written to `.skills-seed/context/`. Maintain long-lived rules with `skills-seed rule` and task procedures with `skills-seed workflow`.

### `skills`

#### Fields

| Field | Default | Description |
|---|---:|---|
| `name` | empty | Explicit Skill name; empty uses `<project-name>-dev` (or `<workspace-name>-workspace-dev` for a workspace root) |
| `dir` | `.agents/skills` | Single-source primary output base directory; full output path is `<skills.dir>/<skill-name>` |
| `links` | `[]` | Optional relative symlink mirror base directories (e.g., `[".claude/skills", ".cursor/skills"]`) |
| `locale` | `en-US` | Language used for AI learning output, persisted content, and generated Skills (`zh-CN` or `en-US`) |

#### Notes

1. `skills-seed sync` writes artifacts to `<skills.dir>/<skill-name>` and maintains managed relative symlinks for each entry in `skills.links`.
2. `skills.locale` supports `zh-CN` and `en-US` and defaults to English; it controls runtime AI natural-language output, persisted learned content, and generated Skills language.
3. Both `skills.dir` and `skills.links` resolve relative to the current project root and must remain inside that project (including after symlink resolution).

Use `skills-seed init --skills-name team-guide --skills-dir .agents/skills --link .claude/skills` to configure the Skill name, primary directory, and symlink mirrors during initialization. Explicit names are used unchanged without a `-dev` suffix and must contain 1–64 lowercase letters, digits, or hyphens with no leading, trailing, or consecutive hyphens.

Runtime AI prompt templates are maintained as English-only source templates. Their final output contract follows `skills.locale`; `profile.locale` only affects tool output, config templates, and seed-context templates.

### `logging`

#### Fields

| Field | Default | Description |
|---|---:|---|
| `enabled` | `false` | Write runtime log files; terminal output, run records, and checkpoints still work when disabled |
| `level` | `DEBUG` | Log level: `DEBUG`, `INFO`, `WARN`, or `ERROR` |
| `logs_path` | `runtime/logs` | Log directory relative to `.skills-seed` |
| `max_log_files` | `30` | Maximum retained log files; older files are cleaned up automatically |

### `exclude`

`exclude` controls global file boundaries shared by learning, preview, project-structure summaries, sample-file collection, and structural pre-scan.

| Field | Default | Description |
|---|---:|---|
| `gitignore` | `true` | Exclude files matched by Git ignore rules, including `.gitignore`, `.git/info/exclude`, and the global Git ignore file |
| `paths` | See below | Relative paths or globs to exclude |

When `gitignore` is disabled, file filtering still applies built-in safety boundaries, generated Skills output directories, and `exclude.paths`, but source files ignored by Git are no longer skipped just because of Git ignore rules.

#### Defaults

| Pattern | Description |
|---|---|
| `.*` | Dot-prefixed files and directories, such as `.github`, `.cursor`, `.env` |
| `vendor/**` | Common dependency directory |
| `node_modules/**` | Common dependency directory |
| `dist/**` | Common build output directory |
| `build/**` | Common build output directory |
| `out/**` | Common output directory |
| `target/**` | Common build output directory |
| `coverage/**` | Coverage report directory |
| `.cache/**` | Cache directory |
| `tmp/**` | Temporary directory |
| `temp/**` | Temporary directory |
| `*.log` | Log files |
| `*.tmp` | Temporary files |
| `*.bak` | Backup files |
| `*.swp` | Editor swap files |
| `*.zip` / `*.tar` / `*.tar.gz` / `*.tgz` / `*.rar` / `*.7z` | Archives |
| `*.png` / `*.jpg` / `*.jpeg` / `*.gif` / `*.webp` / `*.ico` | Image assets |
| `*.pdf` | Document outputs |
| `*.mp4` / `*.mov` | Video assets |

#### Notes

1. `exclude.paths` uses glob-style patterns, not regular expressions. Patterns without `/` (e.g., `*.log`) match against both the file basename and the full path.
2. Exclusion rules affect learning, preview, project-structure summaries, sample-file collection, and structural pre-scan; `exclude.gitignore` is also applied by default.
3. Generated skill directories are also excluded by default, including configured `skills.dir`, `skills.links`, `.claude/skills/**`, and `.agents/skills/**`.
