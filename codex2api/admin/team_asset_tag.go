package admin

import (
	"context"
	"log"
	"time"

	"github.com/gin-gonic/gin"
)

// teamTagCreatedAccounts 为子管理新创建的账号打上归属；Root 创建的账号归属为 NULL。
func (h *Handler) teamTagCreatedAccounts(c *gin.Context, ids []int64) {
	memberID := teamMemberID(c)
	if memberID == 0 || len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if err := h.db.SetAccountsTeamMember(ctx, ids, &memberID); err != nil {
		log.Printf("标记子管理账号归属失败: %v", err)
	}
}
