package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/carlosneir4/tu-agent/internal/codegen"
	"github.com/carlosneir4/tu-agent/internal/crystallize"
	"github.com/carlosneir4/tu-agent/internal/frontmatter"
	"github.com/carlosneir4/tu-agent/internal/memory"
	"github.com/carlosneir4/tu-agent/internal/telemetry"
)

func runCrystallizeGenerate(cmd *cobra.Command, label string) error {
	root := repoRoot()
	s, err := memory.Open(memoryDBPath(root))
	if err != nil {
		return fmt.Errorf("crystallize generate: open store: %w", err)
	}
	obs, err := s.List()
	if err != nil {
		if cerr := s.Close(); cerr != nil {
			slog.Warn("memory store close failed", "err", cerr)
		}
		return fmt.Errorf("crystallize generate: list observations: %w", err)
	}
	if cerr := s.Close(); cerr != nil {
		slog.Warn("memory store close failed", "err", cerr)
	}
	clusters := crystallize.Detect(obs, memCrystallizeMin)
	var notes []codegen.NoteInput
	labels := make([]string, 0, len(clusters))
	for _, c := range clusters {
		labels = append(labels, c.Label)
		if c.Label == label {
			for _, m := range c.Members {
				notes = append(notes, codegen.NoteInput{Topic: m.TopicKey, Type: m.Type, Content: m.Content})
			}
		}
	}
	if len(notes) == 0 {
		return fmt.Errorf("no current cluster labeled %q (available: %s)", label, strings.Join(labels, ", "))
	}
	// Mirror runSynthesize: reuse the package-global `cfg` and the synthesize
	// provider-routing slot (falling back like runSynthesize does).
	task := "synthesize"
	if _, ok := cfg.Routing.Tasks["synthesize"]; !ok {
		if _, ok := cfg.Routing.Tasks["consolidate"]; ok {
			task = "consolidate"
		} else if _, ok := cfg.Routing.Tasks["init"]; ok {
			task = "init"
		}
	}
	prov, err := selectProvider(cfg, task, crystallizeProvider)
	if err != nil {
		return fmt.Errorf("crystallize needs a configured provider for CLI generation (or use the plugin path): %w", err)
	}
	tel, err := telemetry.NewLogger(telemetryPath(root))
	if err != nil {
		return fmt.Errorf("telemetry init: %w", err)
	}
	contextSize := effectiveContextSize(cfg.Providers[resolveProviderName(cfg, task, crystallizeProvider)].ContextSize, prov)
	body, err := codegen.GenerateSkill(cmd.Context(), label, notes, prov, tel, contextSize)
	if err != nil {
		return err
	}
	// saveCrystallizedSkill re-detects the cluster to compute provenance from the members at save time; do not pass these notes through to avoid that.
	path, err := saveCrystallizedSkill(label, memCrystallizeName, body, 0)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "crystallized %s -> %s\n", label, path)
	return nil
}

var memoryCrystallizeCmd = &cobra.Command{
	Use:   "crystallize",
	Short: "List dense note clusters worth consolidating into a skill",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 1 {
			return runCrystallizeGenerate(cmd, args[0])
		}
		if memCrystallizeName != "" {
			return fmt.Errorf("memory crystallize: --name requires a cluster label argument (list mode does not take one); pass the cluster label, e.g. `tu-agent memory crystallize <label> --name %s`", memCrystallizeName)
		}
		start := time.Now()
		err := runMemoryCrystallizeList(cmd)
		if memCrystallizeNudge {
			recordHook("memory crystallize", time.Since(start), err)
		}
		return err
	},
}

func runMemoryCrystallizeList(cmd *cobra.Command) error {
	return withMemStore(repoRoot(), func(s *memory.Store) error {
		obs, err := s.List()
		if err != nil {
			return err
		}
		clusters := crystallize.Detect(obs, memCrystallizeMin)
		// Live clusters keyed by label, for classifying skill records against.
		byLabel := map[string]crystallize.Cluster{}
		for _, c := range clusters {
			byLabel[c.Label] = c
		}
		// Stored skill hashes keyed by the record's bound (parsed) label.
		stored := map[string]string{}
		for _, o := range obs {
			if o.Type == "skill" {
				stored[crystallize.RecordLabel(o)] = crystallize.ParseSourceHash(o.Content)
			}
		}
		status := map[string]crystallize.SkillStatus{}
		for _, c := range clusters {
			status[c.Label] = crystallize.Classify(c, stored[crystallize.SkillName(c.Label)])
		}
		if memCrystallizeNudge {
			needs, err := crystallizeNeeds(repoRoot())
			if err != nil {
				return err
			}
			if needs > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "tu-agent: %d note cluster(s) ready to crystallize — run `tu-agent memory crystallize`\n", needs)
			}
			return nil
		}
		fmt.Fprint(cmd.OutOrStdout(), crystallize.FormatWithStatus(clusters, status))
		orphanCount := 0
		for _, o := range obs {
			if o.Type == "skill" && crystallize.RecordStatus(o, byLabel) == crystallize.StatusOrphan {
				orphanCount++
			}
		}
		if orphanCount > 0 {
			fmt.Fprintf(cmd.OutOrStdout(), "%d orphaned skill record(s)\n", orphanCount)
		}
		return nil
	})
}

// crystallizeNeeds opens the memory store at root, detects clusters (at the
// memCrystallizeMin size threshold), and returns the count of clusters whose
// skill status is not crystallize.StatusCurrent — i.e. still need
// crystallizing. Shared by runMemoryCrystallizeList's --nudge branch and
// `tu-agent advise`'s crystallize-ready rule, so both surfaces agree on the
// same needs count.
func crystallizeNeeds(root string) (int, error) {
	s, err := memory.Open(memoryDBPath(root))
	if err != nil {
		return 0, fmt.Errorf("crystallizeNeeds: %w", err)
	}
	defer func() {
		if cerr := s.Close(); cerr != nil {
			slog.Warn("memory store close failed", "err", cerr)
		}
	}()
	obs, err := s.List()
	if err != nil {
		return 0, fmt.Errorf("crystallizeNeeds: %w", err)
	}
	clusters := crystallize.Detect(obs, memCrystallizeMin)
	// Stored skill hashes keyed by the record's bound (parsed) label.
	stored := map[string]string{}
	for _, o := range obs {
		if o.Type == "skill" {
			stored[crystallize.RecordLabel(o)] = crystallize.ParseSourceHash(o.Content)
		}
	}
	needs := 0
	for _, c := range clusters {
		if crystallize.Classify(c, stored[crystallize.SkillName(c.Label)]) != crystallize.StatusCurrent {
			needs++
		}
	}
	return needs, nil
}

var memoryMaterializeCmd = &cobra.Command{
	Hidden: true,
	Use:    "materialize",
	Short:  "Render crystallized skill records to local .claude/skills files",
	Args:   cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		start := time.Now()
		err := runMemoryMaterialize(cmd)
		if memMaterializeQuiet {
			recordHook("memory materialize", time.Since(start), err)
		}
		return err
	},
}

// invalidSkillName reports whether name is unsafe to use as a skill
// directory segment: empty, ".", "..", or containing a path separator
// (forward or backslash, matching reconcile.ApplyPlanWithOptions's guard).
// Shared so materialize and approve-skill cannot drift on the check.
func invalidSkillName(name string) bool {
	return name == "" || name == "." || name == ".." ||
		strings.ContainsAny(name, "/\\") || strings.ContainsRune(name, filepath.Separator)
}

// isLocalAuthor reports whether a skill record materializes under the
// local-authorship gate. A record is local when it never passed through
// Store.ImportRecords (o.Imported is false — the provenance marker, set only
// by import and never carried in a chunk, so it cannot be spoofed) AND its
// author is either empty (only local saves produce one) or matches the local
// git identity. localIdentity empty means no git identity is configured, so
// no non-empty author can match -- fail closed rather than treat everything
// as local. Checking both o.Imported and the author string is belt and
// suspenders: the marker alone stops a crafted chunk from forging local
// status, and the author check alone stops a record that was locally
// Upserted with a foreign author string. A foreign record can still
// materialize via the skill_approvals gate at the call site (approvals[name]
// == record.Revision).
func isLocalAuthor(o memory.Observation, localIdentity string) bool {
	return !o.Imported && (o.Author == "" || (localIdentity != "" && o.Author == localIdentity))
}

// materializeSkillFile writes content to <base>/<name>/SKILL.md, honoring
// crystallize.MaterializeDecision so a hand-edited file is never clobbered.
// Returns whether it wrote (false when an existing hand-edited file was
// preserved instead). Shared by the materialize loop and approve-skill's
// immediate materialization so both write skill files identically.
func materializeSkillFile(base, name, content string) (bool, error) {
	path := filepath.Join(base, name, "SKILL.md")
	existing, readErr := os.ReadFile(path)
	if readErr != nil && !os.IsNotExist(readErr) {
		return false, fmt.Errorf("read %s: %w", path, readErr)
	}
	if !crystallize.MaterializeDecision(existing) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	return true, nil
}

func runMemoryMaterialize(cmd *cobra.Command) error {
	return withMemStore(repoRoot(), func(s *memory.Store) error {
		obs, err := s.List()
		if err != nil {
			return err
		}
		approvals, err := loadSkillApprovals(s)
		if err != nil {
			return fmt.Errorf("memory materialize: %w", err)
		}
		localIdentity := gitAuthor()
		written := 0
		base := generatedSkillsDir(repoRoot())
		for _, o := range obs {
			if o.Type != "skill" {
				continue
			}
			name := strings.TrimPrefix(o.TopicKey, "skill/")
			if !isLocalAuthor(o, localIdentity) && approvals[name] != o.Revision {
				continue // foreign record; unapproved (or approved at a stale revision)
			}
			if invalidSkillName(name) {
				continue // defensive: skill names are a single path segment
			}
			ok, err := materializeSkillFile(base, name, o.Content)
			if err != nil {
				return fmt.Errorf("memory materialize: %w", err)
			}
			if ok {
				written++
			}
		}
		if !memMaterializeQuiet {
			fmt.Fprintf(cmd.OutOrStdout(), "materialized %d skill(s)\n", written)
		}
		return nil
	})
}

// saveCrystallizedSkill stores a generated skill body as the canonical
// skill/<name> record (with binary-computed provenance, whose marker keeps the
// cluster label) and materializes it to the local .claude/skills file. Shared
// by the CLI and the crystallize_save MCP tool so both paths produce an
// identical record + file. Returns the file path.
//
// min is the minimum cluster size used to re-detect the cluster at save time;
// min <= 0 falls back to the package default (memCrystallizeMin), so the CLI
// caller (which already has its own --min flag state) can pass 0 to keep its
// existing behavior, while the MCP caller can pass the same min it used to
// discover the cluster via mem_clusters.
//
// name is the curated human-facing skill name; empty means "no opinion" —
// saveCrystallizedSkill resolves the effective name via resolveSkillName
// (an existing same-label record's current name wins over the label, so a
// refresh that omits name never reverts a curated name).
func saveCrystallizedSkill(label, name, body string, min int) (string, error) {
	if min <= 0 {
		min = memCrystallizeMin
	}
	// Kebab validation applies ONLY to an explicitly passed name, before any
	// I/O; an adopted existing name (resolveSkillName) is preserved as-is
	// even when it predates kebab validation.
	if name != "" && !crystallize.ValidSkillName(name) {
		return "", fmt.Errorf("saveCrystallizedSkill: %q is not a valid skill name (must be kebab-case)", name)
	}

	s, err := memory.Open(memoryDBPath(repoRoot()))
	if err != nil {
		return "", fmt.Errorf("saveCrystallizedSkill: open store: %w", err)
	}
	defer func() {
		if cerr := s.Close(); cerr != nil {
			slog.Warn("memory store close failed", "err", cerr)
		}
	}()
	obs, err := s.List()
	if err != nil {
		return "", fmt.Errorf("saveCrystallizedSkill: list observations: %w", err)
	}
	var members []memory.Observation
	for _, c := range crystallize.Detect(obs, min) {
		if c.Label == label {
			members = c.Members
			break
		}
	}
	if members == nil {
		return "", fmt.Errorf("saveCrystallizedSkill: no current cluster labeled %q", label)
	}

	// The name/collision corpus must see archived records too: an archived
	// skill record still owns its topic (archive-demote is reversible), so
	// checkNameCollision/resolveSkillName need ListIncludeArchived here, kept
	// separate from the archive-excluded `obs` above that feeds
	// crystallize.Detect (a superseded note must never re-enter clustering).
	allObs, err := s.ListIncludeArchived()
	if err != nil {
		return "", fmt.Errorf("saveCrystallizedSkill: list observations (include archived): %w", err)
	}

	// Resolve the effective name (an explicit name wins; otherwise an
	// existing same-label record's current name wins over the label) and
	// detect a same-label record parked at a different topic (a
	// rename-in-progress that must migrate rather than duplicate) — gated to
	// a locally-authored record so an imported teammate record never drives
	// an automatic migration.
	skillName, oldTopic, oldScope, err := resolveSkillName(allObs, label, name, gitAuthor())
	if err != nil {
		return "", err
	}
	// Unconditional, regardless of whether a migration (oldTopic != "") is
	// happening: an adopted skillName (resolveSkillName reused an existing
	// record's current name because name was omitted) is still an untrusted
	// store-supplied topic segment until proven otherwise -- validate it
	// before it reaches any path/MkdirAll/WriteFile call below. A name that
	// was explicitly passed already cleared the stricter ValidSkillName kebab
	// check above, and a label-derived default is always kebab-safe, so this
	// only ever fires on a malformed adopted topic.
	if invalidSkillName(skillName) {
		return "", fmt.Errorf("saveCrystallizedSkill: existing record for cluster %q (skill/%s@%s) has a topic that is not a valid skill path segment; mem_delete it, then save fresh with an explicit name", label, skillName, oldScope)
	}
	topic := "skill/" + skillName
	// A different cluster already owning this curated name is refused
	// regardless of migration.
	if err := checkNameCollision(allObs, label, skillName, topic); err != nil {
		return "", err
	}

	path := filepath.Join(generatedSkillsDir(repoRoot()), skillName, "SKILL.md")
	existing, rerr := os.ReadFile(path)
	if rerr != nil && !os.IsNotExist(rerr) {
		return "", fmt.Errorf("saveCrystallizedSkill: read %s: %w", path, rerr)
	}
	if !crystallize.MaterializeDecision(existing) {
		return "", fmt.Errorf("saveCrystallizedSkill: %q collides with a hand-written skill at %s; rename the cluster or the skill", skillName, path)
	}

	if oldTopic != "" {
		// Retopic against the record's ACTUAL scope (captured by
		// resolveSkillName), never a hardcoded "project": a same-label record
		// rescoped away from project would otherwise be silently missed by
		// Retopic (which reports changed == false, not an error) and this
		// save would go on to Upsert a duplicate and delete the still-live
		// old folder. Checking changed fails the save closed before that.
		_, changed, migErr := s.Retopic(oldTopic, topic, oldScope, "")
		if migErr != nil {
			return "", fmt.Errorf("saveCrystallizedSkill: migrate %s -> %s: %w", oldTopic, topic, migErr)
		}
		if !changed {
			return "", fmt.Errorf("saveCrystallizedSkill: migrate %s -> %s: no record found in scope %q", oldTopic, topic, oldScope)
		}
	}

	content := assembleSkillContent(label, skillName, body, members)
	// Upsert into the SAME scope the record currently lives in (oldScope,
	// resolved by resolveSkillName for both the migration AND the plain
	// in-place-update case; "" for a fresh record, which Store.Upsert
	// defaults to "project"). Applying it unconditionally -- not only when a
	// migration ran -- keeps an in-place update from creating a duplicate row
	// when the record was rescoped away from "project" without a name change.
	upsertOpts := memory.UpsertOpts{Type: "skill", Scope: oldScope}
	if _, err := s.Upsert(topic, content, upsertOpts); err != nil {
		return "", fmt.Errorf("saveCrystallizedSkill: %w", err)
	}

	// Relocate the old marker-managed folder before writing the new
	// SKILL.md, by renaming the whole folder onto the new path -- this
	// carries bundled sibling files (e.g. references/*) the way
	// reconcile.ApplyPlanWithOptions's rename path does, so the write below
	// lands inside the relocated folder instead of a bare new one. Only
	// applies when the new folder does not already exist; a hand-written or
	// unmarked old folder is never touched (oldFolderMarked gates it, not
	// crystallize.MaterializeDecision, so an empty SKILL.md fails closed).
	oldDir, newDir := "", filepath.Dir(path)
	renamed := false
	if oldTopic != "" {
		oldSeg := strings.TrimPrefix(oldTopic, "skill/")
		if invalidSkillName(oldSeg) {
			// A store record cannot legitimately carry a topic whose suffix
			// is not a single path segment (empty, ".", "..", or containing a
			// separator) -- such a record is corrupt or malicious. Fail
			// closed before it ever reaches the filesystem.
			return "", fmt.Errorf("saveCrystallizedSkill: record topic %q is not a valid skill path segment; refusing to touch the filesystem", oldTopic)
		}
		oldDir = filepath.Join(generatedSkillsDir(repoRoot()), oldSeg)
		if dirExists(oldDir) && oldFolderMarked(oldDir) && !dirExists(newDir) {
			if err := os.Rename(oldDir, newDir); err != nil {
				return "", fmt.Errorf("saveCrystallizedSkill: rename %s -> %s: %w", oldDir, newDir, err)
			}
			renamed = true
		}
	}

	if err := os.MkdirAll(newDir, 0o755); err != nil {
		return "", fmt.Errorf("saveCrystallizedSkill: %w", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("saveCrystallizedSkill: %w", err)
	}
	// Cleanup last, and only when the rename above didn't already relocate
	// the folder (the new folder pre-existed): a mid-flight failure above
	// this point never leaves the user with no skill at all.
	if oldTopic != "" && !renamed {
		if err := removeStaleSkillFolder(oldDir); err != nil {
			return "", fmt.Errorf("saveCrystallizedSkill: %w", err)
		}
	}
	return path, nil
}

// resolveSkillName resolves the effective skill name for a curated save and
// detects whether an existing same-label record needs to migrate to it. At
// most one record may carry label — more than one is a loud, no-write error
// (pre-existing drift the user cleans up with mem_delete).
//
// Name resolution (Option A, amended by Carlos 2026-07-29): an explicitly
// passed name always wins (already kebab-validated by the caller before this
// runs). Otherwise, when a record for this cluster already exists, its
// CURRENT name is reused — so a refresh that omits name never reverts a
// curated name back to the label; the adopted name is preserved as-is even
// if it predates kebab validation. Only a cluster with no existing record
// falls back to the label.
//
// Returns the resolved skillName, the scope to Upsert into (the existing
// record's scope so a rescoped record is never duplicated; "" for a fresh
// record, which Store.Upsert defaults to "project"), and — only when a
// same-label record sits at a DIFFERENT topic than the resolved name — that
// record's topic for the caller to Retopic away from. A record that is not
// isLocalAuthor is refused outright, whether the save would land in-place or
// migrate: an imported teammate record must be dealt with by hand (mem_delete,
// then save fresh), never silently overwritten, migrated, or deleted.
func resolveSkillName(obs []memory.Observation, label, name, localIdentity string) (skillName, oldTopic, scope string, err error) {
	var sameLabel []memory.Observation
	for _, o := range obs {
		if o.Type == "skill" && crystallize.RecordLabel(o) == label {
			sameLabel = append(sameLabel, o)
		}
	}
	// obs is archive-inclusive (checkNameCollision's own requirement, above),
	// so a retired same-label record would otherwise compete with a live one
	// here and hard-block every save for this cluster. A retired record
	// yields to a live one: narrow to the live records, but only when at
	// least one exists — a SOLE archived record is still "the" record to
	// adopt and revive, not filtered out as if none existed.
	var liveSameLabel []memory.Observation
	for _, o := range sameLabel {
		if o.ArchivedAt.IsZero() {
			liveSameLabel = append(liveSameLabel, o)
		}
	}
	if len(liveSameLabel) > 0 {
		sameLabel = liveSameLabel
	}
	if len(sameLabel) > 1 {
		tags := make([]string, 0, len(sameLabel))
		for _, o := range sameLabel {
			tags = append(tags, o.TopicKey+"@"+o.Scope)
		}
		return "", "", "", fmt.Errorf("saveCrystallizedSkill: multiple skill records carry label %q: %s", label, strings.Join(tags, ", "))
	}

	var existing *memory.Observation
	if len(sameLabel) == 1 {
		existing = &sameLabel[0]
	}

	skillName = name
	if skillName == "" {
		if existing != nil {
			skillName = strings.TrimPrefix(existing.TopicKey, "skill/")
		} else {
			skillName = label
		}
	}

	if existing == nil {
		return skillName, "", "", nil
	}
	// Checked unconditionally, before the topic-match branch below, so a
	// foreign/imported record is refused whether the save lands in-place
	// (same topic) or triggers a migration (different topic) -- previously
	// this only guarded the migration branch, leaving an in-place save (the
	// common name-omitted refresh) free to silently overwrite a teammate's
	// record.
	if !isLocalAuthor(*existing, localIdentity) {
		return "", "", "", fmt.Errorf("saveCrystallizedSkill: existing record for cluster %q (%s@%s) is imported from a teammate; mem_delete it, then save fresh under your own identity", label, existing.TopicKey, existing.Scope)
	}
	if existing.TopicKey == "skill/"+skillName {
		return skillName, "", existing.Scope, nil
	}
	return skillName, existing.TopicKey, existing.Scope, nil
}

// checkNameCollision refuses a curated save when a DIFFERENT cluster's
// record already owns topic — never silently merge two clusters into one
// name.
func checkNameCollision(obs []memory.Observation, label, skillName, topic string) error {
	for _, o := range obs {
		if o.Type == "skill" && o.TopicKey == topic {
			if ownerLabel := crystallize.RecordLabel(o); ownerLabel != label {
				if !o.ArchivedAt.IsZero() {
					return fmt.Errorf("saveCrystallizedSkill: %q is already owned by cluster %q (archived; mem_delete it to reuse the name)", skillName, ownerLabel)
				}
				return fmt.Errorf("saveCrystallizedSkill: %q is already owned by cluster %q", skillName, ownerLabel)
			}
		}
	}
	return nil
}

// dirExists reports whether path exists and is a directory.
func dirExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// oldFolderMarked reports whether the skill folder at dir is crystallize-managed
// — the "mine to relocate/delete" gate. Deliberately distinct from
// crystallize.MaterializeDecision, which answers "safe to write into" and
// treats an empty SKILL.md as permissive (nothing to lose there); here an
// empty or unmarked file means unknown provenance and must fail closed, so
// this checks the marker directly instead. Mirrors reconcile.folderMarked.
func oldFolderMarked(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return false
	}
	return strings.Contains(string(b), crystallize.Marker)
}

// removeStaleSkillFolder deletes the on-disk folder left behind by a save
// that migrated its record away via Retopic but could not relocate the
// folder itself by rename (the new folder already existed), gated by
// oldFolderMarked so a hand-written folder, or one with an empty/unmarked
// SKILL.md, is left untouched. The delete is narrow — SKILL.md, then the
// directory itself only if now empty — so bundled sibling files the user
// added survive on disk instead of being destroyed with the folder. Note the
// leftover directory is invisible to `memory reconcile --prune-folders`
// (reconcile's scanFolders skips directories without a SKILL.md), so the
// surviving siblings are inert until the user moves or removes them by hand.
func removeStaleSkillFolder(dir string) error {
	if !dirExists(dir) || !oldFolderMarked(dir) {
		return nil
	}
	skillMD := filepath.Join(dir, "SKILL.md")
	if err := os.Remove(skillMD); err != nil {
		return fmt.Errorf("remove %s: %w", skillMD, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read %s: %w", dir, err)
	}
	if len(entries) == 0 {
		if err := os.Remove(dir); err != nil {
			return fmt.Errorf("remove %s: %w", dir, err)
		}
	}
	return nil
}

// assembleSkillContent builds the SKILL.md content persisted by
// saveCrystallizedSkill: the provenance marker placed after the leading
// frontmatter block (rather than above it), because Claude Code requires the
// frontmatter delimiter on line 1 to parse the skill's description. When body
// opens with a well-formed frontmatter block, its "name:" field is rewritten
// to name (the curated name, or the cluster label when none was supplied) so
// the record, the directory, and the frontmatter identity always agree. The
// provenance marker still carries label verbatim — label and name diverge
// only in the frontmatter. A body with no leading frontmatter falls back to
// prepending the marker directly, matching the pre-fix behavior.
func assembleSkillContent(label, name, body string, members []memory.Observation) string {
	provenance := crystallize.ProvenanceLine(label, members)
	fm, rest, ok := frontmatter.Split(body)
	if !ok {
		return provenance + "\n" + body
	}
	fm = rewriteFrontmatterName(fm, name)
	return "---\n" + fm + "\n---\n" + provenance + "\n" + rest
}

// rewriteFrontmatterName replaces an existing "name:" line within fm (the
// frontmatter content only, without the surrounding "---" delimiters) with
// "name: <name>", or prepends one if fm has no "name:" line.
func rewriteFrontmatterName(fm, name string) string {
	nameLine := "name: " + name
	lines := strings.Split(fm, "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "name:") {
			lines[i] = nameLine
			return strings.Join(lines, "\n")
		}
	}
	return nameLine + "\n" + fm
}

// formatConflicts renders conflicts_with edges, one per line, resolving each
// endpoint to its topic key (falling back to the raw id when an endpoint no
// longer resolves, e.g. a deleted note).
func formatConflicts(rels []memory.Relation, byID map[string]string) string {
	if len(rels) == 0 {
		return "no conflicts recorded\n"
	}
	label := func(id string) string {
		if k := byID[id]; k != "" {
			return k
		}
		return id
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d conflict(s):\n", len(rels))
	for _, r := range rels {
		fmt.Fprintf(&b, "  %s <-> %s\n", label(r.FromID), label(r.ToID))
	}
	return b.String()
}

// conflictTopicMap resolves the endpoints of the given relations to a map of
// observation id -> topic key (non-observation ids are simply absent).
func conflictTopicMap(s *memory.Store, rels []memory.Relation) (map[string]string, error) {
	idset := map[string]bool{}
	for _, r := range rels {
		idset[r.FromID] = true
		idset[r.ToID] = true
	}
	ids := make([]string, 0, len(idset))
	for id := range idset {
		ids = append(ids, id)
	}
	obs, err := s.ObservationsByID(ids)
	if err != nil {
		return nil, fmt.Errorf("conflictTopicMap: %w", err)
	}
	m := make(map[string]string, len(obs))
	for _, o := range obs {
		m[o.ID] = o.TopicKey
	}
	return m, nil
}

var memoryConflictsCmd = &cobra.Command{
	Use:   "conflicts",
	Short: "List recorded conflicts between notes (conflicts_with edges)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		s, err := memory.Open(memoryDBPath(repoRoot()))
		if err != nil {
			return fmt.Errorf("memory conflicts: %w", err)
		}
		defer func() {
			if cerr := s.Close(); cerr != nil {
				slog.Warn("memory store close failed", "err", cerr)
			}
		}()
		rels, err := s.RelationsByType("conflicts_with")
		if err != nil {
			return fmt.Errorf("memory conflicts: %w", err)
		}
		byID, err := conflictTopicMap(s, rels)
		if err != nil {
			return fmt.Errorf("memory conflicts: %w", err)
		}
		fmt.Fprint(cmd.OutOrStdout(), formatConflicts(rels, byID))
		return nil
	},
}
