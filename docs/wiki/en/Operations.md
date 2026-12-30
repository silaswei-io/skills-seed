# Operations and Recovery

By default, `sync` scan locally with CodeGraph (external first, bundled fallback), then select important semantic gaps using changed knowledge evidence and local call relationships. Candidates are dynamically batched by priority and evidence capacity, with independent review and checkpoints. When AI is unavailable, navigation remains usable and pending gaps are recorded. Use `sync --semantic --focus <path>` for explicit deeper analysis. See [Learning and Sync](Learning-and-Sync.md).

> **Use this page when:** sync stops, an Agent call fails, output is unexpected, or you need to decide between archives, resumption, and an explicit restart.

## First Identify the Failure Stage

| Symptom | Check first | Common response |
|---|---|---|
| Unexpected file scope | `sync --dry-run`, exclude configuration | Correct scope or Git-ignore policy |
| Agenda or source-analysis failure | Runtime inputs, rendered prompt, Agent-output archive | Correct Agent, model, Schema, or input boundary, then resume |
| Independent-review failure | Current focus candidates and evidence archive | Check whether output violates structure or evidence scope |
| Generation failure | Stored profile, rules, patterns, and templates | Correct data or template, then regenerate |
| Child-project Skill output reported outside the project | Child `profile.root_path`, `skills.dir`, `skills.links`, and target symlinks | Relative paths resolve from the child root; confirm the real target still lies inside it |
| Isolated worktree `codegraph` fallback error | Main worktree `.codegraph/codegraph.db` presence, corruption/old schema, or symlinks | Fallback mode is strictly read-only and never modifies main DB; run `skills-seed sync` in main repo or locally |
| Incompatible command state | Runtime and command-state diagnostic | Restart explicitly; do not silently clear state |

## Runtime Archives

`.skills-seed/runtime/` contains diagnostic artifacts and should not normally be edited directly. It commonly includes:

- Rendered prompts and manifests.
- Agent raw output, final content, stderr, and call manifests.
- Candidate files, focus inputs, and error diagnostics; resumable checkpoints live under `.skills-seed/cache/`, and generated-Skills manifests (version, template, knowledge, and file-hash metadata) live at `.skills-seed/cache/generated-skills/<target>/manifest.json`.
- Execution logs when file logging is explicitly enabled (read-only commands such as `status`, `codegraph`, and `--dry-run` never write file logs).

The `raw`, `stderr`, and `manifest` paths in an error are first-hand evidence. Read their concrete upstream error before guessing from a top-level "Agent call failed" message.

## Resume or Restart

Learning persists recoverable state. After a normal interruption, recoverable Agent failure, or local save failure, prefer:

```bash
skills-seed sync --resume
```

Resumption should consume the saved candidates, agenda, and focus checkpoints directly. It does not rerun candidate selection or agenda planning, and processes only unfinished focuses. Restart only when state versions are incompatible, inputs are no longer trustworthy, or the user explicitly requests it. The CLI should report incompatibility rather than silently deleting all state.

Resumption revalidates saved Pattern-normalization decisions. If one merges distinct capability entries, the CLI retains separate candidates and replaces that checkpoint. This repair does not require `--restart`.

If interruption happened after pattern admission, resumption can show `0` pending analysis files. That is normal: the CLI continues the source baseline, authority rules, and project-map refresh, while the final learning summary keeps the committed pattern counts and original change scope.

## Agent and Structured-Output Failures

Use this order:

1. Confirm the configured Agent CLI and model are usable in the environment.
2. Read HTTP, rate-limit, authentication, proxy, or Schema errors in raw output.
3. For retryable rate-limit or overload failures, wait for retry or adjust retry configuration.
4. For input or JSON Schema validation errors, fix the caller or output contract; retrying the same request is usually useless.
5. When switching Agents, keep analysis Agent and Skills output target distinct.

## Daily Inspection Commands

```bash
skills-seed sync --dry-run
skills-seed status
```

`skills-seed status` reads runtime records under `.skills-seed/store/journal/`; workspace roots merge child-project records before display.

See [Learning Failures and Manual Repair](Learning-Failures-and-Manual-Repair.md) for the full repair decision process, and the [command reference](../../COMMANDS.EN.md) and [configuration reference](../../CONFIGURATION.EN.md) for details.

---

**Next:** [Learning Failures and Manual Repair](Learning-Failures-and-Manual-Repair.md) - preserve evidence, classify a failure, then resume or explicitly restart.

**Related:** [Configuration and Reference](Reference.md) - find runtime directories and configuration fields; [Command Workbench](Command-Workbench.md) - choose a diagnostic command.

**Language:** [简体中文](../Operations.md)
