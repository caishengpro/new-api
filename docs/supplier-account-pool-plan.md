# 供应商账号池整合计划

## 0. 产品定位（先确认）

这个新页面和现有 new-api 用户后台的定位不同：

- **现有 new-api**：面向 API 使用者，创建用户 token、按 group 调度渠道、消耗 token、计费、查看用量。
- **供应商账号池**：面向供应商/号商，只负责把账号、Key、OAuth 凭证、代理提交进来，并跟踪状态、套餐、额度、健康、结算依据。
- **供应商不消耗 token**：供应商账号不是普通 API 用户，不给供应商发放可调用推理的用户 token；供应商 token 只允许调用供应商上号 API，不能用于聊天/推理。
- **下游用户仍由 new-api 正常消耗和计费**：账号池里的账号经过管理员审核/绑定后进入渠道，由普通用户在现有网关中消耗，计费体系保持原样。

因此实现方向不是在现有用户页面上加几个字段，而是新增一个独立的供应商上号门户/账号池。它和现有渠道、用户、计费系统是桥接关系，不是替代关系。

## 1. 背景结论

查看 `supper.ccgateways.com`、`shandian.fast`、`gm.harmonysteep.com`、`web.agentdata.vip`、`token.lk999.ai` 后可以确认，这些系统并不是单纯的 API Key 中转后台，而是“供应商账号池 + 上号门户 + 调度 + 健康检测 + 结算”系统。

当前 `QuantumNous/new-api` 是 AI API 网关，原生支持渠道、多 Key、分组、渠道级代理和用户 Token，但不原生支持供应商账号池、供应商自助上号、Claude OAuth 套餐识别、每账号独立代理、JSON 文件批量导入等能力。

因此实现方向不是把供应商变成 admin 或直接操作 channel，而是新增一层独立的供应商账号池。现有 channel 继续承担网关调度，账号池负责上号、归属、凭证、代理、健康、用量和审计，再通过桥接层把账号池账号接入转发链路。

## 2. 现状约束

当前 `Channel` 属于分组，不属于用户或供应商，没有 `OwnerID` / `UserID` / `SupplierID`：

```go
// model/channel.go
// Channel 包含 Type / Key / Status / Models / Group / Priority / Setting / ChannelInfo
// 目前没有 OwnerID / UserID / SupplierID
```

渠道管理接口全部在 admin 权限后面：

```go
// router/channel-router.go
// POST   /api/channel/       -> ChannelSensitiveWrite
// PUT    /api/channel/       -> ChannelWrite
// DELETE /api/channel/:id    -> ChannelSensitiveWrite
```

代理当前来自 channel setting，不是每账号独立代理：

```go
// service/http_client.go
// GetHttpClientWithProxySettings(rawProxyURL, settings)
// configureProxyTransport(...)
// proxyHTTPClientCache ...
```

因此供应商账号池必须独立建模，不能只改 channel 表单。

## 3. 目标架构

分四层实现：

1. 供应商身份层
   - 供应商资料、团队、上下级、启用状态。
   - 供应商专用 API Token。
   - IP 白名单、过期时间、权限范围、限流、审计。
   - 供应商只能看到和操作自己名下账号。

2. 账号池层
   - 账号归属、厂商、凭证类型、套餐、状态、额度、模型、分组、代理、失败原因。
   - 凭证加密存储，前端只显示掩码。
   - 批次、模板、导入结果、重复账号规则。

3. 上号适配器层
   - 把各系统的上号方式统一成 adapter。
   - 每个 adapter 做：校验、归一化、去重、探测/授权、套餐识别、写入账号池。

4. 运行桥接层
   - 账号池账号生成或绑定 channel。
   - 请求转发时按账号选择独立代理。
   - 失败自动冷却、切换账号、重试。
   - 不改变现有普通 channel 的行为。

## 4. 整合的上号方式

把市面上看到的方式统一纳入：

- API Key 上号
  - 单条、多行粘贴、逗号分隔。
  - 适用于 OpenAI、OpenRouter、Gemini AI Studio、Moonshot、xAI、Meta、DeepSeek 等。

- JSON 批量上号
  - 兼容三种入口：
    1. 统一格式；
    2. lk999 风格的 `version/provider/accounts[]`；
    3. AGY 风格的 `email/refresh_token/proxy_url`。

- 文件上传上号
  - JSON、ZIP、凭证文件。
  - 兼容 `antigravity-*.json`、sub2api 备份、RT 文本。
  - 上传后先校验预览，再确认导入。

- Account Bundle Base64
  - 参考 `shandian.fast`。
  - 支持 URL-safe Base64，限制大小，例如 65,536 字符。
  - 解码后走同一套 JSON adapter。

- Claude OAuth 授权码上号
  - 生成本地或平台授权链接。
  - 用户打开授权，粘贴完整 callback URL 或 `code#state`。
  - 后端校验 state、code、PKCE、回调地址，换取 token。

- Claude OAT / RT / AT / SK
  - 自动 OAT。
  - 手动 OAT。
  - 导入 RT / AT。
  - 导入 `sk-ant-sid...` session key。
  - 自动识别 Free / Pro / Max / Ultra / Team / Enterprise / unknown。
  - 按 Anthropic organization UUID + account UUID 去重。

- Google Antigravity / Gemini OAuth
  - OAuth 授权上号。
  - Refresh Token 导入。
  - 服务账号 JSON 导入。
  - `oa1` / `oa2` 上游方式。
  - 按邮箱或 sub 去重。

- AWS Bedrock / Azure 类上号
  - AWS Access Key + Secret + Region + ARN。
  - Azure endpoint + api key 或 tenant + client secret。
  - Azure Claude、Azure OpenAI 分开处理。

- 供应商 OpenAPI
  - 供应商可通过 token 自动上号、查询状态、刷新、测试、删除自己的账号。
  - 与 web 后台共用 service 层，不写两套逻辑。

- 代理能力
  - 平台代理池。
  - 单 IP。
  - 自定义 HTTP / HTTPS / SOCKS5。
  - 支持 `ip:port:user:pass` 自动解析。
  - 每账号独立代理优先于渠道默认代理。

## 5. 数据模型规划

新增表：

- `supplier_profiles`
  - `user_id`
  - `parent_id`
  - `name`
  - `status`
  - `settings`

- `supplier_api_tokens`
  - `owner_user_id`
  - `name`
  - `token_hash`
  - `prefix`
  - `scopes`
  - `allow_ips`
  - `expires_at`
  - `last_used_at`
  - `status`

- `supplier_accounts`
  - `owner_user_id`
  - `supplier_id`
  - `vendor`
  - `credential_type`
  - `name`
  - `identity_key`
  - `subscription_tier`
  - `status`
  - `models`
  - `group_name`
  - `proxy_mode`
  - `proxy_ref / proxy_url_encrypted`
  - `region`
  - `rpm`
  - `tpm`
  - `priority`
  - `weight`
  - `last_checked_at`
  - `last_error`
  - `archived_at`

- `supplier_credentials`
  - `account_id`
  - `version`
  - `payload_encrypted`
  - `refresh_token_encrypted`
  - `access_token_encrypted`
  - `session_key_encrypted`
  - `expires_at`

- `supplier_oauth_sessions`
  - `state`
  - `owner_user_id`
  - `vendor`
  - `redirect_uri`
  - `code_verifier`
  - `expires_at`
  - `used_at`

- `supplier_proxy_pools` / `supplier_proxies`
  - `name`
  - `url_encrypted`
  - `region`
  - `protocol`
  - `status`
  - `health_checked_at`
  - `failure_count`

- `supplier_import_batches`
  - `owner_user_id`
  - `source_type`
  - `vendor`
  - `template`
  - `total`
  - `success`
  - `failed`
  - `result_json`

- `supplier_account_usage`
  - `account_id`
  - `tier`
  - `window_5h`
  - `window_7d`
  - `fable_5h`
  - `opus_usage`
  - `quota_json`
  - `synced_at`

- `supplier_account_bindings`
  - `account_id`
  - `channel_id`
  - `enabled`
  - `health_status`

## 6. 统一导入格式

建议使用统一 envelope，同时兼容其他平台的旧格式。

```json
{
  "version": 1,
  "vendor": "anthropic",
  "method": "oauth_code",
  "default": {
    "group": "default",
    "models": ["claude-opus-5-5", "claude-sonnet-5-5"],
    "proxy_mode": "custom",
    "proxy_url": "http://user:pass@203.0.113.10:8080",
    "rpm": 60,
    "tpm": 200000,
    "remark": "supplier batch 2026-12-21"
  },
  "accounts": [
    {
      "name": "claude-account-01",
      "credential": {
        "code": "…",
        "state": "…",
        "redirect_uri": "…"
      }
    }
  ]
}
```

Claude RT/AT 格式：

```json
{
  "version": 1,
  "vendor": "anthropic",
  "method": "rt_at",
  "accounts": [
    {
      "email": "user@example.com",
      "refresh_token": "…",
      "access_token": "…",
      "proxy_url": "socks5://203.0.113.10:1080"
    }
  ]
}
```

AGY 格式：

```json
[
  {
    "email": "user@example.com",
    "refresh_token": "…",
    "proxy_url": "socks5://203.0.113.10:1080"
  }
]
```

lk999 风格格式：

```json
{
  "version": 1,
  "provider": "bedrock",
  "accounts": [
    {
      "model": "claude-opus-5-5",
      "region": "us-east-1",
      "api_key": "…",
      "api_secret": "…",
      "arns": ["…"],
      "proxy_type": "bind_custom",
      "proxy_region": "us",
      "tpm": 200000,
      "rpm": 60,
      "discount": 100
    }
  ]
}
```

## 7. 后端接口规划

供应商端：

- `GET /api/supplier/config`
  - 返回可用厂商、方法、分组、模型、模板、代理池。
- `POST /api/supplier/accounts`
  - 单账号上号。
- `GET /api/supplier/accounts`
  - 列表、筛选、分页。
- `GET /api/supplier/accounts/:id`
  - 详情，凭证掩码。
- `PATCH /api/supplier/accounts/:id`
  - 改名、模型、分组、代理、限流。
- `DELETE /api/supplier/accounts/:id`
  - 删除或归档，二次确认。
- `POST /api/supplier/import/json`
  - JSON 批量导入。
- `POST /api/supplier/import/refresh-tokens`
  - RT / AT 文本或 JSON。
- `POST /api/supplier/import/files`
  - 文件上传。
- `POST /api/supplier/import/bundle`
  - Account Bundle Base64。
- `POST /api/supplier/oauth/start`
- `POST /api/supplier/oauth/complete`
- `GET /api/supplier/oauth/status`
- `POST /api/supplier/accounts/:id/test`
- `POST /api/supplier/accounts/:id/refresh`
- `POST /api/supplier/accounts/:id/diagnose`
- `GET /api/supplier/accounts/:id/usage`
- `GET /api/supplier/api-tokens`
- `POST /api/supplier/api-tokens`
- `DELETE /api/supplier/api-tokens/:id`

管理端：

- `GET /api/admin/supplier/accounts`
- `POST /api/admin/supplier/accounts/:id/enable`
- `POST /api/admin/supplier/accounts/:id/disable`
- `GET /api/admin/supplier/proxies`
- `POST /api/admin/supplier/proxies`
- `GET /api/admin/supplier/audit`
- `GET /api/admin/supplier/batches`
- `POST /api/admin/supplier/templates`

供应商端专用 token 只允许访问 `/api/supplier/*` 上号与管理接口，禁止调用 `/v1/*`、`/api/token/*` 等推理或普通用户 token 接口；供应商账号本身不进入用户 token 消耗链路。

## 8. 前端页面规划

新增 feature：

- `web/src/features/supplier-accounts/`
- `web/src/features/supplier-api-tokens/`
- `web/src/features/supplier-imports/`
- `web/src/features/admin-supplier-accounts/`

路由：

- `/supplier/accounts`
- `/supplier/onboarding`
- `/supplier/imports`
- `/supplier/api-tokens`
- `/admin/supplier/accounts`
- `/admin/supplier/proxies`
- `/admin/supplier/audit`

上号向导：

1. 选择厂商
2. 选择上号方式
3. 填写凭证
4. 设置代理
5. 设置模型、分组、限流
6. 预检
7. 结果

复用现有组件：

- `DataTablePage` / `useDataTable`
- `Dialog`
- `ConfirmDialog`
- `CopyButton`
- `MaskedValueDisplay`
- `StatusBadge`
- `JsonEditor`
- `Tabs`
- `Form` + React Hook Form + Zod
- `useQuery` / `useMutation`
- `plugin-source-picker` 的文件选择交互

所有新增文案加入 7 个 locale 文件。

## 9. 运行时桥接

这是最关键的一步：账号池要真正能用于转发。

方案：

- 普通 channel 保持现状，不影响老用户。
- 新增 channel 模式：`supplier_pool`。
- channel 不直接写死 key，而是绑定账号池筛选条件：
  - vendor
  - group
  - models
  - tier
  - supplier
  - status
- 请求进来后：
  1. 按现有逻辑选 channel；
  2. 如果是 `supplier_pool`，从账号池选一个健康账号；
  3. 用该账号凭证替换 upstream auth；
  4. 用该账号代理覆盖 `ChannelSetting.Proxy`；
  5. 失败时把账号标记为冷却；
  6. 重试时换下一个账号。

需要修改或扩展：

- `service/channel_select.go`
- `middleware/distributor.go`
- `relay/channel/api_request.go`
- `service/http_client.go`
- `service/relay_error.go`

HTTP 和 WebSocket 两条都要覆盖。

## 10. 健康检测与后台任务

参考现有 Codex credential refresh task，新增账号池任务：

- OAuth token 自动刷新。
- Claude 套餐识别。
- Claude 用量同步：5h、7d、Fable、Opus。
- 代理健康检查。
- 账号探活。
- 失败原因分类：
  - 认证失败
  - 代理失败
  - 权限不足
  - 套餐限制
  - 额度耗尽
  - 请求非法
  - 连接失败

状态流转：

`pending → validating → active → cooldown / invalid / expired / banned → archived`

任务必须只在 master 节点运行，避免多实例重复刷新。

## 11. 安全要求

实施前按项目规则读取最新稳定 OWASP ASVS 和 Authentication / Session / OAuth / CSRF Cheat Sheet。

必须做：

- 供应商 token 只存 hash，不明文存储。
- 凭证加密存储，密钥从环境变量来，支持版本轮换。
- 日志和审计不记录 RT / AT / SK / Cookie / token。
- OAuth `state` 一次性、短过期、绑定用户。
- 支持 PKCE 的厂商必须启用。
- 回调 URL 严格解析，禁止开放重定向。
- 删除账号、查看凭证、重置 token 要二次验证。
- 跨供应商访问一律返回 404 或无权限，不泄露账号是否存在。
- 导入接口限流、大小限制、字段长度限制。
- API token 支持 IP 白名单、scope、过期时间、吊销。
- 审计记录只写非敏感上下文：账号 ID、厂商、操作、IP、结果、时间。

## 12. 分阶段实施

### 阶段 1：基础模型与权限

交付：

- supplier profile
- supplier api token
- 账号池核心表
- migration
- Casbin 权限资源
- 管理端和供应商端路由骨架

验证：

- SQLite / MySQL / PostgreSQL 三库 fresh + upgrade + 重复启动。

### 阶段 2：MVP 上号

交付：

- API Key 单条或多行
- JSON 批量导入
- 文件上传
- 代理池或自定义代理
- 账号列表、状态、删除、启停
- 供应商 OpenAPI 基础接口

验证：

- 导入格式校验
- 重复 key 去重
- 跨供应商隔离
- 每账号代理保存与读取

### 阶段 3：Claude 上号

交付：

- OAuth 授权码
- 自动 OAT
- 手动 OAT
- RT / AT
- SK
- 套餐识别
- org UUID + account UUID 去重
- Claude 用量同步

验证：

- state 重放失败
- 过期 state 失败
- 套餐未知时不瞎猜
- 他人账号不能覆盖

### 阶段 4：Google / AGY / 其他厂商

交付：

- Antigravity OAuth
- Refresh Token
- 服务账号 JSON
- Account Bundle Base64
- AWS Bedrock
- Azure OpenAI / Azure Claude
- OpenAI / OpenRouter / Gemini AI Studio / Moonshot / xAI / Meta

验证：

- 每类 adapter 的固定测试向量
- 文件格式兼容
- 厂商字段校验

### 阶段 5：运行桥接

交付：

- `supplier_pool` channel 模式
- 按账号选择凭证
- 按账号覆盖代理
- 失败冷却
- 重试换号
- WebSocket 代理支持

验证：

- 普通 channel 回归
- pool channel 成功转发
- 失败账号自动冷却
- 代理确实按账号生效

### 阶段 6：运维与审计

交付：

- 健康检测任务
- token 刷新任务
- 套餐或用量同步
- 代理健康检查
- 审计日志
- 批次结果导出

验证：

- 多实例只跑一次
- 任务失败不影响主服务
- 审计无敏感信息

### 阶段 7：供应商结算，可选

这一步不是让供应商消耗 token，而是按已上号账号的有效用量、套餐、时长或平台规则生成结算依据，供管理员核对和付款。等账号池稳定后再做。

如果做，需要按项目 billing 规则处理：

- 折扣
- 供应商收益
- 按账号或批次统计
- 结算记录
- 不直接改现有 `PriceData` 预扣费逻辑，除非明确需要。

### 阶段 8：上线验证

- `go test ./...`
- `go build ./...`
- `bun check -b`
- `bun run lint`
- `bun run build`
- 三数据库完整验证
- fresh DB 与升级 DB 各跑两遍 migration
- 用真实 SQLite 启动跑通完整上号、选号、转发、计费日志链路

## 13. 建议的第一刀

先做最小闭环：

**供应商 token → API Key/JSON 上号 → 账号池列表 → 绑定 pool channel → 按账号独立代理转发。**

这个闭环打通后，再接 Claude OAuth、AGY、文件导入和结算。这样每一步都能验证，不会一次性做一个很大的不可测系统。

## 14. 参考站点能力来源

- `supper.ccgateways.com`
  - Claude OAuth、套餐识别、供应商上号 API、代理绑定、重复账号规则。
- `gm.harmonysteep.com`
  - AGY JSON 批量导入、每账号 `proxy_url`、批次管理。
- `web.agentdata.vip`
  - 供应商 API 令牌、文件导入、OAuth 流程、权限隔离、用量与诊断接口。
- `token.lk999.ai`
  - 多厂商供货表单、JSON 模板、开放 API、自定义代理、TPM/RPM、折扣。
- `shandian.fast`
  - 每个服务实例独立代理、连接健康和部署状态、Account Bundle Base64。
## 15. 开源参考与 MVP 落地

已确认这 5 个商业站本身没有公开源码，主要是自研或商业运营系统。为避免从零试错，按模块借鉴成熟开源实现：

- `Wei-Shaw/sub2api`
  - 借鉴点：OAuth PKCE、state 校验、token 刷新并发保护、账号冷却、粘性会话、多平台账号池。
  - 参考文档：DeepWiki `5.7 OAuth Workflows`，源码入口 `backend/internal/pkg/oauth/oauth.go`、`backend/internal/repository/claude_oauth_service.go`、`backend/internal/service/token_refresh_service.go`。
- `Wei-Shaw/claude-relay-service`
  - 借鉴点：Claude OAuth 添加账号、多账号轮换、HTTP/SOCKS5 代理、账号健康状态。
- `Gululu8023/muxrelay`
  - 借鉴点：每账号独立代理、额度/健康调度、四种选号策略、安全重试、管理员 API。
- `0xlin888/lxauto`
  - 借鉴点：量序自动上号插件的 `email + refresh_token` JSON 提交格式、缺口监测、批次查询。
- `Fsouth/ag-proxy-tools`
  - 借鉴点：Antigravity 多账号导入、邮箱去重、额度监控、429/503 冷却、账号封禁逻辑。

### 当前实现的第一刀（MVP）

已实现的范围是：

1. 供应商专用 token 鉴权，不能访问推理接口和普通用户 token 接口。
2. API Key 文本/JSON 批量导入。
3. 供应商只能查看和删除自己的账号。
4. 管理员审核账号，审核通过后绑定到指定 channel。
5. `supplier_pool` channel 在转发时按账号选号，并使用该账号的 key 和代理。
6. 429/503 失败进入冷却，401/403 标记为 invalid。
7. 普通 channel 行为不变。

当前未实现的范围：

- Claude OAuth、套餐识别、用量同步。
- 文件上传、ZIP、Account Bundle Base64。
- 供应商专用登录页。
- 结算、折扣、收益统计。

### 关键接口

供应商端：

- `GET /api/supplier/config`
- `GET /api/supplier/accounts`
- `GET /api/supplier/accounts/:id`
- `DELETE /api/supplier/accounts/:id`
- `POST /api/supplier/import/api-keys`
- `GET /api/supplier/tokens`
- `POST /api/supplier/tokens`
- `DELETE /api/supplier/tokens/:id`

管理端：

- `GET /api/admin/supplier/accounts`
- `POST /api/admin/supplier/accounts/:id/review`
- `POST /api/admin/supplier/accounts/:id/bind`
- `DELETE /api/admin/supplier/accounts/:id/bind`

### 统一 JSON 导入示例

```json
{
  "version": 1,
  "vendor": "openai",
  "default": {
    "group": "default",
    "proxy_url": "http://user:pass@203.0.113.10:8080",
    "models": ["gpt-5"]
  },
  "accounts": [
    {
      "name": "supplier-key-01",
      "api_key": "sk-..."
    }
  ]
}
```

纯文本导入按行读取，每行一个 key；可选第二列为代理 URL。

### 验收标准

1. 供应商 token 不能调用 `/v1/*`、`/api/token/*`、`/api/channel/*`。
2. 普通用户 token 不能调用 `/api/supplier/*`。
3. 重复导入同一个 key 不会产生重复账号。
4. 新账号进入 `pending`，管理员审核前不参与转发。
5. 管理员绑定后，上游看到的是供应商账号 key，不是 channel 占位 key。
6. 供应商账号配置了代理时，实际请求走该代理。
7. 429/503 后账号冷却，重试换其他账号；401/403 后账号失效。
8. 三数据库迁移和重复启动通过。
