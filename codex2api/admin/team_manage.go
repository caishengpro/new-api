package admin

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/codex2api/database"
	"github.com/codex2api/security"
	"github.com/gin-gonic/gin"
)

// isTeamUsernameTaken 兼容 SQLite 与 PostgreSQL 的唯一约束冲突错误。
func isTeamUsernameTaken(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint failed") || strings.Contains(msg, "duplicate key") || strings.Contains(msg, "23505")
}

// registerTeamManageRoutes 注册子管理账号管理端点；仅具备 sub_admins 权限者可访问。
func (h *Handler) registerTeamManageRoutes(api *gin.RouterGroup) {
	api.GET("/teams", h.ListTeamMembers)
	api.POST("/teams", h.CreateTeamMember)
	api.PATCH("/teams/:id", h.UpdateTeamMember)
	api.DELETE("/teams/:id", h.DeleteTeamMember)
}

// ListTeamMembers 返回操作者可见的子管理账号及资产/用量汇总。
func (h *Handler) ListTeamMembers(c *gin.Context) {
	if teamActorID(c) != 0 && teamPermissions(c)&database.TeamPermManageSubAdmins == 0 {
		teamAuthFailure(c, http.StatusForbidden, "当前子管理账号没有管理下级子代理的权限")
		return
	}
	visible, ok := h.teamVisibleMemberIDs(c)
	if !ok {
		return
	}
	summaries, err := h.db.ListTeamUsageSummaries(c.Request.Context())
	if err != nil {
		writeInternalError(c, err)
		return
	}
	members := make([]teamMemberView, 0, len(summaries))
	for _, s := range summaries {
		if visible != nil && !visible[s.MemberID] {
			continue
		}
		members = append(members, teamMemberFromSummary(s))
	}
	c.JSON(http.StatusOK, gin.H{"members": members})
}

// CreateTeamMember 创建子管理账号；子管理仅可创建自己的下级且权限不得超过自身。
func (h *Handler) CreateTeamMember(c *gin.Context) {
	if teamPermissions(c)&database.TeamPermManageSubAdmins == 0 {
		teamAuthFailure(c, http.StatusForbidden, "当前子管理账号没有创建下级子代理的权限")
		return
	}
	var req struct {
		Username    string   `json:"username"`
		Password    string   `json:"password"`
		DisplayName string   `json:"display_name"`
		Enabled     *bool    `json:"enabled"`
		Permissions []string `json:"permissions"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式错误")
		return
	}
	username := strings.ToLower(strings.TrimSpace(req.Username))
	if err := validateTeamUsername(username); err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateTeamPassword(req.Password); err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if len([]rune(displayName)) > 128 {
		writeError(c, http.StatusBadRequest, "显示名称不能超过 128 个字符")
		return
	}
	perms := database.TeamPermAll
	if req.Permissions != nil {
		parsed, err := parseTeamPermissions(req.Permissions)
		if err != nil {
			writeError(c, http.StatusBadRequest, err.Error())
			return
		}
		perms = parsed
	}
	perms, ok := teamPermissionsCap(c, perms)
	if !ok {
		return
	}
	if teamRoleFromContext(c) == "member" && perms&database.TeamPermManageSubAdmins != 0 {
		teamAuthFailure(c, http.StatusForbidden, "下级子代理不能再授予创建子代理权限")
		return
	}
	hash, err := hashTeamPassword(req.Password)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	parentID := teamParentID(c)
	member, err := h.db.CreateTeamMember(c.Request.Context(), username, hash, displayName, perms, parentID)
	if err != nil {
		if isTeamUsernameTaken(err) {
			writeError(c, http.StatusConflict, "用户名已存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if !enabled {
		if err := h.db.UpdateTeamMember(c.Request.Context(), member.ID, nil, nil, &enabled, nil); err != nil {
			writeInternalError(c, err)
			return
		}
		member.Enabled = false
	}
	security.SecurityAuditLog("TEAM_MEMBER_CREATED", "id="+strconv.FormatInt(member.ID, 10)+" username="+username+" permissions="+strconv.Itoa(int(perms)))
	c.JSON(http.StatusCreated, gin.H{"member": teamMemberView{
		ID:          member.ID,
		Username:    member.Username,
		DisplayName: member.DisplayName,
		Enabled:     member.Enabled,
		Permissions: teamPermissionList(perms),
		ParentID:    parentID,
		CreatedAt:   member.CreatedAt.UTC().Format(time.RFC3339),
	}})
}

// UpdateTeamMember 修改显示名、密码、启用状态或权限；重置密码或禁用会立即失效全部会话。
func (h *Handler) UpdateTeamMember(c *gin.Context) {
	if teamPermissions(c)&database.TeamPermManageSubAdmins == 0 {
		teamAuthFailure(c, http.StatusForbidden, "当前子管理账号没有管理下级子代理的权限")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(c, http.StatusBadRequest, "无效 ID")
		return
	}
	if !h.teamManageableMember(c, id) {
		return
	}
	var req struct {
		DisplayName *string  `json:"display_name"`
		Password    *string  `json:"password"`
		Enabled     *bool    `json:"enabled"`
		Permissions []string `json:"permissions"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式错误")
		return
	}
	var passwordHash *string
	if req.Password != nil {
		if err := validateTeamPassword(*req.Password); err != nil {
			writeError(c, http.StatusBadRequest, err.Error())
			return
		}
		hash, err := hashTeamPassword(*req.Password)
		if err != nil {
			writeInternalError(c, err)
			return
		}
		passwordHash = &hash
	}
	if req.DisplayName != nil {
		name := strings.TrimSpace(*req.DisplayName)
		if len([]rune(name)) > 128 {
			writeError(c, http.StatusBadRequest, "显示名称不能超过 128 个字符")
			return
		}
		req.DisplayName = &name
	}
	var permissionBits *database.TeamPermission
	if req.Permissions != nil {
		bits, err := parseTeamPermissions(req.Permissions)
		if err != nil {
			writeError(c, http.StatusBadRequest, err.Error())
			return
		}
		capped, capOK := teamPermissionsCap(c, bits)
		if !capOK {
			return
		}
		if teamRoleFromContext(c) == "member" && capped&database.TeamPermManageSubAdmins != 0 {
			teamAuthFailure(c, http.StatusForbidden, "下级子代理不能再授予创建子代理权限")
			return
		}
		permissionBits = &capped
	}
	if req.DisplayName == nil && passwordHash == nil && req.Enabled == nil && permissionBits == nil {
		writeError(c, http.StatusBadRequest, "没有需要更新的字段")
		return
	}
	if err := h.db.UpdateTeamMember(c.Request.Context(), id, passwordHash, req.DisplayName, req.Enabled, permissionBits); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, "子管理账号不存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	security.SecurityAuditLog("TEAM_MEMBER_UPDATED", "id="+strconv.FormatInt(id, 10))
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// DeleteTeamMember 删除子管理账号并级联停用其整棵下级树与会话；资产保留并归还 Root。
func (h *Handler) DeleteTeamMember(c *gin.Context) {
	if teamPermissions(c)&database.TeamPermManageSubAdmins == 0 {
		teamAuthFailure(c, http.StatusForbidden, "当前子管理账号没有管理下级子代理的权限")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(c, http.StatusBadRequest, "无效 ID")
		return
	}
	if !h.teamManageableMember(c, id) {
		return
	}
	if err := h.db.DeleteTeamMember(c.Request.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, "子管理账号不存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	security.SecurityAuditLog("TEAM_MEMBER_DELETED", "id="+strconv.FormatInt(id, 10))
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
