# Skills and Resources

By default, `sync` scans locally with CodeGraph (external first, bundled 1.6.7 fallback) and renders a lightweight outer `SKILL.md` (with a direct module retrieval table and conditional read rules) plus classic layered on-demand `references/` without calling an LLM, safely cleaning up legacy flattened files on upgrade. Use `sync --semantic` or `sync --semantic --focus <path>` for signature-level semantic refinement. See [Learning and Sync](Learning-and-Sync.md).

> **Use this page when:** you need to understand the generated layout, review an entry Skill, or distinguish references, rules, and workflows.

## Responsibility of Generated Output

Generated Skills use a "lightweight RAG routing `SKILL.md` (~3–5KB) + classic layered on-demand `references/`" layout so Agents can jump directly to a single 1.5–4KB module chunk without carrying bloated inline prose (keeping micro-files at 0.0%):

### Single-Project Layout

```text
<project>-dev/
├── SKILL.md                     # Lightweight RAG entry (~3–5KB): positioning, command boundaries, rules/workflows, 3 conditional read rules, module retrieval table, compact reference shelf, and 2-line codegraph hints
├── references/
│   ├── modules/<mod>.md         # 2-hop per-module business patterns and source evidence (1.5–4KB/chunk)
│   ├── modules.md               # Optional: key module catalog and verified entry points
│   ├── business-methods.md      # Optional: capability entry index (detailed group pages under business-methods/*.md)
│   ├── patterns/                # Categorized source patterns (business.md, api.md, database.md, error.md, utils.md, etc.)
│   ├── project-overview.md      # Optional: architecture layers, dependency graph, data flow, and tech stack
│   ├── project-spec.md          # Optional: explicit authoritative rules and sync coverage
│   ├── project-docs.md          # Optional: repository engineering and testing documentation index
│   ├── idl-contracts.md         # Optional: emitted when protobuf / OpenAPI / GraphQL contracts exist
│   ├── bindings-summary.md      # Optional: emitted when generated binding files exist
│   └── code-navigation.md       # CodeGraph query guide, unindexed files note, and authoritative repo doc paths
├── rules/                       # Projection of authoritative user rules
└── workflows/                   # Projection of user workflows (scripts under scripts/workflows/<id>/)
```

### Workspace Root Layout

```text
<workspace>-workspace-dev/
├── SKILL.md                     # Root entry: root rules/workflows + inline child quick-routing table
├── references/
│   ├── workspace-overview.md    # Complete child routing, stack/responsibilities, evidence-backed dependencies, and sibling root skills
│   └── cross-project-rules.md   # Optional: emitted when cross-project rules exist
├── rules/
└── workflows/
```

The actual layout adapts to project mode, IDL/binding files, learned knowledge, and user resources. When upgrading from v1.1.0 flattened outputs via `skills-seed sync`, both manifest-tracked and manifest-less runs (such as fresh clones, CI, or post-reset trees) verify `resolveSafeLegacyPath` and strict v1.1.0 fingerprints to automatically remove obsolete flattened files (`references/entries.md`, `references/constraints.md`, `references/architecture.md`, and transitional `references/reference.md`) while protecting user custom files and symlink boundaries.

CodeGraph structural facts remain in `.codegraph/` instead of being copied verbatim into Skill pages. `SKILL.md` ends with concise 2-line live query hints (`skills-seed codegraph query/callers/callees/impact/trace`), backed by `references/code-navigation.md`; in isolated Git worktrees (including submodule worktrees) missing a local `.codegraph`, queries automatically fall back read-only to the main worktree index.

## What the Entry Skill Should Answer

A single-project outer `SKILL.md` enables crisp, accurate RAG routing:

1. Which source directory owns the edit, along with concise keywords, risk signals, and a 2-hop link straight to `references/modules/<mod>.md`.
2. Whether an explicit command policy, Rule, Workflow, or repository authority constrains the work first.
3. Three executable conditional read rules: read one `references/modules/<mod>.md` when editing a module, check `references/business-methods.md` before adding shared utilities or core logic, and run `skills-seed codegraph` for call chains or blast radius.
4. A compact layered reference shelf (`project-spec.md`, `project-overview.md`, `business-methods.md`, `modules.md`, `patterns/*.md`, `idl-contracts.md`, `bindings-summary.md`, `project-docs.md`, `code-navigation.md`).

A workspace root `SKILL.md` inlines the child quick-routing table so single-child tasks jump directly to the target child `SKILL.md`. If your agent only discovers skills under the workspace root skills directory, optionally enable `workspace.expose_child_skills: true` (default `false`).

Rule and Workflow `summary` and `route_terms` are entry-navigation metadata only; explicit scopes and full resource text still govern boundaries and permissions.

It must not make "current code wins" a blanket rule that overrides explicit user authority, nor treat a technical service name or incidental keyword as a stable business route.

## References, Rules, and Workflows

| Directory | Content | Maintained by |
|---|---|---|
| `references/` | Classic layered references: `modules/<mod>.md`, `business-methods.md` & group pages, `patterns/*.md`, `modules.md`, `project-overview.md`, `project-spec.md`, `project-docs.md`, `idl-contracts.md`, `bindings-summary.md`, `code-navigation.md` (or `workspace-overview.md` / `cross-project-rules.md` at workspace root) | Generated deterministically from local scan & learned knowledge |
| `rules/` | Projection of durable user constraints | Generated from `.skills-seed/rules/` |
| `workflows/` | User-maintained task procedures and related scripts | Generated from `.skills-seed/workflows/` |

An Agent uses references to understand current implementation, rules to understand non-negotiable boundaries, and workflows to execute team-required procedures. They are not substitutes for one another.

## Reviewing Generated Quality

Review against real development decisions:

- Does the outer `SKILL.md` stay lightweight (~3–5KB) with clear front-loaded guardrails and 3 executable conditional read rules?
- Do mandatory constraints come from the correct authority and remain above source observations?
- Does the module retrieval table route directly in 2 hops to `references/modules/<mod>.md`, and do capability entries carry exact `path:line` locations and reuse contracts?
- Are source-primary evidence ratio and micro-file rate (0.0%) healthy without regressions?
- Does output contain only active managed files (with legacy flattened files cleaned) and valid local links and heading anchors?

Generation readiness parses real Markdown links and confirms, after symlink resolution, that every local target remains inside the current Skill root. Missing or escaping targets block delivery, while valid generic, index, and call expressions in source text are not treated as local links.

See [Quality and Contributing](Quality-and-Contributing.md) for quality testing and maintenance.

---

**Next:** [Rules and Workflows](Rules-and-Workflows.md) - add explicit constraints and task procedures to a generated Skill.

**Related:** [Knowledge Maintenance](Knowledge-Maintenance.md) - correct persisted knowledge; [Quality and Contributing](Quality-and-Contributing.md) - judge delivery value through real changes.

**Language:** [简体中文](../Skills-and-Resources.md)
