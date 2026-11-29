# 智询 Phase 0 调研发现

核验基线为 `zhixun` 分支 `56ceae66e`。本文仅记录本地代码现状。代码路径均相对于 `ai/WeKnora/`，行号对应该基线。

## Q1 平台级共享能力清单

| 资源 | 租户隔离 | 平台级/内置共享机制 | 租户管理员当前 CRUD | 超管能否一处配置、全租户使用 | 证据与结论 |
|---|---|---|---|---|---|
| 模型 | 普通模型按 tenant_id 过滤 | 有 `is_builtin`，列表和 ID 查询均对任意 tenant 暴露内置模型 | 可创建、改、删本租户模型；改内置模型受服务层限制 | **部分可以**。超管可改内置模型的名称/凭据，但没有通用 HTTP 创建/删除内置模型的超管路由；内置定义可由部署 YAML 加载 | `internal/application/repository/model.go:28-48`；`internal/types/model.go:242`；`internal/application/service/model.go:353-361,395-456`；配置加载 `internal/container/container.go:1146-1150` |
| MCP 服务 | 普通服务按 tenant_id；内置行跨租户查询 | 有 `is_builtin`，仓储查询明确允许 `tenant_id = ? OR is_builtin = true` | 可创建、修改、删除本租户服务；内置服务在服务层禁止更新、删除、凭据变更 | **否（当前应用 API）**。内置服务可跨租户使用，但服务层禁止更新，需确认部署/种子配置方式；没有统一平台 CRUD 页面或 API | `internal/types/mcp.go:46`；`internal/application/repository/mcp_service.go:27-67`；`internal/application/service/mcp_service.go:121-139,350-358,517-532,581` |
| 网页搜索 provider | 是，所有 CRUD 仓储方法均以 tenant_id 限定 | 未发现 `is_builtin` 或跨租户查询机制 | Admin 可增改删、保存凭据、探测 provider | **否**。当前只可逐租户配置 | `internal/application/repository/web_search_provider.go:34-95`；`internal/router/routes_infra.go:246-263` |
| 向量库（vector store） | 是，读写按 tenant_id；环境型虚拟 store 由进程环境生成 | 无 DB `is_builtin`。另有每租户均可见的 `env` 虚拟 store，源于 `RETRIEVE_DRIVER` 等部署环境 | Admin 可 CRUD 自建 store 和探测；环境 store 为虚拟只读项 | **仅环境默认可共享**，不是超管在应用内配置的平台资源；数据库 store 逐租户配置 | `internal/application/repository/vectorstore.go:29-74`；`internal/handler/vectorstore.go:140-170,199,252`；`internal/types/vectorstore.go:790-827` |
| 存储后端 | DB 后端按 tenant_id | 无平台内置行；存在从进程环境映射出的 `env` 只读后端 | Admin 可 CRUD 自建后端、设默认、测试；`env` 来源只读 | **仅部署环境配置可跨租户生效**。具体解析会为 tenant 构造环境后端视图，应用内无超管单点 CRUD | `internal/application/repository/storagebackend.go:22-46`；`internal/types/storagebackend.go:326-356`；`internal/application/service/storagebackend.go:293-356`；路由 `internal/router/routes_infra.go:291-302` |
| 沙箱配置 | 是，配置仓储按 tenant_id；工作区级执行策略也按 tenant_id | 未发现平台共享 `is_builtin`。代码中的 GlobalConfig 只提供运行时默认调参，不是共享 provider 凭据配置 | Admin 可创建、更新、删除配置并管理安装技能 | **否**。GlobalConfig 不等价于全租户共享沙箱实例，超管只能逐租户维护配置 | `internal/application/repository/tenant_sandbox_config.go:60-94,113-130`；`internal/sandbox/tenant_resolver.go:77-78,115-116`；`internal/router/routes_infra.go:54-88` |
| 解析器引擎 / DocReader | DocReader 连接地址来自进程环境，租户解析器 override 存在 tenant 配置 | 未见数据库 `is_builtin`；底层共享的是进程级 DocumentReader 客户端 | Admin 可改租户解析器配置、触发检查；`/system/docreader/reconnect` 会重连共享 client | **只有部署级 DocReader 可共享**，无超管应用配置入口。`reconnect` 的实际作用全进程共享，当前却只要求当前租户 Admin | `internal/handler/system.go:409-449,460-510`；`internal/router/routes_auth_tenant.go:260-286`；`internal/types/tenant.go:105-112` |
| WeKnora Cloud | 凭据写入当前租户 Credentials | 无平台级共享标记 | Admin 可保存凭据；调用会先访问 Cloud health endpoint | **否**。每租户一套凭据 | `internal/application/service/weknoracloud.go:38-51,95-119,123-139`；`internal/router/routes_infra.go:357-363` |
| 数据源（datasource） | 由所属知识库租户隔离，查询和归属检查依赖 KB | 未见平台内置机制 | Admin 可创建、修改、删除、验证和同步 | **否**。需逐租户/KB 配置 | `internal/handler/datasource.go:91-113,137-169,205-247`；`internal/application/service/datasource_service.go:133-149,190`；`internal/router/routes_infra.go:318-349` |
| IM 渠道 | 按 tenant_id 和 agent_id 隔离 | 未见平台共享机制 | Admin 可创建、修改、删除、启停和发起微信扫码绑定 | **否** | `internal/im/service.go:3186-3231,3257-3366`；`internal/router/routes_agent.go:316-339` |
| 嵌入渠道 | 按 tenant_id、agent_id 隔离 | 未见平台共享机制 | Admin 可创建、修改、删除、轮换发布 token | **否** | `internal/application/repository/embed_channel.go:53-76`；`internal/router/routes_agent.go:280-298` |

**小结。** 数据库内明确“超管配置、所有租户可见”的只有模型与 MCP 的 `is_builtin` 查询语义。内置模型可由应用服务授权超管修改，但本次在路由扫描中没有找到对应的普通模型 CRUD 写路由改用 `SystemAdmin()`。内置 MCP 的运行时共享存在，但写入和修改约束与模型不同。Vector store 和 storage backend 的环境虚拟项、DocReader 的进程级连接属于部署级共享，不能据此判定有应用层平台配置能力。

## Q2 路由清单（T1）

建议列中的“超管”表示配置所有权应收敛到平台；此表不把知识库、租户内智能体、普通技能、个人 OAuth 等业务动作误列为平台系统配置。系统角色守卫实现见 `internal/router/rbac.go:438-440`，其最终检查 `IsSystemAdmin` 见 `internal/middleware/rbac.go:148-179`。`apiKeyGroup`/`apiKeyRoute` 会为每条路由注册显式 API-key policy，改 guard 时须保留其包装和原 capability 语义，见 `internal/router/rbac.go:357-405`。

| 方法 | 路径（均为 `/api/v1` 下） | 当前守卫 | 位置 | 建议提升 / 说明 |
|---|---|---|---|---|
| POST | `/models` | Admin | `internal/router/routes_infra.go:30` | 是，SystemAdmin |
| POST | `/models/:id/debug` | Admin | `routes_infra.go:34` | 是；真实上游调用可能计费 |
| POST | `/models/:id/copy` | Admin | `routes_infra.go:36` | 是；复制带凭据配置 |
| PUT | `/models/:id` | AdminOrSystemAdmin | `routes_infra.go:40` | 是；仅内置模型需要平台权限，当前 guard 已允许 admin，但 service 仅对 builtin 做 SystemAdmin 检查 |
| PATCH | `/models/:id` | AdminOrSystemAdmin | `routes_infra.go:42` | 是；同上 |
| DELETE | `/models/:id` | Admin | `routes_infra.go:44` | 是，SystemAdmin |
| PUT | `/models/:id/credentials` | AdminOrSystemAdmin | `routes_infra.go:46` | 是，SystemAdmin |
| DELETE | `/models/:id/credentials/:field` | AdminOrSystemAdmin | `routes_infra.go:47` | 是，SystemAdmin |
| PUT | `/sandbox-configs/workspace-policy` | Admin | `routes_infra.go:63` | 是，SystemAdmin |
| POST | `/sandbox-configs/templates/query` | Admin | `routes_infra.go:64` | 是；检查/读取模板，当前可能触及运行时外部资源 |
| POST | `/sandbox-configs` | Admin | `routes_infra.go:65` | 是，SystemAdmin |
| PUT | `/sandbox-configs/:id` | Admin | `routes_infra.go:67` | 是，SystemAdmin |
| DELETE | `/sandbox-configs/:id` | Admin | `routes_infra.go:68` | 是，SystemAdmin |
| POST | `/sandbox-configs/:id/user-sandboxes/:digest/release` | Admin | `routes_infra.go:71` | 是；释放远程 sandbox 资源 |
| POST | `/sandbox-configs/:id/skills` | Admin | `routes_infra.go:76` | 仅当此路由管理平台配置镜像时提升；它当前是配置内安装代码的操作，需与 tenant skill 政策核对 |
| POST | `/sandbox-configs/:id/skills/:skillId/reinstall` | Admin | `routes_infra.go:80` | 同上；会运行安装流程 |
| POST | `/sandbox-configs/:id/skills/:skillId/guidance` | Admin | `routes_infra.go:82` | 同上；会干预安装运行 |
| POST | `/sandbox-configs/:id/skills/:skillId/stop` | Admin | `routes_infra.go:83` | 同上；停止安装运行 |
| PATCH | `/sandbox-configs/:id/skills/:skillId` | Admin | `routes_infra.go:84` | 同上；修改技能状态 |
| DELETE | `/sandbox-configs/:id/skills/:skillId` | Admin | `routes_infra.go:85` | 同上；删除技能 |
| POST | `/initialization/ollama/models/check` | Admin | `routes_infra.go:121` | 是；执行模型服务检查 |
| POST | `/initialization/ollama/models/download` | Admin | `routes_infra.go:122` | 是；下载模型、产生网络/存储成本 |
| POST | `/initialization/remote/check` | Admin | `routes_infra.go:127` | 是；上游探测 |
| POST | `/initialization/embedding/test` | Admin | `routes_infra.go:128` | 是；上游探测/计费可能性 |
| POST | `/initialization/rerank/check` | Admin | `routes_infra.go:129` | 是；上游探测/计费可能性 |
| POST | `/initialization/asr/check` | Admin | `routes_infra.go:130` | 是；上游探测/计费可能性 |
| POST | `/initialization/multimodal/test` | Admin | `routes_infra.go:131` | 是；上游探测/计费可能性 |
| POST | `/initialization/extract/text-relation` | Admin | `routes_infra.go:133` | 是；模型调用可能计费 |
| POST | `/initialization/extract/fabri-tag` | Admin | `routes_infra.go:134` | 是；模型调用可能计费 |
| POST | `/initialization/extract/fabri-text` | Admin | `routes_infra.go:135` | 是；模型调用可能计费 |
| POST | `/mcp-services` | Admin | `routes_infra.go:162` | 是，SystemAdmin |
| PUT | `/mcp-services/:id` | Admin | `routes_infra.go:168` | 是，SystemAdmin；注意内置 MCP 当前在 service 禁止更新 |
| DELETE | `/mcp-services/:id` | Admin | `routes_infra.go:170` | 是，SystemAdmin；内置 MCP service 层禁止删除 |
| POST | `/mcp-services/:id/test` | Admin | `routes_infra.go:172` | 是；连接外部 MCP server |
| POST | `/mcp-services/:id/metadata/refresh` | Viewer | `routes_infra.go:179` | 是；实际连接上游并持久化目录，OAuth snapshot 仅写调用者，静态 auth 另有 handler Admin 判定，见 `handler/mcp_metadata.go:79-127` |
| POST | `/mcp-services/:id/usage-instructions/generate` | Admin | `routes_infra.go:180` | 是；生成调用可能触发模型成本 |
| PUT | `/mcp-services/:id/credentials` | Admin | `routes_infra.go:185` | 是，SystemAdmin |
| DELETE | `/mcp-services/:id/credentials/:field` | Admin | `routes_infra.go:186` | 是，SystemAdmin |
| PUT | `/mcp-services/:id/tool-approvals/:tool_name` | Admin | `routes_infra.go:189` | 需区分。若它是每租户对共享 MCP 的安全执行策略，建议保留租户 Admin；若要求平台强制策略则需单独的平台策略覆盖 |
| POST | `/web-search-providers/test` | Admin | `routes_infra.go:251` | 是；用 body 凭据探测外部 provider |
| POST | `/web-search-providers` | Admin | `routes_infra.go:253` | 是，SystemAdmin |
| PUT | `/web-search-providers/:id` | Admin | `routes_infra.go:256` | 是，SystemAdmin |
| PATCH | `/web-search-providers/:id` | Admin | `routes_infra.go:257` | 是，SystemAdmin |
| DELETE | `/web-search-providers/:id` | Admin | `routes_infra.go:258` | 是，SystemAdmin |
| PUT | `/web-search-providers/:id/credentials` | Admin | `routes_infra.go:260` | 是，SystemAdmin |
| DELETE | `/web-search-providers/:id/credentials/:field` | Admin | `routes_infra.go:261` | 是，SystemAdmin |
| POST | `/web-search-providers/:id/test` | Admin | `routes_infra.go:263` | 是；用已保存凭据探测 provider |
| POST | `/vector-stores/test` | Admin | `routes_infra.go:278` | 是；raw 参数外连探测 |
| POST | `/vector-stores` | Admin | `routes_infra.go:280` | 是，SystemAdmin |
| PUT | `/vector-stores/:id` | Admin | `routes_infra.go:283` | 是，SystemAdmin |
| DELETE | `/vector-stores/:id` | Admin | `routes_infra.go:284` | 是，SystemAdmin |
| POST | `/vector-stores/:id/test` | Admin | `routes_infra.go:286` | 是；已保存或环境 store 探测 |
| POST | `/storage-backends/test` | Admin | `routes_infra.go:295` | 是；raw 参数外连探测 |
| POST | `/storage-backends` | Admin | `routes_infra.go:296` | 是，SystemAdmin |
| PUT | `/storage-backends/:id` | Admin | `routes_infra.go:299` | 是，SystemAdmin |
| DELETE | `/storage-backends/:id` | Admin | `routes_infra.go:300` | 是，SystemAdmin |
| POST | `/storage-backends/:id/test` | Admin | `routes_infra.go:301` | 是；连接外部存储 |
| PUT | `/storage-backends/:id/default` | Admin | `routes_infra.go:302` | 是，SystemAdmin |
| POST | `/datasource/validate-credentials` | Admin | `routes_infra.go:325` | 是；外部连接检查 |
| POST | `/datasource` | Admin | `routes_infra.go:328` | 是否提升取决于目标。它是 tenant/KB 数据源业务资源，不是平台 provider 配置，建议留租户 Admin |
| PUT | `/datasource/:id` | Admin | `routes_infra.go:331` | 建议留租户 Admin |
| PATCH | `/datasource/:id/sync-settings` | Admin | `routes_infra.go:332` | 建议留租户 Admin |
| DELETE | `/datasource/:id` | Admin | `routes_infra.go:333` | 建议留租户 Admin |
| PUT | `/datasource/:id/credentials` | Admin | `routes_infra.go:338` | 建议留租户 Admin；凭据属于其 tenant datasource |
| DELETE | `/datasource/:id/credentials/:field` | Admin | `routes_infra.go:339` | 建议留租户 Admin |
| POST | `/datasource/:id/validate` | Admin | `routes_infra.go:342` | 是；会连接外部数据源，但可保留租户 Admin（对其已配置资源的验证） |
| POST | `/datasource/:id/resource-ancestors` | Admin | `routes_infra.go:344` | 是；外部 provider 查询，可保留租户 Admin |
| POST | `/datasource/:id/sync` | Admin | `routes_infra.go:347` | 否；业务数据同步由租户 Admin 管理 |
| POST | `/datasource/:id/pause` | Admin | `routes_infra.go:348` | 否；租户同步任务控制 |
| POST | `/datasource/:id/resume` | Admin | `routes_infra.go:349` | 否；租户同步任务控制 |
| POST | `/weknoracloud/credentials` | Admin | `routes_infra.go:362` | 是，SystemAdmin；当前凭据仍按 tenant 持久化 |
| POST | `/system/parser-engines/check` | Admin | `routes_auth_tenant.go:281` | 是；会探测 parser/DocReader，结果可关联租户凭据 |
| POST | `/system/docreader/reconnect` | Admin | `routes_auth_tenant.go:282` | 是，优先级高；handler 重连进程级共享 DocumentReader |
| POST | `/system/storage-engine-check` | Admin | `routes_auth_tenant.go:284` | 是；系统存储检查 |
| POST | `/system/sandbox-check` | Admin | `routes_auth_tenant.go:285` | 是；sandbox 外部检查 |
| PUT | `/tenants/kv/:key` | Admin | `routes_auth_tenant.go:88` | 当前可写 web-search/parser/storage 等集成配置；若 R4 目标覆盖旧 tenant KV 配置，该路由也必须拦截或按 key 有选择提升。其他 tenant KV 可留租户 Admin |
| POST | `/tenants/:id/api-principal-test-token` | Owner | `routes_auth_tenant.go:110` | 否；租户自身身份集成操作 |
| POST | `/agents/:id/im-channels` | Admin | `routes_agent.go:320` | 否；租户 IM 渠道业务配置 |
| PUT | `/im-channels/:id` | Admin | `routes_agent.go:328` | 否 |
| DELETE | `/im-channels/:id` | Admin | `routes_agent.go:329` | 否 |
| POST | `/im-channels/:id/toggle` | Admin | `routes_agent.go:330` | 否 |
| POST | `/wechat/qrcode` | Admin | `routes_agent.go:337` | 否；交互式个人账号绑定，不是共享 provider 配置 |
| POST | `/wechat/qrcode/status` | Admin | `routes_agent.go:338` | 否 |
| POST | `/agents/:id/embed-channels` | Admin | `routes_agent.go:286` | 否；租户的 agent 发布渠道 |
| PUT | `/embed-channels/:channel_id` | Admin | `routes_agent.go:293` | 否 |
| DELETE | `/embed-channels/:channel_id` | Admin | `routes_agent.go:294` | 否 |
| POST | `/embed-channels/:channel_id/rotate-token` | Admin | `routes_agent.go:295` | 否；租户渠道 token 生命周期 |
| POST | `/mcp-endpoints` | Admin | `routes_mcp_endpoint.go:24` | 否；租户主动发布的 MCP endpoint |
| PUT | `/mcp-endpoints/:endpoint_id` | Admin | `routes_mcp_endpoint.go:26` | 否 |
| DELETE | `/mcp-endpoints/:endpoint_id` | Admin | `routes_mcp_endpoint.go:27` | 否 |
| POST | `/mcp-endpoints/:endpoint_id/rotate-token` | Admin | `routes_mcp_endpoint.go:28` | 否 |

补充边界：`/initialization/initialize/:kbId`、`/initialization/config/:kbId` 是单 KB 的解析/存储/模型设置变更，受 `OwnedKBOrAdminFromKbIDParam` 和 `KBAccessWrite` 约束，不属于“平台一次配置全租户”，保留 KB 权限较恰当，见 `routes_infra.go:108-114`。`/system/admin/*` 已在 system admin route group 下，见 `routes_auth_tenant.go:305-348`。另有 `POST /image-pipelines/validate` 虽位于 routes_knowledge.go，但它是只读校验且 Viewer 可用，应排除在 T1 写路由之外，见 `routes_knowledge.go:303-308`。

**需要一并检查的读接口。** `GET /embed-channels/:channel_id` 当前 Viewer 可调用，handler 明确返回 `publish_token`；同 tenant 的普通成员可读取可直接使用的发布凭据。对照 `GET /embed-channels` 列表明确不含 token，构成单条详情暴露不一致。证据：`internal/router/routes_agent.go:291-297`、`internal/handler/embed_channel.go:801-814`、`embed_channel.go:185-200`。应提升该单条读取守卫至 Admin 或改成不返回 token。其它凭据 DTO 有脱敏/省略测试：`internal/handler/dto/{model,mcp,datasource,web_search_provider}_test.go`；Tenant viewer redaction 测试见 `internal/handler/tenant_secret_disclosure_test.go:89-175`；sandbox response masking 测试见 `internal/handler/sandbox_config_test.go:27`。IM 列表路径调用 summary，`ListAllIMChannels` 注释和实现说明不返回 credentials，见 `internal/handler/im.go:170-186`。MCP endpoint 的 list 注释为无 token，create/rotate 才一次性返回 token，见 `internal/handler/mcp_endpoint.go:66-74,118,222-266`。对非秘密连接细节（例如 provider URL、proxy）是否属于凭据应按产品定义复核，现有 DTO 将部分连接参数视为非秘密。

## Q3 租户功能开关挂钩点

方案中的 `FeatureEnabled(ctx, feature)` 可在 agent/tool 运行时入口用一次判定完成“整个能力关闭”这一层控制。实际要考虑会并行启动的执行路径，只有一个入口并不能自动覆盖聊天 pipeline、异步工作任务、已有 session 恢复和显式执行 API。

- **沙箱技能/代码执行**：主要 choke point 是 `internal/application/service/session_sandbox_pin.go:283` 的 `resolveSandboxForExecution`，它统一解析/pin 远端 sandbox；在 `session_sandbox_pin.go:361-366` 之前若判定 disabled，可使 agent tool 不拿到 sandbox manager。agent 注册 shell/file 工具的入口为 `internal/application/service/agent_service.go:858` `registerSandboxShellIfAllowed`、`:751` `registerSandboxFileTools`，两者都调用 `resolveWorkspaceSandbox`；技能管理器另在 `agent_service.go:998` `initializeSkillsManager` 调同一解析器。共享 agent 场景下 sandbox owner 与 session tenant 不是同一个：`handler/session/qa.go:785-804` 把 execution tenant 设为来源租户，同时 sandbox tenant 固定为 session owner；开关的 tenant 语义必须先定清楚。对 standard runtime 的 agent 工具，一行检查放 resolver 可以覆盖；对用户技能安装、terminal/desktop、attachment staging 等调用 `resolveTenantSandboxForConfig` 或其他 host/Lite 路径仍需审计，故“所有代码执行全局覆盖”目前未确认只需一行。
- **网页搜索工具加载**：agent 工具加载点 `internal/application/service/agent_service.go:1479-1495`，该处根据 `WebSearchEnabled` 注册 `web_search` / `web_fetch` 并 resolve provider。一行调用可在加载 agent 工具时去掉整组工具。另一个独立 QA pipeline 点为 `internal/application/service/chat_pipeline/search.go:703-743` 的 `PluginSearch.searchWebIfEnabled`，网页抓取另在 `chat_pipeline/web_fetch.go:33-80,128-138`；不在 agent tool 加载路径上的知识库 QA 需要这里也检查。因此单一加载挂钩不能覆盖所有 web search。
- **MCP 工具加载**：`internal/application/service/agent_service.go:535-618` 的 `registerMCPTools` 在按 tenant 查询 enabled services 并 `RegisterMCPTools` 前，可一行调用后设 `MCPSelectionMode="none"` 并 return（或等价地拒绝注册）。但 MCP server 的后续工具暴露/恢复也有 `internal/agent/tools/mcp_exposure.go:323-325`，运行时实际 `CallTool` 在 `internal/agent/tools/mcp_tool.go:172,357-393`。若 feature 变更需对已加载 registry/session 立即生效，仅 load-time 一次检查不保证撤销已恢复的 exposed tool。未确认所有 MCP 执行路径都从这一注册入口经过。
- **向量库使用**：同步 KB 检索通用入口 `internal/application/service/retriever/factory.go:147-165` `CreateRetrieveEngineForKB` 和异步入口 `:175-187` `CreateRetrieveEngineFromPayload`；前者覆盖约 23 处同步 service 调用，后者覆盖异步任务。它们可各加一行 feature 判断并 fail closed。更低层 `GetOrLoadByStoreID` 在 `internal/application/service/retriever/registry.go:225`，只处理具体 store load，不负责 KB 权限与 unbound 的 effective engines；只在低层拦截还需确保 composite engine 没有直接绕行。建议两个 factory 都检查，一行 per entry point。

## Q4 技能租户隔离

- 安装技能实体和 catalog 都含 tenant/config scope。Repository 取单技能、按 config/tenant 列表、更新和删除均以 tenant_id 限定，catalog repository 也按 tenant_id 读写，见 `internal/application/repository/tenant_skill.go:112-163,181-254,409-476`。sandbox config 本身按 tenant 查询，见 `internal/application/repository/tenant_sandbox_config.go:68-94`。普通租户 A 配置内安装的技能，不会进入 B 的 repository 列表；B 不可通过正常 tenant scope 查询或执行 A 的技能。
- HTTP 用户技能列表会按当前租户 config 查可用技能，`internal/handler/skill_handler.go:81-136`。若选择共享智能体，读取来源 agent 的 sandbox config/tenant 并根据共享 agent allow-list 过滤，不能通过 query 指向来源租户其它 config 或任意枚举技能，见同文件 `:82-105,116-123`。执行时 `skillsForRun` 从 session pin 取 sandbox config ID 和 owner tenant，再由 `effectiveTenantSkills` 按 `(tenantID, configID)` 加载，见 `internal/application/service/tenant_skill_effective.go:35-59,82-129`。
- **结论有重要例外**：若租户 A 将自己的 agent 通过 Organization/AgentShare 分享给租户 B，B 可按共享授权运行源 agent。对应 agent 使用源租户的 MCP 和源租户 sandbox config/skill image，技能列表还受 agent skill scope 过滤。故“B 绝对看不到或执行不了 A 的技能”不成立；只有未分享的租户 A agent 与其资源不可由 B 访问。共享 agent runtime 明确把 execution tenant 用于模型/KB/MCP，并保留 session tenant 作为 sandbox owner，证据 `internal/handler/session/qa.go:785-804`、`internal/application/service/session_sandbox_pin.go:279-282`、`tenant_skill_effective.go:51-59`。
- **技能运行的沙箱配置**：普通 agent 使用它的 `AgentConfig.SandboxConfigID` 对应 tenant config；session 有既存 sandbox pin 时 pin config 优先，见 `internal/application/service/session_sandbox_pin.go:300-357`。共享 agent 走来源租户 agent config 和 pin owner。配置重新指向后已有 session 仍沿用 pin 所属配置。需注意技能不能跨 config 混用，`effectiveTenantSkills` 根据实际 boot image 和 served version 筛选。
- **内置/全局技能目录**：存在服务端嵌入资源 `agent-browser`，`internal/application/service/builtin_skills.go:19-48`；每个 effective config 返回该 server-provided builtin，见 `tenant_skill_effective.go:102-112`。另有 TenantSkillCatalog，它是 tenant-owned catalog，不是平台全局目录，`tenant_skill_catalog.go:71-76,213-245` 与 repository `tenant_skill.go:418-450`。tenant Admin 可注册、安装和删除自己租户的 catalog，路由 `internal/router/routes_agent.go:91-98`；未发现租户可编辑 Go embed 的全局 builtin。用户提供的配置技能安装/重装可运行 sandbox installer，所以这类入口权限需与组织共享策略分开看。

## Q5 租户管理员改造智能体

- 路由为 `POST /agents` Contributor+ 创建，`PUT/PATCH/DELETE /agents/:id` 使用 `OwnedAgentOrAdmin()`，`POST /agents/:id/copy` Contributor+，见 `internal/router/routes_agent.go:23-53`。管理员可以编辑和删除本租户普通 agent，Contributor 也可改自己创建的 agent；其它创建者的 agent 由 Admin+ 修改。
- 服务层从 context tenant 取 tenantID，按 `(id, tenant_id)` 读写。普通 agent 修改拒绝 `IsBuiltin` 行；删除也拒绝 builtin，见 `internal/application/service/custom_agent.go:262-285,430-459`。`OwnedAgentOrAdmin` 对内置 agent 因 creator lookup 为空而只放 Admin+，见 `internal/router/rbac.go:462-467`。但**builtin id 的 Update 路径存在每租户配置 override**：`updateBuiltinAgent` 用当前 tenantID 创建或更新一行 builtin config，仅修改 `Config`，保留 builtin 的基础信息，见 `custom_agent.go:268-270,359-426`。这不是只能平台超管改的全局 agent。
- 已有 copy 功能：`POST /agents/:id/copy`。复制目标 tenant 为当前 tenant、`IsBuiltin=false`，`CreatedBy` 为实际调用者（跳过 synthetic API key user），见 `custom_agent.go:474-525`。复制源使用 `GetAgentByID`，能否跨租户取共享 agent 要通过既有共享访问路径核验；handler 再做 KB scope 授权，见 `internal/handler/custom_agent.go:858-895`。
- shared agent 可由源租户 owner/admin/contributor 透过 Organization 分享给目标 tenant，不是 CustomAgent 本体复制或改变 tenant 归属。另有 built-in agent definition 和每租户 DB override 的混合语义，不能将 `IsBuiltin=true` 直接理解为所有字段全局只读。

## Q6 新用户创建路径审计

| 入口 | 路由 / 处理函数 | 创建用户或入租户行为 | 控制条件 |
|---|---|---|---|
| 自助注册 | `POST /auth/register` → `AuthHandler.Register` → `userService.Register` | 创建本地用户；默认 `create_personal` 时创建 personal tenant 并 `EnsureOwner` | `auth.registration_mode=self_serve` 才允许；DB system setting 优先于配置。legacy `DISABLE_REGISTRATION=true` 在配置加载时覆盖为 `invite_only`。配置定义与 defaults：`internal/config/config.go:342-376,940-967`；运行 resolver `internal/handler/auth.go:89-113,180-231`；membership 自助创建 `internal/application/service/user.go:167-234` |
| 邀请链接注册 | `POST /auth/register-by-invite` → `AuthHandler.RegisterByInvite` | 验有效 invite token 后创建 tenantless 用户，再消费 token 加入其 tenant | `registration_mode` 必须为 `self_serve` 或 `invite_register`；有效 token、角色有效、邀请状态/期限；路由前置按 IP 限流。`routes_auth_tenant.go:229-240`、`auth_register_by_invite.go:125-207`。注意设计中把 `invite_only` 描述为允许现有账号接受邀请，匹配该函数对新用户禁用的逻辑 |
| 已登录用户接受邀请 | `POST /me/invitations/:inv_id/accept` → `AcceptMyInvitation` | 将已有用户加入邀请指定 tenant | 已登录；被邀请账号身份/邀请状态由服务校验。无额外 registration_mode 条件。路由 `routes_auth_tenant.go:171-183`；auto-accept 新成员路径条件见 `tenant_invitation.go:301-360` |
| 已登录用户接受共享链接 | `POST /me/invitations/accept-by-token` → `AcceptMyInvitationByToken` | 用 share token 加入指定 tenant | 已登录；token 有效/未过期/未撤销，使用者 role 与邀请 role 有服务层校验。`routes_auth_tenant.go:181-183`；handler `tenant_invitation.go:597-616`；service `application/service/tenant_invitation.go:576-593` |
| 新用户使用邀请链接自动入租户 | 仍是 `POST /auth/register-by-invite` | 创建用户后接受 invitation token 并成为成员 | 同上；这是对“register-by-invite + accept token”的复合入口，不是另一个 HTTP endpoint。`auth_register_by_invite.go:185-207` |
| 通过邮箱邀请已注册用户 | `POST /tenants/:id/invitations` → `CreateInvitation` | 默认写待接受邀请；目标用户接受后入租户 | Owner 路由；`tenant.auto_accept_invitation` / `WEKNORA_TENANT_AUTO_ACCEPT_INVITATION` 可开启立即 AddMember。`routes_auth_tenant.go:126-143`；`tenant_invitation.go:265-360`。此入口不创建新账号，不能单独处理新用户 |
| 邀请链接生成 | `POST /tenants/:id/invite-links` → `CreateInviteLink` | 只创建 share-link invitation；之后由新用户 register-by-invite 或已有用户 accept-by-token 入租户 | Owner；目标 role 必须有效。`routes_auth_tenant.go:139-144`；`tenant_invite_link.go:69-109` |
| Owner 直接添加成员 | `POST /tenants/:id/members` → `TenantMemberHandler.AddMember` | 查找既有用户后 AddMember，不创建 User | Owner；必须以现存用户 email/id 匹配，handler `tenant_member.go:190-230,291-305`；路由 `routes_auth_tenant.go:112-123` |
| OIDC 首次登录自动创建用户 | `GET /auth/oidc/callback`（另有 `/auth/oidc/start` 跳转入口）→ `OIDCRedirectCallback` → `LoginWithOIDC` → `provisionOIDCUser` → `Register` | 首次成功 OIDC 登录时自动 provision 本地账号，可按 default tenant mode 建 workspace | `oidc_auth.enable`、OIDC endpoints/config；service 目前要求 email 并按 email 查重；OIDC 自动创建复用 Register，但未看到它检查 `auth.registration_mode`。因此将注册接口封禁并不能阻止 OIDC 自动创建。`routes_auth_tenant.go:244-248`；`handler/auth.go:432-466`；`application/service/user.go:547-584,1910-1941`；OIDC config validation `config/config.go:698-710` |
| SystemAdmin 管理创建用户 | `POST /system/admin/users/create` → `SystemHandler.CreateSystemUser` → `AdminCreateUser` → `Register` | 建用户；根据 `auth.default_tenant_mode` 创建个人租户并加 Owner，或 tenantless | `/system/admin` 组的 `g.SystemAdmin()`；默认 tenant mode 设置；`registration_mode` 不作为 AdminCreateUser 的拦截条件。`routes_auth_tenant.go:305-328`；`handler/system.go:1767-1827`；`application/service/user.go:905-940` |
| 首个 bootstrap system admin 注册 | 与 `POST /auth/register` 或其它调用 `Register` 路径共用 user service | 若匹配环境邮箱，可创建并升为 system admin | `WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL` 且系统尚无 system admin，见 `internal/application/service/user.go:34-38,207-209,247-269`。这使公开 register 路径具备 bootstrap 权限分配语义，仍由 registration mode 控制普通 HTTP register |
| 自助创建 tenant（不是新用户） | `POST /tenants` → `TenantHandler.CreateTenant` | 当前用户创建 tenant 并成为 Owner，不创建 user | `tenant.self_service_creation_enabled` / `WEKNORA_TENANT_SELF_SERVICE_CREATION_ENABLED`；cross-tenant superuser 可走 catalog path；`tenant_policy.go:10-36`、`tenant.go:235-274,352-355`；路由 `routes_auth_tenant.go:70-79` |
| 认证中间件孤儿租户自愈（不是新用户） | 任一认证请求经过 `Auth` → `resolveTenantRole` | 若用户 home tenant 无活跃成员，自动 `AddMember` 将用户补成 Owner | 仅 home tenant、非跨租户切换且租户无任何成员；`internal/middleware/auth.go:838-858`。它是隐式入租户写路径，后续如统一拦截 membership 变更也需覆盖 |

## 风险与意外发现

1. **“仅超管写系统配置”只拦截 route guard 不完整。** `/tenants/kv/:key` 仍允许租户 Admin 更新 `web-search-config`、`parser-engine-config`、`storage-engine-config`，见 `internal/handler/tenant.go:1342-1363`。若配置迁移到新资源路由而旧 KV 留着，原管理员仍能修改 tenant 级配置。DocReader reconnect 更严重：它直接改变进程级 client，却在 `routes_auth_tenant.go:282` 仅要求 tenant Admin。
2. **内置 MCP 的“所有租户可见”需区分读取共享和可写平台资产。** `ListMCPServices` 跨租户合并 builtin，但 service update/delete/credential methods 均禁止 builtin；因此 `is_builtin` 提供的是可见/运行时选择机制，不是现成 platform management API。内置模型可由服务层接受 SystemAdmin context，但对应 `/models/:id` routes 的普通写仍允许 tenant Admin 到达服务层。
3. **Q2 “系统配置写操作”分类有产品边界。** 数据源、IM、Embed、MCP endpoint、MCP tool approval、sandbox skill 安装在代码里都是 tenant-owned 或 runtime policy。若把“所有外部连接操作”都提升为超管，用户会失去管理自己 tenant 资源的能力。T1 因此把 CRUD 纳入完整盘点，并标出建议保留租户级的业务配置，而非把每个 `Admin()` 写路由一律升权。
4. **读凭据泄露的已确认项是 embed 单条详情。** 普通 Viewer 可从 `GET /embed-channels/:channel_id` 获得 publish token；列表为不含 token 的 DTO。凭据掩码测试覆盖模型、MCP、datasource、provider、sandbox 和 tenant 配置，但没有发现针对 embed `GetEmbedChannel` 的 viewer-secret-disclosure 测试。证据见 Q2。
5. **租户开关要绑定“调用者 tenant”还是“执行资源 tenant”必须明确。** `Caller` 保留认证 tenant，而 `WithExecutionTenant` 会切换数据访问作用域；共享 agent 将其设为 agent source tenant，sandbox tenant 另设成 session owner。开关函数如果只调用 `TenantIDFromContext`，共享 agent 上可能按 source tenant 评估；若用 `CallerFromContext`，则按消费者 tenant 评估。不能仅凭签名 `FeatureEnabled(ctx, feature)` 推断正确对象。
6. **技能隔离有共享 agent 授权例外。** 普通未共享 agent 的安装技能有严格 tenant/config scope；但来源租户主动分享 agent 后，接收租户可在 agent 范围内触发源租户技能与源 sandbox。评估 R5 时应将“分享”视为显式跨租户委托，而不是误判 repository 泄漏。
7. **共享 WebSearch / 向量 store 覆盖尚未完全确认。** WebSearch 的 provider resolver 明确以当前 execution tenant 的 provider ID 查询 tenant-owned provider。共享 agent 使用 source tenant context，故应访问 source provider。向量 store factory 同样要求 `StoreOwnedBy(storeID, tenantID)`，共享 KB/agent 的特殊路径是否使配置 tenant 始终为 source tenant，需要对具体 handler 和 async payload 建立完整调用清单，本文确认到 factory ownership 校验为止。
8. **OIDC 自动创建不受 registration mode 约束是注册拦截的重要旁路。** `LoginWithOIDC` 的首次用户 provision 最终直接调用 `Register`，入口 handler 的 registration mode gate 只保护 password register 与 invite-register handler。设计 R1 若要彻底关闭本地创建，必须把 OIDC provisioning、admin create、tenant invitation 和注册模式分别纳入统一策略语义。
9. **WeKnora Cloud 凭据验证可能只证明 endpoint 可达。** 代码自身注释说明 `/api/v1/health` 通常不校验 app key/signature，故 `SaveCredentials` 中 verify 成功不等于密钥有效，见 `internal/application/service/weknoracloud.go:54-58`。
10. `g.apiKeyGroup`/`g.apiKeyRoute` 把 API-key 权限独立于 JWT role 声明并默认拒绝未登记 route。若用自定义 path/method 中间件替换 handler route 注册，应检查全路径匹配和 capability 覆盖，不要因为套了 `SystemAdmin` 而删除 route policy。证据 `internal/router/rbac.go:216-225,357-405`。

