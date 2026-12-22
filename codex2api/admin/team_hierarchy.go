package admin

import (
	"database/sql"
	"net/http"
	"strconv"

	"github.com/codex2api/database"
	"github.com/codex2api/security"
	"github.com/gin-gonic/gin"
)

// teamParentID 返回当前子管理上级 ID；root 或顶级子管理返回 nil。
func teamParentID(c *gin.Context) *int64 {
	actor := teamMemberID(c)

	if teamRoleFromContext(c) != "member" {
		return nil
	}
	v, ok := c.Get(teamParentIDKey)
	if !ok {
		return &actor
	}
	switch parent := v.(type) {
	case sql.NullInt64:
		if !parent.Valid {
			return &actor
		}
		id := parent.Int64
		return &id
	case *int64:
		return parent
	default:
		return &actor
	}
}

// teamActorID 返回当前操作者 ID；root 返回 0。
func teamActorID(c *gin.Context) int64 {
	if teamRoleFromContext(c) == "root" {
		return 0
	}
	return teamMemberID(c)
}

// teamVisibleMemberIDs 返回操作者可见的子管理 ID（自身及全部后代）。
func (h *Handler) teamVisibleMemberIDs(c *gin.Context) (map[int64]bool, bool) {
	actor := teamActorID(c)
	if actor == 0 {
		return nil, true
	}
	members, err := h.db.ListTeamMembers(c.Request.Context())
	if err != nil {
		writeInternalError(c, err)
		return nil, false
	}
	children := make(map[int64][]int64)
	for _, m := range members {
		if m.ParentID.Valid {
			children[m.ParentID.Int64] = append(children[m.ParentID.Int64], m.ID)
		}
	}
	visible := map[int64]bool{actor: true}
	queue := []int64{actor}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, child := range children[cur] {
			if !visible[child] {
				visible[child] = true
				queue = append(queue, child)
			}
		}
	}
	return visible, true
}

// teamManageableMember 校验目标是否为操作者的后代（root 可管理除自身以外的全部成员）。
func (h *Handler) teamManageableMember(c *gin.Context, targetID int64) bool {
	actor := teamActorID(c)
	if actor == 0 {
		return true
	}
	visible, ok := h.teamVisibleMemberIDs(c)
	if !ok {
		return false
	}
	if !visible[targetID] || targetID == actor {
		security.SecurityAuditLog("TEAM_SUBADMIN_CROSS_TENANT_DENIED", "target="+itoaTeam(targetID))
		teamAuthFailure(c, http.StatusNotFound, "子管理账号不存在")
		return false
	}
	return true
}

// teamPermissionsCap 返回创建/更新下级时允许授予的最大权限集合。
// 下级权限永远不得超过操作者自身的权限；非 root 还会被禁止再授予 sub_admins 之外的越权能力。
func teamPermissionsCap(c *gin.Context, requested database.TeamPermission) (database.TeamPermission, bool) {
	if requested&^database.TeamPermAll != 0 {
		teamAuthFailure(c, http.StatusBadRequest, "包含未知权限位")
		return 0, false
	}
	allowed := teamPermissions(c)
	if requested&^allowed != 0 {
		teamAuthFailure(c, http.StatusForbidden, "不能授予超出自身范围的权限")
		return 0, false
	}
	return requested, true
}

func itoaTeam(v int64) string {
	return strconv.FormatInt(v, 10)
}
