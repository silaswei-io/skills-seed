# Command Workbench

> **Use this page when:** you know the outcome you need but must choose the right command and subcommand. The [command reference](../../COMMANDS.EN.md) remains the source of truth for exact flags, defaults, and complete examples.

## Start With the Outcome

| Outcome | First command | Calls an LLM | Changes durable state |
|---|---|---:|---:|
| Adopt a project for the first time | `init` → `sync` | No (yes with `--semantic`) | Yes |
| Manage LLM API credentials | `auth` / `auth status` | No | Updates global credentials |
| Preview sync scope and readiness | `sync --dry-run` | No | No |
| Refresh knowledge and generated Skills | `sync` / `sync --semantic` | Depends on flag | Yes |
| Query local code graph | `codegraph query/callers/callees/trace/impact` | No | No |
| Inspect index and learned state | `status` | No | No |
| Maintain team constraints or procedures | `rule ...`, `workflow ...` | Yes when writing | Yes |
| Recover, reset, or update | `sync --resume`, `reset ...`, `update` | Depends on command | Yes |

## Initialize, Learn, and Generate

| Command | Use it when | Common form | Next action |
|---|---|---|---|
| `skills-seed` / `help` | You need the version or command help | `skills-seed help sync` | Confirm flags in help |
| `init` | Initializing a project or workspace root | `skills-seed init --mode project` | Run `sync` |
| `auth` | Configuring or checking LLM API credentials | `skills-seed auth status` | Run `sync --semantic`, `rule`, or `workflow` |
| `workspace add` | Registering a workspace child project | `skills-seed workspace add <path>` | Run `sync` at the root |
| `sync --dry-run` | Confirming the sync file scope and readiness | `skills-seed sync --dry-run --focus <path>` | Adjust excludes or run `sync` |
| `sync` | Daily end-to-end refresh (zero-LLM default; optional `--semantic`) | `skills-seed sync` | Review output and `status` |

`--context` and `--context-path` add background only to one sync run. They do not persist as a Rule, Workflow, or Pattern. Use Rules and Workflows for durable constraints and procedures.

## Status and CodeGraph Inspection

| Command | Use it when | Common form | Effect |
|---|---|---|---|
| `status` | Inspecting index, semantic baseline, patterns, and workspace summary | `skills-seed status` | Read only |
| `codegraph query` | Searching local symbol definitions | `skills-seed codegraph query <name>` | Read only |
| `codegraph callers` / `callees` | Inspecting callers and callees | `skills-seed codegraph callers <symbol-id>` | Read only |
| `codegraph trace` / `impact` | Tracing call paths or change impact | `skills-seed codegraph impact <symbol-id>` | Read only |

When learned patterns go stale after source changes, re-run `skills-seed sync` (or `skills-seed sync --semantic`) rather than manually editing generated output.

## Rules and Workflows

| Command | Use it when | Common form | Key boundary |
|---|---|---|---|
| `rule` | Creating or incrementally refining a durable mandatory constraint | `skills-seed rule --name <name> --content "<constraint>"` | Same name refines by default; only `--overwrite` replaces fully |
| `rule show` | Viewing a rule summary or full content | `skills-seed rule show <id> --format json` | Read only |
| `workflow` | Creating or incrementally refining a task procedure | `skills-seed workflow --name <name> --content "<procedure>"` | Same name refines by default; conflicts remain to confirm |
| `workflow show` | Viewing a workflow summary or full content | `skills-seed workflow show <id> --format json` | Read only |

At a workspace root, a Rule's `--child`, `--project`, and `--path` must express a real, explicit scope. Do not let the tool or an Agent infer scope from prose. Run `skills-seed sync` after saving either resource; see [Knowledge Maintenance](Knowledge-Maintenance.md) for the full process.

## Automation, Recovery, and Reset

| Command | Use it when | Common form | Risk boundary |
|---|---|---|---|
| `hook install` | Offering an interactive learning choice before commit | `skills-seed hook install` | Skips by default; never blocks non-interactive use |
| `hook run` | Manually testing the hook menu | `skills-seed hook run` | Meaningful only interactively |
| `hook uninstall` | Removing the current project's hook | `skills-seed hook uninstall` | Does not delete learned data |
| `update` | Updating the installed CLI | `skills-seed update` | Downloads and verifies from GitHub Releases; animates lookup, download, verification, and installation; needs neither Go nor project state |
| `cli-skills install` | Installing the global CLI operation Skill | `skills-seed cli-skills install --target auto` | Does not manage generated project Skills |
| `cli-skills uninstall` | Removing that global CLI operation Skill | `skills-seed cli-skills uninstall --target codex` | Deletes only the fixed global target |
| `log` | Reading recent learning and generation changes | `skills-seed status` | Read-only summary, not detailed diagnostics |
| `sync --resume` | Continuing from a recoverable checkpoint | `skills-seed sync --resume` | Prefer over starting again |
| `sync --restart` | Explicitly discarding this run's recovery state | `skills-seed sync --restart` | Use only for incompatible state or untrustworthy input |
| `reset all` | Discarding all resettable knowledge before relearning | `skills-seed reset all` | Preserves config, Context, and generated output; resources enter a backup |
| `reset patterns ...` | Discarding only selected knowledge | `skills-seed reset patterns rules` | Combine patterns, rules, and workflows; patterns also clear dependent learning state |
| `reset` | Backing up all initialization state or changing mode | `skills-seed reset --mode project` | Moves old `.skills-seed` into a backup directory |

Run `skills-seed sync` immediately after a selective reset. For an interrupted run or one poor pattern, start with [Learning Failures and Manual Repair](Learning-Failures-and-Manual-Repair.md); correcting one pattern body usually starts with `patterns update`.

`update` uses the system `HTTPS_PROXY`, `HTTP_PROXY`, and `NO_PROXY` environment variables to reach GitHub Releases. The download stage shows bytes downloaded, total size, and percentage; each request waits for at most two minutes. If it fails after pausing at a stage, check the corresponding network path or proxy before retrying.

---

**Next:** [Knowledge Maintenance](Knowledge-Maintenance.md) - correct knowledge at the source for Patterns, Rules, Workflows, and the profile.

**Related:** [Learning and Sync](Learning-and-Sync.md) - understand the learning stages; [Learning Failures and Manual Repair](Learning-Failures-and-Manual-Repair.md) - choose resumption, restart, or reset.

**Language:** [简体中文](../Command-Workbench.md)
