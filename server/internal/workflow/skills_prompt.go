package workflow

import (
	"fmt"
	"strings"

	"ai-dev-platform/server/internal/model"
)

// BuildProjectSkillsPrompt builds the two-level AI Skill prompt block for a project:
//   - Level 1 (always): inlines full SKILL.md + project custom_note directly into the prompt.
//   - Level 2 (on_demand): emits a compact trigger catalog table and instructs the AI to fetch
//     full skill instructions via MCP `get_skill(name)` only when the task matches.
func (s *Service) BuildProjectSkillsPrompt(tenantID, projectID uint64) string {
	if s == nil || s.db == nil || projectID == 0 {
		return ""
	}
	var bindings []model.ProjectSkill
	if err := s.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", tenantID, projectID, true).
		Order("id ASC").Find(&bindings).Error; err != nil || len(bindings) == 0 {
		return ""
	}
	skillIDs := make([]uint64, 0, len(bindings))
	for _, b := range bindings {
		skillIDs = append(skillIDs, b.SkillID)
	}
	var skills []model.Skill
	if err := s.db.Where("tenant_id = ? AND id IN ? AND enabled = ? AND deleted = ?", tenantID, skillIDs, true, false).
		Find(&skills).Error; err != nil || len(skills) == 0 {
		return ""
	}
	skMap := make(map[uint64]model.Skill, len(skills))
	for _, sk := range skills {
		skMap[sk.ID] = sk
	}

	var alwaysBlocks []string
	var onDemandRows []string
	for _, b := range bindings {
		sk, ok := skMap[b.SkillID]
		if !ok {
			continue
		}
		effMode := strings.TrimSpace(b.LoadModeOverride)
		if effMode == "" {
			effMode = strings.TrimSpace(sk.LoadMode)
		}
		if effMode == "" {
			effMode = "on_demand"
		}
		if effMode == "always" {
			verID := b.PinnedVersionID
			if verID == 0 {
				verID = sk.CurrentVersionID
			}
			var ver model.SkillVersion
			if verID > 0 {
				_ = s.db.First(&ver, verID).Error
			}
			var sb strings.Builder
			sb.WriteString(fmt.Sprintf("### Skill: %s", sk.Name))
			if strings.TrimSpace(sk.Description) != "" {
				sb.WriteString(" — " + strings.TrimSpace(sk.Description))
			}
			sb.WriteString("\n")
			if strings.TrimSpace(ver.SkillMD) != "" {
				sb.WriteString(strings.TrimSpace(ver.SkillMD) + "\n")
			}
			if strings.TrimSpace(b.CustomNote) != "" {
				sb.WriteString("\n**项目补充约束**：" + strings.TrimSpace(b.CustomNote) + "\n")
			}
			alwaysBlocks = append(alwaysBlocks, strings.TrimSpace(sb.String()))
		} else {
			hint := strings.TrimSpace(sk.TriggerHint)
			if hint == "" {
				hint = strings.TrimSpace(sk.Description)
			}
			if strings.TrimSpace(b.CustomNote) != "" {
				hint += "（项目补充：" + strings.TrimSpace(b.CustomNote) + "）"
			}
			cat := sk.Category
			if cat == "" {
				cat = "general"
			}
			onDemandRows = append(onDemandRows, fmt.Sprintf("| `%s` | %s | %s |", sk.Name, cat, strings.ReplaceAll(hint, "\n", " ")))
		}
	}

	var out strings.Builder
	if len(alwaysBlocks) > 0 {
		out.WriteString("【项目必载 AI Skills（每次执行必须严格遵循）】\n")
		out.WriteString(strings.Join(alwaysBlocks, "\n\n"))
	}
	if len(onDemandRows) > 0 {
		if out.Len() > 0 {
			out.WriteString("\n\n")
		}
		out.WriteString(fmt.Sprintf("【项目可用 AI Skills 按需清单（共 %d 项，按需通过 MCP 工具 `get_skill` 加载）】\n", len(onDemandRows)))
		out.WriteString("若本次需求命中下表任意场景，请**立即调用 MCP 工具 `get_skill(name=\"技能名\")` 读取完整规范后再编码**；不相关技能无需加载以节省上下文：\n")
		out.WriteString("| Skill 名称 | 分类 | 触发场景与说明 |\n|---|---|---|\n")
		out.WriteString(strings.Join(onDemandRows, "\n"))
	}
	return strings.TrimSpace(out.String())
}
