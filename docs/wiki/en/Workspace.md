# Workspace

By default, `sync` scans locally with CodeGraph (external first, bundled 1.6.7 fallback) and renders each child's lightweight `SKILL.md` (with a direct module retrieval table and conditional read rules) + classic layered `references/` alongside the workspace root `SKILL.md` (with an inline child quick-routing table) without calling an LLM. Use `sync --semantic` or run `sync --semantic --focus <path>` inside a child for semantic refinement. See [Learning and Sync](Learning-and-Sync.md).

Workspace mode is for a root directory containing multiple independent Git projects. It preserves ownership rather than merging all code into one project: children learn their own source, while the root routes work, captures shared constraints, and describes cross-project impact.

> **Use this page when:** your root contains independent Git child projects and requests need ownership or cross-project impact judgment first.

## When to Use It

Use it when:

- The root contains several independently developed, tested, or released Git projects.
- A request can affect multiple projects and needs ownership and change-order judgment first.
- Each child should retain independent `.skills-seed` data and final Skills.

Do not use it merely because one Git project has many directories. Use project mode with its lightweight `SKILL.md` module retrieval table and layered `references/` instead.

## Initialize and Manage Child Projects

Initialize at the workspace root and register child projects:

```bash
skills-seed init --workspace
skills-seed workspace add .
skills-seed sync
```

Remove a child registration later with `skills-seed workspace remove <project>` (source directories are untouched). Interactive behavior and flags are defined in the [command reference](../../COMMANDS.EN.md).

Use `skills-seed init --workspace --skills-name team-guide` to name the root Skill. The name applies only to the root; children retain their own default or custom names, and root routing reads their configuration. To customize a child name, run `skills-seed init --skills-name backend-guide` inside that child before initializing the workspace or adding the child. Existing child configurations are preserved.

## Root Routing and `workspace.expose_child_skills`

The workspace root `SKILL.md` inlines a **child quick-routing table** (path patterns, child IDs, type/language, and child `SKILL.md` relative paths) by default, requiring zero symlinks and staying Windows/Git friendly out of the box.

If your agent only scans the workspace root skills directory (e.g. root `.agents/skills/` or `.claude/skills/`) and does not traverse child `SKILL.md` paths automatically, you can explicitly enable:

```yaml
workspace:
  expose_child_skills: true
```

When enabled, `skills-seed sync` maintains managed relative symlinks (`filepath.Rel`) for each child Skill under the workspace root `skills.dir` and `skills.links`, strictly verified to remain inside the workspace root without overwriting real directories or unmanaged symlinks. Disabling the flag or removing a child safely cleans up managed symlinks. On Windows without Developer Mode, symlink creation degrades gracefully with warnings; if the root repo uses Git with Windows collaborators, avoid committing symlinks or keep the default `false`.

## Workspace CodeGraph Queries and Isolated Worktree Fallback

Query any child repository's CodeGraph index from the workspace root with `--project <id>` (never creates a `.codegraph` directory at the workspace root):

```bash
skills-seed codegraph --project api query "HandleOrder"
skills-seed codegraph --project api callers "VerifySig"
```

When the workspace or a child repository runs inside an isolated Git worktree (including normal `git worktree` and `git submodule` worktrees) without a local child `.codegraph/codegraph.db`, `skills-seed codegraph --project <id>` validates and falls back strictly read-only to the main worktree child's index, keeping `stdout` pure JSON and emitting a fallback/staleness notice on `stderr`.

## Responsibility Split

| Location | Owns |
|---|---|
| Workspace root | Inline child quick-routing table, cross-project relations, root Rules, and impact descriptions |
| Child project | Its own source learning, patterns, profile, `.codegraph` index, and independent Skill |
| Root Rule | Must explicitly affect several children or a workspace-root path |
| Child Rule | Belongs to that child and must not be incorrectly promoted to the root |

A root Rule does not automatically become every child's Rule. Resource ownership must be explicitly declared; the system must not infer and expand scope from natural language.

## Runtime Strategy

- `workspace.parallelism` (default `4`, overridable via `SKILLS_SEED_WORKSPACE_PARALLELISM` or `sync --project-parallelism`) controls concurrent child projects, decoupled from `llm.parallelism` which caps process-wide in-flight LLM calls.
- Cross-project work routes from the root `SKILL.md` and `references/workspace-overview.md` to affected child `SKILL.md` files and source.
- Prefer `skills-seed sync --resume` after interruption to reuse plans and checkpoints instead of rescanning unchanged children.

See [Configuration and Reference](Reference.md) and [Operations and Recovery](Operations.md) for configuration and root-state details.

---

**Next:** [Operations and Recovery](Operations.md) - inspect runtime archives, state, and daily diagnostic entry points.

**Related:** [Rules and Workflows](Rules-and-Workflows.md) - define child-project or root-path scope; [Command Workbench](Command-Workbench.md) - choose a workspace subcommand.

**Language:** [简体中文](../Workspace.md)
