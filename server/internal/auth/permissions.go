package auth

import "ai-dev-platform/server/internal/model"

const (
	RiskSystem      = "system"
	RiskCrossUser   = "cross_user"
	RiskDestructive = "destructive"
)

// Permission keys (Dual-layer RBAC: Global + Project)
const (
	// Dashboard
	PermDashboardView = "dashboard:view"

	// Requirements
	PermReqView          = "requirement:view"
	PermReqCreate        = "requirement:create"
	PermReqSmartChat     = "requirement:smart_chat"
	PermReqSupplement    = "requirement:supplement"
	PermReqReview        = "requirement:review"
	PermReqReviewBack    = "requirement:review_back"
	PermReqEdit          = "requirement:edit"
	PermReqDelete        = "requirement:delete"
	PermReqDeleteAny     = "requirement:delete_any"
	PermReqRestore       = "requirement:restore"
	PermReqRelease       = "requirement:release"
	PermReqTestConfirm   = "requirement:test_confirm"
	PermReqAssignee      = "requirement:change_assignee"
	PermReqTokenCost     = "requirement:token_cost"

	// Development Management
	PermDevView           = "dev:view"
	PermDevSplitModule    = "dev:split_module"
	PermDevAdjust         = "dev:adjust"
	PermDevStart          = "dev:start"
	PermDevAssign         = "dev:assign"
	PermDevReject         = "dev:reject"
	PermDevUpdateProgress = "dev:update_progress"
	PermDevBackToPending  = "dev:back_to_pending"

	// Projects
	PermProjectView            = "project:view"
	PermProjectCreate          = "project:create"
	PermProjectEdit            = "project:edit"
	PermProjectEditAll         = "project:edit_all"
	PermProjectAssignMember    = "project:assign_member"
	PermProjectMemberRole      = "project:member_role"
	PermProjectFeatureCategory = "project:feature_category"
	PermProjectFuncArea        = "project:func_area"
	PermProjectArchive         = "project:archive"
	PermProjectDelete          = "project:delete"

	// Panorama Planning & QA Center (M6/M7)
	PermPlanningView   = "planning:view"
	PermPlanningManage = "planning:manage"
	PermQAView         = "qa:view"
	PermQAManage       = "qa:manage"

	// Workflows, MCP & Execution (M2/M3/M4 foundations)
	PermWorkflowView     = "workflow:view"
	PermWorkflowManage   = "workflow:manage"
	PermWorkflowRun      = "workflow:run"
	PermWorkflowTakeover = "workflow:takeover"
	PermMCPUse           = "mcp:use"
	PermTermList         = "term:list"
	PermTermConnect      = "term:connect"
	PermNodeManage       = "node:manage"
	PermNodeGovernance   = "node:governance" // global rules / skills / env
	PermModelAccess      = "model:manage"
	PermIMManage         = "im:manage"
	PermUsageView        = "usage:view"

	// Users, Roles, Audit & System
	PermUserView        = "user:view"
	PermUserManage      = "user:manage"
	PermRoleView        = "role:view"
	PermRoleManage      = "role:manage"
	PermLogView         = "log:view"
	PermSystemSettings  = "system:settings"
)

type PermissionNode struct {
	Key      string           `json:"key"`
	Title    string           `json:"title"`
	Scope    int              `json:"scope"` // 1 global, 2 project-capable
	Risk     string           `json:"risk,omitempty"`
	IsLeaf   bool             `json:"is_leaf"`
	Children []PermissionNode `json:"children,omitempty"`
}

func PermissionTree() []PermissionNode {
	g := model.RoleScopeGlobal
	p := model.RoleScopeProject
	leaf := func(key, title string, scope int, risk string) PermissionNode {
		return PermissionNode{Key: key, Title: title, Scope: scope, Risk: risk, IsLeaf: true}
	}
	return []PermissionNode{
		{
			Key: "group:dashboard", Title: "项目看板", Scope: p,
			Children: []PermissionNode{
				leaf(PermDashboardView, "项目看板-查看", p, ""),
			},
		},
		{
			Key: "group:planning", Title: "全景需求规划", Scope: p,
			Children: []PermissionNode{
				leaf(PermPlanningView, "全景规划-查看PRD与史诗", p, ""),
				leaf(PermPlanningManage, "全景规划-编辑PRD与AI拆解", p, ""),
			},
		},
		{
			Key: "group:qa", Title: "质量与测试中心", Scope: p,
			Children: []PermissionNode{
				leaf(PermQAView, "质量测试-查看用例与报告", p, ""),
				leaf(PermQAManage, "质量测试-编辑执行与用例晋升", p, ""),
			},
		},
		{
			Key: "group:requirement", Title: "需求管理", Scope: p,
			Children: []PermissionNode{
				leaf(PermReqView, "需求管理-查看列表", p, ""),
				leaf(PermReqCreate, "需求管理-录入需求", p, ""),
				leaf(PermReqSmartChat, "需求管理-智能会话", p, ""),
				leaf(PermReqSupplement, "需求管理-补充信息", p, ""),
				leaf(PermReqReview, "需求管理-需求审核", p, ""),
				leaf(PermReqReviewBack, "需求管理-退回需求待审", p, ""),
				leaf(PermReqEdit, "需求管理-编辑需求", p, ""),
				leaf(PermReqDelete, "需求管理-删除需求", p, RiskDestructive),
				leaf(PermReqDeleteAny, "需求管理-删除任意需求", p, RiskDestructive),
				leaf(PermReqRestore, "需求管理-恢复需求", p, ""),
				leaf(PermReqRelease, "需求管理-发布上线", p, ""),
				leaf(PermReqTestConfirm, "需求管理-测试确认", p, ""),
				leaf(PermReqAssignee, "需求管理-修改职责人", p, ""),
				leaf(PermReqTokenCost, "需求管理-查看Token费用", p, ""),
			},
		},
		{
			Key: "group:dev", Title: "开发管理", Scope: p,
			Children: []PermissionNode{
				leaf(PermDevView, "开发管理-查看", p, ""),
				leaf(PermDevSplitModule, "开发管理-拆分功能模块", p, ""),
				leaf(PermDevAdjust, "开发管理-调整点数工期", p, ""),
				leaf(PermDevStart, "开发管理-设置进入开发", p, ""),
				leaf(PermDevAssign, "开发管理-指派开发", p, ""),
				leaf(PermDevReject, "开发管理-拒绝开发", p, RiskDestructive),
				leaf(PermDevUpdateProgress, "开发管理-更新进度", p, ""),
				leaf(PermDevBackToPending, "开发管理-退回开发待审", p, ""),
			},
		},
		{
			Key: "group:project", Title: "项目管理", Scope: p,
			Children: []PermissionNode{
				leaf(PermProjectView, "项目管理-查看列表", g, ""),
				leaf(PermProjectCreate, "项目管理-创建项目", g, RiskSystem),
				leaf(PermProjectEdit, "项目管理-编辑项目", p, ""),
				leaf(PermProjectEditAll, "项目管理-编辑全部项目", g, RiskCrossUser),
				leaf(PermProjectAssignMember, "项目管理-分配成员", p, ""),
				leaf(PermProjectMemberRole, "项目管理-配置成员角色", p, ""),
				leaf(PermProjectFeatureCategory, "项目管理-配置功能分类", p, ""),
				leaf(PermProjectFuncArea, "项目管理-配置功能区", p, ""),
				leaf(PermProjectArchive, "项目管理-归档项目", p, RiskDestructive),
				leaf(PermProjectDelete, "项目管理-删除项目", g, RiskDestructive),
			},
		},
		{
			Key: "group:ai_exec", Title: "工作流、终端与MCP", Scope: g,
			Children: []PermissionNode{
				leaf(PermWorkflowView, "工作流-查看列表", g, ""),
				leaf(PermWorkflowManage, "工作流-创建与编辑", g, RiskSystem),
				leaf(PermWorkflowRun, "工作流-手动发起", p, ""),
				leaf(PermWorkflowTakeover, "工作流-人工接管与旁路", p, RiskCrossUser),
				leaf(PermMCPUse, "MCP接入-使用", p, ""),
				leaf(PermTermList, "终端会话-查看列表", g, ""),
				leaf(PermTermConnect, "终端会话-连接终端", g, RiskCrossUser),
				leaf(PermNodeManage, "节点管理-节点维护", g, RiskSystem),
				leaf(PermNodeGovernance, "节点管理-规则/Skill/环境变量", g, RiskSystem),
				leaf(PermModelAccess, "模型接入-渠道与计价管理", g, RiskSystem),
				leaf(PermIMManage, "消息推送-飞书/钉钉通道管理", g, RiskSystem),
				leaf(PermUsageView, "用量观测-查看Token与额度报表", g, ""),
			},
		},
		{
			Key: "group:system", Title: "账号、角色与系统管理", Scope: g,
			Children: []PermissionNode{
				leaf(PermUserView, "用户管理-查看列表", g, ""),
				leaf(PermUserManage, "用户管理-编辑与启停", g, RiskCrossUser),
				leaf(PermRoleView, "角色权限-查看列表", g, ""),
				leaf(PermRoleManage, "角色权限-创建与编辑", g, RiskSystem),
				leaf(PermLogView, "系统日志-查看列表", g, ""),
				leaf(PermSystemSettings, "系统设置-编辑", g, RiskSystem),
			},
		},
	}
}

func AllPermissionKeys() []string {
	var keys []string
	for _, g := range PermissionTree() {
		for _, c := range g.Children {
			keys = append(keys, c.Key)
		}
	}
	return keys
}

func ProjectScopedPermissionSet() map[string]bool {
	m := make(map[string]bool)
	for _, g := range PermissionTree() {
		for _, c := range g.Children {
			if c.Scope == model.RoleScopeProject {
				m[c.Key] = true
			}
		}
	}
	return m
}

func ValidPermissionSet() map[string]bool {
	m := make(map[string]bool)
	for _, k := range AllPermissionKeys() {
		m[k] = true
	}
	return m
}
