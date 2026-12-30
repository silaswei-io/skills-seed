# Knowledge Maintenance

> **Use this page when:** learned patterns are inaccurate, incomplete, or redundant, or when you need to maintain Rules, Workflows, and the project profile. Correct the source of truth and regenerate; do not edit the generated Skill directly.

## Identify What to Maintain First

| Finding | Maintain this | Do not |
|---|---|---|
| Source changed and an old conclusion is stale | Re-sync with `skills-seed sync` or `sync --semantic` | Edit generated output directly |
| A long-lived team prohibition or contract | `rule` | Assume source can derive it |
| Release, acceptance, deployment, or other task steps | `workflow` | Let source learning infer it as fact |
| Saved knowledge or generated navigation changed | `skills-seed sync` | Edit generated artifacts manually |

## Reset Knowledge Before Relearning

When incorrect or stale knowledge affects a whole set of resources and individual repair is no longer appropriate, use `reset` to clear the relevant source of truth before relearning. Selective reset keeps config, durable Context, and generated Skills; removed resources first move to `.skills-seed.backup/<timestamp>/knowledge/`.

| Goal | Command | Next action |
|---|---|---|
| Relearn everything from clean knowledge | `skills-seed reset all` | `skills-seed sync` |
| Relearn only source patterns, profiles, and analysis state | `skills-seed reset patterns` | `skills-seed sync` |
| Remove only team Rules | `skills-seed reset rules` | Add needed `rule` resources again, then `skills-seed sync` |
| Remove only task Workflows | `skills-seed reset workflows` | Add needed `workflow` resources again, then `skills-seed sync` |

`patterns` also clears project profiles, resumable checkpoints, and learning history so the next `sync` cannot reuse stale analysis. Scopes can be combined, such as `skills-seed reset patterns rules`; `all` must stand alone, and a selective reset cannot be combined with `--mode`, `--workspace`, `--locale`, or `--skills-locale`.

For interrupted learning, prefer `sync --resume`. Full `skills-seed reset` without a scope is for reinitializing or switching between project and workspace modes.

## Inspecting and Refreshing Learned Patterns

1. Run `skills-seed status` to inspect index, semantic baseline, learned patterns, and quality summary.
2. For targeted semantic refinement on a specific path, run `skills-seed sync --semantic --focus <path>`.
3. To discard stale learned patterns and relearn cleanly, run `skills-seed reset patterns` followed by `skills-seed sync --semantic`.

## Maintain Rules and Workflows

Rules are authoritative constraints; Workflows are user-defined task procedures. Both keep their source of truth in `.skills-seed` and are projected into a Skill during generation.

```bash
# Add or extend a durable rule; an existing name is refined by default.
skills-seed rule --name <rule-name> --content "<explicit constraint>"

# Add or extend a task procedure; an existing name is merged and conflicts remain visible.
skills-seed workflow --name <workflow-name> --content "<explicit procedure>"

# Read what was saved, then generate its projection.
skills-seed rule show <rule-id> --format json
skills-seed workflow show <workflow-id> --format json
skills-seed sync
```

Use `--overwrite` only when the old body and scope must genuinely be discarded. At a workspace root, state `--child`, `--project`, or `--path` explicitly, covering only truly affected child projects or root paths. When scope is uncertain, clarify it before replacing or expanding a Rule.

## Project Profile and Durable Background

Use `skills-seed status` to inspect the current index and learned state:

```bash
skills-seed status
skills-seed sync
```

Maintain durable business background, terminology, and external-system facts that source cannot show in `.skills-seed/context/`. Use `sync --context` or `--context-path` for one-time guidance; do not accidentally convert it into durable Context, Rule, or Pattern.

## Content You Must Not Edit Directly

- `.skills-seed/cache/` and `.skills-seed/runtime/`: the former holds resumable checkpoints and generated-Skills manifests (`.skills-seed/cache/generated-skills/<target>/manifest.json`), while the latter holds diagnostics, Agent output, and optional file logs; manual edits break recovery and audit evidence.
- The database and profile files under `.skills-seed/store/`: use the CLI to preserve consistency and provenance.
- Generated output directories such as `.agents/skills/` and `.claude/skills/`: `skills-seed sync` incrementally syncs managed files.

For failure states, Agent output, or a recovery plan, continue to [Learning Failures and Manual Repair](Learning-Failures-and-Manual-Repair.md). See [Command Workbench](Command-Workbench.md) and the [command reference](../../COMMANDS.EN.md) for all command paths and flags.

---

**Next:** [Learning Failures and Manual Repair](Learning-Failures-and-Manual-Repair.md) - handle runtime archives, checkpoints, and non-recoverable state.

**Related:** [Rules and Workflows](Rules-and-Workflows.md) - understand the boundary between the two user resources; [Command Workbench](Command-Workbench.md) - find maintenance subcommands.

**Language:** [简体中文](../Knowledge-Maintenance.md)
