# Changelog

[简体中文](CHANGELOG.md) | [English](CHANGELOG.en.md)

## [v1.1.1]

> Released: 2026-12-31

### Unified Module Views, Cross-Category References & `SKILL.md` Signal Feedback

- **Zero-LLM cross-category references in module pages**: Consolidated `plan_builder.go` and `module_index.go` onto a single module view model (`buildBusinessModuleViews`). While keeping existing `CategoryBusiness` content and heading anchors untouched, each `references/modules/<slug>.md` now gathers active non-`business` patterns under the same `scope_path` (such as `middleware`, `api`, `database`, `error`, and `utils`) into compact single-line cross-references with exact target-template anchors (ClaimGroup headings for `default`, newline-normalized headings for `utils`), primary source locations, and distinctive symbols without duplicating prose, rendered symmetrically in Chinese and English templates.
- **Width-bounded `SKILL.md` retrieval feedback**: Surfaces high-signal cross-category patterns and uncovered entry hints in the outer `SKILL.md` Module Knowledge Retrieval Table under strict row-width budgets and multi-pass sanitization (splitting `](` after backtick stripping and whitespace normalization to prevent synthesized broken links), with the truncation count placed directly after business titles so blind lookups reach the right module in one hop without bloating `SKILL.md`.

### Deterministic CodeGraph Uncovered Subpackage & Entry Completion

- **Language-agnostic deterministic entry index (zero LLM)**: Added `internal/service/generator/module_codegraph.go` consuming only the existing `.codegraph` navigation index. It assigns files by longest module prefix to avoid duplicating dedicated child modules, filters out already-covered files/subpackages and multilingual test/generated/contract artifacts, and appends a compact capped list (up to 10 lines plus omission notice) of uncovered entries—one line per direct subpackage with Top 1–2 exported entries and relative paths for multi-subpackage modules, or one line per file for flat modules—rendering every dynamic field through CommonMark `mdCode`/`mdLinkText`.
- **Cross-language heat folding & strict deterministic ordering**: Folds cross-file call heat from same-file methods and factory constructors (including `New<T>`/`create<T>`/`make<T>` and Python/Rust `snake_case` factories via `canonicalFactoryIdent`) into their exported container types; retains exported `get`/`set`/`is`/`has` functions and high-in-degree methods (downweighting only zero-in-degree accessors and filtering only unfolded boilerplate methods), with strict total ordering for byte-level determinism.

### Multi-Subpackage Round-Robin Guarantee in `module_pack.go`

- **Balanced sampling without extra LLM cost**: Added `rebalanceMultiSubpackageRanking` in `internal/service/learncurrent/module_pack.go` so multi-subpackage modules exceeding the detailed sampling limit first guarantee one highest-scoring entry file per direct subpackage via round-robin and then backfill remaining slots in score order—preventing large subpackages from monopolizing sampling quotas without relaxing byte/file caps or adding LLM calls.

## [v1.1.0]

> Released: 2026-12-30

### Classic Layered RAG Layout, Lightweight `SKILL.md` Retrieval Table & Conditional Triggers

- **Classic layered RAG reference structure**: Preserves the cohesive layered reference layout (`references/modules/*.md`, `references/modules.md`, `references/patterns/*.md`, `references/business-methods.md` with grouped detail pages, `references/project-overview.md`, `references/project-spec.md`, `references/project-docs.md`, `references/code-navigation.md`, plus on-demand `idl-contracts.md`, `bindings-summary.md`, and `cross-project-rules.md`), keeping micro-file rate at 0.0% with full primary source evidence coverage.
- **Lightweight ~3–5 KB `SKILL.md` with 2-hop module retrieval table**: Upgrades the single-repo `SKILL.md` entry into a clean RAG routing hub—surfacing command execution boundaries, user-authored `rules/`, `workflows/`, and authoritative docs up front, pairing 3 actionable "On-Demand Read Rules" (open the single matching `references/modules/<mod>.md` before editing a module; check `references/business-methods.md` before adding shared utilities or core logic; query `skills-seed codegraph` directly for call chains and blast radius) with a compact single-row "Module Knowledge Retrieval Table" (source path, retrieval keywords & risk signals, 2-hop direct link), a compact Reference Shelf, and live CodeGraph hints to slash on-demand token cost.
- **Safe legacy reference reclamation**: In-place `sync` safely reclaims obsolete non-layered reference files left over from upgrades using manifest tracking, `resolveSafeLegacyPath` per-segment `Lstat` symlink rejection with `CanonicalWithinRoot` verification, and strict template fingerprints so user-authored files and symlinks remain untouched.

### Zero-Write Git / Submodule Worktree Fallback for CodeGraph

- **Read-only main-repo fallback across 4 Git/Submodule worktree topologies**: Refined `isGitBoundaryDir` to stop nested linked worktrees and worktree submodules from leaking into parent `.skills-seed` while allowing normal main-repo submodules to walk upward, enabling automatic read-only fallback to the main repository's `.codegraph/codegraph.db` with accurate `HEAD`, gitlink, and orphan staleness detection.
- **Unified `gitRunner` & zero-write SQLite read-only snapshot channel**: Centralized read-only Git execution with full `GIT_*` environment sanitization, `--no-optional-locks`, `-c core.fsmonitor=false`, and `--local`; upgraded `bridge.cjs` strict read-only queries to use Go-managed `0700` isolated snapshot temp directories, `O_RDONLY|O_NOFOLLOW|O_NONBLOCK`, `bigint` metadata checks, and isolated-copy hot `-wal`/`-journal` recovery so main repositories experience physically zero writes and zero created files even under `0555` permissions.

### First-Class `ReadOnly` Mode & Two-Phase Managed Symlinks

- **Explicit `ReadOnly` runtime mode contract**: Established first-class read-only execution across `bootstrap` and `container` so `codegraph`, `status`, and `sync --dry-run` (including workspace child containers) uniformly skip log writes, obsolete snapshot cleanup, and implicit default `config.yaml` creation.
- **Optional `workspace.expose_child_skills` & two-phase managed symlink sync**: Added YAML round-trip support for `workspace.expose_child_skills`, unified managed root/child symlink lifecycle and stale degraded-record convergence (preventing Windows degradation loops), switched workspace root updates to two-phase prune-then-create syncing, and scoped `WorkspaceOverviewChildReferencesDrifted` to the routing table section with child `SKILL.md` rename detection.

### Full-Template CommonMark Rendering Hardening & Polish

- **Full-template `mdCode` / `mdCodeBlock` / `mdCell` / `mdLinkText` hardening**: Adopted CommonMark dynamic multi-backtick inline code spans, multi-line fenced blocks, table cell escaping, and link label escaping across all bilingual project and workspace templates with unified 0–3-space fence parsing and `AuditReadiness` verification, eliminating broken links or Markdown corruption from backticks, pipes, or embedded links inside paths, symbols, or `ScopePath`.
- **Micro-file & rendering refinements**: Added compact quick-command cheat entries to `code-navigation*.md.tmpl` so repositories without authority docs or indexed symbols stay safely above the micro-file threshold; improved ASCII word-boundary truncation for retrieval keywords and removed duplicate copy in resource-only projects.

## [v1.0.1]

> Released: 2026-12-30

### Security & Path Sandboxing

- **Consistent symlink & root containment guards**: Added `Lstat` symlink checks and `CanonicalWithinRoot`/`ResolveProjectRoot` validation to `NewContainer` obsolete `snapshots` cleanup, `resetknowledge.Reset`, `collectWorkspaceChildSeedPaths`, `runtimeclean.Clear`, `status` workspace child inspection, and `rule`/`workflow` storage read/write/script copy paths. Replaced `os.CopyFS` in `workflow.Repository.Save` with a regular-file-only recursive copier and anchored `copyWorkflowScripts` to the authoritative `workflows` root.
- **Global config & authoritative project root protection**: `ProjectRootFromSeedPath` now overrides `profile.root_path` on config load and container startup. `IsGlobalConfigDir` reuses `resolvePathFromExistingAncestor` with `os.SameFile` and case-insensitive matching on macOS/Windows to protect `~/.skills-seed`.
- **Safe `logging.logs_path` & config overwrite prevention**: Unified `ResolveLogsDir` across single-project and workspace runs (including `learncurrent/workspace_current`), rejecting `.`, absolute paths, parent traversal, and symlink escapes. `NewRepository` now uses an internal `errConfigFileNotExist` sentinel with `Lstat` checks so unreadable configs, symlink loops, or dangling `logs_path`/`config.yaml` symlinks never overwrite existing `config.yaml`.
- **Credential & Git remote sanitization**: Restricted `project.api_key_env` to `SKILLS_SEED_*` with same-origin forwarding checks; enhanced `SanitizeGitRemote` to strip authority userinfo containing unescaped special characters (`%`, `@`, `[`, `]`, `^`, spaces) while preserving SCP-style URLs, and applied it in `normalizeProjectConfig`; hardened `SyncManaged` to preserve unmanaged files and re-verify canonical output paths.

### Self-Update Hardening & Cross-Platform Replacement

- **Atomic replacement & permission safety**: Replaced `.cmd` updater scripts on Windows with `.old` atomic swap and rollback; enforced HTTPS, redirect validation, response/archive size caps, and regular-file-only Tar/Zip extraction; `writeExtractedBinary` now adds execute bits only where read bits exist (minimum `0o100`), avoiding widening `0o700` binaries.

### LLM SDK Isolation, Endpoint Normalization & Resilient Retries

- **Disabled implicit SDK environment defaults**: Isolated Anthropic, Gemini, and OpenAI (both official production and custom `BaseURL`) from ambient `*_BASE_URL`, auth tokens, `OPENAI_ORG_ID`, `OPENAI_PROJECT_ID`, and `*_CUSTOM_HEADERS` to prevent credential/header leakage or `auth set --verify` hijacking.
- **Transport & redaction hardening**: Blocked cross-origin redirects with auth-header stripping, rejected non-loopback plaintext `http://`, and expanded `redactError` to mask raw/query-escaped keys and URL passwords. Preserved custom `BaseURL` subpaths and query parameters across OpenAI (`?api-version=`), Anthropic (`?tenant=`), and Gemini (`/v1beta`).
- **Timeouts, downgrade & diagnostics**: Raised `Probe` `maxOutputTokens` to `512` with explicit `ReasoningEffortOff`; added bounded 4-step Gemini downgrade, `<=128` token thinking disablement, and nil-safe response extraction; cached OpenAI `max_completion_tokens -> max_tokens` and `16384→8192→4096` step-downs with overflow-safe `parseRetryAfter`; reused parent context directly in `deriveAttemptContext` when `remaining <= budget` and preserved `InvocationDiagnosticError` when outer context expires during retry backoff.

### CodeGraph Bridge & Index Isolation

- **Shared DB lock safety**: Set `PRAGMA busy_timeout` in `inspectSchema` and rethrew `SQLITE_BUSY`/`SQLITE_LOCKED`/`EACCES`/`SQLITE_IOERR` without deleting `.codegraph/codegraph.db` even under `needs_upgrade`; masked extended SQLite error codes with `& 0xff` in `isSchemaCorruptError` (covering e.g. `SQLITE_CORRUPT_VTAB = 267`); made unresolved-ref compaction best-effort.
- **Accurate file isolation & grammar failure detection**: Excluded `size_exceeded` (>4 MiB) and errored files with zero valid non-`file` nodes from `indexed` into `unindexed` without aborting whole-repo scans; added explicit post-sync `getUnavailableGrammarErrors()` checks to fail fast on `.wasm` grammar initialization failures; aligned all 78/78 CodeGraph source extensions and added corrupt embedded-runtime cache self-healing.

### Multilingual Scope Matching, YAML & Concurrency Stability

- Fixed nested `**/<dir>/**` directory pruning and `**/<name>` path-segment boundary matching; completed YAML tags for `WorkspaceDependency`/`WorkspaceReference`; fixed `MultiTracker` race conditions, BoltDB nil-bucket crashes across read-only `View` methods, `retry`/`call_budget` edge cases, and Windows test isolation.

## [v1.0.0]

### Major Changes & Architecture

- **Removed local Claude/Codex CLI dependencies in favor of official Go SDKs**: Semantic refinement and resource optimization now call OpenAI, Anthropic, and Gemini directly via their official SDKs. Added `skills-seed auth` three-tier credential management, three-tier configurable `reasoning_effort` (default `off`) with automatic 400/422 downgrade retries, two-tier process concurrency semaphores, 429 cooldown backoff, and adaptive `max_tokens`.
- **Single-source Skills output with managed relative symlinks**: Decoupled generated Skills output directories from the LLM engine, writing to a single source of truth while managing relative mirror symlinks (such as `.claude/skills`) via `skills.links` and `init --link`.
- **Zero-LLM deterministic projection & CodeGraph 1.6.7**: Rebuilt semantic learning around CodeGraph module-level structure packs and upgraded bundled CodeGraph to `1.6.7` with smaller binary footprints. Added multilingual function-skeleton summaries, universal IDL contract indexing, cross-subproject static dependency extraction, adaptive module partitioning, sparse micro-file merging, strict GFM anchors, and workspace language self-healing.
- **Streamlined CLI & modern terminal output**: Consolidated the CLI to 9 core commands and removed Charmbracelet TUI dependencies; rebuilt console rendering and progress tracking with `TERM=dumb` support, monotonic concurrent progress, multi-repo failure summaries, and Unicode grapheme-safe truncation.

### Breaking Changes & Legacy Removals

- **Removed pre-1.0 legacy compatibility paths** (existing 0.x repositories should re-run `skills-seed init` or migrate `.skills-seed/config.yaml` to `llm:` with `skills.dir` and `skills.links`):
  - Removed the deprecated `init --skills <claude|codex>` flag (use `--skills-dir` and `--link` instead).
  - Removed read-only migration for legacy `agent:`, `skills.target`, and `skills.paths` config keys.
  - Removed legacy `codex-agent-openai` (`agents/openai.yaml`) metadata template rendering.
  - Removed legacy `.skills-seed/runtime/generated-skills/*/manifest.json` migration and 64/16-char hash-fragment reference cleanup.

### Quality Gates & Reliability

- Introduced four universal quality gates (primary source evidence priority, shared library protection, core-referenced demo allowlisting, and render denoising) with anti-regression targeted self-healing.
- Embedded strict JSON Schemas on the first structured LLM call with resilient code-fence stripping and expanded multilingual adversarial regression tests.
- Removed obsolete pre-v0.21 AI contracts (`ProjectProfile`, `AuthorityExtraction`, `WorkspaceProfile`, `WorkspaceSpec`), legacy parsers, unused prompt builders, and dead helper symbols.

### Release Engineering

- Bumped `metadata.ProgramVersion` to `v1.0.0` with build-time `-ldflags -X` injection; updated the Release workflow to inject the Git tag version with `-trimpath`.

## [v0.21.1]

### Improvements

- Added `codegraph.runtime`: `auto` prefers an installed external CodeGraph platform package and falls back to the bundled runtime; `external` and `embedded` force one source. Scans and queries share the same selection logic.
- Checks the shared `.codegraph` database schema before opening the SDK, refusing incompatible versions instead of migrating the index implicitly.

### Tests and Documentation

- Added runtime-selection and index-compatibility regressions; updated bilingual config templates, configuration references, and learning Wiki pages.

## [v0.21.0]

### Architecture Refactoring

- Reworked learning around local CodeGraph structure scans, call-path navigation, and targeted semantic supplementation. AI is used only when important business semantics cannot be determined from local evidence, while independent review and resumable runs remain.
- Reworked Skill generation into a concise entry and on-demand details for business methods, patterns, rules, and workflows, helping future Agents find the right owner, reuse existing capabilities, and check impact boundaries.
- Removed the code-snapshot pipeline, made diagnostic files conditional, and disabled file logging by default; consolidated duplicated learning orchestration and static knowledge output.

### Fixes

- Fixed workspace child projects with an empty `profile.root_path`: relative `skills.paths` no longer resolve from the workspace root and fail as outside the project. Generation and output safety checks now use the current child-project root consistently.

### Tests and Documentation

- Corrected dependency classification in `go.mod` so CI's `go mod tidy` check passes; added regressions for Skill generation and relative output replacement with an unset root path, and updated bilingual configuration, operations, and development-build documentation.

## [v0.20.35]

### Improvements

- Converged Claude/Codex current-learning tasks into a shared `agent/learning` implementation so providers only keep process and session differences.
- Moved learning orchestration into `service/learncurrent`, leaving the `learn` command as a CLI adapter, and split analyze/review/commit/profile stages into focused files.
- Grouped learn-session fields by dependencies, project, change, agenda, and knowledge to reduce orchestration coupling.
- Removed the hollow file-selection console step and reduced project-level `learn current` top-level stages to six.
- Orchestrated focus analysis through a unified `Mode` (`full`/`delta`) entry point instead of scattered boolean branches.
- Recorded normalization drops in the run journal and changelog, and exposed drop counts and reasons on the learning summary.
- Split the Pattern domain model into its own file; `patternview.Normalize` and `NormalizeForSave` clear run-ephemeral fields such as `DiffAnchors`.
- Skill generation can derive DevelopmentFocus navigation from evidence paths when a reviewed focus is missing; derived focuses use category-level references to avoid dead links.

### Fixes

- Moved `LearningRuntime` out of the `agent` package to eliminate the `agent` ↔ `prompts` import cycle in tests.

### Tests and Documentation

- Added regressions for FocusBatch dispatch, learncurrent session structure, and generated focus derivation. Updated the bilingual Learning-and-Sync wiki.

## [v0.20.34]

### Added

- `init --skills-name <name>` and interactive initialization now accept a custom Skill name, persisted as `skills.name` and used for the generated entry and output directory. Explicit names receive no `-dev` suffix, and workspace roots and children keep independent names.
- Name validation rejects path separators, invalid characters, and excessive length before writing configuration or backing up reset state. Workspace routing reads each child's configured Skill name and path.

### Improvements

- Source analysis and independent knowledge review now have separate resumable checkpoints. Successful analysis immediately saves candidates and evidence; resumption after review failure retries only review, while successful in-flight analyses are retained to avoid duplicate calls.
- Source analysis and serial review run as a pipeline sharing the Agent call budget. Workspace children cannot multiply root concurrency. Review uses an independent session with source paths, diff references, and structural facts.
- Separated exclusive learning responsibility from shared read-only evidence. Isolated candidates skip Agent normalization, single-source patterns retain their reviewed identity, wording, and confidence, and normalization checkpoints bind related knowledge and user context.
- Invalid structured output gets at most one repair carrying the previous result and validation error. Queueing, execution, backoff, and repair share one stage timeout instead of extending the deadline on every retry.

### Upgrade Notes

- Checkpoints now use schema 5 without migrating old execution state. For an unfinished run from an earlier version, use `skills-seed sync --restart` after upgrading.

### Tests and Documentation

- Added regressions for stage recovery, cancellation and concurrency budgets, result repair, normalization fidelity, custom-name persistence, and workspace boundaries. Updated bilingual command, configuration, getting-started, learning, and troubleshooting documentation.

## [v0.20.33]

### Fixes

- Unified Skill output-directory and local Markdown-link validation on canonical paths after symlink resolution. Generated directories configured outside the project, output targets replaced with escaping symlinks during a build, and links escaping the generated Skill root are now rejected.
- Switched CommonMark source-expression exemptions to Go syntax parsing so complex generic, index, and call expressions no longer produce false positives while adjacent real links remain fully validated.

### Tests

- Expanded critical branch coverage across the CLI entrypoint, retry lifecycle, file-change classification, knowledge-evidence verification, domain models, output manifests, repositories, and synchronization flows, raising whole-repository statement coverage to 75.3%.
- Added regressions for path traversal, symlink replacement, encoding and filesystem errors, cancellation and recovery, and bilingual output; race, vet, and staticcheck checks all pass.

## [v0.20.32]

### Fixes

- Replaced the handwritten Markdown link scanner in Skills readiness with a standards-based Markdown AST parser. Go generic calls such as `SetCtxValue[bool](ctx, ...)` and ordinary source-code parentheses are no longer misclassified as local links, while real inline links, reference links, and images remain validated.
- Added coverage for frontmatter, link boundaries, output replacement, and manifest failure paths, raising the `skilloutput` package coverage to 95.1%.

## [v0.20.31]

### Fixes

- Unified JSON Schema and business-parser validation for structured Agent output inside each call's retry boundary. Even when a CLI incorrectly reports success, missing verdicts, invalid enums, incomplete receipts, and other contract errors no longer terminate the current learning focus directly.
- Classified provider invocation timeouts as retryable errors. Every failed attempt keeps an independent diagnostic archive, and exhausted retries remain resumable with `sync --resume` without rerunning completed focuses.
- Aligned optional DTO fields that are explicitly returned as `null` with both the runtime Schema and Go decoding semantics, preventing false local validation failures.
- Added Claude and Codex regressions for pseudo-success structured output, business-semantic errors, timeout retries, and diagnostic archives, with increased parser-path coverage.

## [v0.20.30]

### Documentation

- Documented that generation readiness checks real local Markdown references while ignoring inline code, fenced code, and source index expressions, making generated-content failures easier to distinguish from validator false positives.

## [v0.20.29]

### Fixes

- Narrowed the Markdown readiness link parser's code-index exemption to quoted or numeric source indices while continuing to check adjacent real Markdown links, preventing the validator from missing broken links.

## [v0.20.28]

### Fixes

- Fixed `sync --resume` entering the normal candidate-selection and agenda-planning stages, which made a resumed run look like it started from zero. Resumption now consumes the saved candidates and agenda directly and processes only unfinished evidence focuses.
- Corrected resume diagnostics to distinguish input files, completed focuses, and pending focuses so progress cannot be misread.
- Strengthened the shared boundary validation for AI structured results to reject empty verdicts, invalid reason codes, missing fields, out-of-range confidence, and invalid knowledge flags, with regression coverage for parsing and cross-run recovery.
- Fixed generation readiness misclassifying source index expressions such as `params["deadline"](RFC3339Nano)` as Markdown links, while continuing to validate real local links and ignoring link-shaped text in code spans and fences.

## [v0.20.27]

### Changes

- Improved workspace `sync` child-project terminal states to distinguish learned-change counts, no learned changes with generation skipped, and no learned changes with missing Skills restored, replacing ambiguous completion and globally prefixed skip messages.
- Workspace-level learning results now aggregate file changes, candidate patterns, normalized writes, and retired Patterns across all children and preserve those totals in terminal summaries, changelog details, and sync journals. Unchanged workspace relationships no longer obscure child learning output.
- Added regression coverage for workspace sync outcomes and bilingual statistics, with matching updates to configuration documentation and both Wiki locales.

## [v0.20.26]

### Fixes

- Unified learning-summary terminology: review output is now labeled “candidate patterns found,” while the final upsert count, including related existing Patterns, is labeled “normalized patterns written.” This avoids implying that a `5 found / 7 written` result created more new Patterns than were discovered.
- Updated bilingual wording across analysis results, live `sync` summaries, learn/sync journals, and changelog details, with i18n regression coverage.

## [v0.20.25]

### Fixes

- Fixed current-code normalization expanding an existing Pattern's historical `MergedFrom` lineage during initial hydration and then misclassifying that valid lineage as an unknown source during pre-storage revalidation.
- The source index now resolves only unambiguous historical lineage to the effective Pattern and deduplicates hydrated sources by canonical Pattern ID. Current candidates still replace same-ID stored records, and lineage with multiple owners remains rejected.
- Added regression coverage for the reported `heartbeat-driven-node-registration-and-sync` / `heartbeat-driven-node-lifecycle` case and source-index boundaries for unique and ambiguous lineage.

## [v0.20.24]

### Fixes

- Fixed full and delta current-source analysis declaring focus constraints in prompts without passing the focus IDs into the Claude/Codex runtime Schema. Provider invocations now constrain both the focus enum and result count to the current batch.
- Fixed local evidence admission dropping an entire delta-focus decision when its proposed candidate was rejected. When no other decision is admitted for that focus, the pipeline now retains exactly one `no_change` receipt instead of misreporting “no admissible Pattern” as an omitted evidence focus.
- Added regression coverage for the actual Claude and Codex CLI Schemas and delta-admission fallback using the reported `api-contract-design` case.

## [v0.20.23]

### Fixes

- Fixed local fallback treating inherited `MergedFrom` lineage on a current source candidate as current ownership and consequently conflating distinct capability entries. Every current candidate now rebuilds source identity from its own Pattern ID, so historical merge lineage cannot flow back into current inputs.
- Unified current-candidate preparation across independent knowledge review and final normalization, with regression coverage for the reported `RunConfiguredHealthChecks`, `RegisterConfiguredResources`, and `config-driven-resource-initialization` case.
- Clarified that `sync --resume` automatically discards stale execution state and replans the agenda when target-repository source fingerprints no longer match the checkpoint; upgrading the CLI alone does not trigger this behavior.

## [v0.20.22]

### Fixes

- Fixed a current candidate sharing a Pattern ID with an existing stored record being misclassified as a merge across capability entries. The current candidate is now the single effective version of that Pattern during validation and hydration.
- Unified normalization validation and hydration on one source index so an existing record cannot leak capability, evidence, or knowledge fields into its current replacement, with regression coverage using the reported capability names.

## [v0.20.21]

### Fixes

- Fixed current-code learning replaying a saved pattern-normalization decision without applying capability-entry ownership validation. An invalid merge now falls back to separate candidates and replaces the checkpoint instead of failing `sync --resume` during admission.
- Added regression coverage for replaying an invalid checkpoint, ensuring distinct capability entries cannot be merged into one Pattern by a historical decision.
- Ignored this repository's generated root `.skills-seed/` state so release staging cannot accidentally commit local learning data.

## [v0.20.20]

### Changes

- Narrowed `.skills-seed/context/` into a non-authoritative background layer: it may provide terminology, business background, and facts unavailable in source, but cannot override Rules, command permission, Workflows, or source evidence.
- Learning agendas, source/delta analysis, independent knowledge review, pattern normalization, project maps, and authority extraction now receive a snapshot of user-maintained Rules and Workflows. Rules constrain inference; Workflows can no longer be incorrectly persisted as source patterns or authority rules.
- Learning prompts now receive a minimal projection of user-maintained resources without timestamps or script metadata, avoiding irrelevant context growth.

### Fixes

- Moved persistent `skills-seed log` run records from disposable `.skills-seed/runtime/journal/` to `.skills-seed/store/journal/` and removed the deprecated change-summary fallback, so runtime cleanup no longer loses history.

## [v0.20.19]

### Fixes

- Split runtime records out of change summaries and store them under `.skills-seed/runtime/journal/`; `skills-seed log` now prefers this runtime record layer.
- Workspace-root `log` now merges child-project runtime records and prints them in reverse chronological order, so child details are no longer hidden behind the root summary.
- `learn`, `generate`, and `sync` now pass run scope explicitly instead of inferring it from project mode, reducing mixed root/child record writes.

## [v0.20.18]

### Fixes

- Tightened the optional-context wording for `user_context`; when it is absent, prompts now say so explicitly instead of implying an unprovided user context exists.
- Added one-to-one focus constraints to the current-code batch contract so every input focus is returned and validated independently instead of silently allowing missing or reused focus IDs.
- Added matching prompt, schema, and regression updates so this contract stays consistent across the chain.

## [v0.20.17]

### Fixes

- Added a one-to-one structured constraint to `learning-delta-pack-analyze` so `knowledge_changes` is narrowed by input focus IDs, reducing the chance of missing a focus during incremental analysis.
- Tightened the delta prompt wording to require one decision per input focus, including `no_change`.
- Added regression coverage for the delta schema and prompt rendering so the contract does not regress back to an underspecified batch shape.

## [v0.20.16]

### Fixes

- Added `skills-seed clear runtime` to clean runtime data under `.skills-seed/runtime`; by default it only clears runtime and leaves store/cache untouched.
- Added a configurable runtime pre-clean step for reanalysis. It is enabled by default, but conservatively skipped on resume paths to avoid deleting data that is still being restored.
- Clarified the boundary between terminal progress output and runtime artifacts, reducing confusion when logs, prompts, and AI results are mixed together.

## [v0.20.15]

### Fixes

- Changed `preview files` to write a Markdown review page under `.skills-seed/runtime/preview/files/`, while the terminal prints only the report path and marks it as deletable for manual review of the full file scope.
- Standardized the workspace child-step prefixes to “Learning / Generating” so live progress is clearer and runtime prompts do not mix Chinese and English.
- Unified AI runtime prompt prose to English while keeping final Skills output language controlled by configuration, so prompt language and output language stay separate.

## [v0.20.14]

### Fixes

- Fixed lost learning summaries when `sync` resumes only the remaining post-analysis stages. Pattern found/saved counts and the original change scope are now persisted with the recovery state, so resumed completion no longer reports zeros or skips generation as if nothing changed.
- Added one-to-one structured constraints to authority extraction: every authority section in the current input must return a coverage receipt, preventing missing sections from failing later during authority-rule and project-map refresh.
- Added regression coverage for resumed learning summaries, command-state commit summaries, and authority-section Schemas, with synchronized Wiki updates.

## [v0.20.13]

### Fixes

- Fixed `patterns update` missing from project-runtime detection; the command now loads the project container correctly in an initialized repository.
- Added a startup-detection regression test for `patterns update` so command help, runtime initialization, and execution remain aligned.

## [v0.20.12]

### Changes

- Added one-to-one structured constraints for independent knowledge review: the current candidate IDs become a dynamic enum, the decision count must equal the candidate count, and local validation still rejects duplicates, omissions, and unknown IDs.
- Clarified that `business_method` and `revision` must be sibling fields inside each decision object, preventing malformed nesting that causes strict parsing failures.
- Reduced generated Skill development-focus entries to a primary reference and representative evidence entry, limiting context growth caused by overlapping keywords.
- Clarified the responsibilities of `project-spec`, business patterns, and the capability entry index, with synchronized bilingual prompt, configuration, Wiki, and regression-test updates.

## [v0.20.11]

### Changes

- Improved Agent failure diagnostics by archiving the output Schema, error cause, and complete manifest, and showing the diagnostic location in retry messages.
- Generate runtime structured-output contracts according to Agent capabilities; workspace profile and specification Schemas now constrain project IDs to the currently valid set, reducing invalid output during recovery and cross-project routing.
- Added bilingual regression coverage for retry reasons, diagnostic archives, and workspace project-ID constraints.

## [v0.20.10]

### Changes

- Strengthened the current-code evidence-focus pipeline: the agenda now organizes reusable source responsibility boundaries, while unassigned paths use configurable coverage-safety batches; terminal output distinguishes development focuses from coverage batches.
- Improved interruption recovery: the agenda is persisted immediately after planning, and the resume fingerprint binds only the analysis scope, plan contract, and explicit forced reruns, so unrelated configuration changes do not trigger replanning.
- Improved Rule, Workflow, project-focus, and capability-entry generation routing with incremental optimization, progressive loading, and expanded bilingual Wiki, configuration, and quality-lab regression coverage.

### Fixes

- Fixed boundary validation for agenda coverage receipts, empty candidate IDs, focus-level knowledge review, and structured-output contracts to keep invalid knowledge out of the pattern store.
- Clarified that local source-analysis context preparation does not call the AI, and aligned terminal, runtime-state, and recovery wording across locales.

## [v0.20.9]

### Changes

- Added real download progress to `skills-seed update`: the download stage shows bytes downloaded, total size, and percentage while retaining animated lookup, verification, and installation stages.
- Added a two-minute timeout for self-update network requests and documented inheritance of `HTTPS_PROXY`, `HTTP_PROXY`, and `NO_PROXY`; unreachable networks no longer wait indefinitely.
- Updated the bilingual command reference, Wiki, and CLI help with the download source, proxy configuration, progress display, and timeout behavior.

### Fixes

- Fixed the download stage showing only a spinner with no indication that bytes were still transferring; progress events are throttled by time and byte thresholds to avoid terminal churn.

## [v0.20.8]

### Changes

- Added recoverable selective knowledge reset: `skills-seed reset all` clears all relearnable knowledge, while `skills-seed reset patterns rules workflows` resets selected resource sets. Reset resources move into a timestamped backup while config, durable Context, and generated output remain intact.
- Standardized `reset` on concise positional scopes, removing the redundant `--all`, `--patterns`, `--rules`, and `--workflows` flags. Updated bilingual CLI help, command references, Wiki pages, and the global CLI Skill guide.

### Fixes

- Resetting patterns now also removes dependent project profiles, file snapshots, resumable checkpoints, and learning history, so the next `sync` relearns from clean knowledge rather than reusing stale analysis state.
- Added localized validation for unknown or duplicate scopes, mixing `all` with another scope, and conflicts with initialization flags, preventing ambiguous reset behavior.

## [v0.20.7]

### Changes

- Added `skills-seed update`: downloads the current platform asset from the official GitHub Release, verifies `checksums.txt`, and updates the installed CLI. It supports `--version` and never reads or modifies project `.skills-seed` state.
- Added CLI-update routing, boundaries, and recovery guidance to the global `skills-seed-cli` operation Skill, command reference, Wiki, and quick start. Normal installation and future updates no longer require Go.

### Fixes

- Added safeguards for release-asset naming, checksum failure, missing assets, malformed archives, and unsupported platforms so a failed update preserves the existing executable.

## [v0.20.6]

### Changes

- Moved generated-Skill audit manifests out of Agent-consumed directories into `.skills-seed/runtime/generated-skills/<target>/manifest.json`. Manifests now record the actual output path while continuing to hash every generated file, so runtime metadata does not pollute generated Skills.
- Reworked the bilingual Wiki into a task-oriented operating manual with Command Workbench, Knowledge Maintenance, and Learning Failures and Manual Repair paths, plus consistent Next, Related, and Language navigation.
- Broadened the global `skills-seed-cli` trigger description. Natural-language operations for initialization, learning, sync, generation, inspection, and Pattern, Rule, or Workflow maintenance now match without requiring an exact CLI subcommand.
- Defined Workflow script ownership and path bases: scripts belong in the owning `.skills-seed/workflows/<id>/scripts/`; workspace workflows use workspace-root-relative paths, while project and child workflows use target-project-root-relative paths. Generation projects scripts to `scripts/workflows/<id>/`.

### Fixes

- Fixed the global CLI Skill failing to match natural-language maintenance requests such as adding a Workflow or revising a Rule, and standardized its incremental file-preview examples.

## [v0.20.5]

### Fixes

- Fixed strict Codex structured-output providers rejecting JSON Schemas with optional fields. Codex now uses a general strict-schema projection that recursively completes object `required` lists, preserves optional DTO semantics with nullable values or empty collections, and aligns optional enums with `null`.

## [v0.20.4]

### Changes

- Upgraded authority synchronization to a complete two-stage extract-and-independent-review pipeline. The review Agent rereads only the same user-instruction sources and first-pass candidate, then returns a complete replacement set against the immutable section catalog; local code continues to validate source, section, scope, and command policy.
- Final Skill development-focus routing now filters by known changed paths before supplementing request semantics. Multiple matches require reading every matching reference and resolving ownership from evidence; unresolved ambiguity is reported explicitly.

### Fixes

- Fixed unconditional “current code wins” guidance in entry Skills overriding explicit user authority. Explicit rules now define editable boundaries and command permissions; code only corrects a stale source-learned summary.
- Fixed build, CI, and automation files being treated as authority for command permission, and “the user runs it manually” being projected as `requires_authorization`. Automation files no longer independently grant command permission, and the generated entry explicitly defines `forbidden`, `describe_only`, `requires_authorization`, and `allowed`.
- Fixed temporary coverage focuses appearing in long-lived development navigation and equivalent authority-rule deduplication dropping distinct constraints.

## [v0.20.2]

### Changes

- Simplified the capability-entry contract in independent knowledge review: a complete `business_method` sets or replaces the entry, while omission removes it. This eliminates contradictory state/object output combinations. The review prompt now requires opening an exactly defined entry from the directly related source chain and retaining its full signature, prerequisites, and result semantics.

### Fixes

- Fixed valid reusable entries being rejected when candidate evidence is in a caller while the capability definition is in a directly related implementation. Local validation still requires a complete capability contract and safe project-relative location; independent source review confirms semantic relevance.
- Fixed retryable Claude/Codex failures being recorded as `ERROR` while displaying only truncated raw JSON. Structured-output Schema retry exhaustion is now recognized, and localized causes, invocation details, and raw archive paths are preserved for terminal and structured-log diagnostics.

## [v0.20.1]

### Changes

- Broadened project and workspace Skill frontmatter triggers. Descriptions retain the project name as a scope signal and cover requirements, debugging, business flows, API and data contracts, configuration, module boundaries, Rules/Workflows, generated artifacts, impact analysis, and verification without narrowing first-match behavior to the project's language.
- Added a configurable frontmatter contract to `.test/quality`, independently scoring the pre-load `name` and `description` for trigger coverage, naming, and length. The scoring engine contains no project-, language-, framework-, or business-specific decisions.
- Moved generated user Rule projections to root-level `rules/` beside `workflows/`, updating generation plans, links, documentation, and regression coverage.

### Fixes

- Fixed broken authoritative-file symlinks being mislabeled as a failure to get the current directory during project preparation. Errors now retain the authority source path and original cause with locale-specific stage context.
- Fixed independent knowledge review rejecting a complete capability entry when its location was already recorded by the candidate itself but not duplicated in ordinary evidence locations. Locations outside the candidate boundary remain rejected.

## [v0.20.0]

### Changes

- Rebuilt the knowledge-production pipeline around `docs/ULTIMATE_GOAL.md`, separating authority extraction, project-map refresh, source-evidence learning, independent review, global normalization, and final Skill projection. Production logic and prompts contain no project-, language-, framework-, or quality-fixture-specific decisions.
- Upgraded learning agendas to evidence focuses: every locally eligible candidate reaches planning, the Agent groups evidence by source responsibility and decision boundary, and explicit skip receipts account for omitted inputs. Current analysis and diff learning now share structured context, evidence ownership, and strict output contracts.
- Reworked independent knowledge review into a serial focus-level pipeline. Candidates from one focus stay in one Agent call, every completed focus is checkpointed immediately, and one global cross-focus normalization pass runs only after all focuses succeed. Fixed-size candidate batching was removed.
- Added complete project Rule maintenance and generation. Rules and Workflows now use `.skills-seed` as their single source of truth and consistently accept `--content`; same-name input is incrementally optimized against existing content by a dedicated prompt, while `--overwrite` remains the only full replacement path.
- Reworked generated Skill knowledge boundaries and progressive loading so authority constraints, source knowledge, capability entries, user Rules, and Workflows are projected separately. Removed source-inferred test/deployment procedures, redundant validation matrices, and repeated aggregate content, and added delivery-readiness checks plus a generation manifest.
- Expanded `.test/quality` into a stable 100-point quality evaluation with a generic multi-domain fixture and gates for authority coverage, capability entries, architecture relations, evidence links, progressive loading, output stability, and production-prompt independence. All evaluation resources remain under `.test/quality`.
- Unified Claude/Codex structured-task execution, DTO schemas, prompt input files, and output archives. Authority sections, learning focuses, knowledge review, and normalization now use validated one-to-one receipts while local code retains deterministic ownership and evidence checks.
- Updated the eight-stage terminal pipeline and bilingual i18n to show candidate preparation, agenda focuses, isolated analysis, focus-level review, knowledge storage, authority extraction, project mapping, and Skill readiness. CLI runtime errors now print one locale-specific prefix.

### Fixes

- Fixed sync failures caused by learning skip receipts referencing unknown paths and authority rules referencing empty or unknown source sections by validating deterministic input collection and structured ownership at their source boundary.
- Fixed independent review accepting irrelevant revisions, relying on an implicit business-method `keep`, retaining incomplete capability receipts, or preserving unsupported security, atomicity, ordering, and consistency guarantees.
- Fixed key API and project constraints being buried in profile summaries, mechanically clustered business routing, self-referential or invalid module dependency paths, misleading capability indexes, and repeated reference loading.
- Fixed workspace-root Rules requiring artificial multi-project impact, same-name Rules/Workflows rejecting incremental updates, and Agent-inferred scope expansion.
- Fixed command permissions conflicting with Workflow safety boundaries, source behavior being rendered as a user procedure, and generated directories feeding back into authority learning.
- Fixed incompatible command-state schemas deleting recovery data automatically. The checkpoint is now preserved and reported explicitly so the user can decide whether to run `sync --restart`.
- Fixed Cobra's hard-coded English `Error:` being printed alongside the application-localized error; Chinese now prints only `错误:` and English only `Error:`.

## [v0.15.5]

### Changes

- Relaxed the user workflow optimization template so workflow bodies use task-appropriate Markdown structure instead of forcing fixed sections or requiring every workflow to include Validation / rollback content.
- Updated workflow command documentation, configuration documentation, prompt documentation, and the CLI Skill reference to clarify that workflow body structure can vary by task and validation steps are kept only when relevant.

### Fixes

- Fixed same-name workflow merging treating section names, optional sections, or flexible document content formats as conflicts. When new input relaxes or narrows formatting requirements, the workflow body is updated instead.
- Fixed missing `--name` workflows failing with an unsafe-title error when the AI generated a non-ASCII title. The title remains the display name, while the safe ID falls back to a stable hash from the user input.
- Fixed workspace-mode prompts that still referenced the old `skills-seed add` command, standardizing them on `skills-seed workspace add`.
- Fixed workflow summary extraction using short label lines such as "Applicable scenarios:" as the summary.

## [v0.15.4]

### Changes

- Reworked current-code focus analysis into independent runtime calls with shared runtime context from agenda planning, avoiding context growth from reusing one analysis conversation across serial batches.
- Added AI optimization for current-learning pattern merging: AI only returns source ownership and canonicalization proposals, while the local normalization service still hydrates fields, recovers coverage, validates strictly, checkpoints, and stores patterns. Invalid or failed AI output falls back to deterministic local normalization.
- Tightened generated Skill templates and learning prompts so business/category references route by topic instead of printing long pattern summaries, and source-learned observations are not presented as authoritative hard rules or security guarantees.

### Fixes

- Fixed slow and repetitive current-learning focus analysis caused by unclear new-session versus reused-session behavior across batches.
- Fixed source observations such as `html.UnescapeString` being learnable/renderable as an XSS mitigation claim.

## [v0.15.3]

### Changes

- Workspace profile/spec Agent output schemas now dynamically constrain project IDs from the current workspace config. `project_id`, `from_project_id`, `producers`, `consumers`, `affected_projects`, and `project_ids` can only use configured child project IDs.
- `learning.current.structural.provider: auto` now prefers CodeGraph and falls back to embedded tree-sitter when the CodeGraph command or index is unavailable. Explicit `provider: codegraph` still requires CodeGraph.

### Fixes

- Fixed workspace relationship learning where the root workspace name could be emitted as a child project ID, causing errors such as `unknown project "ntls-workspace"`.
- Fixed GitHub CI failures when the runner does not have the `codegraph` command installed, affecting project-profile symbol verification and generated Skill evidence filtering tests.

## [v0.15.2]

### Changes

- Adjusted workspace `sync` so each child project completes `learn current` and its own Skill generation before the workspace root Skill is generated after all children and workspace-level artifacts finish.
- Improved workspace sync progress output to reduce noisy concurrent child logs while keeping the active child project, step, and elapsed time visible on the refresh line.
- Moved current-learning pattern curation from an Agent prompt to deterministic local normalization, merging, and validation. Removed the `learning-pattern-curate` prompt and `--curation-output` debug path to reduce AI round trips and schema drift risk.
- Improved generated Skill quality by merging duplicate patterns, preferring repository-backed validation commands, producing deterministic testing coverage gaps, and hiding empty Common Utilities sections.

### Fixes

- Fixed learning failures where already-valid Agent JSON was repaired first, causing nested objects to be extracted as top-level results and raising errors such as `unknown field "needed"` or `unknown field "profile_refresh_recommended"`.
- Upgraded `github.com/silaswei-io/jsonrepair-go` to `v1.1.2` and added a valid-JSON fast path in the local JSON parsing entrypoint so normal structured output is parsed strictly as returned.
- Fixed workspace resume output/state alignment so resumed child-project flows no longer look like a fresh terminal run while reusing prior child learning memory.

## [v0.15.1]

### Changes

- Simplified Agent model configuration to only `agent.model` and `init --agent-model`; an empty value inherits the local Agent CLI default model, avoiding profile, effort, budget, or provider-specific configuration.
- Unified Claude and Codex calls so `agent.model` becomes the native `--model` argument. Interactive init asks for the model only in advanced settings and shows the effective source in the summary.
- Newly initialized workspace children now inherit the root `agent.model`, keeping low-cost model settings consistent across multi-project learning.
- Updated config templates, README, command docs, and configuration docs to clarify that accepted model-name formats are defined by the selected Agent CLI.

### Fixes

- Removed draft config leftovers for `agent.profile`, `agent.effort`, `agent.max_budget_usd`, and `agent.provider_options` when config files are saved, preventing unpublished fields from lingering.
- Fixed test coverage and stale imports after the Agent factory signature began carrying runtime model options.

## [v0.15.0]

### Changes

- Rebuilt current-code learning as independent runtime calls: candidate narrowing, learning agenda planning, evidence-focus analysis, incremental diff analysis, and project-profile sync now run as single structured calls, with cross-stage context passed explicitly through runtime files to avoid oversized conversation state.
- Reworked the learning prompt architecture with consistent `learning-*` and `core-*` names, stronger requirements for source evidence, business patterns, code patterns, boundary statements, recall-first discovery, and anti-generalization. Removed obsolete stateless learning, legacy analysis-unit prompts, and non-core fix/check/review/history paths.
- Added a shared JSON parsing utility for Agent structured output. Agent responses now extract and repair JSON from text before strict schema parsing, tolerating Claude/Codex responses wrapped in Markdown code fences, prefixed explanations, or minor JSON formatting issues.
- Consolidated internal package boundaries: removed ambiguous `internal/pkg`, moved terminal logging/progress to `internal/terminal`, moved project path handling to `internal/projectpath`, moved source classification to `internal/sourcecode`, and merged learned-knowledge presentation subpackages into `internal/knowledge`.
- Raised the Go module version to `go 1.26` and updated configuration, command, prompt, and Skill-template documentation.

### Fixes

- Fixed learning failures when an Agent succeeded but returned structured JSON inside normal text or Markdown JSON code fences.
- Fixed delayed terminal stage reporting, long silent AI candidate-narrowing periods, and indirect failure diagnostics.
- Fixed incremental and workspace learning issues around focus numbering, duplicate focuses, project-profile refresh, and unclear global curation boundaries that could cause repeated analysis or coverage regressions.
- Fixed generated Skills using non-i18n coverage warnings, overstating learned results as authoritative hard rules, and drifting between template documentation and code structure.
- Removed inaccurate token cost/usage calculation and related redundant state to simplify terminal output and runtime architecture.

## [v0.14.2]

### Changes

- Unified Agent CLI retry execution so Claude and Codex share retry reporting, recovery progress, and retryable-output detection.
- Reduced Agent token-usage reporting to token counts only; terminal output, diagnostic fields, and runtime manifests no longer include cost details.
- Improved workspace relationship candidate normalization: configuration remains the source of project identity, while project path aliases, external system names, and invalid paths from AI output are normalized or dropped before strict validation.

### Fixes

- Fixed workspace profile learning failing when platform names, registry names, Jenkins URLs, or missing root paths were emitted in `shared`/`contracts`/`infra`.
- Fixed duplicate workspace default/impact routes, unknown projects caused by child path aliases, and incomplete consumer/producer merging for workspace paths.
- Fixed generate guidance when saved workflows exist but no learned patterns have been stored.

## [v0.14.1]

### Changes

- Removed the low-quality `local`/`hybrid` learning backends that added disproportionate architectural complexity. Current-code learning, Git-history learning, project profiling, and pattern curation now share one Agent workflow, while CodeGraph remains available for structural source analysis and symbol validation.
- Modeled repository engineering rules as source- and evidence-backed knowledge, extracting actionable rules from repository instruction files and keeping them distinct from source-learned patterns in generated Skills.
- Refactored workspace profile and specification boundaries: configuration owns project identity, while the Agent owns relationship facts and candidate guidance. Project references are now typed, and system rules, user rules, and inferred guidance have explicit semantics.
- Unified workspace child Skill target resolution so learning and generation share configuration lookup and legacy default-path normalization.

### Fixes

- Fixed local learning causing nil-pointer crashes, producing only a few low-quality patterns, and weakening history learning semantics; removed the associated local analyzer, deterministic curation, and redundant source-collection code.
- Fixed recovery state losing hash algorithm, timestamps, provenance, selection reason, and analysis status by persisting complete file-analysis records for reliable resume behavior.
- Fixed changed workspace relationship fingerprints still skipping analysis, AI output replacing configured default routes or system rules, and unknown project references surviving until generation.
- Fixed child routes still targeting the legacy `skills-seed-skills` directory, rule evidence escaping the project root through symlinks, and Go modules without test files missing a baseline compilation-check command.

## [v0.14.0]

### Changes

- Added `learning.backend: local|hybrid|agent`. The default `hybrid` backend uses CodeGraph for local unit planning and deterministic pattern discovery, sending only uncovered files and contested curation candidates to the Agent. `local` creates no Agent during learning, while `agent` preserves the full AI workflow.
- Consolidated local source facts behind a shared `SymbolCollector`: `auto`/`codegraph` prefer and maintain CodeGraph, while `auto` falls back to tree-sitter only when CodeGraph is unavailable. Local patterns require repeated source-backed signals.
- Split current-pattern curation into deterministic and ambiguous candidates. Ambiguous candidates use Agent batches of at most 25, each batch is checkpointed independently, and all decisions share final ownership normalization, coverage validation, and one atomic store mutation.
- Reduced `learn history` to fully local historical evidence enrichment. It correlates Git change paths with source evidence on existing patterns and records commits, first/last seen times, and co-changed paths idempotently, without asking an Agent to synthesize new patterns.

### Fixes

- Fixed incompatible recovery state being reused after backend changes, old checkpoint schemas blocking a new run, and newly initialized workspace children not inheriting the root learning backend.
- Fixed local learning still requiring a configured Agent provider or CLI, and project/workspace profile paths still reaching an Agent in local mode.

## [v0.13.12]

### Changes

- Consolidated CodeGraph index lifecycle, structural context, and source-symbol resolution into shared infrastructure. `auto` now uses and maintains CodeGraph consistently, embedded tree-sitter is selected only through an explicit `treesitter` provider, and gotreesitter was upgraded to eliminate stack overflows on deeply nested syntax trees.
- Refactored current-code and workspace learning into stateful run objects. Analysis-unit results are checkpointed batch by batch, resume starts at the first unfinished unit, and project logs, worker log scopes, and concurrent workspace errors retain their originating project.
- Delayed file-fingerprint and source-snapshot commits until every unit, project-profile update, pattern curation, and pattern-store write succeeds, preventing interrupted results from being marked as learned.
- Added candidate-bound curation decision checkpoints and `sync --resume --curation-output` for importing existing Claude/Codex structured archives. Local validation or storage failures now replay completed curation without another AI call or token cost.
- Unified source-location validation behind a selectable symbol resolver so generation reuses the same CodeGraph/tree-sitter fact catalog as learning and validation.

### Fixes

- Fixed AI curation assigning one source to kept, merged, and dropped decisions simultaneously, producing duplicate ownership, duplicate drops, or coverage gaps. Same-ID outputs own their source, unresolved conflicts use deterministic local recovery, and final strict validation remains authoritative.
- Fixed workspace child failures being replaced by sibling cancellation errors, final project errors missing from scoped logs, worker goroutines losing log scope, and completed projects repeating file selection, planning, and analysis on the next run.
- Fixed incomplete analysis plans advancing to project-profile sync, partial unit completion committing file state, and incompatible command parameters reusing stale recovery plans.
- Fixed file selection and analysis planning being unable to read path-referenced runtime inputs or necessary repository source, plus duplicated source parsing and inconsistent symbol verification during generation.

## [v0.13.11]

### Changes

- Reworked the generated-Skill knowledge model into explicit user/built-in rules, source-backed reusable solutions, and weak-evidence observations. Entry Skills now cover debugging, testing, API work, plugins, database migrations, and architecture analysis, with compact on-demand routing for long references, validation strategy, business entries, and source locations.
- Consolidated generator, knowledge, domain, and template ownership. Removed duplicate Claude/Codex project templates, string-guessing rule softening and business grouping, and generator dependencies on Agent DTOs; project profiles, pattern evidence, business entries, and validation commands now render from typed local models.
- Reduced `learn current` semantic curation to a minimal AI contract: the Agent owns canonical text, confidence, and real `source_ids`, while examples, evidence, business methods, frequency, provenance, and statistics are restored locally from inputs. Only unclassified candidates use deterministic local recovery, replacing full expensive curation retries.
- Marked file selection, analysis-unit planning, and pattern curation as self-contained prompt-only tasks. Claude disables repository read tools when all required input is already present, while code analysis and project profiling retain read-only source tools.
- Agent runtime archives now preserve every invocation attempt independently and record input, output, cache, and cost usage in manifests. Console output separates uncached tokens from total context processed, and failed invocations contribute to totals.
- `learn current` now reports “AI curation → curation validation → pattern-store write” explicitly, and learner APIs use the accurate `CurateAndSavePatterns` name instead of presenting a long AI call as local persistence.
- Generated Skills now centralize learned validation commands in `references/validation.md` and local test facts in `references/testing.md`. Go test matrices are derived deterministically from real `go.mod` and `_test.go` files, including each module's workdir, command, test count, and source evidence.
- The release script retains Go tests, vet, staticcheck, and build gates but no longer runs an external shell quality case or exposes the related `--skip-quality` branch.

### Fixes

- Fixed `error_max_structured_output_retries` being reported as an API rate limit, 30-minute deadlines surfacing only as `signal: killed`, and retry attempts overwriting earlier runtime evidence.
- Fixed invented curation source IDs causing a full AI retry, unknown dropped entries corrupting coverage, and one candidate appearing in both a canonical pattern and `dropped` and failing storage. `compact --ai` remains strict.
- Fixed completed analysis units being rerun after failures during project-profile sync or pattern curation. Resume state now keeps complete analysis output and profile-commit status so `sync --resume` continues at the unfinished curation/persistence stage.
- Fixed generated Skills containing zero-evidence claims, duplicate patterns, empty project rules, no validation closure, long references without contents, local learned observations rendered as hard constraints, and business entries grouped under generic directory names.
- Fixed validation-command classification accepting deployment/startup commands, path cleanup and business routing relying on language/framework special cases, and evidence ordering disagreeing with the selected primary source.
- Fixed validation matrices presenting business source locations as command evidence, unscoped `jzero gen` commands being associated with unrelated business functions through semantics alone, and validation content drifting across the entry, spec, and overview.
- Fixed workspace child routes still targeting legacy `skills-seed-skills/SKILL.md`, entry Skills duplicating every business-detail link, and learned patterns overstating Base64 and other encodings as secure storage or transport.

## [v0.13.10]

### Changes

- Claude and Codex now use DTO-generated JSON Schema for native structured output. Parsing is consolidated around `jsonrepair-go` syntax repair followed by strict DTO decoding, with empty Agent results, unknown fields, and invalid structures rejected consistently.
- Refactored `learn current` into clear preparation, change detection, file selection, unit analysis, progress, and persistence responsibilities. Recovery state now records an invocation fingerprint, schema version, and artifact-commit marker so incompatible runs cannot reuse old plans or persist learned output twice.
- Added source-level pattern evidence validation and curation hydration for current-code learning, checking files, symbols, lines, examples, and provenance before recalculating frequency and confidence from canonical evidence.
- Added table/JSON summaries and detail inspection through `workflow show`, workspace-child queries, conflict handling, and stable suffixes for generated-name collisions. Workflow documents and scripts now use generated-Skill templates and transactional directory output.
- Added `cli-skills install|uninstall` so skills-seed fully generates and manages the global `skills-seed-cli` operation Skill, using CLI version and prompt/skills template fingerprints to detect stale installations.
- Generated Skills now exclusively own their configured output directories and publish complete trees through sibling staging, persistent transaction records, target locks, pre-publish path validation, and rollback. Default paths are now `<project-name>-dev` and `<workspace-name>-workspace-dev`, with legacy workspace output cleaned up.
- Completed bilingual i18n coverage for user-facing errors, command indexes, workspace fallbacks, weak-evidence hints, and auto-fix patch headers. Workflow documents, Git hooks, and prompt scaffold cleanup now use embedded templates as their single source.

### Fixes

- Fixed interrupted `learn current` runs potentially losing completed units, persisting patterns/profile twice, reusing state from incompatible arguments, or swallowing history-learning and fingerprint-commit errors.
- Fixed concurrent analysis progress inconsistencies in completion counts, running-unit labels, and stable ordering, while preserving original plan order when merging batch results.
- Fixed directory generation and snapshot replacement leaving partial output, publishing after target boundaries changed, or failing to recover an interrupted publish.
- Fixed Chinese workspace fallback rules leaking into English Skills, AutoFix message template parameters remaining unexpanded, and seed-context default scaffold text drifting from its source templates.

## [v0.13.9]

### Fixes

- Agent CLI retryable rate-limit or overload errors now print a stable terminal retry notice with the wait duration and extracted API reason, so the concrete cause is not lost when dynamic progress lines refresh.
- Claude / Codex retryable call failures no longer print as final “CLI call failed” warnings, avoiding misleading output after a later retry succeeds during AI file selection.

## [v0.13.8]

### Changes

- Added shared abstraction-level rules to pattern learning, curation, and current-code analysis prompts, consistently separating facts, local implementations, project patterns, and workspace rules so weak facts or code summaries are less likely to enter the pattern store.
- Expanded current-code learning, project profile, workspace profile, workflow optimization, and fix-generation prompts with stable ordering, evidence boundaries, and abstraction-level guidance for more repeatable and routeable outputs.

### Fixes

- Runtime prompt and Agent output archives continue to use second-level timestamps, with an incrementing same-second sequence appended to avoid debug-file overwrites without introducing microsecond or nanosecond filenames.
- Fixed `NameWithID` so explicitly supplied runtime IDs no longer consume an automatic ID sequence value, preventing meaningless gaps in later generated runtime filenames.
- User-defined pattern prompts no longer append code-learning-specific abstraction rules, preventing manually entered conventions without source evidence from being treated as invalid learned-code patterns.

## [v0.13.7]

### Changes

- Init prompts and default config templates now explain how to choose `learning.current.mode` and `learning.current.scope`, making `normal` / `flow` the clearly recommended stable default while documenting when `fast`, `deep`, `domain`, and `module` fit.
- Configuration docs now expand the learning-mode and analysis-unit scope guidance so users can choose between long-lived domain rules, stable workflow-level splits, and module-oriented repositories.
- Analysis-unit planning and current-code learning prompts now require the model to follow the active mode / scope exactly, reducing blended decisions across learning modes or split strategies.

## [v0.13.6]

### Fixes

- Runtime AI output contracts now require a final self-check for both JSON parseability and target-language consistency. If any natural-language field does not match `skills.locale`, the model must translate or rewrite it internally before returning, preventing Chinese learned patterns from leaking into English Skills.
- The language self-check applies only to user-facing natural-language fields; verbatim code snippets may preserve source comments and string literals when the task requires exact evidence.

## [v0.13.5]

### Changes

- `learn current` / `sync` AI file selection now detects overbroad `include` results in large candidate sets. When a model returns an oversized directory or glob, explicit `selected_paths` are preferred; otherwise only files with structural signals such as entries, orchestration, services, models, config, or middleware are kept, preventing large projects from expanding back to whole-package learning.
- The current-code batch learning prompt now uses a reusable appended pattern-evidence fragment and tighter candidate-admission, evidence-snippet, profile-delta, and validation-command rules, reducing weak facts, unconfirmed paths, and oversized examples in patterns and project profiles.
- Generated Skills validation matrices now show only commands that can be mapped from evidence to a concrete change scope. Other learned commands remain as confirm-before-running entries instead of being promoted as precise validation advice.
- The README now includes a medusa-demo real-project case entry, with a dedicated case-study document explaining how the default `sync` output complements hand-written task Skills and where its value comes from.

### Fixes

- Project-profile cleanup now removes placeholders such as `unconfirmed`, `unknown`, and `待确认`; generation drops modules and utility methods without real paths so `project-spec`, module indexes, and utility indexes are not polluted by unverified locations.
- The appended output-contract template now states JSON string escaping requirements explicitly, preventing invalid escapes such as `\s` or `\ ` in code snippets or regex-like text.
- Runtime prompt slugs no longer repeat overlapping batch labels, so `pattern-learn-current-batch` plus `batch-008` produces a stable, shorter runtime slug.
- Added prompt-template documentation covering loader templates, append templates, and production callers to reduce maintenance risk when future prompt compression work happens.

## [v0.13.4]

### Changes

- `learn current` / `sync` file selection and analysis-unit planning now prefer CodeGraph structural context; missing or unhealthy indexes are initialized, synced, or repaired automatically, and embedded tree-sitter is used only when CodeGraph is truly unavailable.
- Analysis planning and project-profile prompts no longer inline full candidate/focused file lists. Path lists are deduplicated, sorted, written to runtime input files, and referenced from prompts by path and count to reduce large-repository prompt noise.
- File selection, analysis planning, and current-code learning prompts now include stable decision rules. The final JSON output contract also adds generic stable-ordering guidance to reduce drift for identical inputs.

### Fixes

- Removed fixed-count budget leftovers from AI file selection so the final scope is driven by relevance recommendations plus local validation rather than an accidental fixed file count.
- Simplified console output for local filtering, AI file selection, and fingerprint commit planning so it focuses on source, filtered, and final counts while detailed diagnostics stay in runtime logs.
- Split pre-selection structural context collection into a dedicated boundary, preventing tree-sitter from scanning the whole repository without explicit seeds and making structural-context propagation testable.

## [v0.13.3]

### Changes

- Changed AI file selection for `learn current` / `sync` to write the full candidate file list and metadata into runtime, letting AI recommend relevant files from paths, status, size, and kind while removing the gotree structural-index and candidate-confirmation stages.
- Tightened language-configuration ownership: `locale` now only controls tool output, config templates, and seed-context templates, while `skills.locale` controls runtime AI output contracts, persisted learned content, and generated Skills language to prevent tool language from mixing with Skills content language.
- Added `AGENTS.md` to ignore rules and removed it from repository tracking so local Agent project memory does not enter the remote source repository.

### Fixes

- Removed file-selection DTO fields, command helpers, test fixtures, and prompt wording left behind by the gotree structural-index path, reducing drift between runtime prompts and Go DTOs.
- Consolidated generated skill naming and workspace child skill-path resolution, avoiding duplicated generator/workspace naming logic and preventing workspace learning input collection from creating default child configs while reading.

## [v0.13.2]

### Fixes

- Cleaned up unused functions, ineffective appends, simplifiable struct conversions, and redundant formatting calls reported by `staticcheck`, allowing `staticcheck ./...` to run as an effective quality gate.
- Migrated bbolt lock-timeout checks to the new `go.etcd.io/bbolt/errors` error variables instead of the deprecated `bolt.ErrTimeout`.
- Removed unused test helpers and legacy render context types to reduce noise for future refactors.

## [v0.13.1]

### Changes

- Split `learn current` / `sync` file selection into clear stages: local filtering, gotree structural indexing, gotree file confirmation, AI file selection, and AI analysis-unit selection. Console progress now shows only important stages, while detailed metrics live in logs and the unified summary.
- AI file selection for large repositories now uses a gotreesitter structural index to produce high-value entry candidates instead of sending oversized file trees to the Agent, reducing large swings in analyzed file counts across runs.
- Runtime AI JSON output contracts are now generated from Go DTOs, removing hand-written JSON field descriptions that could drift from parser structures.
- Moved init-generated long-lived context templates to `embedfs/templates/seed/context/`, keeping runtime prompts, seed templates, and generated Skills templates under clearer ownership boundaries.

### Fixes

- Fixed JSON field contract drift across learning, profile, generation, and workspace prompts, including validation-command evidence, profile deltas, location fields, and batched unit output.
- Fixed resumable analysis-plan console summaries to report source files, local-filtered plan inputs, files sent to AI selection, files finally selected by AI, pending analysis files, and analysis units.
- Kept `jsonrepair-go` as the generic JSON repair layer while removing extra patch-style compatibility parsing; malformed output is now addressed at the prompt/contract source.

## [v0.13.0]

### Changes

- Consolidated runtime AI prompt templates into English-only source templates and removed separate `.en-US` runtime variants, reducing drift between Chinese and English prompt copies.
- Clarified that `skills.locale` controls AI learning output, generated Skills, and persisted natural-language content; runtime prompts now use a shared output contract to require the target language while preserving code identifiers, paths, commands, and config keys.
- Removed deprecated workspace runtime prompt template paths. Workspace profile/spec learning continues through the loader prompt system, keeping long-lived context templates separate from runtime analysis templates.
- Updated the README, command docs, configuration docs, and template README with core features, `skills.locale` semantics, and the single-source runtime prompt rule.

### Fixes

- Fixed prompt loader fallback when Skills language is omitted: it now uses the built-in Skills locale instead of the tool UI locale, preventing a Chinese UI from accidentally changing AI output language.
- The appended output-contract template is now rendered with target-language rules, keeping final JSON constraints after user context while enforcing the configured output language.

## [v0.12.2]

### Changes

- Renamed the long-lived `.skills-seed/context/` files to `background.md`, `constraints.md`, `terminology.md`, and `workspace.md`, and updated the README, command docs, configuration docs, and context templates.
- Init now removes deprecated `project.md`, `rules.md`, `glossary.md`, and the old `.skills-seed/prompts/` directory so legacy prompt scaffolding no longer participates in runtime context composition.
- Generated output now softens weak-evidence or local patterns into verification hints and emits coverage warnings for thin business groups, reducing the chance that a single observation becomes a hard rule.
- Tightened command architecture boundaries by adding `internal/service/syncflow` for the learn-then-generate sync use case; `sync` and `workspace` commands no longer depend sideways on other command packages.

### Fixes

- Reference generation now removes missing code snippets and treats likely non-project-relative references more conservatively, avoiding accidental removal of URLs, external identifiers, or descriptive text.
- Workspace context templates no longer write runtime placeholders or analysis-goal text, keeping them focused on long-lived editable project context.

## [v0.12.1]

### Changes

- Consolidated long-lived AI context created by `init` under `.skills-seed/context/`, adding `project.md`, `rules.md`, `glossary.md`, and workspace context files; runtime prompt rendering now merges the user-authored context fragments from that directory.
- Added candidate-admission budgets and current-change profiling to `learn current`, limiting new stored patterns by analysis unit, run, micro/minor change size, confidence, and routeable evidence to reduce fragmented rules from small edits.
- Added lifecycle fields to patterns, and made check, curate, generate, and statistics consume active patterns by default, leaving a clear boundary for stale, superseded, and deprecated pattern maintenance.
- Updated the README, command docs, configuration docs, and default config templates for the new project context directory and `learning.current.budget` settings.

### Fixes

- Fixed JSON-contract drift between learning/project-profile prompts and the Go data model by removing the outdated `business_method.layer` example and tightening string, array, object, and numeric type requirements for business methods, profile deltas, evidence locations, and validation commands.
- Deprecated prompt scaffold cleanup now preserves files with existing user-authored content, avoiding accidental removal of real project guidance during the context-directory migration.

## [v0.12.0]

### Changes

- Refactored the Skills generation architecture with an `internal/skillgen` generation plan and renderer, separating plan building, template rendering, and file writing from the generator service.
- Added `internal/knowledge` layers for policy decisions, business routing, validation command selection, and rule-claim view models; generation now consumes stable knowledge views instead of mixing classification, routing, and presentation rules inside template adapters.
- Upgraded pattern references from importance layers to rule claims, rendering each learned pattern as an actionable claim with evidence count, scope, locations, and usage guidance so weak observations are less likely to be treated as hard constraints.
- Consolidated generated text into i18n keys for workflows, categories, related references, validation matrix entries, rule claims, and renderer errors, reducing hardcoded user-visible strings in generation code.

### Fixes

- Agent invocation and result-parse failures now include unified diagnostics with agent, operation, attempt, output/error lengths, short previews, and content/raw/stderr/manifest archive paths, making it clear whether the CLI call failed or the Agent returned non-JSON output.

## [v0.11.6]

### Changes

- Tightened current-code and history-learning prompts with a Candidate Admission Gate and Facts Are Not Patterns rules, requiring direct source evidence, project specificity, actionability, routeability, and conservative confidence before emitting a pattern.
- Reframed the business coverage matrix as a missed-candidate check instead of a force-output rule; low-frequency, local, or fact-only candidates are now dropped first instead of filling space with weak evidence.
- Optimized learning read-scope guidance so Agents expand only to directly related files that can prove a candidate rule, avoiding broader reads just to strengthen weak candidates.

## [v0.11.5]

### Changes

- Moved the HTML overview page to `docs/html/skills-seed.html` and updated the README entry links to the new location.
- Split the HTML overview page into standalone CSS and JS, added light/dark theme switching and Chinese/English switching, and made README links open the matching GitHub README.

### Fixes

- Fixed the generated Skills structure examples in the docs by removing the nonexistent `testing.md` entry and listing the currently generated pattern categories.

## [v0.11.4]

### Changes

- `init` now adapts to repository state: first runs still open the setup flow, while later interactive runs offer inspecting the current configuration, reinitializing, or canceling instead of repeating first-run prompts or silently overwriting config.
- `sync` now distinguishes first sync, normal incremental sync, and unfinished resumable state: missing generated Skills shows a first-context flow, existing output offers current-state sync or restart, and unfinished state still offers resume or restart.

### Fixes

- Reinitialization now reuses the reset backup flow while preserving the Agent, Skills target, parallelism, analysis depth, and split-scope choices selected during the interactive reset.

## [v0.11.3]

### Changes

- Replaced the in-tree JSON repair implementation with `github.com/silaswei-io/jsonrepair-go`, and added a structured fallback that can recover JSON from text when direct unmarshalling fails.
- Unified one-shot context input across `learn current`, `patterns add/update`, and `sync` with repeatable `--context-path`, supporting files or directories. The old single-file `--context-file` and `patterns --files` semantics are now folded into context paths.
- Narrowed `sync` to learning current code and generating skills when needed. User-pattern creation is now handled by `patterns add/update`, which also records changelog entries.
- Added a local stable policy for AI file selection: explicit focus paths are force-kept, and overly narrow AI recommendations on large candidate sets are deterministically filled to a minimum budget to reduce coverage swings across runs.
- Generated business-method indexes now separate business entries from supporting entries, trigger hints use business-method signals for authorization, state-transition, and persistence scenarios, and validation command selection is weighted by change area.
- Updated the README, command/configuration docs, and added an HTML overview page for `--context-path`, the stable file-selection policy, and the new `sync` / `patterns` split.

### Fixes

- Pattern and business-method payload parsing now tolerates string code locations, string line numbers, and string confidence values, reducing failures from minor Agent output type drift.
- Resumed `learn current` progress now starts from the completed unit count instead of miscounting pending units as completed.

## [v0.11.2]

### Changes

- Added `learning.current.max_units_per_call` to control how many analysis units may be grouped into one AI call. The default is `1`, keeping per-unit calls by default to reduce oversized-output parse failures and cross-unit conclusion bleed.
- `learn current` can now analyze multiple units in one batch while reusing the same codebase snapshot context; progress, pattern storage, file-fingerprint commits, and profile-delta merging still land per unit.
- Generated skills now use stricter core-rule layering: only patterns with enough confidence, frequency, and evidence become strong constraints, while low-frequency or local evidence is rendered as reference guidance instead of a hard standard.

### Fixes

- JSON extraction now recognizes top-level `units` in batch analysis results, preventing valid batch responses from failing because the outer key was not detected.
- Current-code learning prompts now harden the JSON type contract for profile-layer fields, requiring `layers` to be an object array instead of a string and reducing parse failures from `profile_delta.layers` type drift.

## [v0.11.1]

### Changes

- `learn current` now supports in-project analysis-unit concurrency through `learning.current.parallelism`; in workspace mode, root `agent.parallelism` controls child-project concurrency while `learning.current.parallelism` controls unit concurrency inside each child project.
- Interactive init now prioritizes the common path: by default it asks only for tool language, initialization type, Agent, total parallelism, and the execution plan; analysis depth, split scope, Skills language, and Skills type are grouped under optional advanced settings.
- Init now accepts total Agent parallelism, automatically writes the derived project-unit or workspace project/unit concurrency settings, and shows the final config in the summary.
- Added `learning.current.scope` with `domain`, `flow`, and `module` to guide analysis-unit planning by business domain, workflow, or module/plugin granularity.
- Concurrent analysis progress now shows the current progress and running units, and workspace learning output shows both child-project concurrency and per-project unit concurrency.

### Fixes

- Resume state now includes `learning.current.scope`, so changing analysis depth or split scope no longer reuses stale analysis-unit plans.
- Agent JSON repair now tolerates invalid numeric line ranges such as `"line": 29-43`, and learning prompts now require evidence line numbers to be a single integer.
- Failed concurrent units no longer refresh the final progress line to `running []`, preserving the last useful running-unit context.

## [v0.11.0]

### Changes

- Added `learning.current.mode` with `fast`, `normal`, and `deep` strategies. The selected mode now participates in resume-state fingerprints so runs do not reuse stale analysis units from another mode.
- Simplified and abstracted current-code learning prompts while preserving key quality constraints for business subdomains, coverage matrices, candidate filtering, business expansion directions, and utils misclassification prevention.
- Generated project skills now include related-reference routing, business-pattern importance layers, change-scope validation matrices, and module-grouped entry method indexes.
- Entry method indexes now add receiver, module, or path context for generic entry names such as `Run`, `main`, `Start`, and `Init`, improving readability and navigation precision.
- Reference generation now validates evidence, business-entry, and module paths against the project root before rendering, reducing incorrect navigation links.

## [v0.10.7]

### Changes

- Changed `patterns add` to require `--context` for the natural-language pattern description, with `--files` accepting related files or directories. `sync --context` is now the unified path for adding a user pattern and regenerating skills, replacing the old `sync --add` semantics.
- Added `patterns update <pattern-id> --context <request>` so an Agent can regenerate structured pattern content while preserving the original pattern ID, creation time, and workspace ownership.
- `patterns show` now sorts overview output by latest update by default and supports `--sort updated|score|hits|category` for quality, hit-count, or category-oriented inspection.
- Reorganized `internal/agent/parser`: JSON extraction and repair now live under the `jsonrepair` subpackage, while result parsing, payload conversion, and workspace parsing are grouped by responsibility.

### Fixes

- Strengthened Agent JSON output repair for trailing commas, comments, single-quoted strings, Python-style `True`/`False`/`None`, and missing commas between object fields or array values.
- Made business-method parsing tolerate `prerequisites` and `returns` returned as string arrays, preventing valid JSON with minor field-type drift from interrupting `learn current`.

## [v0.10.6]

### Changes

- Added a unified interactive command entrypoint. Running `init` without flags now opens a terminal selection flow for tool language, project mode, Skills language, Agent type, and Skills type; running `sync` without flags now prompts to resume unfinished state or restart when applicable.
- Updated the `init` startup banner to show CLI version and embedded prompt-template short hash, removing the `open-source` tag while keeping version metadata in English.
- Reused the shared terminal selector across `check`, `hook`, `init`, and `sync`, reducing duplicated command UI logic.
- Extracted a reusable console step runner for `learn current`, unifying stage details, Agent retry status, and failure labels.

### Fixes

- Added `sync --resume`, `sync --restart`, and `sync --no-interactive` so users can explicitly continue unfinished learning state, clear command state before rerunning, or disable prompts in scripts.
- Made project-profile JSON parsing tolerate list fields returned either as strings or arrays, reducing failures from minor Agent output drift.

## [v0.10.5]

### Changes

- `learn current` unit analysis no longer injects the existing pattern store into every unit prompt, preventing prompt context from growing with stored pattern count. Deduplication remains handled by local deterministic post-storage merging, with `patterns compact --ai` still available for explicit semantic compaction.
- Improved learning progress output in both single-project and workspace modes. Progress lines now show concrete sub-actions inside the current stage and use the full planned unit count, for example `Analyze current codebase · unit 6/7 · NTLS API Gateway`.
- Generated `project-overview.md` now uses a more conservative project overview summary instead of promoting unit-scoped profile summaries into whole-project facts.

### Fixes

- Strengthened Agent JSON output repair for raw newlines/control characters inside strings, bare object keys, and array items missing an object-start marker, reducing parse failures during long-context learning runs.

## [v0.10.4]

### Fixes

- Fixed deterministic pattern merging potentially emitting duplicate curated pattern IDs when a candidate reused an existing pattern ID, preventing `learn current` from falling back after structural validation.
- Fixed malformed historical pattern stores with duplicate IDs from producing structurally invalid local merge results; deterministic merging now keeps its accepted set unique by ID internally.

### Documentation

- Updated the README and configuration guide to describe local deterministic pre-storage merging and same-ID deduplication.

## [v0.10.3]

### Changes

- Agent output archives still use `.md`, but valid JSON final content is now formatted as a readable fenced `json` block for easier inspection under `runtime/agent-outputs`.
- Strengthened the final output contract for JSON prompts so the Agent must fix invalid JSON internally before returning the final object.

### Fixes

- Relaxed runtime filename semantic-part length so labels such as `pattern-learn-current-unit-auth-admin-login` are no longer truncated into incomplete names like `...auth-admi`.

## [v0.10.2]

### Changes

- Refactored `learn current` into a business analysis unit plan plus unit-level learning flow: the Agent first plans units by business capability, then each unit is analyzed and immediately persists patterns and file fingerprints so failed runs can continue from already stored results.
- Added `.skills-seed/cache/commands/<command>/state.json` as deletable, rebuildable command resume state. Authoritative learning facts remain in `store/project.db`, while `runtime` only stores prompts, Agent outputs, logs, and other disposable diagnostics.
- Clarified `.skills-seed` directory semantics: `store/documents` stores persistent readable documents such as profiles, specs, state, and changelog; `cache` stores rebuildable caches; `runtime` stores disposable run artifacts.
- Split and renamed current-learning prompts so project initialization, project profile analysis, current-code business learning, and business-unit planning each do one job. Prompts and skill templates remain template/i18n driven instead of hard-coded in code.
- Improved generated project skills so business pattern overviews, business methods, touchpoint indexes, and pattern details focus more on how requesters describe business needs instead of only code structure.

### Fixes

- Fixed AI file-selection skipped files still being included in business-unit planning input during current learning.
- Fixed project profile deltas in unit-level learning risking retention of only the last unit's delta; successful unit deltas are now merged across the run.
- Fixed later units in the same run using a stale known-patterns snapshot after earlier units had already saved new patterns.

### Documentation

- Updated the README, command reference, and configuration guide for the new `store/cache/runtime` boundary, current-learning plan cache, and prompt/skill generation responsibilities.

## [v0.9.19]

### Changes

- Generated project `SKILL.md` workflow descriptions now summarize the Agent-organized workflow body instead of echoing the user's original notes.
- Project skill entry files no longer embed maintenance commands such as `skills-seed learn history` or `skills-seed generate skills`, keeping the skill focused on the learned project itself; configuration-controlled generated notices are unchanged.

### Fixes

- Workflow output context, script, and summary-heading text now comes from i18n messages, avoiding hard-coded Chinese or English headings during workflow description extraction.

## [v0.9.18]

### Changes

- When `--name` is omitted, new workflows now get a readable ID from the Agent-generated English title. Repeated titles receive a numbered suffix instead of implicitly updating an existing workflow.

### Documentation

- Updated the Chinese and English README and configuration guide to clarify that workflow storage directories use `<id>`, generated from the Agent's English title slug when no explicit name is provided.

## [v0.9.17]

### Changes

- Removed the skills dirty-state mechanism. `sync` now always enters `generate skills` after learning or adding a pattern, and explicit generation continues to fully rebuild from the current profile, patterns, and workflows without maintaining or clearing dirty targets.
- Changed user workflow update semantics: same-name workflows merge and deduplicate by default, and only `--overwrite` fully replaces one. The old `--append` flag was removed.
- When `--name` is omitted, new workflows now get a stable ID based on the Agent title and current input. Repeated inputs receive a numbered suffix instead of implicitly updating an existing workflow.
- Changed the workflow prompt from an organizer to an inferrer. It can infer development, testing, validation, code generation, and release workflows from explicitly provided goals, constraints, background, paths, or rough notes.

### Fixes

- Fixed `learn current` skipping profile refresh when files were unchanged but the project profile was missing, which could leave workspace child skills generation unable to recover after a missing-profile failure.

### Documentation

- Updated the Chinese and English README, command reference, and configuration guide to remove outdated skills dirty, `--append`, and sync generation-skip descriptions.

## [v0.9.16]

### Changes

- Refactored skills generation so an explicit `generate skills` run no longer skips through generation-input fingerprints or dirty state. It now deletes the old skills-seed generated output directory and fully rebuilds from the current profile, patterns, and workflows; `--force` was removed.
- Changed pattern storage and `patterns compact` to use local deterministic merging by default. Candidates are processed one by one and the higher-quality pattern is kept as the primary entry; Agent semantic merging is used only with `patterns compact --ai`.
- Removed automatic workflow extraction. Workflows are now added only through explicit user input with `skills-seed workflow --context ...`; workspace roots can use `--child` to save a workflow into a child project.
- Skills generation no longer calls the Agent for a summary. It generates directly from curated patterns, profiles, and workflows, reducing generation latency and nondeterminism.

### Documentation

- Updated the Chinese and English README, command reference, and configuration guide to document full regeneration semantics, explicit AI pattern compaction, and user workflow storage/generation.

## [v0.9.15]

### Changes

- Added `skills-seed log`, which prints learned and generated changes in a git-log-like format. Change entries are stored in `.skills-seed/memory/change-log.json`, keeping user-facing summaries separate from diagnostic logs.
- Changed the Git pre-commit hook flow. Installed hooks no longer force checks or learning by default; interactive terminals now show a menu for "sync and generate skills", "learn only", or "skip this time". Non-interactive environments skip directly so IDEs, scripts, and Git automation are not blocked.

### Documentation

- Updated the command reference in both languages for `skills-seed log` and the new hook menu behavior.

## [v0.9.14]

### Documentation

- Improved the command reference opening with a linked command overview and common workflows so readers can jump to commands by usage scenario.
- Added the missing `skills-seed preview` command documentation and documented the `generate skills --no-references` flag.

### Maintenance

- Added a command index generated from the Cobra command tree, plus tests that verify the generated sections in both command-reference documents stay aligned with the CLI implementation.

## [v0.9.13]

### Changes

- Split runtime prompt templates from `embedfs/templates/prompts/common` into the `loader` directory, and moved appended final-output contracts into a separate `append` directory so normal prompt templates and appended constraints stay separate.
- Centralized the final output contract for all JSON runtime prompts. The loader now appends stronger mandatory JSON rules requiring the final response to be one directly parseable JSON object and to pass an internal JSON self-check before responding.

### Fixes

- Fixed historical snapshot files matched by `.gitignore` or `exclude` still appearing as deleted diffs in AI input. Snapshots still preserve the full current state, but diffs sent for AI analysis now follow the current file-filtering policy.
- Fixed unclear pattern-curation warnings when `dropped` referenced non-candidate IDs. These invalid dropped entries are now ignored with clearer informational logging instead of making the run look like a full learning failure.

## [v0.9.12]

### Changes

- Added the `exclude.gitignore` setting, enabled by default. Learning, preview, project-structure summaries, sample-file collection, and structural pre-scan now apply Git ignore rules in addition to `exclude.paths`, and the setting can be disabled when ignored source files should still be analyzed.
- Changed the previous top-level `exclude` list to `exclude.paths` and moved the Git ignore switch under `exclude.gitignore`, removing the standalone `file_filter` block. Legacy config shapes now fail during parsing instead of being silently migrated.

## [v0.9.11]

### Changes

- Added the global `file_filter.apply_git_ignore` setting, enabled by default. Learning, preview, project-structure summaries, sample-file collection, and structural pre-scan now apply Git ignore rules in addition to `exclude`, and the setting can be disabled when ignored source files should still be analyzed.

## [v0.9.10]

### Fixes

- Improved workspace `learn current` / `sync` output for parallel child-project learning: each child still keeps its own progress bar and step count, child names and step columns are aligned, and detailed child start/skip/completion logs no longer interrupt the progress panel in unchanged runs.

## [v0.9.9]

### Fixes

- Fixed workspace `learn current` / `sync` potentially re-analyzing the workspace profile and workspace spec when child repos were unchanged but the CLI version or prompt templates changed. Workspace relationship learning now skips based on relationship facts and this run's one-shot context, and migrates legacy fingerprints when existing artifacts still match.

## [v0.9.8]

### Changes

- Expanded `skills-seed patterns show <pattern-id>` detail output with good/bad examples, quality metrics, merge/generated state, workspace ownership, business-method fields, code-location history, and language-agnostic symbol snapshots.
- Added pattern-level evidence locations; when a learned pattern has no business method binding, the `patterns show` overview falls back to evidence locations instead of showing empty location state/current location.
- Optimized workspace `skills-seed sync`: when all child projects and workspace relationship artifacts produce no skills dirty target, sync skips `generate skills` after learning completes.

### Documentation

- Updated README and the command reference to clarify that `patterns show` without arguments prints the overview, passing a pattern ID prints the full detail view, and unchanged `sync` runs skip generation.

## [v0.9.7]

### Changes

- Expanded `skills-seed patterns show <pattern-id>` detail output with good/bad examples, quality metrics, merge/generated state, workspace ownership, business-method fields, code-location history, and language-agnostic symbol snapshots.

### Documentation

- Updated README and the command reference to clarify that `patterns show` without arguments prints the overview, while passing a pattern ID prints the full detail view for one pattern.

## [v0.9.6]

### Changes

- Unified debug record filename prefixes under `.skills-seed/memory/runtime` as `YYYYMMDD-HHMMSS.NNNNNNNNN-<kind>-<name>`, so rendered prompts, Agent output archives, and runtime temporary input directories can be located by time order.

### Maintenance

- Added the shared `runtimefiles` naming helper to centralize safe runtime filename parts and timestamp prefixes instead of keeping separate naming logic in prompt, Agent, and workspace flows.

## [v0.9.5]

### Fixes

- Fixed retryable HTTP status detection still treating standalone `429` / `503` / `529` numbers in normal output as rate limits.
- Fixed Codex multi-part `agent_message` merging still returning only the last message segment.
- Fixed `ExtractJSON` potentially parsing a non-JSON code block before the later JSON result in multi-language project output.

### Maintenance

- Backfilled the English `CHANGELOG.en.md` entry for `v0.9.4`.
- Removed scache-specific analysis reports from the repository root so release content stays aligned with the all-language, all-project tool positioning.

## [v0.9.4]

### Fixes

- Fixed inconsistent path normalization between `SaveAnalyzedFiles` and `DeleteAnalyzedFiles`, which could leave stale incremental-learning fingerprints.
- Fixed `ExtractJSON` failing to extract nested JSON from code blocks by replacing non-greedy regex extraction with brace-counting.
- Fixed `TruncString` truncating by byte and splitting multi-byte characters; log truncation now uses rune boundaries.
- Fixed retry detection so normal output containing numbers like "429" is not treated as rate limiting.
- Unified Claude/Codex error handling and rate-limit messages.
- Fixed `repairUnescapedQuotesInStrings` incorrectly splitting on commas inside string content.
- Fixed Codex final-content extraction losing earlier message events when output is split across multiple agent messages.
- Fixed Codex `LearnFromCommit` not setting `LearnedAt`.
- Fixed `safeRelativePath` incompletely blocking traversal paths such as `foo/..`.

## [v0.9.3]

### Fixes

- Fixed direct Pattern saves writing non-canonical category buckets when categories include uppercase letters or surrounding whitespace; saves and category queries now normalize categories first.
- Fixed stale same-ID Pattern copies left in legacy non-canonical category buckets after saving again, which could duplicate counts; deleting a Pattern now removes all historical category copies.
- Fixed similar Pattern lookup missing existing canonical-category patterns when the input category uses compatible aliases, different casing, or whitespace.
- Fixed `patterns compact --category` missing canonical categories when the input uses different casing, whitespace, or compatible category aliases.
- Fixed the `learn current` project-init prompt JSON example using explanatory text as the `category` value, reducing the chance that models copy an invalid category string.

## [v0.9.2]

### Changes

- Centralized the pattern-category contract in the domain layer so prompts, curator validation, and storage paths share the same allowed category list.
- Updated Chinese and English prompts for `learn history`, `learn current`, `patterns add`, and `pattern-curate` to show the shared allowed categories.

### Fixes

- Fixed pattern curation fallback when AI outputs the compatible `security` category; it is now normalized to `utils`.
- Fixed misleading curator logs so validation failures are reported separately from parse failures.

## [v0.9.1]

### Features

- Added AI relevant-file selection for `learn current`, narrowing large candidate file sets from the file tree and change metadata before analysis.
- Added `skills-seed patterns delete` to remove patterns by ID and synchronize linked child-project patterns from a workspace root.
- Added skills dirty state and `generate skills --force`; generation can now skip unchanged targets and regenerate only skills affected by learning, pattern, or workspace relationship changes.
- Added a stronger AI JSON repair pipeline for common model-output issues such as duplicated object starts, invalid escapes, unescaped quotes inside strings, and missing closing containers.

### Changes

- Reorganized learning config into `learning.current` and `learning.history`: structural context moved from `analysis.structural` to `learning.current.structural`, and history defaults moved under `learning.history`.
- `learn current --profile auto` now refreshes project profiles only when missing or when this run actually writes or updates patterns.
- Workspace relationship analysis skips unchanged inputs when artifacts already exist and marks only affected workspace or child skills dirty.
- Generated skills and references now include validation commands and tighter module and business-method evidence guidance.

### Fixes

- Removed the root `completion` command and deleted its command-reference sections.
- Fixed Chinese locale help text for `help`, `preview`, `review`, and `patterns show/stats` so command descriptions, flags, and table headers no longer fall back to English.
- Fixed the English README root example to use `skills-seed workspace add .`.

## [v0.9.0]

### Features

- Added the `curator` service as the single pre-storage boundary for candidate patterns: it retrieves related historical patterns, asks AI to deduplicate/consolidate/drop candidates, validates the result server-side, then writes to the database.
- Added the `pattern-curate` prompt, requiring pre-storage validation for candidate coverage, duplicate-rule consolidation, code-evidence provenance, summary consistency, and low-quality candidate drops.
- Added the explicit maintenance command `skills-seed patterns compact` for curating the existing pattern store; supports `--category` and `--dry-run`.

### Changes

- `learn current`, `learn history`, `learn staged/commit`, and `patterns add` now produce candidate patterns; all add/update/merge/drop decisions happen inside the curator storage boundary.
- `generate skills` is now read-only with respect to the pattern store. It no longer merges or repairs patterns; it only reads stored project profiles, workspace profile/spec data, and patterns to generate skills.
- `sync` now runs `learn current -> generate skills` or `patterns add -> generate skills`; pattern curation happens while learning or adding patterns stores candidates.
- Project-structure summaries, sample-file collection, and structural pre-scan now share the configured file-selection policy. Apart from built-in safety boundaries and `exclude`, analyzer no longer maintains extra directory-name keyword rules.
- Skills templates and generated references were tightened toward language-agnostic, evidence-driven wording so the generator does not synthesize hardcoded project guidance.

### Breaking Changes

- Removed `skills-seed generate skills --merge`.
- Removed the old `skills-seed patterns merge` command; use `skills-seed patterns compact` instead.
- Removed the old `internal/service/merger`, `pattern-merge` prompt, and `MergePatterns*` Agent API.

## [v0.8.1]

### Features

- Business pattern references now use an index + domain-detail structure: `business.md` keeps only reading guidance and detail links, while full rules and code evidence are written to `references/patterns/business/*.md` to avoid oversized single files.
- Business pattern domains are grouped from code location, scope, and stable directory names; rules without stable ownership fall back to `other`, avoiding project-specific business keywords in the generic generator.
- Generated main skills and project specs now link references conditionally based on the files actually generated, preventing broken links in sparse projects or `--no-references` output.

### Changes

- Project-init, incremental learning, and pattern-merge prompts now require `good_example` to be copied from read source as a complete semantic snippet, forbidding synthesized or rewritten “good examples”.
- Skills templates now label examples as “Code Evidence” instead of “Good Example” to reduce the chance that models treat examples as freely generated code.
- Project specs no longer cap business rules; all executable business rules are retained, with reference splitting controlling context size.

### Fixes

- Fixed `GenerateSkillsWithOptions` dropping its options. `SkipReferences` now actually skips reference file generation.
- Fixed unchanged-input generation checks only validating `business.md` and ignoring business detail files, preventing false skips when detail files are missing.
- Fixed remaining `skills-seed generate-skills` template references, standardizing on `skills-seed generate skills`.

## [v0.8.0]

### Features

- Agent call outputs are now archived separately under `.skills-seed/memory/runtime/agent-outputs/`, including final content, raw CLI output, stderr, and a manifest for model-output debugging without polluting runtime logs.
- Business-method code locations now use structured `code_location` metadata throughout, preserving current location, historical location, status, and language-agnostic symbol snapshots. Generated business-method references show location status.

### Changes

- Runtime logs no longer include Agent reply previews, raw stdout/stderr, or JSON snippets. They now keep lengths and runtime archive paths only.
- Initial project learning and pattern-merge prompt examples now use `code_location.current_location`; example JSON is fenced as documentation while the actual model response is still required to be unfenced JSON.
- Generated project skills and references are more compact: entry skills guide the Agent to read only the minimum relevant references, project specs focus on executable rules, and project overviews avoid repeated structure dumps.
- Project profiles clean unusable business methods before saving; a business method must have both a name and a displayable location to be retained.

### Fixes

- Fixed `learn current` failing immediately when Agent output only missed trailing JSON container closers. The parser now conservatively restores missing `}` / `]` closers, while still rejecting unterminated strings and truly invalid JSON.

## [v0.7.4]

### Fixes

- Improved the error message when the project database is locked. When BoltDB cannot acquire the `.skills-seed/memory/project.db` lock before its timeout, the CLI now explains that another `skills-seed` command may be using the database and suggests waiting or checking for a stale process.

## [v0.7.3]

### Features

- Added `skills-seed patterns show` to inspect pattern timestamps, source, code-location status, and language-agnostic symbol snapshots from the DB; supports single-record details and JSON output.

### Changes

- Pattern, file-analysis fingerprint, pattern-hit, review-comment, and analyzed-commit records now maintain `created_at/updated_at`.
- Business-method code locations now include structured DB metadata for historical location, current location, status, change kinds, and language-agnostic symbol snapshots. Generated docs prefer the current location while retaining historical location and status.

### Fixes

- Fixed `learn current` committing file-analysis fingerprints when pattern persistence fails, preventing unsuccessfully learned files from being skipped by later incremental learning.

## [v0.7.2]

### Fixes

- Fixed project-profile JSON parsing when `AnalyzeProject` output contains an occasional duplicated object-start fragment inside object arrays, covering malformed model output such as `{"{"name": ...`.
- Fixed `AnalyzeProject` parse failures being converted into a successful `unknown/parse failed` fallback profile. Parse failures now return errors so existing valid profiles are not overwritten.
- Fixed misleading `learn current` output that could report “project profile saved” even when the saved profile was only a parse-failure placeholder.

### Documentation

- Updated README and changelog notes for 0.7.2 project-profile JSON recovery and parse-failure protection.

## [v0.7.1]

### Features

- Prompt rendering now strips default scaffolding and generated metadata, merging only user-authored project constraints, workspace constraints, and instruction fragments into Agent input.
- Rendered prompts are saved under the runtime directory with a manifest that records whether each fragment was included, plus raw and final lengths, making prompt-context debugging easier.
- `learn current` file selection, excludes, incremental fingerprints, and commit bookkeeping moved into the `fileanalysis` service so analysis, preview, and learning share one policy.

### Changes

- Project prompt templates now default to empty comment guidance, preventing generic bootstrap text from being repeatedly appended as user constraints.
- Structural analysis and sample selection now default to source, build config, and dependency config files while continuing to skip documents, generated outputs, and generated Skills directories.
- The skills-seed generated footer in Skills templates is now configuration-controlled and omitted by default.
- Default config templates, source comments, and constant documentation now use Chinese-first wording with mixed English where technical names are clearer, such as Agent, Skills, CLI, and tree-sitter.

### Documentation

- Updated README, configuration reference, and changelog for 0.7.1 prompt merge cleanup, runtime debug manifests, unified file-selection policy, and comment/documentation wording.

## [v0.7.0]

### Breaking Changes

- Removed CodeGraph integration and the `analysis.codegraph` config section. Old fields are not kept for compatibility.
- Structural analysis is now configured through `analysis.structural`, with only `enabled`, `max_symbols`, and `max_file_size`.
- Renamed `max_nodes` to `max_symbols` to make the meaning explicit: the maximum number of symbols emitted into structural context.

### Features

- Added a lightweight embedded tree-sitter structural pre-scan that extracts symbols, imports, entry points, and module clues without an external command or local index.
- Structural pre-scan only runs when bounded inputs such as focus paths, diffs, samples, or entry files exist, avoiding unbounded whole-repository scans.
- Current-code learning now handles added, modified, and deleted file states. After analysis, snapshots are replaced within the learned scope so the next run can compute incremental diffs from a clean snapshot.

### Documentation

- Updated README, command reference, and configuration reference for the 0.7.0 embedded structural pre-scan, `analysis.structural` config, and CodeGraph removal.

## [v0.6.4]

### Features

- Added `generate skills --no-references` flag to skip reference document generation (`references/` directory); SKILL.md and Agent metadata are always generated.

### Changes

- Refactored Generator into a pure orchestration layer:
  - Extracted `SkillWriter` (`writer.go`) for all template rendering and file I/O.
  - Moved pure functions to the domain layer: `CleanProjectProfile`, `RankPatternsForGeneration`, `NewProjectSpecFromProfile`, etc.
  - Split workspace generation into a standalone sub-package `internal/service/workspace/`, fully decoupled from single-project generation.
- Reduced `GeneratorService` dependencies from 10 to 5 (`patternRepo`, `profileRepo`, `agent`, `configRepo`, `writer`).

## [v0.6.3]

### Features

- Added `--skills-locale` so tool output/config template language can be separated from generated Skills and prompt language.

### Changes

- Added `skills.locale` to config. Generated Skills now default to English, while `profile.locale` continues to control CLI output and config templates.
- Agent prompts, project prompts, Skills templates, and workspace generation now consistently read the Skills language setting instead of inheriting the tool UI language.

### Documentation

- Updated command and configuration references for the different responsibilities of `--locale` and `--skills-locale`.

## [v0.6.2]

### Fixes

- Fixed repeated workspace root relationship analysis and skill generation when inputs had not changed. Skills Seed now records input md5 values and skips unchanged work when outputs are complete.
- Fixed mismatches between actual CLI help and the command reference by removing the obsolete `generate skills --context` example and correcting flag descriptions for `sync --context`, `patterns add --files`, and related commands.

### Changes

- Fast skipped/completed workspace child steps now share a global `200ms` pause instead of scattered fixed waits, reducing idle terminal time for unchanged runs.

### Documentation

- Updated the command reference for workspace root relationship-analysis and `generate skills` input-md5 skip behavior.
- Synchronized the command reference with actual CLI help for `init` / `reset` defaults, `learn history --batch-size` default source, repeated `patterns add --files`, and the scope of `sync --context`.

## [v0.6.1]

### Fixes

- Fixed workspace learning writing only the `workspace.projects` config skeleton to `workspace-profile.json`, which prevented root workspace skills from inheriting child project profiles and one-shot learning context.
- Fixed workspace child learning/generation Agent calls that could still execute from the root workspace path; Agent calls now resolve their working directory from the active child `.skills-seed`.
- Fixed the boundary where generation could accept one-shot user context and include it in skill summaries; `generate skills` no longer accepts `--context` / `--context-file` and only consumes profile/spec/patterns already learned.
- Fixed missing terminal progress during root workspace profile/spec analysis after child learning completed, which made long workspace analysis look stuck.
- Tightened skill output path validation so workspace roots and child projects cannot write generated skills outside their corresponding project root.

### Changes

- `learn current --context` / `--context-file` remain one-shot learning inputs. Workspace learning passes them into workspace profile/spec analysis, while prompts explicitly forbid copying the original text or long paraphrases into persisted artifacts.
- Workspace root learning now reads each child project's learned `project-profile.json` summary, frameworks, and key modules before generating and saving richer `workspace-profile.json` and `workspace-spec.json`.
- Workspace profile/spec merge logic moved into `internal/workspace`, so learning and generation share the same fallback routing and merge rules.

### Documentation

- Updated README, command reference, and configuration reference for the 0.6.1 one-shot context boundary, workspace learning artifact flow, and removal of context flags from `generate skills`.

## [v0.6.0]

### Breaking Changes

- Renamed the top-level config key from `project` to `profile`. `profile` describes the project or workspace that owns the config file and avoids confusion with `profile.mode: "project"`.
- Removed `workspace.shared`, `workspace.contracts`, and `workspace.infra` from user config. Workspace shared paths, contract paths, and infrastructure paths are now learned/analyzed into workspace profile/spec from repository evidence and user context instead of being hand-written by users.
- Workspace child discovery is now limited to first-level directories that have their own `.git`. Files such as `go.mod`, `package.json`, install scripts, Helm charts, or Terraform files only classify project type and language; they no longer decide whether a child project exists.

### Features

- Workspace initialization leaves root `profile.language` empty by default, supporting workspaces that contain multiple languages.
- `init` now fills `profile.git_remote` from the current repository's `origin` remote.
- Shell installer/base repositories can be classified as `type: "infra"` and `language: "shell"`, for example independent Git children containing `install.sh`, `_install.sh`, or `install.ini`.

### Experience

- Default `config.yaml` now uses large module comment headers and field-level preceding comments, keeps blank lines between modules, and avoids sentence-ending punctuation in comments.
- `workspace.projects` is now the only user-facing workspace config field, reducing confusion between project/profile/workspace/shared/infra concepts.
- Saving an old config rewrites it to the new structure and removes deprecated workspace path fields.

### Documentation

- Updated README, command reference, and configuration reference for the 0.6.0 config structure, workspace child boundary rule, and removed path config fields.

## [v0.5.0]

### Breaking Changes

- `skills-seed add` migrated to `skills-seed workspace add`
- `skills-seed generate-skills` split into `skills-seed generate skills`
- Removed the legacy `internal/command/add` package; logic unified under `internal/command/workspace`

### Features

- Added `skills-seed patterns add <description>`: define coding patterns in natural language; AI generates structured patterns
- Added `skills-seed sync` one-step command:
  - `sync` = learn current → patterns merge → generate skills
  - `sync --add <description>` = patterns add → patterns merge → generate skills
- Added `skills-seed generate` parent command with `generate skills` subcommand, reserving room for future generation types
- Added `skills-seed workspace` parent command with `workspace add` subcommand for cleaner command structure
- AI agents now support exponential backoff retry for 429 / 529 / overloaded errors; retry count and interval configurable in `config.yaml` under `agent.retry`; the active progress line distinguishes normal, waiting, and retrying states, showing the agent error, failed call duration, and backoff wait
- Added `UserPatternDefiner` agent interface for user-defined pattern generation
- Added user-defined pattern prompt templates (`user-define-pattern`) in both Chinese and English
- User-defined patterns are automatically tagged with `source: user_defined`

### Changes

- Updated command routing table: `generate/skills`, `sync`, `workspace/add`, `patterns/add` require project runtime
- Removed unreachable code in `commandNeedsProjectRuntime`

### Documentation

- Updated README, command reference, and configuration reference for the 0.5.0 command structure, `patterns add`, `sync`, and `agent.retry`

## [v0.4.4]

### Improvements

- Improve runtime prompt JSON output constraints by removing markdown code fences from examples, reducing the chance that agents return fenced JSON that parser-facing calls cannot consume.
- Tighten file-reading scope in prompts related to `learn current`, `learn history`, `generate-skills`, and `check` fix generation: prompts now prioritize target files, changed files, CodeGraph structural context, and directly related call relationships instead of encouraging whole-repository scans.
- Improve project initialization analysis prompts: fixed framework, ORM, and logging catalogs were removed, so the agent extracts only the technology stack actually used by the project instead of being biased by examples.

### Changes

- `fix-generate` now parses and uses `summary` and `warnings`; generated fixes shown through `check` can surface manual-review warnings when a file cannot be safely rewritten in full.
- `skill-project-summary` now passes `key_insights` and `improvement_suggestions` into generated project `SKILL.md` files, making summary-stage insights and improvement suggestions visible to agents.
- `pattern-merge` now preserves good examples, bad examples, and business method data on merged patterns, so generated skills can still use those fields after merging.

### Fixes

- Fix the misspelled `concurrency` category in the Chinese `skill-project-summary` prompt.

## [v0.4.3]

### Fixes

- Fix Windows generating English config by default when `--locale` is omitted; the implicit default is now consistently Chinese.
- Fix root project `init` not auto-detecting frontend/Node project language and leaving config as `go`.
- Improve Windows path compatibility by supporting `~\path` expansion and avoiding Unix `tree` arguments on Windows.

### Release

- Add a Windows arm64 release asset.

## [v0.4.2]

### Fixes

- Fix `skills-seed help` hanging on Windows in uninitialized directories because parent-directory traversal did not stop at drive roots.
- Fix project-independent commands such as `help`, `--version`, `completion`, `init`, and `hook` being unavailable while project learning holds the database/runtime; `reset` still requires the project runtime guard to avoid resetting `.skills-seed` during learning.
- Fix `skills-seed reset help` being treated as a real `reset` execution; commands that do not accept positional arguments now reject extra arguments before running business logic.

## [v0.4.1]

### Changes

- Clarify `.skills-seed/prompts/` semantics: user files are now merged with built-in prompts as project context, workspace constraints, and user instructions instead of acting as full prompt replacements.
- Move user instructions to `.skills-seed/prompts/instructions/<prompt-id>.md`, and use `.skills-seed/prompts/project/<prompt-id>.md` for project-level prompt fragments.
- Rename initialized workspace prompt files to canonical runtime prompt IDs: `skill-workspace-profile.md` and `skill-workspace-spec.md`.
- Change the default `project-profile.md` content to fact-style `Not recorded` placeholders, avoiding task instructions such as "describe" or "analyze" inside runtime prompt context.
- Add built-in `output-contract-guard` prompt templates appended after user instructions to protect JSON / Markdown output formats.

### Documentation

- Add README / README.en coverage for prompt merging and one-time `--context` / `--context-file` guidance.
- Update command and configuration references with `.skills-seed/prompts/` directory purposes, merge order, final output contract behavior, and the difference between one-time guidance flags and persistent instructions.

## [v0.4.0]

### Fixes

- Improve workspace `generate-skills` progress output: the first line now shows aggregate child-project completion and each child line shows its own 5-step detailed progress, avoiding the old `1/1 Writing skill files` display and root/child progress overlap.
- Make fast progress steps visibly animate so short steps still provide stable spinner and elapsed-time feedback.
- Fix JSON parsing failures caused by invalid escaped characters in Agent output, and centralize JSON file read/write handling.

### Experience

- Improve `.skills-seed/config.yaml` comment layout with clearer block comments and less inline-comment noise.
- Reuse workspace child-project progress naming between `learn` and `generate-skills` for consistent output.

## [v0.3.0]

### Breaking Changes

- Rename config from `agent.provider` / `output.skills_paths` to `agent.engine` / `skills.target` / `skills.paths`, clearly separating the Agent CLI used for analysis, learning, and summaries from the generated skills target format
- Remove `workspace.init_children` and the `init --children` / `init children` semantics; workspace initialization now initializes the child projects detected at that time

### Features

- Add `skills-seed add .` to auto-detect and add all current child projects from a workspace root, initializing child repositories that are missing `.skills-seed`
- Add `skills-seed add <child...>` to add specific child projects by ID or path; targets such as `./frontend`, `frontend/`, and `frontend\` are normalized to the same child
- Make `add` initialize child repositories before syncing root `workspace.projects`; failed child initialization no longer pollutes the root config
- Make workspace initialization initialize detected child projects by default. Newly created children inherit root Agent and Skills config, while existing child configs are preserved
- Make `generate-skills` resolve its default output path from `skills.paths` using `skills.target`, allowing `claude` to run generation summaries while producing `codex` skills

### Documentation

- Rewrite README / README.en as proper project entry points covering positioning, workflow, workspace behavior, `add`, and the Agent engine vs skills target split
- Update command reference, configuration reference, CLI help, and prompt text to remove old `provider`, `output.skills_paths`, and `init children` wording

## [v0.2.0]

### Changes

- Flip template locale convention: Chinese templates no longer carry the `.zh-CN` suffix (e.g., `learn-analyze.txt.tmpl`), while English templates are explicitly suffixed `.en-US` (e.g., `learn-analyze.en-US.txt.tmpl`); `zh-CN` is now the default locale for all template loading
- Unify all prompt and skills template names to `domain-feature` kebab-case, replacing the previous snake_case / mixed naming:
  `analyze` → `learn-analyze`, `batch-learn` → `learn-batch`, `generate_fixes` → `fix-generate`, `generate_skills_summary` → `skill-project-summary`, `merge-patterns` → `pattern-merge`, `project-analysis` → `project-analyze`, `init-skills` → `skill-project-init`, `workspace-profile` → `skill-workspace-profile`, `workspace-spec` → `skill-workspace-spec`, `skill` → `project-skill`, `workspace/SKILL` → `workspace-skill`
- Introduce a centralized skills template catalog system: `TemplateEntry` declaratively maps template IDs to paths and provider allowlists, replacing the previous `fs.WalkDir` dynamic scan

### Features

- Extract `DefaultExcludePatterns()` as a standalone function; full static exclusion rules are now written to the config file during initialization
- Expand default exclude patterns from 7 to 31 entries, covering common build outputs (`dist`, `build`, `out`, `target`), temporary files (`*.tmp`, `*.bak`, `*.swp`), archives (`*.zip`, `*.tar.gz`), images, and video assets
- Add basename glob matching in file filter: patterns without `/` (e.g., `*.log`) now match against both the file basename and the full path

### Documentation

- Update the `exclude` defaults table in the configuration reference to reflect the expanded exclusion rules

## [v0.1.0]

### Fixes

- Fix `skills-seed init --workspace --children` leaving the root `.skills-seed` behind when child project initialization fails, preventing the next retry from incorrectly reporting that initialization already completed
- Improve terminal output ordering: active steps keep the progress title visible first, regular logs and token details are printed after the step completes, and workspace child generation token details keep their child-project scope

## [v0.0.9]

### Features

- Add pattern quality metrics that are recalculated when patterns are saved or merged, including specificity, evidence count, generic penalty, and effective score
- Record `check` issues with `PatternID` as pattern hits, preserving whether each learned rule is actually used by later checks
- Add `skills-seed patterns stats` to show pattern category, specificity, confidence, effective score, hit count, and last hit time
- Add `skills-seed review import --from-file` and `skills-seed review stats` to import local review comments and measure prevention against existing pattern hits by file and line window

### Experience

- Include quality metrics in known-pattern snapshots so later learning can account for existing rule quality and avoid amplifying generic rules
- Sort pattern stats by hit count and effective score, making high-value rules and never-hit rules easier to identify
- `generate-skills` now ranks patterns by `EffectiveScore*0.6 + normalized(HitCount)*0.3 + Confidence*0.1`, passing quality metrics and hit stats to the Agent so project-specific rules with actual usage are prioritized
- Review stats use a default `±3` line matching window and show total comments, prevented comments, missed comments, and matched pattern counts

### Documentation

- Update README and command references for pattern quality metrics, `patterns stats`, review comment import/statistics, and `generate-skills` quality ranking

## [v0.0.8]

### Documentation

- Simplify README and move the full command reference to `docs/COMMANDS.md` / `docs/COMMANDS.EN.md`
- Add configuration reference documents at `docs/CONFIGURATION.md` / `docs/CONFIGURATION.EN.md`, covering config fields, defaults, path semantics, and related behavior
- Organize the command reference by top-level command with standard sections such as command overview, command forms, flags, subcommand flags, and notes
- Document every command, subcommand, and flag, including `help`, `completion`, `--context`, `--profile`, workspace, hook, patterns, and profile usage
- Rework README as an overview page focused on capabilities, workflow, Agent support, and quick start, with detailed command and configuration references linked at the end
- Add a centered README header that highlights positioning, language links, supported Agents, and key documentation entry points

### Experience

- Add `Long`, `Example`, and flag help for all business subcommands so `skills-seed <command> --help` shows complete usage
- Shorten the root command help intro to reduce noise in `skills-seed help`
- Add bilingual help coverage tests to prevent missing help text or unresolved i18n keys in new commands
- Change successful `init` output to print the relative `.skills-seed` path on the success line and show the README URL for the current version tag
- Remove optional follow-up command hints from `init` and `learn current` output
- Add `--agent` to `init` so project and workspace initialization can directly set providers such as `claude` or `codex`
- Add `skills-seed init --workspace --children` so workspace initialization can also initialize child projects from `workspace.projects` when `.skills-seed` is missing
- Add `workspace.init_children`, default `false`; when enabled, `learn current` initializes missing child `.skills-seed` directories before learning
- Newly initialized workspace child projects inherit root `agent.provider`, `agent.commands`, and `output.skills_paths`; children that already use a different agent are reported and preserved

## [v0.0.7]

### Changes

- Make `generate-skills` always call the current Agent for summary merging and remove the `generation.mode` config field
- Enable CodeGraph `auto_init` by default so missing indexes are initialized automatically
- Simplify default `config.yaml` section headings for easier reading
- Fix workspace child-project task cancellation and share child container validation between learn/generate
- Consolidate learn-current excludes: built-in code now only protects `.git/**`, `.skills-seed/**`, `.claude/**`, and `.agents/**`; optional tool/project artifacts live in default `exclude`
- Use the glob-style `.*` default `exclude` to skip dot-prefixed files/directories at any depth, covering `.github`, `.cursor`, `.codegraph`, `.env`, and similar local/tool artifacts
- Translate English explanatory comments in source code and the Chinese config template while preserving required identifiers, command names, and English templates

## [v0.0.6]

### Features

- Add `--context` / `--context-file` to `learn current` and `generate-skills` for one-shot user guidance during a single run
- Make workspace root skill generation run extra workspace fact/profile and development-rule analysis when `generation.mode = ai` or runtime context is provided, then merge the result into root skill references
- Add structured workspace analysis for project responsibilities, frameworks/runtimes, child-project dependencies, impact routes, workspace-specific rules, change order, and parallel-agent boundaries
- Add Claude and Codex Agent support for workspace profile/spec analysis, parsed into `WorkspaceProfile` / `WorkspaceSpec`

### Templates

- Simplify the workspace root `SKILL.md` so it focuses on routing, child-skill selection, and cross-project rule decisions
- Expand `workspace-overview.md` with user-provided guidance, AI-analyzed workspace facts, dependencies, impact routes, responsibilities, and framework information
- Expand `cross-project-rules.md` with workspace-specific rules, routes, change order, multi-skill loading cases, and parallel-agent constraints
- Update learning, profile, and generation prompts to read large inputs and one-shot user guidance through file paths

### Experience

- Write large Agent inputs to temporary files under `.skills-seed/memory/runtime`, reducing rendered prompt size
- Mask root-level one-shot context while generating child-project skills from a workspace root, preventing workspace guidance from leaking into child skills
- Require an available Agent when runtime context is provided, even in the default template generation mode, so the context can affect generated output

### Documentation

- Remove outdated project architecture, generation pipeline, and incremental-learning design/plan documents

## [v0.0.5]

### Features

- Add md5-based incremental file learning to `learn current`, recording fingerprints after successful current-code learning
- Skip both pattern learning and project profile refresh when no learnable files changed
- Make workspace-root `learn current` enter each independent Git child repo and run incremental learning through that child's own `.skills-seed`
- Keep workspace-root storage limited to the workspace profile and cross-project relationship artifacts; child patterns and file fingerprints stay in child repos
- Refresh the existing profile for deleted-file-only runs without running pattern extraction
- Add `generation.mode` for `generate-skills`; default `template` avoids an extra AI call, while `ai` keeps pre-render summary merging
- Make workspace-root `generate-skills` enter each independent Git child repo first, generate child skills from each child's own `.skills-seed`, then generate the root workspace skill

### Experience

- Exclude configured skills output paths plus `.claude/skills/**` and `.agents/skills/**` by default to prevent generated content from feeding back into learning
- Pass existing pattern summaries into current-code learning prompts to reduce duplicate rules under new names
- Add incremental file statistics and generated-skills exclusion messages to learning output
- Do not overwrite an existing manual `SKILL.md` without a `generated-by: skills-seed` marker; workspace generation skips that child skill and still regenerates the root skill

### Documentation

- Update README, generation pipeline docs, and config templates for md5 incremental learning, workspace/child-repo decoupling, generation mode config, and generated-skills exclusion

## [v0.0.4]

### Features

- Limit workspace initialization discovery to first-level directories and expand common project marker support
- Generate the root workspace skill for the current `agent.provider`; child-project skills are generated by child repos themselves
- Make root workspace routing point to independently generated child skill paths, avoiding root writes into child output directories
- Generate provider metadata for the root workspace skill, including standard `agents/openai.yaml` for Codex output
- Treat child projects with `.skills-seed/config.yaml` as independently initialized, so the workspace root does not generate or overwrite their child skills

### Templates

- Expand the workspace root skill with a workspace map, impact-radius decisions, cross-project order, default special-path detection, and parallel write boundaries
- Expand `workspace-overview.md` and `cross-project-rules.md` so they provide default detection rules even when contracts/shared/infra paths are not configured
- Mark independently initialized child projects in the root workspace skill and overview, with instructions to use the child project's own `.skills-seed/config.yaml`

### Experience

- Keep template comments and double-quoted style when saving workspace config, avoiding full-file YAML marshal fallback
- Keep workspace root generation limited to the root workspace skill, avoiding overwrites of child repo agent configuration
- Align workspace child-project learning logs with single-project mode, including child start, analysis result, saved patterns, saved profile, and skip reasons
- Defer workspace child-project token usage output to the end of that child-project log block and include the child project name
- Make `learn current` token usage the final learning log line in project mode, and print workspace token usage after each child project's completion log to avoid concurrent log ordering drift

### Documentation

- Rewrite the README structure with single-project and workspace quick starts, mode locking, configuration, and common commands
- Update `docs/` architecture and generation pipeline documents, including matching English documents

## [v0.0.3]

### Features

- Add `skills-seed init --mode workspace` / `--workspace` for multi-project workspace initialization
- Add `skills-seed reset --mode ...` with automatic `.skills-seed` backup before reinitialization
- Add `project.mode`, `workspace.projects`, and `agent.parallelism` configuration
- Support concurrent child-project learning in workspace mode, with `project_id`, `scope_path`, and `workspace_role` written to learned patterns
- Generate root `.claude/.agents` workspace skills plus child-project `.claude/.agents` skills in workspace mode
- Generate project-level `project-spec.json` and `references/project-spec.md`, including independent specs for workspace child projects

### Templates

- Add `embedfs/templates/prompts/common/workspace-*` common workspace prompts
- Add `embedfs/templates/prompts/workspace/*` workspace initialization prompt templates
- Add `embedfs/templates/skills/common/workspace/*` root workspace skill and reference templates
- Expand workspace common prompts with strict JSON output, routing rules, impact radius, cross-project change order, and parallel-agent constraints
- Normalize top-level section comments in config templates so every module title is wrapped with `# ========================================`
- Keep child projects on existing `embedfs/templates/prompts/project/` and project skill templates, with generated content linking to `references/project-spec.md`

### Compatibility

- Lock the initialization mode after learning or skill generation starts to prevent project/workspace data shape drift

### Experience

- Adjust Agent token-usage console output order so it no longer interrupts the active progress step completion line

## [v0.0.2]

### Features

- Support incremental project profile refresh with `learn current --focus ... --profile refresh` using the existing project profile and focused paths
- Update the project profile analysis prompt to preserve unchanged modules, utilities, business methods, dependencies, and architecture details from the existing profile
- Add diagnostic logs for incremental project profile refresh so users can confirm whether the incremental path was used

### Documentation

- Add README examples for focused learning, local pattern learning, and project profile refresh commands
- Normalize Chinese and English Markdown documentation and Go comment style

### Experience

- Change init completion follow-up wording to optional next steps

## [v0.0.1]

Initial public release of Skills Seed

### Features

- Learn project-specific coding patterns from the current working tree or Git history
- Generate Claude Code, Codex, and common skill documentation from learned patterns
- Check staged code against learned rules and report actionable issues
- Provide interactive and automated patch-based fixes for detected issues
- Maintain local pattern, profile, memory, and log data under `.skills-seed`
- Support Chinese and English prompts, generated skills, configuration templates, and active UI messages
- Generate project profiles, module references, common utility references, and business-method references
- Support configurable output paths for Claude and Codex skill directories
- Track AI token usage during agent interactions
- Provide Git hook integration for pre-commit checks

### CLI Commands

- `skills-seed init`
- `skills-seed learn current`
- `skills-seed learn history`
- `skills-seed check`
- `skills-seed generate-skills`
- `skills-seed patterns merge`
- `skills-seed profile refresh`
- `skills-seed hook install pre-commit`
- `skills-seed patterns show`

### Distribution

- Add GitHub Actions CI for formatting, module consistency, `go vet`, and unit tests
- Add a simple GitHub Actions release workflow based on native `go build` commands
- Publish Linux, macOS, and Windows archives for x86_64 / arm64 where supported
- Include checksums and release notes in GitHub Releases
