# 智询 Phase 4 · 平台智能体授权

标准版 PostgreSQL 部署使用 `ZHIXUN_POLICY_ENABLED=true` 启用。平台空间取自 `zx_uaa_tenants` 的空 UAA 租户键。超管可在平台空间用常规智能体界面配置草稿，通过发布接口将草稿纳入目录。普通用户的问答授权取认证用户在当前空间的 UAA 角色授权与个人授权的并集。角色读取要求 `zx_user_roles.tenant_id` 精确匹配。UAA 角色变更随下一次登录同步，智询授权变更在下一次问答、恢复或追问生成时检查。

## PostgreSQL 数据

`000139_zx_agent_access` 接在 `000138_zx_uaa` 后面，提供 `up` 和 `down`。

| 表 | 键和用途 |
| --- | --- |
| `zx_role_agent_grants` | 以来源空间、智能体和角色键为主键，记录分配人与时间。每个智能体通过同表的空角色键记录发布状态。普通角色授权接口拒绝空键，查询角色权限排除它。取消发布立即撤下目录并停止执行资格。再次发布时沿用现有角色和个人授权。 |
| `zx_agent_access_requests` | UUID 主键。用户、消费空间、来源空间和智能体组成申请范围，部分唯一索引限制每组只有一个待审申请。保存原因、审批状态、审批人、时间和意见。 |
| `zx_user_agent_grants` | 以用户、消费空间、来源空间和智能体为主键。复合外键要求授权与批准申请的范围相同。批准状态和个人授权一次提交，撤权只删除个人授权行，保留已审历史。 |

申请和批准会在事务内锁定目标智能体，批准前复查发布状态。审批使用 `status = 'pending'` 条件更新，同一个申请只会产生一个终态。撤销个人授权后仍可按当前角色获得授权。取消发布后可拒绝既有待审申请。软删除的智能体退出目录，已知软删除 ID 的问答也会被拒绝。

## 接口

路径均以 `/api/v1/zhixun` 开头。身份取已认证网页用户。管理接口检查 `IsSystemAdmin` 并拒绝 API Key。

| 方法与路径 | 请求与结果 |
| --- | --- |
| `GET /platform-agents` | 当前空间中已发布的目录条目，包含名称、描述、头像、问答模式、来源空间、个人授权结果和最新申请状态。 |
| `POST /platform-agents/:id/access-requests` | 可选 `reason`，成功返回申请 `id`。已有授权或待审记录返回 409。 |
| `GET /me/agent-access-requests` | 当前用户与消费空间的申请及审批历史。支持 `limit` 和 `offset`。 |
| `GET /admin/platform-agents` | 管理目录，包含草稿与发布状态。 |
| `PUT /admin/platform-agents/:id/publication` | `published` 为必填布尔值。 |
| `GET /admin/platform-agents/:id/role-grants` | 已分配的 UAA 角色键。 |
| `PUT /admin/platform-agents/:id/role-grants` | `role_key` 与 `granted` 分别指定角色键和授予或撤销。 |
| `GET /admin/agent-access-requests` | 全平台审批队列，待审优先。支持 `limit` 和 `offset`。 |
| `PUT /admin/agent-access-requests/:id/review` | `status` 取 `approved` 或 `rejected`，可带 `note`。并发或重复审批的后续提交返回 409。 |
| `DELETE /admin/agent-access-requests/:id/grant` | 撤销对应申请产生的个人授权。 |

智能体页提供申请入口，审批页路径为 `/platform/system/agent-access`。发布和角色分配通过超管接口操作。对话选择器继续使用 `GET /shared-agents`，平台条目带来源空间和 `zx:` 前缀的 `share_id`，只公开会话选择需要的字段。

## 问答与资源边界

[设计 §8](design.md#8-上游合并策略) 列出所有上游挂钩与行号。跨租户执行复用共享智能体的只读执行上下文，使用来源空间的模型和智能体限定的知识库。平台智能体授权不能换取知识库详情、预览或导出权限。知识库直接获得的组织授权仍由原有规则判定。平台智能体也不通过共享选择器提供文档、MCP 和技能清单。

沙箱分配复查当前问答所用智能体和沙箱配置。在已通过握手的终端和桌面上继续沿用现有生命周期。后续新连接受仅问答限制，包含对旧沙箱绑定的检查。平台空间业务路由要求通过网页认证的系统管理员。

## 验证与交付边界

- Go 基线为 `d977b392a`。在两个智询环境变量均未设置时运行 `go test -json ./internal/...`，按包和测试名对比失败集合。基线记录 319 条测试失败及 7 条包级失败。测试失败含 `internal/models/parity` 的 258 条和其余 61 条。提交版本的 319 条测试失败及 7 条包级失败与基线逐项相同。
- PostgreSQL 测试使用 `WEKNORA_MIGRATION_TEST_POSTGRES_DSN` 指向本地临时实例。执行 `go test ./internal/zhixun ./internal/router ./internal/database ./internal/application/access ./internal/handler/session -run 'TestZhixun|TestResolveAgent|TestResolveKB' -count=1`。涉及的 5 个 Go 包通过聚焦测试。覆盖迁移回滚、同租户不同用户、换租户、空租户角色、发布与下架、并发审批、撤权、API Key 拒绝、直接 KB 授权及问答检索范围、沙箱访问。
- 前端执行 `npm test -- src/views/agent/zhixunPlatformAgentAccess.test.ts src/views/agent/AgentList.test.ts src/views/agent/AgentList.pageContext.test.ts` 和 `npm run build-with-types`。16 项测试通过，类型检查和构建通过。Vite 提示部分构建分块超过 500 kB。
- 集成测试使用 PostgreSQL 隔离 schema 和最少上游表。真实 UAA 登录、整库生产升级、浏览器交互、外部 MCP 副作用、生产模型检索结果及真实沙箱连接生命周期尚待环境验收。UAA 项目角色声明实现 `70ba9d21` 位于独立分支，实际环境需包含该实现才会同步角色。Lite 和平台智能体复制属于阶段范围之外。

## 改动文件

### 后端和迁移

- `internal/application/access/files.go`
- `internal/application/access/knowledgebase.go`
- `internal/application/access/zhixun_platform_agents.go`
- `internal/application/service/agent_share.go`
- `internal/application/service/message_suggestion.go`
- `internal/application/service/session_sandbox_pin.go`
- `internal/application/service/zhixun_platform_agents.go`
- `internal/application/service/zhixun_platform_execution.go`
- `internal/container/container.go`
- `internal/handler/auth.go`
- `internal/handler/message_suggestion.go`
- `internal/handler/organization.go`
- `internal/handler/session/qa.go`
- `internal/handler/session/sandbox_desktop_ws.go`
- `internal/handler/session/sandbox_terminal_ws.go`
- `internal/handler/session/zhixun_platform_agents.go`
- `internal/handler/shared_agent_access.go`
- `internal/handler/zhixun_platform_agents.go`
- `internal/router/router.go`
- `internal/router/zhixun_platform_agents.go`
- `internal/router/zhixun_platform_agents_test.go`
- `internal/zhixun/zhixun_agent_access_requests.go`
- `internal/zhixun/zhixun_platform_agents.go`
- `internal/zhixun/zhixun_platform_agents_test.go`
- `internal/zhixun/zhixun_platform_policy.go`
- `migrations/versioned/000139_zx_agent_access.down.sql`
- `migrations/versioned/000139_zx_agent_access.up.sql`

### 前端

- `frontend/src/api/zhixunPlatformAgents.ts`
- `frontend/src/router/index.ts`
- `frontend/src/views/agent/AgentList.vue`
- `frontend/src/views/agent/zhixunPlatformAgentAccess.test.ts`
- `frontend/src/views/agent/zhixunPlatformAgentAccess.vue`
- `frontend/src/views/agent/zhixunPlatformShare.ts`

### 文档

- `docs/zhixun/design.md`
- `docs/zhixun/phase4-impl.md`
