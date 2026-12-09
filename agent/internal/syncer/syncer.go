package syncer

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Syncer struct {
	StateDir string
}

func New(stateDir string) *Syncer {
	return &Syncer{StateDir: stateDir}
}

func (s *Syncer) SyncRules(commonMD, localMD, fingerprint string) error {
	rulesDir := filepath.Join(s.StateDir, "rules")
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "platform-common.md"), []byte(commonMD), 0o644); err != nil {
		return err
	}
	combined := fmt.Sprintf("<!-- ai-dev-platform:common fp=%s -->\n%s\n<!-- /ai-dev-platform:common -->\n\n%s\n",
		fingerprint, strings.TrimSpace(commonMD), strings.TrimSpace(localMD))
	return os.WriteFile(filepath.Join(rulesDir, "CLAUDE.md"), []byte(combined), 0o644)
}

func (s *Syncer) SyncSkill(name, skillMD string, targets []string, enabled bool) error {
	if len(targets) == 0 {
		targets = []string{"claude"}
	}
	for _, t := range targets {
		dir := filepath.Join(s.StateDir, "skills", t, name)
		if !enabled {
			_ = os.RemoveAll(dir)
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(skillMD), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (s *Syncer) SyncEnv(files map[string]map[string]string) error {
	envDir := filepath.Join(s.StateDir, "env")
	if err := os.MkdirAll(envDir, 0o700); err != nil {
		return err
	}
	for fname, kv := range files {
		keys := make([]string, 0, len(kv))
		for k := range kv {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var sb strings.Builder
		sb.WriteString("# Managed by AI自动化开发平台\n")
		for _, k := range keys {
			sb.WriteString(fmt.Sprintf("%s=%q\n", k, kv[k]))
		}
		if err := os.WriteFile(filepath.Join(envDir, filepath.Base(fname)), []byte(sb.String()), 0o600); err != nil {
			return err
		}
	}
	return nil
}
