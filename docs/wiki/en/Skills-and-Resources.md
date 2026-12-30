# Skills and Resources

By default, `sync` scans locally with CodeGraph (external first, bundled 1.6.7 fallback) and renders a compact one-hop `SKILL.md` plus single-topic on-demand `references/` pages without calling an LLM, automatically cleaning up legacy fragmented files and transitional `reference.md` on upgrade. Use `sync --semantic` or `sync --semantic --focus <path>` for signature-level semantic refinement. See [Learning and Sync](Learning-and-Sync.md).

> **Use this page when:** you need to understand the generated layout, review an entry Skill, or distinguish references, rules, and workflows.

## Responsibility of Generated Output

Generated Skills use a compact "one-hop high-density entry + two-hop single-topic on-demand references" layout instead of 30–50 deeply nested fragment pages (empty or micro-sized topics are omitted or losslessly inlined into `SKILL.md` to keep micro-files at 0.0%):

### Single-Project Layout

```text
<project>-dev/
├── SKILL.md                     # One-hop entry: triggers, rules/workflows/authorities, positioning, directory overview, top 15 reusable entries, top 8 high-risk boundaries, and live codegraph query hints
├── references/
│   ├── entries.md               # On demand: remaining reusable entries + full entry contracts (signatures, prerequisites, returns)
│   ├── constraints.md           # On demand: all business constraints, high-risk boundaries & categorized patterns (source anchors, hard rules, anti-patterns)
│   ├── architecture.md          # On demand: authoritative rules & sync coverage + architecture/dependency summary + repo engineering & testing docs
│   ├── idl-contracts.md         # Optional: emitted when protobuf / OpenAPI / GraphQL contracts exist
│   └── bindings-summary.md      # Optional: emitted when generated binding files exist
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

The actual layout adapts to project mode, IDL/binding files, learned knowledge, and user resources. When upgrading via `skills-seed sync`, both manifest-tracked and manifest-less runs (such as fresh clones, CI, or post-reset trees) automatically remove obsolete deep fragment files (legacy `project-overview.md`, `project-spec.md`, `modules/`, `business-methods/`, `code-navigation.md`, `patterns/`), fingerprint-verified transitional `reference.md`, and empty directories while protecting user custom files and symlink boundaries.

CodeGraph structural facts remain in `.codegraph/` instead of being copied verbatim into Skill pages. `SKILL.md` provides concise 2-line live query hints (`skills-seed codegraph query/callers/callees/impact/trace`), and in isolated Git worktrees (including submodule worktrees) missing a local `.codegraph`, queries automatically fall back read-only to the main worktree index.

## What the Entry Skill Should Answer

A single-project `SKILL.md` answers in one hop:

1. Which core directory, module, or top reusable entry (`path:line` + when to reuse / do not rewrite) owns the task.
2. Whether an explicit command policy, Rule, Workflow, or repository authority constrains the work first.
3. Which top high-risk boundaries and source anchors apply.
4. When to drill down into `references/entries.md`, `references/constraints.md`, `references/architecture.md`, `references/idl-contracts.md`, `references/bindings-summary.md`, or live `skills-seed codegraph` queries.

A workspace root `SKILL.md` inlines the child quick-routing table so single-child tasks jump directly to the target child `SKILL.md`. If your agent only discovers skills under the workspace root skills directory, optionally enable `workspace.expose_child_skills: true` (default `false`).

Rule and Workflow `summary` and `route_terms` are entry-navigation metadata only; explicit scopes and full resource text still govern boundaries and permissions.

It must not make "current code wins" a blanket rule that overrides explicit user authority, nor treat a technical service name or incidental keyword as a stable business route.

## References, Rules, and Workflows

| Directory | Content | Maintained by |
|---|---|---|
| `references/` | Single-topic `entries.md` / `constraints.md` / `architecture.md`, plus optional `idl-contracts.md` / `bindings-summary.md` (or `workspace-overview.md` / `cross-project-rules.md` at workspace root) | Generated deterministically from local scan & learned knowledge |
| `rules/` | Projection of durable user constraints | Generated from `.skills-seed/rules/` |
| `workflows/` | User-maintained task procedures and related scripts | Generated from `.skills-seed/workflows/` |

An Agent uses references to understand current implementation, rules to understand non-negotiable boundaries, and workflows to execute team-required procedures. They are not substitutes for one another.

## Reviewing Generated Quality

Review against real development decisions:

- Does the one-hop entry cover implementation, diagnosis, contracts, configuration, boundaries, and verification work?
- Do mandatory constraints come from the correct authority and remain above source observations?
- Do inline reusable entries carry exact `path:line` locations and clear reuse/do-not-rewrite guidance?
- Do high-risk boundaries cite exact source anchors, with full details reachable in `references/constraints.md` and 0.0% micro-files?
- Does output contain only active managed files (with legacy fragments cleaned) and valid local links?

Generation readiness parses real Markdown links and confirms, after symlink resolution, that every local target remains inside the current Skill root. Missing or escaping targets block delivery, while valid generic, index, and call expressions in source text are not treated as local links.

See [Quality and Contributing](Quality-and-Contributing.md) for quality testing and maintenance.

---

**Next:** [Rules and Workflows](Rules-and-Workflows.md) - add explicit constraints and task procedures to a generated Skill.

**Related:** [Knowledge Maintenance](Knowledge-Maintenance.md) - correct persisted knowledge; [Quality and Contributing](Quality-and-Contributing.md) - judge delivery value through real changes.

**Language:** [简体中文](../Skills-and-Resources.md)
