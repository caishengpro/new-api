package database

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// TeamPermission 子管理能力位。按最小权限默认授予，超出白名单的能力一律拒绝。
type TeamPermission uint32

const (
	TeamPermManageAccounts  TeamPermission = 1 << iota // 账号增删改查与刷新
	TeamPermManageProxies                              // 代理池查看与账号代理绑定
	TeamPermManageKeys                                 // API Key 增删改查
	TeamPermViewUsage                                  // 用量日志与统计
	TeamPermManageSubAdmins                            // 继续创建/管理下级子代理账号
)

const TeamPermAll = TeamPermManageAccounts | TeamPermManageProxies | TeamPermManageKeys | TeamPermViewUsage | TeamPermManageSubAdmins

// TeamMember 子管理账号。密码只保存 bcrypt 哈希，任何 API 响应都不回传。
type TeamMember struct {
	ID           int64
	Username     string
	DisplayName  string
	PasswordHash string
	Enabled      bool
	Permissions  TeamPermission
	ParentID     sql.NullInt64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// TeamAssetScope 资产归属清单。
type TeamAssetScope struct {
	AccountIDs []int64
	ProxyIDs   []int64
	KeyIDs     []int64
}

// TeamUsageSummary 单个子管理的资产数量与累计跑量。
type TeamUsageSummary struct {
	MemberID      int64
	Username      string
	DisplayName   string
	Enabled       bool
	Permissions   TeamPermission
	ParentID      sql.NullInt64
	AccountCount  int64
	ProxyCount    int64
	KeyCount      int64
	TotalRequests int64
	TotalTokens   int64
	CreatedAt     time.Time
}

const teamSessionTTLSeconds = 8 * 60 * 60

// migrateTeamSchema 在 SQLite 与 PostgreSQL 上幂等创建团队表并补齐归属列。
func (db *DB) migrateTeamSchema(ctx context.Context) error {
	if db.isSQLite() {
		for _, stmt := range []string{
			`CREATE TABLE IF NOT EXISTS team_members (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			display_name TEXT NOT NULL DEFAULT '',
			enabled INTEGER NOT NULL DEFAULT 1,
			permissions INTEGER NOT NULL DEFAULT 31,
			parent_id INTEGER NULL,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		);`,
			`CREATE TABLE IF NOT EXISTS team_sessions (
				token_hash TEXT PRIMARY KEY,
				member_id INTEGER NOT NULL REFERENCES team_members(id) ON DELETE CASCADE,
				expires_at TIMESTAMP NOT NULL,
				created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
			);`,
			`CREATE INDEX IF NOT EXISTS idx_team_sessions_member ON team_sessions(member_id);`,
		} {
			if _, err := db.conn.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("migrate team schema: %w", err)
			}
		}
		for _, table := range []string{"accounts", "proxies", "api_keys"} {
			if err := db.ensureSQLiteColumn(ctx, table, "team_member_id", "INTEGER NULL"); err != nil {
				return fmt.Errorf("migrate team schema: %w", err)
			}
		}
		if err := db.ensureSQLiteColumn(ctx, "team_members", "permissions", fmt.Sprintf("INTEGER NOT NULL DEFAULT %d", int(TeamPermAll))); err != nil {
			return fmt.Errorf("migrate team schema: %w", err)
		}
		if err := db.ensureSQLiteColumn(ctx, "team_members", "parent_id", "INTEGER NULL"); err != nil {
			return fmt.Errorf("migrate team schema: %w", err)
		}
		if _, err := db.conn.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_team_members_parent ON team_members(parent_id);`); err != nil {
			return fmt.Errorf("migrate team schema: %w", err)
		}
		for _, stmt := range []string{
			`CREATE INDEX IF NOT EXISTS idx_accounts_team_member ON accounts(team_member_id);`,
			`CREATE INDEX IF NOT EXISTS idx_proxies_team_member ON proxies(team_member_id);`,
			`CREATE INDEX IF NOT EXISTS idx_api_keys_team_member ON api_keys(team_member_id);`,
		} {
			if _, err := db.conn.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("migrate team schema: %w", err)
			}
		}
		return nil
	}
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS team_members (
			id BIGSERIAL PRIMARY KEY,
			username VARCHAR(64) NOT NULL UNIQUE,
			password_hash VARCHAR(255) NOT NULL,
			display_name VARCHAR(128) NOT NULL DEFAULT '',
			enabled BOOLEAN NOT NULL DEFAULT TRUE,
			permissions BIGINT NOT NULL DEFAULT 31,
			parent_id BIGINT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);`,
		`CREATE TABLE IF NOT EXISTS team_sessions (
			token_hash VARCHAR(64) PRIMARY KEY,
			member_id BIGINT NOT NULL REFERENCES team_members(id) ON DELETE CASCADE,
			expires_at TIMESTAMPTZ NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);`,
		`CREATE INDEX IF NOT EXISTS idx_team_sessions_member ON team_sessions(member_id);`,
		`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS team_member_id BIGINT NULL;`,
		`ALTER TABLE proxies ADD COLUMN IF NOT EXISTS team_member_id BIGINT NULL;`,
		`ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS team_member_id BIGINT NULL;`,
		fmt.Sprintf(`ALTER TABLE team_members ADD COLUMN IF NOT EXISTS permissions BIGINT NOT NULL DEFAULT %d;`, int(TeamPermAll)),
		`ALTER TABLE team_members ADD COLUMN IF NOT EXISTS parent_id BIGINT NULL;`,
		`CREATE INDEX IF NOT EXISTS idx_team_members_parent ON team_members(parent_id);`,
		`CREATE INDEX IF NOT EXISTS idx_accounts_team_member ON accounts(team_member_id);`,
		`CREATE INDEX IF NOT EXISTS idx_proxies_team_member ON proxies(team_member_id);`,
		`CREATE INDEX IF NOT EXISTS idx_api_keys_team_member ON api_keys(team_member_id);`,
	} {
		if _, err := db.conn.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migrate team schema: %w", err)
		}
	}
	return nil
}

// ph 返回第 n 个（1-based）参数占位符。
func (db *DB) ph(n int) string {
	if db.isSQLite() {
		return "?"
	}
	return fmt.Sprintf("$%d", n)
}

func (db *DB) CreateTeamMember(ctx context.Context, username, passwordHash, displayName string, permissions TeamPermission, parentID *int64) (*TeamMember, error) {
	now := time.Now().UTC()
	query := fmt.Sprintf(`INSERT INTO team_members (username, password_hash, display_name, enabled, permissions, parent_id, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s) RETURNING id`,
		db.ph(1), db.ph(2), db.ph(3), db.ph(4), db.ph(5), db.ph(6), db.ph(7), db.ph(8))
	var member TeamMember
	var parentArg any
	if parentID != nil {
		parentArg = *parentID
	}
	if err := db.conn.QueryRowContext(ctx, query, username, passwordHash, displayName, true, int(permissions), parentArg, now, now).Scan(&member.ID); err != nil {
		return nil, err
	}
	member.Username = username
	member.DisplayName = displayName
	member.PasswordHash = passwordHash
	member.Enabled = true
	member.Permissions = permissions
	if parentID != nil {
		member.ParentID = sql.NullInt64{Int64: *parentID, Valid: true}
	}
	member.CreatedAt = now
	member.UpdatedAt = now
	return &member, nil
}

func (db *DB) GetTeamMemberByUsername(ctx context.Context, username string) (*TeamMember, error) {
	query := fmt.Sprintf(`SELECT id, username, password_hash, display_name, enabled, permissions, parent_id, created_at, updated_at
		FROM team_members WHERE username = %s`, db.ph(1))
	return scanTeamMember(db.conn.QueryRowContext(ctx, query, username))
}

func (db *DB) GetTeamMemberByID(ctx context.Context, id int64) (*TeamMember, error) {
	query := fmt.Sprintf(`SELECT id, username, password_hash, display_name, enabled, permissions, parent_id, created_at, updated_at
		FROM team_members WHERE id = %s`, db.ph(1))
	return scanTeamMember(db.conn.QueryRowContext(ctx, query, id))
}

type teamRowScanner interface {
	Scan(dest ...any) error
}

func scanTeamMember(row teamRowScanner) (*TeamMember, error) {
	var m TeamMember
	var enabled bool
	var permissions int64
	if err := row.Scan(&m.ID, &m.Username, &m.PasswordHash, &m.DisplayName, &enabled, &permissions, &m.ParentID, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return nil, err
	}
	m.Enabled = enabled
	m.Permissions = TeamPermission(permissions)
	return &m, nil
}

func (db *DB) ListTeamMembers(ctx context.Context) ([]*TeamMember, error) {
	rows, err := db.conn.QueryContext(ctx, `SELECT id, username, password_hash, display_name, enabled, permissions, parent_id, created_at, updated_at FROM team_members ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []*TeamMember
	for rows.Next() {
		m, err := scanTeamMember(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

func (db *DB) UpdateTeamMember(ctx context.Context, id int64, passwordHash, displayName *string, enabled *bool, permissions *TeamPermission) error {
	sets := []string{}
	args := []any{}
	if passwordHash != nil {
		sets = append(sets, "password_hash = "+db.ph(len(args)+1))
		args = append(args, *passwordHash)
	}
	if displayName != nil {
		sets = append(sets, "display_name = "+db.ph(len(args)+1))
		args = append(args, *displayName)
	}
	if enabled != nil {
		sets = append(sets, "enabled = "+db.ph(len(args)+1))
		args = append(args, *enabled)
	}
	if permissions != nil {
		sets = append(sets, "permissions = "+db.ph(len(args)+1))
		args = append(args, int(*permissions))
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = "+db.nowExpr())
	args = append(args, id)
	query := fmt.Sprintf(`UPDATE team_members SET %s WHERE id = %s`, strings.Join(sets, ", "), db.ph(len(args)))
	res, err := db.conn.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	if passwordHash != nil || (enabled != nil && !*enabled) {
		return db.DeleteTeamSessionsByMember(ctx, id)
	}
	return nil
}

// DeleteTeamMember 删除子管理账号及其整棵下级树并清理会话；资产保留并归还 Root。
func (db *DB) DeleteTeamMember(ctx context.Context, id int64) error {
	tx, err := db.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	members, err := db.listTeamMembersTx(ctx, tx)
	if err != nil {
		return err
	}
	children := make(map[int64][]int64)
	for _, m := range members {
		if m.ParentID.Valid {
			children[m.ParentID.Int64] = append(children[m.ParentID.Int64], m.ID)
		}
	}
	targetIDs := []int64{id}
	toDelete := map[int64]bool{id: true}
	for len(targetIDs) > 0 {
		cur := targetIDs[0]
		targetIDs = targetIDs[1:]
		for _, child := range children[cur] {
			if !toDelete[child] {
				toDelete[child] = true
				targetIDs = append(targetIDs, child)
			}
		}
	}
	for memberID := range toDelete {
		for _, table := range []string{"accounts", "proxies", "api_keys"} {
			if _, err := tx.ExecContext(ctx,
				fmt.Sprintf(`UPDATE %s SET team_member_id = NULL WHERE team_member_id = %s`, table, db.ph(1)), memberID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM team_sessions WHERE member_id = %s`, db.ph(1)), memberID); err != nil {
			return err
		}
	}
	placeholders := make([]string, 0, len(toDelete))
	args := make([]any, 0, len(toDelete))
	for memberID := range toDelete {
		args = append(args, memberID)
		placeholders = append(placeholders, db.ph(len(args)))
	}
	res, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM team_members WHERE id IN (%s)`, strings.Join(placeholders, ", ")), args...)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

func (db *DB) listTeamMembersTx(ctx context.Context, tx *sql.Tx) ([]*TeamMember, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, username, password_hash, display_name, enabled, permissions, parent_id, created_at, updated_at FROM team_members`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []*TeamMember
	for rows.Next() {
		m, err := scanTeamMember(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

func newTeamSessionToken() (string, string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	token := fmt.Sprintf("%x", raw)
	sum := sha256.Sum256([]byte(token))
	return token, fmt.Sprintf("%x", sum[:]), nil
}

func hashTeamSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return fmt.Sprintf("%x", sum[:])
}

// CreateTeamSession 生成 256-bit 随机会话令牌并只存储其哈希。
func (db *DB) CreateTeamSession(ctx context.Context, memberID int64) (string, error) {
	token, hash, err := newTeamSessionToken()
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	expiresAt := now.Add(teamSessionTTLSeconds * time.Second)
	query := fmt.Sprintf(`INSERT INTO team_sessions (token_hash, member_id, expires_at, created_at)
		VALUES (%s, %s, %s, %s)`, db.ph(1), db.ph(2), db.ph(3), db.ph(4))
	if _, err := db.conn.ExecContext(ctx, query, hash, memberID, expiresAt, now); err != nil {
		return "", err
	}
	return token, nil
}

// GetTeamSessionMember 校验会话并滑动续期（绝对有效期 8 小时）。
// 续期只延长 expires_at，不更换令牌：管理页会并发发出多个请求，
// 轮换令牌会让并发的旧令牌请求立刻 401，前端随即把子管理踢回主管理员登录页。
// 会话过期、成员被禁用或删除时返回 nil，不续期。
func (db *DB) GetTeamSessionMember(ctx context.Context, token string) (*TeamMember, string, error) {
	if len(token) != 64 {
		return nil, "", nil
	}
	hash := hashTeamSessionToken(token)
	tx, err := db.conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()

	query := fmt.Sprintf(`SELECT m.id, m.username, m.password_hash, m.display_name, m.enabled, m.permissions, m.parent_id, m.created_at, m.updated_at, s.expires_at
		FROM team_sessions s JOIN team_members m ON m.id = s.member_id
		WHERE s.token_hash = %s`, db.ph(1))
	var member TeamMember
	var enabled bool
	var permissions int64
	var expiresAt time.Time
	err = tx.QueryRowContext(ctx, query, hash).
		Scan(&member.ID, &member.Username, &member.PasswordHash, &member.DisplayName, &enabled, &permissions, &member.ParentID, &member.CreatedAt, &member.UpdatedAt, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	now := time.Now().UTC()
	if !enabled || !expiresAt.After(now) {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM team_sessions WHERE token_hash = %s`, db.ph(1)), hash); err != nil {
			return nil, "", err
		}
		return nil, "", tx.Commit()
	}
	member.Enabled = true
	member.Permissions = TeamPermission(permissions)
	// 滑动续期只延长过期时间，不更换令牌：页面会并发发出多个请求，
	// 轮换令牌会让并发的旧令牌请求立刻 401，前端随即把子管理踢回主管理员登录页。
	// 距离绝对过期不足 5 分钟则不续期，避免临近到期时不断续命。
	if expiresAt.Sub(now) > 5*time.Minute {
		update := fmt.Sprintf(`UPDATE team_sessions SET expires_at = %s WHERE token_hash = %s`, db.ph(1), db.ph(2))
		if _, err := tx.ExecContext(ctx, update, now.Add(teamSessionTTLSeconds*time.Second), hash); err != nil {
			return nil, "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, "", err
	}
	return &member, "", nil
}

func (db *DB) DeleteTeamSession(ctx context.Context, token string) error {
	_, err := db.conn.ExecContext(ctx, fmt.Sprintf(`DELETE FROM team_sessions WHERE token_hash = %s`, db.ph(1)), hashTeamSessionToken(token))
	return err
}

func (db *DB) DeleteTeamSessionsByMember(ctx context.Context, memberID int64) error {
	_, err := db.conn.ExecContext(ctx, fmt.Sprintf(`DELETE FROM team_sessions WHERE member_id = %s`, db.ph(1)), memberID)
	return err
}

func (db *DB) validateTeamAssetTable(table string) error {
	switch table {
	case "accounts", "proxies", "api_keys":
		return nil
	default:
		return fmt.Errorf("invalid team asset table: %s", table)
	}
}

// GetAssetTeamMemberID 返回资产归属；sql.ErrNoRows 表示资产不存在。
func (db *DB) GetAssetTeamMemberID(ctx context.Context, table string, id int64) (sql.NullInt64, error) {
	if err := db.validateTeamAssetTable(table); err != nil {
		return sql.NullInt64{}, err
	}
	var owner sql.NullInt64
	err := db.conn.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT team_member_id FROM %s WHERE id = %s`, table, db.ph(1)), id).Scan(&owner)
	return owner, err
}

func (db *DB) SetAssetTeamMember(ctx context.Context, table string, id int64, memberID *int64) error {
	if err := db.validateTeamAssetTable(table); err != nil {
		return err
	}
	_, err := db.conn.ExecContext(ctx,
		fmt.Sprintf(`UPDATE %s SET team_member_id = %s WHERE id = %s`, table, db.ph(1), db.ph(2)), memberID, id)
	return err
}

func (db *DB) ListTeamAssetIDs(ctx context.Context, memberID int64) (TeamAssetScope, error) {
	var scope TeamAssetScope
	for _, item := range []struct {
		table  string
		target *[]int64
	}{
		{"accounts", &scope.AccountIDs},
		{"proxies", &scope.ProxyIDs},
		{"api_keys", &scope.KeyIDs},
	} {
		rows, err := db.conn.QueryContext(ctx,
			fmt.Sprintf(`SELECT id FROM %s WHERE team_member_id = %s`, item.table, db.ph(1)), memberID)
		if err != nil {
			return scope, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return scope, err
			}
			*item.target = append(*item.target, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return scope, err
		}
	}
	return scope, nil
}

// ListTeamUsageSummaries 统计每个子管理的资产数量与累计跑量。
// SetAccountsTeamMember 为一批新创建的账号打上子管理归属；Root 创建的账号不传 memberID。
func (db *DB) SetAccountsTeamMember(ctx context.Context, ids []int64, memberID *int64) error {
	if len(ids) == 0 {
		return nil
	}
	// 占位符按 SQL 出现顺序编号：team_member_id 在 WHERE 之前，所以归属必须是第一个参数。
	// 归属值写成 nil 或 int64，不传指针：驱动对 *int64 的处理不一致。
	var owner any
	if memberID != nil {
		owner = *memberID
	}
	args := make([]any, 0, len(ids)+1)
	args = append(args, owner)
	placeholders := make([]string, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
		placeholders = append(placeholders, db.ph(len(args)))
	}
	query := fmt.Sprintf(`UPDATE accounts SET team_member_id = %s WHERE id IN (%s)`, db.ph(1), strings.Join(placeholders, ", "))
	_, err := db.conn.ExecContext(ctx, query, args...)
	return err
}

// InsertProxiesWithTeam 批量插入代理并绑定子管理归属（已存在代理不覆盖归属）。
func (db *DB) InsertProxiesWithTeam(ctx context.Context, urls []string, label string, memberID *int64) (int, error) {
	inserted := 0
	for _, u := range urls {
		var id int64
		if db.isSQLite() {
			res, err := db.conn.ExecContext(ctx, `INSERT INTO proxies (url, label, team_member_id) VALUES ($1, $2, $3) ON CONFLICT(url) DO NOTHING`, u, label, memberID)
			if err != nil {
				return inserted, err
			}
			affected, err := res.RowsAffected()
			if err != nil {
				return inserted, err
			}
			if affected > 0 {
				inserted++
			}
			continue
		}
		err := db.conn.QueryRowContext(ctx,
			`INSERT INTO proxies (url, label, team_member_id) VALUES ($1, $2, $3) ON CONFLICT (url) DO NOTHING RETURNING id`, u, label, memberID).Scan(&id)
		if err == nil {
			inserted++
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return inserted, err
		}
	}
	return inserted, nil
}

func (db *DB) ListTeamUsageSummaries(ctx context.Context) ([]TeamUsageSummary, error) {
	rows, err := db.conn.QueryContext(ctx, `
		SELECT m.id, m.username, m.display_name, m.enabled, m.permissions, m.parent_id, m.created_at,
			(SELECT COUNT(*) FROM accounts a WHERE a.team_member_id = m.id AND COALESCE(a.status, '') <> 'deleted') AS account_count,
			(SELECT COUNT(*) FROM proxies p WHERE p.team_member_id = m.id) AS proxy_count,
			(SELECT COUNT(*) FROM api_keys k WHERE k.team_member_id = m.id) AS key_count,
			(SELECT COALESCE(SUM(u.total_tokens), 0) FROM usage_logs u JOIN api_keys k ON k.id = u.api_key_id WHERE k.team_member_id = m.id) AS total_tokens,
			(SELECT COUNT(*) FROM usage_logs u JOIN api_keys k ON k.id = u.api_key_id WHERE k.team_member_id = m.id) AS total_requests
		FROM team_members m ORDER BY m.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []TeamUsageSummary
	for rows.Next() {
		var s TeamUsageSummary
		var permissions int64
		if err := rows.Scan(&s.MemberID, &s.Username, &s.DisplayName, &s.Enabled, &permissions, &s.ParentID, &s.CreatedAt,
			&s.AccountCount, &s.ProxyCount, &s.KeyCount, &s.TotalTokens, &s.TotalRequests); err != nil {
			return nil, err
		}
		s.Permissions = TeamPermission(permissions)
		result = append(result, s)
	}
	return result, rows.Err()
}
