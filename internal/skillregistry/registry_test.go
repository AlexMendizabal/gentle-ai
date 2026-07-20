package skillregistry

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRegenerateWritesRegistryAndCacheThenHitsCache(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSkill(t, filepath.Join(cwd, "skills", "react", "SKILL.md"), `---
name: react
description: React patterns
---

## Hard Rules

- Prefer composition.
- Keep state local.
`)

	if err := EnsureATLIgnored(cwd); err != nil {
		t.Fatalf("EnsureATLIgnored() error = %v", err)
	}
	first, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatalf("Regenerate() error = %v", err)
	}
	if !first.Regenerated || first.SkillCount != 1 || first.Reason != "fingerprint-changed" {
		t.Fatalf("first result = %#v", first)
	}
	registry, err := os.ReadFile(filepath.Join(cwd, RegistryRelPath))
	if err != nil {
		t.Fatalf("read registry: %v", err)
	}
	for _, want := range []string{"## Skills", "| `react` | React patterns | project |", filepath.Join(cwd, "skills", "react", "SKILL.md")} {
		if !strings.Contains(string(registry), want) {
			t.Fatalf("registry missing %q:\n%s", want, registry)
		}
	}
	if strings.Contains(string(registry), "Prefer composition") {
		t.Fatalf("registry should index skill paths, not copy skill rules:\n%s", registry)
	}
	if _, err := os.Stat(filepath.Join(cwd, CacheRelPath)); err != nil {
		t.Fatalf("cache missing: %v", err)
	}

	second, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatalf("second Regenerate() error = %v", err)
	}
	if second.Regenerated || second.Reason != "cache-hit" {
		t.Fatalf("second result = %#v", second)
	}
}

func TestRegenerateForceBypassesCacheAndProjectSkillWins(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSkill(t, filepath.Join(home, ".claude", "skills", "dup", "SKILL.md"), `---
name: dup
description: user copy
---

## Hard Rules

- User rule.
`)
	writeSkill(t, filepath.Join(cwd, "skills", "dup", "SKILL.md"), `---
name: dup
description: project copy
---

## Hard Rules

- Project rule.
`)

	first, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if first.SkillCount != 1 {
		t.Fatalf("SkillCount = %d, want 1", first.SkillCount)
	}
	forced, err := Regenerate(cwd, home, true)
	if err != nil {
		t.Fatal(err)
	}
	if !forced.Regenerated || forced.Reason != "forced" {
		t.Fatalf("forced result = %#v", forced)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	projectPath := filepath.Join(cwd, "skills", "dup", "SKILL.md")
	userPath := filepath.Join(home, ".claude", "skills", "dup", "SKILL.md")
	if !strings.Contains(registry, projectPath) || strings.Contains(registry, userPath) || strings.Contains(registry, "Project rule") || strings.Contains(registry, "User rule") {
		t.Fatalf("project skill should win over user duplicate:\n%s", registry)
	}
}

func TestRegenerateScansProjectOpenCodeSkillsBeforeGlobalOpenCode(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSkill(t, filepath.Join(home, ".config", "opencode", "skills", "dup", "SKILL.md"), `---
name: dup
description: global OpenCode copy
---

## Hard Rules

- Global OpenCode rule.
`)
	writeSkill(t, filepath.Join(cwd, ".opencode", "skills", "dup", "SKILL.md"), `---
name: dup
description: project OpenCode copy
---

## Hard Rules

- Project OpenCode rule.
`)

	result, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkillCount != 1 {
		t.Fatalf("SkillCount = %d, want 1", result.SkillCount)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	for _, want := range []string{filepath.FromSlash("- .opencode/skills"), filepath.Join(cwd, ".opencode", "skills", "dup", "SKILL.md")} {
		if !strings.Contains(registry, want) {
			t.Fatalf("registry missing %q:\n%s", want, registry)
		}
	}
	if strings.Contains(registry, filepath.Join(home, ".config", "opencode", "skills", "dup", "SKILL.md")) || strings.Contains(registry, "Global OpenCode rule") || strings.Contains(registry, "Project OpenCode rule") {
		t.Fatalf("project .opencode skill should win over global duplicate:\n%s", registry)
	}
}

func TestRegenerateKeepsUserSkillSourceOrderForGlobalDuplicates(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSkill(t, filepath.Join(home, ".claude", "skills", "dup", "SKILL.md"), `---
name: dup
description: Claude copy
---

## Hard Rules

- Claude rule.
`)
	writeSkill(t, filepath.Join(home, ".config", "opencode", "skills", "dup", "SKILL.md"), `---
name: dup
description: OpenCode copy
---

## Hard Rules

- OpenCode rule.
`)

	result, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkillCount != 1 {
		t.Fatalf("SkillCount = %d, want 1", result.SkillCount)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	openCodePath := filepath.Join(home, ".config", "opencode", "skills", "dup", "SKILL.md")
	claudePath := filepath.Join(home, ".claude", "skills", "dup", "SKILL.md")
	if !strings.Contains(registry, openCodePath) || strings.Contains(registry, claudePath) || strings.Contains(registry, "OpenCode rule") || strings.Contains(registry, "Claude rule") {
		t.Fatalf("user duplicate should respect UserSkillDirs source order:\n%s", registry)
	}
}

func TestUserSkillDirsIncludesSupportedAgentSkillLocations(t *testing.T) {
	home := t.TempDir()
	dirs := UserSkillDirs(home)

	for _, want := range []string{
		filepath.Join(home, ".config", "opencode", "skills"),
		filepath.Join(home, ".config", "kilo", "skills"),
		filepath.Join(home, ".claude", "skills"),
		filepath.Join(home, ".gemini", "skills"),
		filepath.Join(home, ".gemini", "antigravity", "skills"),
		filepath.Join(home, ".cursor", "skills"),
		filepath.Join(home, ".copilot", "skills"),
		filepath.Join(home, ".codex", "skills"),
		filepath.Join(home, ".codeium", "windsurf", "skills"),
		filepath.Join(home, ".config", "agents", "skills"),
		filepath.Join(home, ".kimi", "skills"),
		filepath.Join(home, ".qwen", "skills"),
		filepath.Join(home, ".kiro", "skills"),
		filepath.Join(home, ".openclaw", "skills"),
		filepath.Join(home, ".pi", "agent", "skills"),
		filepath.Join(home, ".agents", "skills"),
		filepath.Join(home, ".hermes", "skills"),
	} {
		if !containsPath(dirs, want) {
			t.Fatalf("UserSkillDirs() missing %q in %#v", want, dirs)
		}
	}
}

func TestProjectSkillDirsIncludesHermesSkillLocation(t *testing.T) {
	cwd := t.TempDir()
	dirs := ProjectSkillDirs(cwd)
	want := filepath.Join(cwd, ".hermes", "skills")
	if !containsPath(dirs, want) {
		t.Fatalf("ProjectSkillDirs() missing Hermes skill location %q", want)
	}
}

func TestProjectSkillDirsIncludesWorkspaceSkillLocations(t *testing.T) {
	cwd := t.TempDir()
	dirs := ProjectSkillDirs(cwd)

	for _, want := range []string{
		filepath.Join(cwd, "skills"),
		filepath.Join(cwd, ".opencode", "skills"),
		filepath.Join(cwd, ".claude", "skills"),
		filepath.Join(cwd, ".gemini", "skills"),
		filepath.Join(cwd, ".cursor", "skills"),
		filepath.Join(cwd, ".github", "skills"),
		filepath.Join(cwd, ".codex", "skills"),
		filepath.Join(cwd, ".qwen", "skills"),
		filepath.Join(cwd, ".kiro", "skills"),
		filepath.Join(cwd, ".openclaw", "skills"),
		filepath.Join(cwd, ".pi", "skills"),
		filepath.Join(cwd, ".agent", "skills"),
		filepath.Join(cwd, ".agents", "skills"),
		filepath.Join(cwd, ".atl", "skills"),
	} {
		if !containsPath(dirs, want) {
			t.Fatalf("ProjectSkillDirs() missing %q in %#v", want, dirs)
		}
	}
}

func TestRegenerateIndexesSkillWithoutCopyingRules(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSkill(t, filepath.Join(cwd, "skills", "go-testing", "SKILL.md"), `---
name: go-testing
description: "Trigger: Go tests. Apply focused Go testing patterns."
---

## Activation Contract

Use this for Go tests.

## Hard Rules

- Run focused tests before broad tests.
- Keep table tests readable.

	## Execution Steps

- This should not be copied.
`)

	result, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkillCount != 1 {
		t.Fatalf("SkillCount = %d, want 1", result.SkillCount)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	for _, want := range []string{"| `go-testing` | Trigger: Go tests. Apply focused Go testing patterns. | project |", filepath.Join(cwd, "skills", "go-testing", "SKILL.md"), "## Loading protocol"} {
		if !strings.Contains(registry, want) {
			t.Fatalf("registry missing %q:\n%s", want, registry)
		}
	}
	for _, dontWant := range []string{"Run focused tests before broad tests.", "Keep table tests readable.", "This should not be copied."} {
		if strings.Contains(registry, dontWant) {
			t.Fatalf("registry should not copy skill body content %q:\n%s", dontWant, registry)
		}
	}
}

func TestRegenerateIndexesFullMultilineDescription(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSkill(t, filepath.Join(cwd, "skills", "ai-sdk-5", "SKILL.md"), `---
name: ai-sdk-5
description: >
  Trigger: AI chat features, Vercel AI SDK 5, streaming UI.
  Use AI SDK 5 patterns and avoid v4 APIs.
license: Apache-2.0
---

## Hard Rules

- Do not copy this rule into the registry.
`)

	result, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkillCount != 1 {
		t.Fatalf("SkillCount = %d, want 1", result.SkillCount)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	for _, want := range []string{"Trigger: AI chat features, Vercel AI SDK 5, streaming UI. Use AI SDK 5 patterns and avoid v4 APIs.", filepath.Join(cwd, "skills", "ai-sdk-5", "SKILL.md")} {
		if !strings.Contains(registry, want) {
			t.Fatalf("registry missing %q:\n%s", want, registry)
		}
	}
	if strings.Contains(registry, "| `ai-sdk-5` | > |") || strings.Contains(registry, "Do not copy this rule") {
		t.Fatalf("registry should use full description and not body rules:\n%s", registry)
	}
}

func TestRegenerateExcludesSkillRegistrySharedAndSDD(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSkill(t, filepath.Join(cwd, "skills", "_shared", "SKILL.md"), `---
name: _shared
---

## Compact Rules
- no
`)
	writeSkill(t, filepath.Join(cwd, "skills", "skill-registry", "SKILL.md"), `---
name: skill-registry
---

## Compact Rules
- no
`)
	writeSkill(t, filepath.Join(cwd, "skills", "sdd-apply", "SKILL.md"), `---
name: sdd-apply
---

## Compact Rules
- no
`)
	writeSkill(t, filepath.Join(cwd, "skills", "go-testing", "SKILL.md"), `---
name: go-testing
---

## Compact Rules
- yes
`)
	result, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkillCount != 1 {
		t.Fatalf("SkillCount = %d, want 1", result.SkillCount)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	if !strings.Contains(registry, "go-testing") || strings.Contains(registry, "`sdd-apply`") || strings.Contains(registry, "`skill-registry`") {
		t.Fatalf("unexpected registry content:\n%s", registry)
	}
}

func TestParseFrontmatterHandlesCRLF(t *testing.T) {
	cases := []struct {
		name     string
		source   string
		wantName string
		wantDesc string
	}{
		{
			name:     "LF baseline",
			source:   "---\nname: demo\ndescription: ok\n---\n\nBody.\n",
			wantName: "demo",
			wantDesc: "ok",
		},
		{
			name:     "CRLF Windows",
			source:   "---\r\nname: demo\r\ndescription: ok\r\n---\r\n\r\nBody.\r\n",
			wantName: "demo",
			wantDesc: "ok",
		},
		{
			name:     "bare CR (legacy Mac)",
			source:   "---\rname: demo\rdescription: ok\r---\r\rBody.\r",
			wantName: "demo",
			wantDesc: "ok",
		},
		{
			name:     "mixed CRLF + LF",
			source:   "---\r\nname: demo\ndescription: ok\r\n---\n",
			wantName: "demo",
			wantDesc: "ok",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotName, gotDesc := parseFrontmatter(tc.source)
			if gotName != tc.wantName {
				t.Errorf("name = %q, want %q", gotName, tc.wantName)
			}
			if gotDesc != tc.wantDesc {
				t.Errorf("description = %q, want %q", gotDesc, tc.wantDesc)
			}
		})
	}
}

func TestFindAllSkillFilesFollowsSymlinkedSkillDir(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	// A real skill living outside the project, linked in as a project skill.
	// filepath.WalkDir would silently skip this; the one-level scan must not.
	realDir := filepath.Join(t.TempDir(), "linked-skill")
	writeSkill(t, filepath.Join(realDir, "SKILL.md"), `---
name: linked
description: linked via symlink
---

## Hard Rules

- ok
`)
	linkParent := filepath.Join(cwd, "skills")
	if err := os.MkdirAll(linkParent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, filepath.Join(linkParent, "linked")); err != nil {
		t.Skipf("symlink unsupported on this platform: %v", err)
	}

	result, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkillCount != 1 {
		t.Fatalf("SkillCount = %d, want 1 (symlinked skill dir must be indexed)", result.SkillCount)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	if !strings.Contains(registry, "`linked`") || !strings.Contains(registry, "linked via symlink") {
		t.Fatalf("registry missing symlinked skill:\n%s", registry)
	}
}

func TestRegenerateIgnoresNestedSkillMd(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSkill(t, filepath.Join(cwd, "skills", "parent", "SKILL.md"), `---
name: parent
description: top-level skill
---

## Hard Rules

- ok
`)
	// A SKILL.md bundled as an example inside the skill must not be indexed.
	writeSkill(t, filepath.Join(cwd, "skills", "parent", "examples", "SKILL.md"), `---
name: nested-example
description: should not be indexed
---

## Hard Rules

- no
`)

	result, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkillCount != 1 {
		t.Fatalf("SkillCount = %d, want 1 (nested SKILL.md must be ignored)", result.SkillCount)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	if strings.Contains(registry, "nested-example") || strings.Contains(registry, "should not be indexed") {
		t.Fatalf("nested SKILL.md leaked into registry:\n%s", registry)
	}
}

func TestListReturnsDedupedEntriesWithoutWriting(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSkill(t, filepath.Join(home, ".claude", "skills", "dup", "SKILL.md"), "---\nname: dup\ndescription: user copy\n---\n")
	writeSkill(t, filepath.Join(cwd, "skills", "dup", "SKILL.md"), "---\nname: dup\ndescription: project copy\n---\n")
	writeSkill(t, filepath.Join(cwd, "skills", "solo", "SKILL.md"), "---\nname: solo\ndescription: solo\n---\n")

	entries, err := List(cwd, home)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("len(entries) = %d, want 2", len(entries))
	}
	// Sorted by name: dup, solo. The project copy of dup must win.
	if entries[0].Name != "dup" || entries[0].Description != "project copy" {
		t.Fatalf("entries[0] = %#v, want project dup", entries[0])
	}
	if got := ScopeForPath(cwd, entries[0].Path); got != "project" {
		t.Fatalf("dup scope = %q, want project", got)
	}
	// List is read-only: it must not write the registry or cache.
	if _, err := os.Stat(filepath.Join(cwd, RegistryRelPath)); !os.IsNotExist(err) {
		t.Fatalf("List wrote registry (stat err = %v), want it absent", err)
	}
}

// --- .atl/skill-registry.sources (project-defined extra skill sources) ---

func TestExtraSourceDirsAbsentFileReturnsNil(t *testing.T) {
	cwd := t.TempDir()
	dirs, err := ExtraSourceDirs(cwd)
	if err != nil {
		t.Fatalf("ExtraSourceDirs() error = %v, want nil", err)
	}
	if dirs != nil {
		t.Fatalf("ExtraSourceDirs() = %#v, want nil when %s is absent", dirs, SourcesRelPath)
	}
}

func TestRegenerateWithoutSourcesFileMatchesBaselineBehavior(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSkill(t, filepath.Join(cwd, "skills", "react", "SKILL.md"), `---
name: react
description: React patterns
---
`)

	result, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkillCount != 1 || result.Reason != "fingerprint-changed" {
		t.Fatalf("result = %#v, want 1 skill / fingerprint-changed (no %s present)", result, SourcesRelPath)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	if strings.Contains(registry, "skill-registry.sources") {
		t.Fatalf("registry should not mention sources file when absent:\n%s", registry)
	}
}

func TestExtraSourceDirsParsesRelativeAbsoluteCommentsAndBlanks(t *testing.T) {
	cwd := t.TempDir()
	outside := t.TempDir()
	writeSourcesFile(t, cwd, "  backend/.agents/skills  \n\n# a full-line comment\nnested/skills\n"+outside+"\n")

	got, err := ExtraSourceDirs(cwd)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(cwd, "backend", ".agents", "skills"),
		filepath.Join(cwd, "nested", "skills"),
		filepath.Clean(outside),
	}
	if len(got) != len(want) {
		t.Fatalf("ExtraSourceDirs() = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ExtraSourceDirs()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestExtraSourceDirsIndexesRelativeNestedSkillAsProjectScope(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSourcesFile(t, cwd, "backend/.agents/skills\n")
	writeSkill(t, filepath.Join(cwd, "backend", ".agents", "skills", "foo", "SKILL.md"), `---
name: foo
description: FastAPI monorepo skill
---
`)

	result, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkillCount != 1 {
		t.Fatalf("SkillCount = %d, want 1", result.SkillCount)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	for _, want := range []string{
		"| `foo` | FastAPI monorepo skill | project |",
		filepath.Join(cwd, "backend", ".agents", "skills", "foo", "SKILL.md"),
		"- " + filepath.FromSlash("backend/.agents/skills"),
	} {
		if !strings.Contains(registry, want) {
			t.Fatalf("registry missing %q:\n%s", want, registry)
		}
	}
}

func TestExtraSourceDirsIgnoresCommentsBlanksAndNonexistentPaths(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSourcesFile(t, cwd, "# comment line\n\n  \nbackend/.agents/skills\ndoes-not-exist/skills\n")
	writeSkill(t, filepath.Join(cwd, "backend", ".agents", "skills", "foo", "SKILL.md"), `---
name: foo
description: extra source skill
---
`)

	result, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkillCount != 1 {
		t.Fatalf("SkillCount = %d, want 1 (comments/blanks ignored, nonexistent path skipped)", result.SkillCount)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	if strings.Contains(registry, "does-not-exist") {
		t.Fatalf("nonexistent extra source dir must be silently skipped:\n%s", registry)
	}
}

func TestExtraSourceDirsAbsolutePathOutsideCwdWorks(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	outside := t.TempDir()
	writeSourcesFile(t, cwd, outside+"\n")
	writeSkill(t, filepath.Join(outside, "bar", "SKILL.md"), `---
name: bar
description: shared skill outside the repo
---
`)

	result, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkillCount != 1 {
		t.Fatalf("SkillCount = %d, want 1", result.SkillCount)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	if !strings.Contains(registry, "| `bar` | shared skill outside the repo | user |") {
		t.Fatalf("registry missing absolute-outside-cwd skill (expected user scope):\n%s", registry)
	}
}

func TestExtraSourceDirsCacheHitsThenInvalidatesOnNewSkill(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	extraDir := filepath.Join(cwd, "backend", ".agents", "skills")
	writeSourcesFile(t, cwd, "backend/.agents/skills\n")
	writeSkill(t, filepath.Join(cwd, "skills", "baseline", "SKILL.md"), `---
name: baseline
description: baseline project skill
---
`)

	first, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Regenerated || first.SkillCount != 1 {
		t.Fatalf("first result = %#v", first)
	}

	second, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if second.Regenerated || second.Reason != "cache-hit" {
		t.Fatalf("second result = %#v, want cache-hit with no changes", second)
	}

	writeSkill(t, filepath.Join(extraDir, "foo", "SKILL.md"), `---
name: foo
description: added later via extra source
---
`)

	third, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if !third.Regenerated || third.SkillCount != 2 || third.Reason != "fingerprint-changed" {
		t.Fatalf("third result = %#v, want regenerated with 2 skills (new file in extra source dir must bust the cache)", third)
	}
}

func TestExtraSourceDirsProjectDedupeWinsOverUserDuplicate(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSourcesFile(t, cwd, "backend/.agents/skills\n")
	writeSkill(t, filepath.Join(home, ".claude", "skills", "dup", "SKILL.md"), `---
name: dup
description: user copy
---
`)
	writeSkill(t, filepath.Join(cwd, "backend", ".agents", "skills", "dup", "SKILL.md"), `---
name: dup
description: extra source copy
---
`)

	result, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.SkillCount != 1 {
		t.Fatalf("SkillCount = %d, want 1", result.SkillCount)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	extraPath := filepath.Join(cwd, "backend", ".agents", "skills", "dup", "SKILL.md")
	userPath := filepath.Join(home, ".claude", "skills", "dup", "SKILL.md")
	if !strings.Contains(registry, extraPath) || strings.Contains(registry, userPath) ||
		strings.Contains(registry, "user copy") {
		t.Fatalf("project extra-source skill should win over user duplicate:\n%s", registry)
	}
	if !strings.Contains(registry, "extra source copy") {
		t.Fatalf("registry missing winning description:\n%s", registry)
	}
}

func TestListIncludesExtraSourceDirs(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSourcesFile(t, cwd, "backend/.agents/skills\n")
	writeSkill(t, filepath.Join(cwd, "backend", ".agents", "skills", "foo", "SKILL.md"), `---
name: foo
description: extra
---
`)

	entries, err := List(cwd, home)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != "foo" {
		t.Fatalf("List() = %#v, want a single foo entry", entries)
	}
	if got := ScopeForPath(cwd, entries[0].Path); got != "project" {
		t.Fatalf("scope = %q, want project", got)
	}
	// List is read-only and must still not write anything.
	if _, err := os.Stat(filepath.Join(cwd, RegistryRelPath)); !os.IsNotExist(err) {
		t.Fatalf("List wrote registry (stat err = %v), want it absent", err)
	}
}

func TestExtraSourceDirsStripsUTF8BOM(t *testing.T) {
	cwd := t.TempDir()
	bom := "\xEF\xBB\xBF"
	writeSourcesFile(t, cwd, bom+"backend/.agents/skills\n")

	got, err := ExtraSourceDirs(cwd)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(cwd, "backend", ".agents", "skills")
	if len(got) != 1 || got[0] != want {
		t.Fatalf("ExtraSourceDirs() = %#v, want [%q] (leading UTF-8 BOM must be stripped)", got, want)
	}
}

func TestExtraSourceDirsPropagatesRealReadErrors(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	// Make the sources "file" a directory instead of a regular file, so
	// os.ReadFile fails with something other than IsNotExist.
	if err := os.MkdirAll(filepath.Join(cwd, SourcesRelPath), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := ExtraSourceDirs(cwd); err == nil {
		t.Fatal("ExtraSourceDirs() error = nil, want a propagated read error")
	}
	if _, err := Regenerate(cwd, home, false); err == nil {
		t.Fatal("Regenerate() error = nil, want the ExtraSourceDirs error threaded through resolveSkillDirs")
	}
	if _, err := List(cwd, home); err == nil {
		t.Fatal("List() error = nil, want the ExtraSourceDirs error threaded through resolveSkillDirs")
	}
}

func TestExtraSourceDirsRejectsOversizedFile(t *testing.T) {
	cwd := t.TempDir()
	data := make([]byte, maxSourcesFileSize+1)
	writeSourcesFile(t, cwd, string(data))

	if _, err := ExtraSourceDirs(cwd); err == nil {
		t.Fatal("ExtraSourceDirs() error = nil, want max-size rejection")
	}
}

func TestRegenerateInvalidatesCacheWhenEmptyDirAddedToSources(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	writeSkill(t, filepath.Join(cwd, "skills", "baseline", "SKILL.md"), `---
name: baseline
description: baseline project skill
---
`)

	first, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Regenerated || first.SkillCount != 1 {
		t.Fatalf("first result = %#v", first)
	}
	second, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if second.Regenerated || second.Reason != "cache-hit" {
		t.Fatalf("second result = %#v, want cache-hit", second)
	}

	// Point the sources file at a directory that exists but currently has no
	// SKILL.md in it. findAllSkillFiles contributes zero new files for it,
	// but the resolved dir set itself changed, so the fingerprint still must.
	emptyDir := filepath.Join(cwd, "backend", ".agents", "skills")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSourcesFile(t, cwd, "backend/.agents/skills\n")

	third, err := Regenerate(cwd, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if !third.Regenerated || third.SkillCount != 1 || third.Reason != "fingerprint-changed" {
		t.Fatalf("third result = %#v, want regenerated (empty extra-source dir must still bust the cache)", third)
	}
	registry := readFile(t, filepath.Join(cwd, RegistryRelPath))
	if !strings.Contains(registry, "- "+filepath.FromSlash("backend/.agents/skills")) {
		t.Fatalf("registry should list the newly added (empty) source dir:\n%s", registry)
	}
}

// --- .atl/.gitignore managed entries ---

func TestEnsureATLIgnoredWritesGlobExceptionPairForFreshSetup(t *testing.T) {
	cwd := t.TempDir()
	if err := EnsureATLIgnored(cwd); err != nil {
		t.Fatalf("EnsureATLIgnored() error = %v", err)
	}
	gitignore := readFile(t, filepath.Join(cwd, ".gitignore"))
	for _, want := range []string{atlIgnoreGlob, atlIgnoreSourcesException} {
		if !strings.Contains(gitignore, want) {
			t.Fatalf("gitignore missing %q:\n%s", want, gitignore)
		}
	}
	if strings.Contains(gitignore, "\n"+legacyAtlIgnoreEntry+"\n") {
		t.Fatalf("fresh gitignore should not contain the old directory-level entry:\n%s", gitignore)
	}

	// Idempotent: a second call must not duplicate the pair.
	if err := EnsureATLIgnored(cwd); err != nil {
		t.Fatal(err)
	}
	second := readFile(t, filepath.Join(cwd, ".gitignore"))
	if strings.Count(second, atlIgnoreGlob) != 1 || strings.Count(second, atlIgnoreSourcesException) != 1 {
		t.Fatalf("EnsureATLIgnored should be idempotent, got duplicated entries:\n%s", second)
	}
}

func TestEnsureATLIgnoredMigratesLegacyDirectoryEntryToPair(t *testing.T) {
	cwd := t.TempDir()
	legacy := "# Local AI runtime state\n.atl/\n"
	if err := os.WriteFile(filepath.Join(cwd, ".gitignore"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := EnsureATLIgnored(cwd); err != nil {
		t.Fatalf("EnsureATLIgnored() error = %v", err)
	}
	migrated := readFile(t, filepath.Join(cwd, ".gitignore"))
	if strings.Contains(migrated, "\n"+legacyAtlIgnoreEntry+"\n") {
		t.Fatalf("legacy %q entry should have been migrated away:\n%s", legacyAtlIgnoreEntry, migrated)
	}
	for _, want := range []string{atlIgnoreGlob, atlIgnoreSourcesException} {
		if !strings.Contains(migrated, want) {
			t.Fatalf("migrated gitignore missing %q:\n%s", want, migrated)
		}
	}

	// Idempotent: re-running after migration must not add a second pair.
	if err := EnsureATLIgnored(cwd); err != nil {
		t.Fatal(err)
	}
	second := readFile(t, filepath.Join(cwd, ".gitignore"))
	if strings.Count(second, atlIgnoreGlob) != 1 || strings.Count(second, atlIgnoreSourcesException) != 1 {
		t.Fatalf("re-running after migration duplicated entries:\n%s", second)
	}
}

func TestEnsureATLIgnoredKeepsSourcesFileIncludableViaGit(t *testing.T) {
	if testing.Short() {
		t.Skip("uses real git commands")
	}
	repo := t.TempDir()
	runGitCmd(t, repo, "init")

	if err := EnsureATLIgnored(repo); err != nil {
		t.Fatalf("EnsureATLIgnored() error = %v", err)
	}
	writeSourcesFile(t, repo, "backend/.agents/skills\n")
	if err := os.WriteFile(filepath.Join(repo, RegistryRelPath), []byte("registry"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, CacheRelPath), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	if !gitIgnoresPath(t, repo, RegistryRelPath) {
		t.Fatalf("%s should remain ignored", RegistryRelPath)
	}
	if !gitIgnoresPath(t, repo, CacheRelPath) {
		t.Fatalf("%s should remain ignored", CacheRelPath)
	}
	if gitIgnoresPath(t, repo, SourcesRelPath) {
		t.Fatalf("%s should be includable (not ignored) so it can be committed", SourcesRelPath)
	}
}

func runGitCmd(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func gitIgnoresPath(t *testing.T, repo, relPath string) bool {
	t.Helper()
	cmd := exec.Command("git", "-C", repo, "check-ignore", "-q", relPath)
	return cmd.Run() == nil
}

func writeSkill(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeSourcesFile(t *testing.T, cwd, content string) {
	t.Helper()
	path := filepath.Join(cwd, SourcesRelPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func containsPath(paths []string, want string) bool {
	want = filepath.Clean(want)
	for _, path := range paths {
		if filepath.Clean(path) == want {
			return true
		}
	}
	return false
}
