# Getting Started

By default, `sync` scans locally with CodeGraph (external first, bundled 1.6.7 fallback) and renders a lightweight `SKILL.md` (with a direct module retrieval table and conditional read rules) plus classic layered on-demand `references/` without calling an LLM, safely cleaning up legacy flattened files on upgrade. Use `sync --semantic` or `sync --semantic --focus <path>` for signature-level semantic refinement. See [Learning and Sync](Learning-and-Sync.md).

This page sets up one project. For a multi-repository root, see [Workspace](Workspace.md).

> **Use this page when:** you are generating Skills for an existing Git project for the first time, or need to reconfirm the shortest first-setup path.

## Prerequisites

- Work inside a Git project, or a subdirectory from which its Git root is discoverable.
- Install `skills-seed`.
- Configure an API key for OpenAI, Anthropic, or Gemini (via `skills-seed auth` or environment variables) if you plan to use `--semantic`, `rule`, or `workflow`. Zero-LLM `skills-seed sync` works without any API key.

Download the archive for the current system and architecture from the [latest release](https://github.com/silaswei-io/skills-seed/releases/latest), extract `skills-seed` (`skills-seed.exe` on Windows), and place it on `PATH`. Then verify it:

```bash
skills-seed --version
```

To update an installed CLI later:

```bash
skills-seed update
```

The command downloads and verifies an official release, requires no local Go installation, and does not affect project `.skills-seed` state. Building from source is for contributors:

```bash
go build -o skills-seed ./cmd/skills-seed
./skills-seed --version
```

## Initialize a Project

Run this at the project root:

```bash
skills-seed init
```

Interactive initialization selects project mode, LLM provider, Skills output directory/symlinks, locale, and base configuration. In automation, provide those choices explicitly:

```bash
skills-seed init --mode project --provider openai --skills-dir .agents/skills --link .claude/skills --locale en-US --yes
```

Use `skills-seed init --skills-name team-guide` to choose the generated Skill name. The exact name is used in `SKILL.md` frontmatter and the final output directory, such as `.agents/skills/team-guide/`; no `-dev` suffix is appended. Names must contain 1–64 lowercase letters, digits, or hyphens, with no leading, trailing, or consecutive hyphens. Omit it to keep the project-derived default.

After initialization, `.skills-seed/` is the local working area for project knowledge. It holds configuration, user resources, learning state, runtime archives, and local data. Teams decide which collaborative files belong in version control.

## Configure LLM and Output Directory

`llm.provider` and `llm.model` select the official SDK (OpenAI, Anthropic, or Gemini; credentials managed via `skills-seed auth` or environment variables). `skills.dir` (default `.agents/skills`) sets the single-source primary output directory, and `skills.links` optionally maintains relative symlink mirrors such as `.claude/skills` or `.cursor/skills`.

Routine sync runs in fast zero-LLM mode by default; use `skills-seed sync --semantic` when you want semantic refinement. The [configuration reference](Reference.md) remains canonical for all fields.

## Learn and Generate for the First Time

```bash
skills-seed sync
```

`sync` is the normal entry point: it scans locally with CodeGraph and renders modular Skills. The first run indexes all source files; later runs prefer incremental state.

The primary output directory follows `skills.dir` (default `.agents/skills/<project>-dev/SKILL.md`), with optional relative symlink mirrors configured via `skills.links`.

## Verify the Result

1. Check the terminal summary for successful learning and generation.
2. Open the generated `SKILL.md` and confirm it clearly presents positioning, 3 conditional read rules, the module knowledge retrieval table, a compact layered reference shelf, and `codegraph` query hints, with on-demand links to `references/modules/<mod>.md`, `business-methods.md`, `patterns/*.md`, `project-overview.md`, `project-spec.md`, user Rules, and Workflows.
3. Use `skills-seed status` to inspect index, semantic baseline, and learned state; inside isolated Git worktrees you can also run `skills-seed codegraph query <keyword>` to fall back read-only to the main repository index.
4. In a real change, verify that the target Agent loads the entry Skill and finds the correct module and constraints.

If the first run stops, do not delete `.skills-seed` first. Use [Operations and Recovery](Operations.md) to decide whether `sync --resume` is appropriate.

## Next Steps

- Read [Core Concepts](Concepts.md) to understand what learning stores.
- Read [Configuration and Reference](Reference.md) to control scope, model, parallelism, or output paths.
- Read [Rules and Workflows](Rules-and-Workflows.md) to record constraints that source code cannot prove.

---

**Next:** [Core Concepts](Concepts.md) - distinguish Rules, Workflows, Context, and source-learned knowledge.

**Related:** [Workspace](Workspace.md) - initialize a multi-project root; [Learning Failures and Manual Repair](Learning-Failures-and-Manual-Repair.md) - handle an interrupted first run.

**Language:** [简体中文](../Getting-Started.md)
