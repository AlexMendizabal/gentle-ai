package skillregistry

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gentleman-programming/gentle-ai/internal/components/filemerge"
)

const (
	RegistryRelPath = ".atl/skill-registry.md"
	CacheRelPath    = ".atl/.skill-registry.cache.json"
	SourcesRelPath  = ".atl/skill-registry.sources"
	RegistrySchema  = 4
	sectionMarker   = "## Skills"

	// atlIgnoreGlob + atlIgnoreSourcesException are the managed .gitignore
	// pair. A directory-level ".atl/" ignore (the old behavior) makes
	// SourcesRelPath impossible to re-include: git cannot un-ignore a file
	// whose parent directory is itself excluded. Ignoring file-by-file via
	// the glob lets the "!" negation actually work, so the committed sources
	// file stays trackable while the generated registry/cache stay ignored.
	atlIgnoreGlob             = ".atl/*"
	atlIgnoreSourcesException = "!" + SourcesRelPath

	// legacyAtlIgnoreEntry / legacyAtlIgnoreEntryNoSlash are the pre-fix
	// single-line managed entries. EnsureATLIgnored migrates either of them
	// in place to the glob+exception pair above.
	legacyAtlIgnoreEntry        = ".atl/"
	legacyAtlIgnoreEntryNoSlash = ".atl"
)

// Excluded skills never appear in the registry. This policy is intentionally
// hardcoded and applied silently: `_shared` and `skill-registry` are internal
// plumbing, and `sdd-*` skills are orchestrator-managed via the SDD workflow,
// not delegator-selected. NOTE: a user skill whose name collides with these
// (e.g. any name starting with `sdd-`) is dropped without warning. Revisit as
// configuration if that collision ever becomes a real constraint.
var (
	excludeNames    = map[string]bool{"_shared": true, "skill-registry": true}
	excludePrefixes = []string{"sdd-"}
	frontmatterLine = regexp.MustCompile(`^(\w+):\s*(.*)$`)
)

type SkillEntry struct {
	Name        string
	Path        string
	Description string
}

type Result struct {
	Regenerated bool
	SkillCount  int
	Reason      string
	Registry    string
	Cache       string
}

type cacheFile struct {
	Fingerprint string `json:"fingerprint"`
}

// Keep these source roots in sync with the gentle-pi skill-registry extension.
func UserSkillDirs(home string) []string {
	return []string{
		// Gentle AI/Pi and generic Agent Skills locations.
		filepath.Join(home, ".pi", "agent", "skills"),
		filepath.Join(home, ".config", "agents", "skills"),
		filepath.Join(home, ".agents", "skills"),
		filepath.Join(home, ".kimi", "skills"),

		// Agent-specific global skill locations supported by Gentle AI adapters.
		filepath.Join(home, ".config", "opencode", "skills"),
		filepath.Join(home, ".config", "kilo", "skills"),
		filepath.Join(home, ".claude", "skills"),
		filepath.Join(home, ".gemini", "skills"),
		filepath.Join(home, ".gemini", "antigravity", "skills"),
		filepath.Join(home, ".cursor", "skills"),
		filepath.Join(home, ".copilot", "skills"),
		filepath.Join(home, ".codex", "skills"),
		filepath.Join(home, ".codeium", "windsurf", "skills"),
		filepath.Join(home, ".qwen", "skills"),
		filepath.Join(home, ".kiro", "skills"),
		filepath.Join(home, ".openclaw", "skills"),
		filepath.Join(home, ".hermes", "skills"),
	}
}

func ProjectSkillDirs(cwd string) []string {
	return []string{
		// Generic project skills first: repo-local intent beats user/global skills.
		filepath.Join(cwd, "skills"),

		// Agent-native workspace skill locations.
		filepath.Join(cwd, ".opencode", "skills"),
		filepath.Join(cwd, ".claude", "skills"),
		filepath.Join(cwd, ".gemini", "skills"),
		filepath.Join(cwd, ".cursor", "skills"),
		filepath.Join(cwd, ".github", "skills"),
		filepath.Join(cwd, ".codex", "skills"),
		filepath.Join(cwd, ".qwen", "skills"),
		filepath.Join(cwd, ".kiro", "skills"),
		filepath.Join(cwd, ".openclaw", "skills"),

		// Gentle AI/Pi and generic Agent Skills workspace locations.
		filepath.Join(cwd, ".pi", "skills"),
		filepath.Join(cwd, ".agent", "skills"),
		filepath.Join(cwd, ".agents", "skills"),
		filepath.Join(cwd, ".atl", "skills"),
		filepath.Join(cwd, ".hermes", "skills"),
	}
}

// maxSourcesFileSize mirrors filemerge.maxAtomicFileSize (16 MiB). Duplicated
// locally rather than imported: filemerge's constant is unexported, and
// pulling in the whole package here just to cap a plain-text config file
// isn't worth the extra coupling.
const maxSourcesFileSize = 16 << 20

// ExtraSourceDirs reads project-defined extra skill source directories from
// SourcesRelPath (".atl/skill-registry.sources"), one path per line. Blank
// lines and lines starting with "#" are ignored. Relative paths are resolved
// against cwd; absolute paths are used as-is. A leading UTF-8 BOM (common
// when the file is created or edited with Notepad on Windows) is stripped
// before parsing. A missing sources file returns (nil, nil) so projects that
// never opt in see byte-identical behavior; any other read error (permission
// denied, oversized file, ...) is propagated rather than swallowed.
func ExtraSourceDirs(cwd string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(cwd, SourcesRelPath))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", SourcesRelPath, err)
	}
	if len(data) > maxSourcesFileSize {
		return nil, fmt.Errorf("%s exceeds max size of %d bytes", SourcesRelPath, maxSourcesFileSize)
	}

	content := strings.TrimPrefix(string(data), "\ufeff")
	var dirs []string
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if filepath.IsAbs(trimmed) {
			dirs = append(dirs, filepath.Clean(trimmed))
		} else {
			dirs = append(dirs, filepath.Join(cwd, trimmed))
		}
	}
	return dirs, nil
}

// resolveSkillDirs builds the deduplicated, existing source directories
// shared by Regenerate and List: project dirs first (repo-local intent beats
// user/global skills), then project-defined extra sources, then user/global
// dirs last. It stays unexported deliberately: it is glue between the two
// exported entry points, not a source-root list callers should depend on
// directly the way they can with ProjectSkillDirs/UserSkillDirs/ExtraSourceDirs.
func resolveSkillDirs(cwd, home string) ([]string, error) {
	extra, err := ExtraSourceDirs(cwd)
	if err != nil {
		return nil, err
	}
	dirs := append(ProjectSkillDirs(cwd), extra...)
	dirs = append(dirs, UserSkillDirs(home)...)
	return uniqueExistingDirs(dirs), nil
}

func Regenerate(cwd, home string, force bool) (Result, error) {
	cwd = filepath.Clean(cwd)
	home = filepath.Clean(home)

	existingDirs, err := resolveSkillDirs(cwd, home)
	if err != nil {
		return Result{}, err
	}
	files, err := findAllSkillFiles(existingDirs)
	if err != nil {
		return Result{}, err
	}

	registryPath := filepath.Join(cwd, RegistryRelPath)
	cachePath := filepath.Join(cwd, CacheRelPath)
	fp := Fingerprint(existingDirs, files)
	cached := readCachedFingerprint(cachePath)
	if !force && cached == fp && fileExists(registryPath) {
		return Result{Regenerated: false, Reason: "cache-hit", Registry: registryPath, Cache: cachePath}, nil
	}

	entries := make([]SkillEntry, 0, len(files))
	for _, file := range files {
		entry, ok := LoadSkill(file)
		if ok {
			entries = append(entries, entry)
		}
	}
	entries = dedupeBySkillName(entries, cwd)

	sources := make([]string, 0, len(existingDirs))
	for _, dir := range existingDirs {
		rel, err := filepath.Rel(cwd, dir)
		if err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			sources = append(sources, rel)
		} else if err == nil && rel == "." {
			sources = append(sources, ".")
		} else {
			sources = append(sources, dir)
		}
	}

	if err := os.MkdirAll(filepath.Join(cwd, ".atl"), 0o755); err != nil {
		return Result{}, fmt.Errorf("create .atl directory: %w", err)
	}
	md := RenderRegistry(cwd, sources, entries)
	if _, err := filemerge.WriteFileAtomic(registryPath, []byte(md), 0o644); err != nil {
		return Result{}, fmt.Errorf("write registry: %w", err)
	}
	cacheBytes, err := json.MarshalIndent(cacheFile{Fingerprint: fp}, "", "  ")
	if err != nil {
		return Result{}, err
	}
	cacheBytes = append(cacheBytes, '\n')
	if _, err := filemerge.WriteFileAtomic(cachePath, cacheBytes, 0o644); err != nil {
		return Result{}, fmt.Errorf("write registry cache: %w", err)
	}

	reason := "fingerprint-changed"
	if force {
		reason = "forced"
	}
	return Result{Regenerated: true, SkillCount: len(entries), Reason: reason, Registry: registryPath, Cache: cachePath}, nil
}

// List resolves the deduplicated, sorted set of skills that Regenerate would
// index, without writing the registry, cache, or .gitignore. It is the
// read-only inspection path behind `gentle-ai skill-registry list`.
func List(cwd, home string) ([]SkillEntry, error) {
	cwd = filepath.Clean(cwd)
	home = filepath.Clean(home)
	existingDirs, err := resolveSkillDirs(cwd, home)
	if err != nil {
		return nil, err
	}
	files, err := findAllSkillFiles(existingDirs)
	if err != nil {
		return nil, err
	}
	entries := make([]SkillEntry, 0, len(files))
	for _, file := range files {
		if entry, ok := LoadSkill(file); ok {
			entries = append(entries, entry)
		}
	}
	return dedupeBySkillName(entries, cwd), nil
}

// EnsureATLIgnored writes (or migrates) the managed .gitignore entries for
// the .atl runtime directory. It ignores the directory's contents file by
// file via a glob (atlIgnoreGlob) rather than the directory itself, and
// carves out an exception for SourcesRelPath so that the project-defined
// extra-sources config — meant to be committed and shared — can actually be
// tracked. A directory-level ".atl/" ignore would make that impossible: git
// cannot re-include a path whose parent directory is itself excluded.
func EnsureATLIgnored(cwd string) error {
	gitignorePath := filepath.Join(cwd, ".gitignore")
	existingBytes, err := os.ReadFile(gitignorePath)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read .gitignore: %w", err)
	}
	existing := string(existingBytes)
	lines := strings.Split(existing, "\n")

	hasGlob, hasException := false, false
	legacyIndex := -1
	for i, line := range lines {
		switch strings.TrimSpace(line) {
		case atlIgnoreGlob:
			hasGlob = true
		case atlIgnoreSourcesException:
			hasException = true
		case legacyAtlIgnoreEntry, legacyAtlIgnoreEntryNoSlash:
			legacyIndex = i
		}
	}
	if hasGlob && hasException {
		return nil
	}

	// Migrate a pre-existing single-line managed entry (".atl" or ".atl/")
	// to the glob+exception pair in place, in the same spot in the file.
	if legacyIndex >= 0 {
		migrated := make([]string, 0, len(lines)+1)
		migrated = append(migrated, lines[:legacyIndex]...)
		migrated = append(migrated, atlIgnoreGlob, atlIgnoreSourcesException)
		migrated = append(migrated, lines[legacyIndex+1:]...)
		content := strings.TrimRight(strings.Join(migrated, "\n"), "\n") + "\n"
		if _, err := filemerge.WriteFileAtomic(gitignorePath, []byte(content), 0o644); err != nil {
			return fmt.Errorf("write .gitignore: %w", err)
		}
		return nil
	}

	var toAppend []string
	if !hasGlob {
		toAppend = append(toAppend, atlIgnoreGlob)
	}
	if !hasException {
		toAppend = append(toAppend, atlIgnoreSourcesException)
	}
	prefix := ""
	if len(existing) > 0 && !strings.HasSuffix(existing, "\n") {
		prefix = "\n"
	}
	header := ""
	if !hasGlob && !strings.Contains(existing, "# Local AI runtime state") && !strings.Contains(existing, "# Local Pi runtime state") {
		header = "# Local AI runtime state\n"
	}
	// Atomic write guards against concurrent startup hooks (Codex + OpenCode +
	// Claude) racing on .gitignore, matching how the registry file is written.
	content := existing + prefix + header + strings.Join(toAppend, "\n") + "\n"
	if _, err := filemerge.WriteFileAtomic(gitignorePath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write .gitignore: %w", err)
	}
	return nil
}

// Fingerprint hashes both the resolved set of scanned directories and the
// discovered skill files. Dirs matter on their own (not just via the files
// they contain): editing .atl/skill-registry.sources to add a directory that
// exists but currently has no SKILL.md in it must still invalidate the
// cache, so "Sources scanned" in the rendered registry gets refreshed even
// though findAllSkillFiles contributes zero new files for it.
func Fingerprint(dirs, files []string) string {
	lines := make([]string, 0, len(dirs)+len(files)+1)
	lines = append(lines, fmt.Sprintf("schema:%d", RegistrySchema))
	for _, dir := range dirs {
		lines = append(lines, "dir:"+dir)
	}
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil {
			lines = append(lines, file+":missing")
			continue
		}
		lines = append(lines, fmt.Sprintf("%s:%d:%d", file, info.ModTime().UnixNano(), info.Size()))
	}
	sort.Strings(lines)
	sum := sha1.Sum([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

func LoadSkill(file string) (SkillEntry, bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		return SkillEntry{}, false
	}
	name, desc := parseFrontmatter(string(data))
	if strings.TrimSpace(name) == "" {
		name = filepath.Base(filepath.Dir(file))
	}
	if isExcluded(name) {
		return SkillEntry{}, false
	}
	return SkillEntry{Name: name, Path: file, Description: desc}, true
}

func RenderRegistry(cwd string, sources []string, entries []SkillEntry) string {
	projectName := filepath.Base(cwd)
	var lines []string
	lines = append(lines, "# Skill Registry — "+projectName, "")
	lines = append(lines, "<!-- Auto-generated by gentle-ai skill-registry refresh. Run `gentle-ai skill-registry refresh --force` to regenerate. -->", "")
	lines = append(lines, "Last updated: "+time.Now().UTC().Format("2006-01-02"), "")
	lines = append(lines, "## Sources scanned", "")
	for _, src := range sources {
		lines = append(lines, "- "+src)
	}
	lines = append(lines, "", "## Contract", "")
	lines = append(lines, "**Delegator use only.** This registry is an index, not a summary. Any agent that launches subagents reads it to select relevant skills, then passes exact `SKILL.md` paths for the subagent to read before work.", "")
	lines = append(lines, "`SKILL.md` remains the source of truth. Do not inject generated summaries or compact rules by default; pass paths so subagents load the full runtime contract and preserve author intent.", "")
	lines = append(lines, sectionMarker, "")
	lines = append(lines, "| Skill | Trigger / description | Scope | Path |")
	lines = append(lines, "| --- | --- | --- | --- |")
	for _, entry := range entries {
		scope := ScopeForPath(cwd, entry.Path)
		lines = append(lines, fmt.Sprintf("| `%s` | %s | %s | `%s` |", markdownCell(entry.Name), markdownCell(entry.Description), markdownCell(scope), markdownCell(entry.Path)))
	}
	lines = append(lines, "", "## Loading protocol", "")
	lines = append(lines, "1. Match task context and target files against the `Trigger / description` column.")
	lines = append(lines, "2. Pass only the matching `Path` values to the subagent under `## Skills to load before work`.")
	lines = append(lines, "3. Instruct the subagent to read those exact `SKILL.md` files before reading, writing, reviewing, testing, or creating artifacts.")
	lines = append(lines, "4. If no matching skill exists, proceed without project skill injection and report `skill_resolution: none`.")
	return strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
}

// findAllSkillFiles scans each root exactly one level deep for
// <root>/<skill>/SKILL.md, the Agent Skills layout. A single-level scan is
// deliberate: it follows symlinked skill directories (dotfiles/nix setups,
// which filepath.WalkDir silently skips) and never indexes nested fixture or
// example SKILL.md files that would otherwise pollute the registry with
// phantom entries named after their parent directory.
func findAllSkillFiles(dirs []string) ([]string, error) {
	var out []string
	for _, root := range dirs {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			// dirExists/fileExists use os.Stat, so symlinked skill dirs and
			// symlinked SKILL.md files are resolved instead of skipped.
			skillDir := filepath.Join(root, entry.Name())
			if !dirExists(skillDir) {
				continue
			}
			candidate := filepath.Join(skillDir, "SKILL.md")
			if fileExists(candidate) {
				out = append(out, candidate)
			}
		}
	}
	return out, nil
}

func uniqueExistingDirs(dirs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, dir := range dirs {
		clean := filepath.Clean(dir)
		if seen[clean] || !dirExists(clean) {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out
}

func parseFrontmatter(source string) (name, description string) {
	source = strings.ReplaceAll(source, "\r\n", "\n")
	source = strings.ReplaceAll(source, "\r", "\n")
	if !strings.HasPrefix(source, "---\n") {
		return "", ""
	}
	end := strings.Index(source[4:], "\n---")
	if end == -1 {
		return "", ""
	}
	end += 4
	fm := source[4:end]
	lines := strings.Split(fm, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		m := frontmatterLine.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		value := strings.TrimSpace(m[2])
		if value == ">" || value == "|-" || value == "|" || value == ">-" {
			var block []string
			for i+1 < len(lines) {
				next := lines[i+1]
				if strings.TrimSpace(next) == "" {
					block = append(block, "")
					i++
					continue
				}
				if !strings.HasPrefix(next, " ") && !strings.HasPrefix(next, "\t") {
					break
				}
				block = append(block, strings.TrimSpace(next))
				i++
			}
			value = strings.Join(block, " ")
		} else {
			value = strings.Trim(value, `"'`)
		}
		switch m[1] {
		case "name":
			name = value
		case "description":
			description = value
		}
	}
	return name, description
}

func dedupeBySkillName(entries []SkillEntry, cwd string) []SkillEntry {
	projectPrefix := filepath.Clean(cwd) + string(os.PathSeparator)
	buckets := map[string][]SkillEntry{}
	for _, entry := range entries {
		buckets[entry.Name] = append(buckets[entry.Name], entry)
	}
	out := make([]SkillEntry, 0, len(buckets))
	for _, list := range buckets {
		chosen := list[0]
		for _, entry := range list {
			if strings.HasPrefix(filepath.Clean(entry.Path), projectPrefix) {
				chosen = entry
				break
			}
		}
		out = append(out, chosen)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ScopeForPath reports whether a skill path is project-local or user-global,
// relative to cwd.
func ScopeForPath(cwd, path string) string {
	projectPrefix := filepath.Clean(cwd) + string(os.PathSeparator)
	if strings.HasPrefix(filepath.Clean(path), projectPrefix) {
		return "project"
	}
	return "user"
}

func markdownCell(value string) string {
	value = strings.ReplaceAll(value, "\n", " ")
	value = strings.ReplaceAll(value, "|", "\\|")
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "—"
	}
	return trimmed
}

func readCachedFingerprint(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var cache cacheFile
	if err := json.Unmarshal(data, &cache); err != nil {
		return ""
	}
	return cache.Fingerprint
}

func isExcluded(name string) bool {
	if excludeNames[name] {
		return true
	}
	for _, prefix := range excludePrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
