# Skill Registry

← [Back to README](../README.md)

The skill registry is a project-local index that lets every supported agent find the same skills without rewriting them. It stores skill names, full descriptions, scopes, and exact `SKILL.md` paths.

## When To Use It

Use `gentle-ai skill-registry refresh` after you add, remove, rename, or move skills. Normal installs wire this refresh into startup hooks where the agent supports them, including Codex, Claude Code, OpenCode, and Pi through `gentle-pi`.

## Runtime Flow

```text
User task
   │
   ▼
Orchestrator reads .atl/skill-registry.md
   │
   ▼
Matches task + file context against full skill descriptions
   │
   ▼
Passes exact SKILL.md paths to subagent
   │
   ▼
Subagent reads full skills before work
   │
   ▼
Subagent executes with original skill intent preserved
```

## Refresh Flow

```text
gentle-ai skill-registry refresh
   │
   ├─ Scan project skill roots first
   │     skills/, .opencode/skills/, .claude/skills/, ...
   │
   ├─ Scan project-defined extra sources second
   │     paths listed in .atl/skill-registry.sources
   │
   ├─ Scan global agent skill roots third
   │     ~/.config/opencode/skills/, ~/.claude/skills/, ...
   │
   ├─ Deduplicate by skill name
   │     project skill wins over global skill
   │
   ├─ Parse frontmatter
   │     name + full description + path + scope
   │
   └─ Write .atl/skill-registry.md + cache
```

## Project-Defined Extra Sources

Some repos keep Agent Skills in a nested directory instead of one of the
built-in roots — for example a monorepo-style backend at `backend/.agents/skills`.
`ProjectSkillDirs` only scans hardcoded repo-root paths, so those skills would
otherwise be dropped on every `refresh`.

Add an optional `.atl/skill-registry.sources` file to list extra directories to
scan, one path per line:

```text
# .atl/skill-registry.sources
backend/.agents/skills
```

Rules:

- One path per line. Blank lines and lines starting with `#` are ignored.
- Relative paths are resolved against the current working directory.
- Absolute paths are used as-is (useful for a skill directory shared outside the repo).
- Listed paths that don't exist are silently skipped — same as any other skill root.
- Extra sources are scanned **after** the built-in project roots and **before**
  global/user roots, so a project copy still wins dedupe over a user copy with
  the same skill name.
- A skill found under an extra source that resolves under the project's `cwd`
  is reported with `project` scope; a skill found via an absolute path outside
  `cwd` is reported with `user` scope, matching how scope is derived everywhere
  else in the registry. A relative line that walks out of the project with
  `../` (e.g. `../shared-skills`) resolves outside `cwd` too, so it also
  reports as `user` scope even though the line itself was relative.
- This file is optional. Projects without it see byte-identical behavior to
  today, and `skill-registry list` reflects the same extra sources as `refresh`.
- **The sources file is meant to be committed.** Unlike the generated
  `.atl/skill-registry.md` and its cache, `.atl/skill-registry.sources` is
  project-authored config that should be shared with the team. `EnsureATLIgnored`
  therefore ignores the rest of `.atl/` file-by-file (`.atl/*`) and carves out
  an explicit exception (`!.atl/skill-registry.sources`) instead of ignoring
  the whole directory — a directory-level `.atl/` ignore would make the
  sources file impossible to re-include, since git cannot un-ignore a file
  whose parent directory is itself excluded. Existing repos with the old
  single-line `.atl/` entry are migrated to the glob+exception pair
  automatically the next time `refresh` runs.

## Registry Contract

The registry is an **index**, not a generated summary.

| Field | Meaning |
| --- | --- |
| `Skill` | Skill `name` from frontmatter, or directory name fallback |
| `Trigger / description` | Full `description`, including YAML folded multiline descriptions |
| `Scope` | `project` or `user` |
| `Path` | Exact `SKILL.md` file to load |

## Skill Loading Contract

Delegators pass paths, not digested rules:

```markdown
## Skills to load before work

Read these exact files before reading, writing, reviewing, testing, or creating artifacts:

- /path/to/skills/go-testing/SKILL.md
- /path/to/skills/docs-writer/SKILL.md
```

The subagent then reads those files. This keeps the original `SKILL.md` as the source of truth and avoids breaking author intent through automatic summarization.

## Skill Authoring Flow

```text
New reusable pattern
   │
   ▼
skill-creator creates SKILL.md
   │
   ▼
skill-registry indexes SKILL.md path and full description
   │
   ▼
orchestrator passes matching paths to agents
```

## Skill Improvement Flow

```text
Existing skills
   │
   ▼
skill-improver reads .atl/skill-registry.md
   │
   ▼
Audits each indexed SKILL.md against docs/skill-style-guide.md
   │
   ├─ Audit mode: report issues only
   │
   └─ Apply mode: safely refactor skills and preserve intent
   │
   ▼
Run gentle-ai skill-registry refresh again
```

## Why Not Compact Rules?

Compact rules were cheaper per delegation but could distort skills. The index-first design spends tokens only when a subagent actually needs a skill, and it preserves the complete runtime contract.

| Design | Benefit | Tradeoff |
| --- | --- | --- |
| Compact summaries | Small prompt injection | Can lose nuance and break custom skills |
| Index + paths | Preserves full skill intent | Subagents read selected full skills |

## Excluded Skills

The registry never indexes `_shared`, `skill-registry`, or any `sdd-*` skill.
The first two are internal plumbing; `sdd-*` skills are orchestrator-managed by
the SDD workflow, not delegator-selected. This exclusion is intentional and
silent, so a user skill whose name collides with these prefixes is dropped
without a warning.

## Inspecting Without Writing

`skill-registry list` resolves the same deduplicated skill set as `refresh`, but
prints it instead of writing `.atl/skill-registry.md`, the cache, or
`.gitignore`. Handy for debugging what a delegator would see.

```bash
gentle-ai skill-registry list          # name<TAB>scope<TAB>path
gentle-ai skill-registry list --json   # machine-readable, includes descriptions
```

## Quick Check

```bash
gentle-ai skill-registry refresh --force
```

Open `.atl/skill-registry.md` and verify each row has a useful description and a real `SKILL.md` path.

← [Back to README](../README.md)
