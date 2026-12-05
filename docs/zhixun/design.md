# 智询(WeKnora 定制)设计方案

状态:**待评审**,评审通过前不开发。基线:WeKnora 0.9.1(Unreleased)。
本文放在 `docs/zhixun/` 新目录,不与上游文件冲突。

## 1. 目标与硬约束

1. 不改变 WeKnora 现有代码结构;上游更新可直接合并。
2. 所有定制代码集中在带 `zhixun`/`zx_` 前缀的**新增文件**中;对上游原文件只允许"一行级挂钩"改动,并登记在 §8 的挂钩清单里。
3. 只改用户可见文案与资源,不改 Go 模块名、包名、API 路径、代码标识符。

## 2. 现状核实(代码事实)

| 事实 | 位置 |
|---|---|
| 已有 `auth.registration_mode`(self_serve / invite_only / invite_register)和 `DISABLE_REGISTRATION` | `internal/config/config.go:344-376`, `internal/handler/auth.go:91` |
| 已有 OIDC:`oidc_auth` 配置、PKCE、回调;按 **email** 查用户,没有则自动创建;**不读取任何角色** | `internal/application/service/user.go:547-628` |
| 已有超级管理员:`User.IsSystemAdmin`,守卫 `g.SystemAdmin()`,路由组 `/system/admin/*` | `internal/router/rbac.go:438`, `routes_auth_tenant.go:305` |
| 租户角色 owner/admin/contributor/viewer | `internal/types/tenant_member.go` |
| 配置类路由(模型、沙箱、MCP、网页搜索、向量库、存储)当前是租户 `g.Admin()` 级;**模型、MCP 已有 `is_builtin` 概念("所有空间可见",仅 SystemAdmin 可改)** | `internal/router/routes_infra.go`, `types/model.go:242`, `types/mcp.go:46` |
| 智能体 `CustomAgent` 主键 (ID, TenantID);跨租户共享走 **Organization(组织)** 机制 `AgentShare` | `types/custom_agent.go`, `service/agent_share.go` |
| 登录页已有 OIDC 按钮,由 `oidcEnabled` 控制 | `frontend/src/views/auth/Login.vue:228` |

UAA(`uaa/uaa-go`)事实:
- 标准 OIDC:discovery、`/oauth/authorize|token|userinfo|jwks.json|end_session`,强制 PKCE S256,scope 仅 `openid`。
- 已有声明:`sub,name,preferred_username,email,tenant_id,membership_id,employee_id,platform_admin`。**无角色声明;`email` 可能为空。**
- 租户成员角色固定 4 个(`tenant_admin/auditor/user_manager/member`),无"质量经理"。
- 已有 `management.project_roles` + `project_members.role_keys`(迁移 096),可建"质量经理"等角色,但未输出到令牌。
- `grant_types_supported` 含 `password`。

## 3. 总体架构

```
浏览器 ──(A) 点击 UAA 登录 ──────────► UAA /oauth/authorize ─┐
   │                                                          │ code
   └─(B) 账号密码 ► WeKnora /auth/login ─► UAA password grant ─┤
                                                              ▼
                         WeKnora zhixun/uaa 适配层:取 userinfo
                         ├ 身份:按 UAA sub 绑定本地用户(无则创建)
                         ├ 租户:UAA tenant_id → WeKnora 租户(无则创建)
                         ├ 租户角色:UAA 项目角色 weknora_tenant_admin → admin,其余 → viewer
                         ├ 超管:platform_admin → IsSystemAdmin
                         └ 业务角色:userinfo.roles → 同步到 zx_user_roles(每次登录刷新)
```

两种登录入口(A、B)汇入同一个适配层,UAA 用户使用随机不可登录的密码标记，已有本地兜底超管保留密码登录。

## 4. 逐需求设计

### R1 去除自主注册
- 配置:`registration_mode=invite_only` + 关闭 `DISABLE_REGISTRATION` 相关入口。
- 路由层:新增 `zhixun` 中间件,直接拒绝 `/auth/register`、`/auth/register-by-invite` 及租户邀请注册类入口(返回 403)。账号只在 UAA 创建。
- 前端:`registrationPolicy.ts` 已按配置隐藏入口,通过 `/auth/config` 返回值生效,验证即可,无需改动。

### R2 UAA 登录(两种方式并存)
- A:复用现有 OIDC。需要 UAA 注册一个 WeKnora OAuth 客户端(授权码 + PKCE)。因 UAA `email` 可能为空且 WeKnora 强制要求 email,**不改上游 OIDC 函数**,而由适配层按 `sub` 绑定(新表 `zx_external_identities(provider, subject, user_id)`)。
- B:`/auth/login` 增加一个挂钩:`zhixun.uaa.enabled=true` 时,把凭据转给 UAA password grant,成功后走适配层。
- 本地超管兜底:保留一个本地账号,仅 `IsSystemAdmin` 可用本地密码登录,其余用户的本地密码登录一律拒绝。

### R3 角色分配智能体 + 非角色智能体需申请
- 角色来源:UAA 项目角色。由**平台管理员在 UAA 管理端自行创建公共角色**(UAA 已具备此能力,见 §6),不需要开发;userinfo 增加 `roles` 声明(见 §6)。
- **每个角色拥有各自不同的智能体集合**:授权表以 `role_key` 为键,同一智能体可授权给多个角色,不同角色互不影响;用户持有多个角色时取并集。
- 智能体归属:超管在"平台租户"内维护平台智能体。
- 授权表 `zx_role_agent_grants(role_key, agent_id, source_tenant_id)`:超管维护。
- 申请表 `zx_agent_access_requests(user_id, agent_id, status, reason, reviewer, ...)`:用户对无权限的平台智能体发起申请,**超管审批**,通过后写入 `zx_user_agent_grants`。
- 判定:用户可用某平台智能体 = 持有授权角色 OR 有已通过的个人授权。
- **接入点待 Phase 0 验证**:优先复用现有 Organization + `AgentShare`(把 UAA 角色同步为组织成员,智能体共享给组织),这样现有的列表、运行时校验、KB 范围限制都不用动;若组织模型表达不了,再回退到在 `GetSharedAgentForTenant` 前加一个新增的判定函数。

### R4 配置项仅超管
- 新增 `zhixun` 路由守卫:把模型、沙箱配置、MCP 服务、网页搜索、向量库、存储后端、解析器检查、初始化、WeKnora Cloud 等路由的**写操作**从 `g.Admin()` 提升为 `g.SystemAdmin()`;读操作保持不变,以便租户使用。
- 做法:不逐个改 handler,在 `internal/router` 之外新增一个中间件,按"方法 + 路径前缀"白名单拦截,并在 `router.go` 加一行挂载。路径清单见 §9 表 T1,Phase 0 逐条核对。
- 知识库、租户内智能体、技能不属于配置项,不受影响。
- **租户级功能开关**(已确认):超管可按租户配置是否开启沙箱、网页搜索、MCP、向量库等能力。新增表 `zx_tenant_feature_policies(tenant_id, feature, enabled)`,仅超管可写;租户内成员和管理员只读。运行时在功能入口处(沙箱执行、工具加载等)检查开关,默认值由超管设定的全局默认决定。这些检查点需要在上游代码里加挂钩,Phase 0 逐项定位,尽量集中在一个 `zhixun.FeatureEnabled(ctx, feature)` 函数上,原文件只加调用。

### R5 租户管理员边界
- 租户管理员(WeKnora `admin`/`owner`)可:改造本租户智能体、创建技能、管理知识库,**仅本租户生效**(WeKnora 已按 tenant_id 隔离)。
- 不可:新增或修改模型、MCP、沙箱、存储等(R4)。智能体只能引用超管已配置的**内置**模型/MCP。
- 平台智能体:租户管理员选择"复制到本租户",复制出的智能体归本租户,可自由改造;平台原件只读。
- 技能含沙箱代码执行,安全边界依赖超管配置的沙箱;Phase 0 复核技能在租户间是否隔离。

### R6 品牌
- 名称"智询":`frontend/index.html` 标题与描述、i18n 语言包中可见的"WeKnora"文案、登录页、欢迎语。**不改** `localStorage` 键 `WeKnora_theme`(改了会重置主题偏好,且是上游标识符)。
- LOGO:纯图标 SVG。创意:对话气泡内嵌问号,问号下点处理成放大镜,对应"智"+"询"。主色碧青 `#41B5C2`,深色 `#1F7A85`,浅底 `#E6F6F8`(`AGENTS.md` 中 `ai/` 产品线色板)。出 2~3 版供选,选定后覆盖 `frontend/public` 与 `frontend/src/assets` 中的 logo 资源和 favicon。

## 5. 数据模型(全部新增表,不改上游表)

`zx_external_identities`、`zx_uaa_tenants`、`zx_user_roles`、`zx_role_agent_grants`、`zx_agent_access_requests`、`zx_user_agent_grants`、`zx_tenant_feature_policies`。
迁移文件放 `migrations/versioned/` 末尾新序号(当前最新 000137),文件名带 `zx_`,**仅 PostgreSQL**(不支持 Lite,见 §9)。上游新增迁移时序号可能冲突,**合并时需重排序号**,已记入 §8。

## 6. UAA 侧改动(`uaa/uaa-go`)

**UAA 已具备"自建角色"能力,无需开发**:`POST /v1/projects/{id}/roles`(增删改查角色),管理端 `uaa-admin/src/api/projects.ts` 已有对应调用;用户与角色的绑定用 `management.user_grants`(迁移 097:org、project、user、`role_keys`),`project_grants`(迁移 111)可把项目角色授予其他租户。

"公共角色"做法:平台管理员在**平台自己的组织**下建一个"智询"项目,在其中创建角色(质量经理等),再通过项目授权(project grants)开放给各租户,各租户的管理员给本租户用户分配角色。

需要开发的只有:
1. userinfo 增加 `roles` 声明:取自用户在"智询"项目下 `user_grants.role_keys`(state=active)。注意 `projects.project_role_assertion` 开关已存在但**令牌侧并未实现**,应让声明受此开关控制。
2. 注册 WeKnora 的 OAuth 客户端,允许 password 授权,回调地址指向 WeKnora。
3. `email` 为空时的处理(WeKnora 不依赖,按 `sub` 绑定)。
4. 待 Phase 1 核实:`user_grants` 与 `project_members` 的语义差异,以及公共项目角色能否被其他租户的 `user_grants` 引用(依赖 `project_grants`)。
5. `GET /v1/oidc/client-roles`:客户端用自己的 `client_id`/`client_secret` 走 Basic 认证,返回该客户端所属项目的 `management.project_roles`。`/v1/projects/{id}/roles` 只接受管理端会话,智询无法调用;此接口让租户管理员在分配智能体时看到尚未同步到 `zx_user_roles` 的角色。智询侧缓存 60 秒,接口不可用时回退到本地已同步角色。

## 7. 测试与验收

- 每条行为改动先写失败测试(TDD),Go 侧用现有 `*_test.go` 风格。
- 必测:注册入口全部 403;UAA 两种登录均得到相同用户;`platform_admin` 才是超管;非超管写配置 403 而读 200;租户 A 管理员改造智能体不影响租户 B;无角色用户访问平台智能体 403,申请通过后 200。
- 验收命令:`go test ./internal/...`(受影响包)、前端 `npm run build` 与相关测试。

## 8. 上游合并策略

- 新增文件使用 `zhixun` 或 `zx_` 前缀。以下挂钩清单记录 Phase 2 至 Phase 4 已落地的上游文件改动。

  | 文件 | 作用 |
  |---|---|
  | `internal/router/router.go:213` | 在 Auth 前挂载注册和成员新增拦截，覆盖匿名注册与邀请注册。 |
  | `internal/router/router.go:266` | 在 API-key 能力校验后挂载 R4 和 D3，按 HTTP 方法与 Gin 路由模板精确匹配。 |
  | `internal/application/service/user.go:584` | 在旧 OIDC 首次登录自动建号前检查策略，沿用回调现有的错误重定向。 |
  | `internal/application/service/user.go` 的 `NewUserService` | 双开关启用时包装上游服务。原 OIDC handler 保留 state 签名检查、nonce 和 PKCE cookie 校验，回调通过原服务接口进入适配层。 |
  | `internal/application/service/user.go` 的 `generateTokensForTenant` | 为 UAA 用户签发的 access 和 refresh JWT 加入唯一 ID，使同秒换签和撤销独立生效。 |
  | `internal/config/config.go` 的 `IsRBACEnforced` | UAA 模式强制执行成员和租户角色校验。 |
  | `internal/handler/auth.go` 的 `resolveRegistrationMode` | 智询策略通过 `/auth/config` 报告 `invite_only`，隐藏注册入口。 |
  | `internal/handler/auth.go` 的 `Login` | 允许 UAA 用户名作为登录标识。 |
  | `internal/router/routes_auth_tenant.go` 的 `RegisterAuthRoutes` | UAA 密码登录复用上游公开认证 IP 限流器，OIDC 配置路由公开按钮文案。 |
  | `internal/middleware/auth.go` 的 `resolveTenantRole` | 智询策略关闭孤儿租户 Owner 自愈。 |
  | `internal/middleware/logger.go` 的 `skipsBodyLogging` | UAA 登录路径仅记录访问元数据，省略请求和响应体。 |
  | `frontend/src/api/auth/index.ts` 和 `frontend/src/views/auth/Login.vue` | 接收并显示 `login_text`，启用 UAA 时允许用户名和邮箱。 |
  | `internal/container/container.go:274` | 注入 PostgreSQL 平台智能体授权服务。 |
  | `internal/router/router.go:180` | 向会话、问答和票据路由提供平台授权服务。 |
  | `internal/router/router.go:267` | 在认证后限制平台空间业务路由的主体。 |
  | `internal/router/router.go:334` | 注册平台目录、申请和超管接口。 |
  | `internal/application/service/agent_share.go:115` | 保存可选的平台智能体授权服务。 |
  | `internal/application/service/agent_share.go:206` | 拒绝向组织分享平台智能体。 |
  | `internal/application/service/agent_share.go:328` | 组织共享记录移除平台条目。 |
  | `internal/application/service/agent_share.go:337`, `internal/application/service/agent_share.go:406`, `internal/application/service/agent_share.go:463` | 普通共享列表、单组织及多组织列表移除平台条目。 |
  | `internal/application/service/agent_share.go:536` | 跨租户单件解析优先检查平台发布状态和用户授权。 |
  | `internal/handler/organization.go:1585` | `GET /shared-agents` 合并已授权的最少字段目录项。 |
  | `internal/handler/session/qa.go:296` | 显式选择不可用的平台智能体时中止问答。 |
  | `internal/handler/session/qa.go:687` | 限制平台空间的自有智能体调用。 |
  | `internal/handler/session/qa.go:791` | 为沙箱检查传递服务端解析的问答智能体。 |
  | `internal/application/access/knowledgebase.go:127` | `ResolveKB` 禁止通过平台智能体授权直接读取知识库。 |
  | `internal/application/access/files.go:247` | 限制通过问答引用打开平台知识库原文件。 |
  | `internal/handler/shared_agent_access.go:49` | 限制共享智能体的知识库、文档、技能及 MCP 选择器。 |
  | `internal/application/service/message_suggestion.go:79` | 自动生成和重新生成追问前复查平台授权。 |
  | `internal/handler/message_suggestion.go:141` | 将撤权后的追问生成拒绝返回为 403。 |
  | `internal/application/service/session_sandbox_pin.go:139` | 核对并发请求选定的最终沙箱配置。 |
  | `internal/application/service/session_sandbox_pin.go:297` | 开始新执行前复查沙箱所属平台智能体的授权。 |
  | `internal/application/service/session_sandbox_pin.go:320` | 读取已有沙箱分配时验证授权。 |
  | `internal/application/service/session_sandbox_pin.go:336` | 对旧会话保存的沙箱绑定执行同样的检查。 |
  | `internal/handler/session/sandbox_terminal_ws.go:188` | 限制平台沙箱的新终端连接。 |
  | `internal/handler/session/sandbox_desktop_ws.go:196` | 限制平台沙箱的新桌面连接。 |
  | `internal/handler/auth.go:873` | 标准版启用时向前端提供平台智能体功能标志。 |
  | `frontend/src/views/agent/AgentList.vue:14` | 挂载申请入口和超管审批链接。 |
  | `frontend/src/views/agent/AgentList.vue:202`, `frontend/src/views/agent/AgentList.vue:203` | 隐藏平台条目的空间级停用操作。 |
  | `frontend/src/views/agent/AgentList.vue:689` | 隐藏平台智能体私有配置面板。 |
  | `frontend/src/views/agent/AgentList.vue:740` | 引入智询申请组件。 |
  | `frontend/src/views/agent/AgentList.vue:741` | 引入平台目录条目标识判断。 |
  | `frontend/src/router/index.ts:200` | 注册超管审批页。 |
  | `frontend/index.html` 的 `<title>`、`description`、`<link rel="icon">` | 阶段 5:浏览器标题改为“智询”,描述改为智询文案,增加 SVG 标签页图标。`favicon.ico` 未重新生成,仍是旧图标。 |
  | `frontend/src/components/menu.vue` 的 logo `<img>` 与暗色模式 `.logo.zhixun-logo` 规则 | 阶段 5:侧边栏换用 `zhixun-logo.svg`,暗色模式下取消原有的反色滤镜,保持碧青。 |
  | `frontend/src/views/auth/Login.vue` 的 logo `<img>`、logo 链接、右上角两个外链 | 阶段 5:换用智询 logo,logo 链接改为站内 `/`,隐藏上游官网和 GitHub 外链(`v-if="false"`)。 |
  | `frontend/src/components/UserMenu.vue` 的 GitHub 菜单项 | 阶段 5:隐藏上游 GitHub 入口(`v-if="false"`)。 |
  | `frontend/src/i18n/locales/zh-CN/{auth,common,chat}.ts` 的品牌文案 | 阶段 5:仅 zh-CN 的 WeKnora 品牌用语改为“智询”。WeKnora Cloud 等产品名、其他语言、`SystemInfo.vue` 的上游问题链接未改。 |

- 标准版部署设置 `ZHIXUN_POLICY_ENABLED=true` 启用 Phase 2，默认关闭。前端继续读取 `/auth/config`，策略启用时返回 `registration_mode=invite_only`。R4 要求用户具有 `IsSystemAdmin`，其中已通过租户访问校验的超管在当前受保护请求内具备操作所需的 Admin 权限。D3 对登录用户强制执行 Admin 门槛，API key 继续按上游声明的渠道能力校验。
- 数据源按 T1 提升凭据验证、连接验证和资源上级查询，租户 Admin 可继续维护数据源、凭据与同步。成员改角色、移除、退出空间、拒绝和撤销邀请仍走原路由守卫。单独启用 Phase 2 时，超管保留兜底建号入口。UAA 模式只允许适配层建号，已有本地超管仍可使用本地密码。
- UAA 模式需要同时设置 `ZHIXUN_POLICY_ENABLED=true` 和 `ZHIXUN_UAA_ENABLED=true`。必填项为 `ZHIXUN_UAA_ISSUER`、`ZHIXUN_UAA_CLIENT_ID`、`ZHIXUN_UAA_CLIENT_SECRET`、`ZHIXUN_UAA_REDIRECT_URI`。回调地址与 UAA 注册值和浏览器访问的 WeKnora 回调地址一致。部署使用 HTTPS，UAA 发现文档的端点与 issuer 同源。超管通过现有 `WEKNORA_TENANT_ENABLE_CROSS_TENANT_ACCESS=true` 开启跨租户切换。
- 可选项为 `ZHIXUN_UAA_CLIENT_AUTH_METHOD`（默认 `client_secret_basic`，也支持 `client_secret_post`）、`ZHIXUN_UAA_PROJECT_NAME`、`ZHIXUN_UAA_LOGIN_TEXT`（默认“统一认证登录”）、`ZHIXUN_UAA_TENANT_ADMIN_ROLE`（默认 `weknora_tenant_admin`）和 `ZHIXUN_UAA_PLATFORM_TENANT_NAME`（默认“智询平台”）。项目角色由客户端所属 UAA 项目决定。
- UAA 两种登录都通过 userinfo 按 `sub` 绑定。平台超管同步两个管理标志，并以 Admin 身份进入当前租户。其他用户按项目角色映射为 Admin 或 Viewer。纯平台超管使用平台租户，失去 UAA 租户的普通用户进入无租户会话，旧成员关系停用。用户、租户、角色和 WeKnora 会话写入同一事务。生产 UAA 当前将 MFA 拒绝和错误密码都返回为 `invalid_grant`，两者共用凭据错误。适配层收到明确的 `mfa_required` 才显示统一认证提示。
- PostgreSQL 迁移为 `000138_zx_uaa`，回滚删除适配层的绑定、映射与角色记录。合并上游后复核挂钩、路由覆盖测试与迁移序号。

- Phase 4 使用 `000139_zx_agent_access`，平台目录、授权接口和验证范围见 [Phase 4 实现](phase4-impl.md)。

## 9. 风险与开放问题

1. **租户级配置与"仅超管配置"的冲突**:模型和 MCP 有内置机制,可由超管一处配置、全租户可见;但网页搜索、向量库、存储后端、沙箱是否也有平台级共享,尚未核实。若没有,超管只能逐租户配置。Phase 0 先出清单(表 T1),再定是否需要新增"平台级默认配置"。
2. **password grant 的取舍**:OAuth 2.1 已弃用它,并且绕过 UAA 的 MFA 和登录策略页。如果 UAA 租户启用了 MFA,方式 B 登不进去。建议:启用 MFA 的用户只能走方式 A。需你确认。
3. **租户角色映射**:UAA `tenant_admin` → WeKnora `admin`,其余映射到 `contributor` 还是 `viewer`?按"只能使用"的要求,建议 `viewer`。
4. **Lite 模式不支持**:Lite 是单空间、免注册、零依赖的单机版,没有共享空间与多租户(`docs/LITE.md`),与"多租户 + 角色 + 申请审批"不兼容。结论:只做标准版,迁移只写 PostgreSQL 一套。
5. 技能的租户隔离、技能沙箱执行的风险,Phase 0 核验。

## 10. 交付阶段与分工

| 阶段 | 内容 | 执行 |
|---|---|---|
| 0 | 基线提交;核验 §9 风险 1/5,产出表 T1 | Claude |
| 1 | UAA 侧:userinfo roles、客户端、角色数据 | Codex |
| 2 | R1 + R4(中间件与守卫)+ 测试 | Codex |
| 3 | R2 适配层与登录挂钩 + 测试 | Codex |
| 4 | R3 授权表、申请审批、接入点 + 测试 | Codex |
| 5 | R6 品牌与 LOGO | Claude 出图,Codex 替换 |
| 6 | 全量验证与合并清单复核 | Claude 审查 |

Codex 可用(`gpt-6.x` 系列,已通过 `orchestrator_capabilities` 确认)。每阶段由我先写任务简报,派发后由我审查结果。

## 11. Phase 0 结论与设计调整(已核验,详见 `phase0-findings.md`)

Claude 复核了下列关键结论的代码证据(`user.go:1910-1941`、`routes_auth_tenant.go:88`、`tenant.go:1342-1363`、`routes_agent.go:291-297`、`embed_channel.go:801-814`)。

1. **超管逐租户配置可行。** 超管凭 `X-Tenant-ID` 切入任意租户需要 `CanAccessAllTenants=true`,它与 `IsSystemAdmin` 是**两个独立标志**。UAA `platform_admin` 登录时两个标志都要置位。
2. **平台级共享只有模型与 MCP 的 `is_builtin`**,且没有通用的 HTTP 创建入口(内置模型由部署 YAML 加载;内置 MCP 服务层禁止修改)。网页搜索、向量库、存储后端、沙箱、WeKnora Cloud 全部按租户隔离。结论:这些配置由超管切入各租户后配置(与你"超管可以配置当前租户是否开启沙箱"的决定一致),不新增"平台级默认配置"机制。
3. **共享智能体运行在来源租户的资源上**(来源租户的模型、MCP、知识库、沙箱配置)。所以平台智能体放在平台租户里,超管只需在平台租户配置一次;消费租户无需任何配置即可使用。
4. **R4 路由做法确定**:用一个新增中间件按"方法+路径"拦截,覆盖 `phase0-findings.md` 表 T1 中标"是"的路由。数据源、IM、嵌入渠道、MCP endpoint、MCP 工具审批、沙箱技能安装保留租户管理员权限(属租户业务,且是 R5 "技能创建"所需)。**特例**:`PUT /tenants/kv/:key` 的 `web-search-config / parser-engine-config / storage-engine-config` 三个 key 也必须拦截,否则租户管理员可绕过;`POST /system/docreader/reconnect` 改的是进程级共享客户端,优先提升。
5. **R1 必须覆盖 OIDC 旁路**:上游 `LoginWithOIDC` 首次登录会调用 `Register` 自动建号,**不检查 `registration_mode`**。因此仅关闭注册接口不够,账号创建必须收敛到 `zhixun` 适配层这一个入口。T1 之外还要拦截的入口见 findings Q6。
6. **功能开关语义**:`FeatureEnabled` 必须按**调用者租户**(`CallerFromContext`)评估,而不是执行租户,否则共享智能体会按来源租户判断。挂钩点:沙箱 `session_sandbox_pin.go:283`、网页搜索 `agent_service.go:1479` 与 `chat_pipeline/search.go:703`、MCP `agent_service.go:535`、向量库 `retriever/factory.go:147,175`。**没有单点能覆盖全部路径**,每类能力 2~3 处挂钩,已计入合并挂钩清单。
7. **已发现的上游问题**:`GET /embed-channels/:id` 对 Viewer 返回发布 token(列表不返回)。属于凭据泄露,建议把该路由守卫提升为 Admin(一行改动)。

### 待你决策(影响后续阶段)

- **D1 成员管理权威**:UAA 是身份与租户成员的唯一权威后,WeKnora 内的"添加成员/邀请成员/邀请链接"是否关闭?建议关闭,租户成员与角色每次登录从 UAA 同步,避免两处不一致。
- **D2 复制平台智能体的局限**:租户复制出的智能体归本租户,会改用**本租户**的模型、MCP、沙箱,而平台智能体引用的**平台租户知识库在复制后不可用**。建议:复制时清空知识库引用,租户管理员自行挂接本租户知识库;模型和 MCP 依赖超管配置的内置项。
- **D3 embed 详情接口**:是否按第 7 点修复(新增一处挂钩)。
