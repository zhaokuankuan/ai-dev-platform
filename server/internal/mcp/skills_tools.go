package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"ai-dev-platform/server/internal/model"
	"gorm.io/gorm"
)

func (s *Server) registerSkillAndPlanTools() {
	// ---- Skills On-Demand Loading ----
	s.register(ToolDef{
		Name:        "list_project_skills",
		Category:    "技能与规范 (Skills)",
		Description: "列出当前项目已启用的 AI Skills 清单（名称、分类、触发场景与加载模式）",
		InputSchema: objSchema(map[string]any{
			"project_id": intProp("项目 ID（可选，默认取当前 MCP Key 绑定项目）"),
		}),
		Handler: func(ctx context.Context, key *model.MCPKey, args map[string]any) (any, error) {
			pid := s.resolveMCPProjectID(key, argUint(args, "project_id"))
			if pid == 0 {
				return nil, errors.New("请指定 project_id 或使用绑定项目的 MCP Key")
			}
			if err := checkProjectScope(key, pid); err != nil {
				return nil, err
			}
			var bindings []model.ProjectSkill
			_ = s.db.Where("tenant_id = ? AND project_id = ? AND enabled = ?", key.TenantID, pid, true).Order("id ASC").Find(&bindings).Error
			if len(bindings) == 0 {
				return map[string]any{"project_id": pid, "items": []any{}}, nil
			}
			sids := make([]uint64, 0, len(bindings))
			for _, b := range bindings {
				sids = append(sids, b.SkillID)
			}
			var skills []model.Skill
			_ = s.db.Where("tenant_id = ? AND id IN ? AND enabled = ? AND deleted = ?", key.TenantID, sids, true, false).Find(&skills).Error
			skMap := make(map[uint64]model.Skill, len(skills))
			for _, sk := range skills {
				skMap[sk.ID] = sk
			}
			out := make([]map[string]any, 0, len(bindings))
			for _, b := range bindings {
				sk, ok := skMap[b.SkillID]
				if !ok {
					continue
				}
				mode := b.LoadModeOverride
				if mode == "" {
					mode = sk.LoadMode
				}
				if mode == "" {
					mode = "on_demand"
				}
				out = append(out, map[string]any{
					"name":         sk.Name,
					"category":     fallback(sk.Category, "general"),
					"description":  sk.Description,
					"trigger_hint": fallback(sk.TriggerHint, sk.Description),
					"load_mode":    mode,
					"custom_note":  b.CustomNote,
				})
			}
			return map[string]any{"project_id": pid, "items": out}, nil
		},
	})

	s.register(ToolDef{
		Name:        "get_skill",
		Category:    "技能与规范 (Skills)",
		Description: "按需读取指定 AI Skill 的完整 SKILL.md 规范正文（及可选参考文件），自动计入技能调用统计",
		InputSchema: objSchema(map[string]any{
			"name":       strProp("Skill 名称"),
			"file_path":  strProp("可选：读取该 Skill 附属参考文件的路径"),
			"project_id": intProp("项目 ID（可选，用于读取项目绑定版本与补充说明）"),
		}, "name"),
		Handler: func(ctx context.Context, key *model.MCPKey, args map[string]any) (any, error) {
			name := argStr(args, "name")
			if name == "" {
				return nil, errors.New("Skill 名称不能为空")
			}
			var sk model.Skill
			if err := s.db.Where("tenant_id = ? AND name = ? AND enabled = ? AND deleted = ?", key.TenantID, name, true, false).First(&sk).Error; err != nil {
				return nil, fmt.Errorf("未找到已启用的 Skill「%s」", name)
			}
			pid := s.resolveMCPProjectID(key, argUint(args, "project_id"))
			verID := sk.CurrentVersionID
			customNote := ""
			if pid > 0 {
				var ps model.ProjectSkill
				if s.db.Where("tenant_id = ? AND project_id = ? AND skill_id = ?", key.TenantID, pid, sk.ID).First(&ps).Error == nil {
					if ps.PinnedVersionID > 0 {
						verID = ps.PinnedVersionID
					}
					customNote = strings.TrimSpace(ps.CustomNote)
				}
			}
			var ver model.SkillVersion
			if verID > 0 {
				_ = s.db.First(&ver, verID).Error
			}
			// Parse optional companion files
			files := map[string]string{}
			if strings.TrimSpace(ver.FilesJSON) != "" {
				_ = json.Unmarshal([]byte(ver.FilesJSON), &files)
			}
			filePath := argStr(args, "file_path")
			if filePath != "" {
				content, ok := files[filePath]
				if !ok {
					return nil, fmt.Errorf("Skill「%s」中不存在附属文件 %s", sk.Name, filePath)
				}
				return map[string]any{
					"name":      sk.Name,
					"version":   ver.VersionNo,
					"file_path": filePath,
					"content":   content,
				}, nil
			}
			// Atomically increment usage_count & record audit trail on bound requirement
			_ = s.db.Model(&model.Skill{}).Where("id = ?", sk.ID).UpdateColumn("usage_count", gorm.Expr("usage_count + 1")).Error
			if key.BoundReqID > 0 {
				var r model.Requirement
				if s.db.Select("id, project_id, status").First(&r, key.BoundReqID).Error == nil {
					_ = s.db.Create(&model.RequirementLog{
						TenantID:      key.TenantID,
						RequirementID: r.ID,
						ProjectID:     r.ProjectID,
						Action:        "skill_loaded",
						FromStatus:    r.Status,
						ToStatus:      r.Status,
						Note:          fmt.Sprintf("[SKILL] AI 按需加载了技能「%s」(v%d)", sk.Name, ver.VersionNo),
						CreatedBy:     key.UserID,
						CreatedByName: "AI MCP",
						CreatedAt:     time.Now(),
					}).Error
				}
			}
			fileKeys := make([]string, 0, len(files))
			for k := range files {
				fileKeys = append(fileKeys, k)
			}
			return map[string]any{
				"name":            sk.Name,
				"category":        fallback(sk.Category, "general"),
				"description":     sk.Description,
				"version":         ver.VersionNo,
				"skill_md":        ver.SkillMD,
				"custom_note":     customNote,
				"available_files": fileKeys,
			}, nil
		},
	})

	// ---- Batch 3: Plan Approval Gate ----
	s.register(ToolDef{
		Name:        "submit_dev_plan",
		Category:    "工作流与接管",
		WriteOp:     true,
		Description: "在「先审后写 (Plan)」模式下提交结构化改动方案并暂停等待人工审阅批准后再开始写代码",
		InputSchema: objSchema(map[string]any{
			"requirement_id": intProp("需求 ID（默认取当前绑定需求）"),
			"plan_md":        strProp("Markdown 格式的实施方案（改动文件清单、数据/接口变更、风险与自测计划）"),
		}, "plan_md"),
		Handler: func(ctx context.Context, key *model.MCPKey, args map[string]any) (any, error) {
			reqID := argUint(args, "requirement_id")
			if reqID == 0 {
				reqID = key.BoundReqID
			}
			planMD := argStr(args, "plan_md")
			if reqID == 0 || planMD == "" {
				return nil, errors.New("requirement_id 与 plan_md 均不能为空")
			}
			var req model.Requirement
			if err := s.db.Where("tenant_id = ? AND id = ?", key.TenantID, reqID).First(&req).Error; err != nil {
				return nil, errors.New("需求不存在")
			}
			if err := checkProjectScope(key, req.ProjectID); err != nil {
				return nil, err
			}
			now := time.Now()
			_ = s.db.Model(&model.Requirement{}).Where("id = ?", req.ID).Updates(map[string]any{
				"plan_status":  "pending_approval",
				"plan_md":      planMD,
				"plan_comment": "",
			}).Error
			// Transition active run to Attention waiting for human plan approval
			_ = s.db.Model(&model.WorkflowRun{}).
				Where("tenant_id = ? AND requirement_id = ? AND status IN ?", key.TenantID, req.ID, []int{model.WfRunStarting, model.WfRunRunning}).
				Updates(map[string]any{
					"status":       model.WfRunAttention,
					"block_kind":   1,
					"block_reason": "实施方案已提交，等待人工审阅批准后自动继续编码",
					"ended_at":     &now,
				}).Error
			_ = s.db.Create(&model.RequirementLog{
				TenantID:      key.TenantID,
				RequirementID: req.ID,
				ProjectID:     req.ProjectID,
				Action:        "plan_submitted",
				FromStatus:    req.Status,
				ToStatus:      req.Status,
				Note:          "AI 已提交实施方案，等待人工审阅批准后再执行代码改动",
				CreatedBy:     key.UserID,
				CreatedByName: "AI MCP",
				CreatedAt:     now,
			}).Error
			if s.OnWorkflowSlotFreed != nil {
				go s.OnWorkflowSlotFreed(key.TenantID, req.ProjectID)
			}
			return map[string]any{
				"requirement_id": req.ID,
				"plan_status":    "pending_approval",
				"message":        "方案已提交并挂起当前运行，请立即停止本轮操作，等待人工审阅批准后平台将自动启动编码阶段。",
			}, nil
		},
	})
}

func (s *Server) resolveMCPProjectID(key *model.MCPKey, explicit uint64) uint64 {
	if explicit > 0 {
		return explicit
	}
	if key != nil && len(key.ProjectIDs) > 0 {
		return key.ProjectIDs[0]
	}
	if key != nil && key.BoundReqID > 0 {
		var r model.Requirement
		if s.db.Select("project_id").First(&r, key.BoundReqID).Error == nil {
			return r.ProjectID
		}
	}
	return 0
}
