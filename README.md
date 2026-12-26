# AI Gateway

一个企业级的 AI 网关服务，提供 OpenAI 和 Anthropic 兼容接口，实现不同 LLM 提供商之间的协议双向转换，并提供完整的用户管理、成本控制和使用统计功能。

[![Go Version](https://img.shields.io/badge/Go-1.24.3-blue.svg)](https://golang.org)
[![License](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

## ✨ 核心特性

### 🔄 协议转换
- **OpenAI Chat Completions、Responses 与 Anthropic Messages 双向转换**
  - 使用 OpenAI SDK 访问 Claude 模型
  - 使用 Anthropic SDK 访问 GPT 模型
- **流式响应支持** (Server-Sent Events)
- **完整功能映射**
  - 工具/函数调用 (Tool/Function Calling)
  - 多模态支持 (图片/视觉输入)
  - JSON 模式输出 (Structured Output)
  - 扩展思考模式 (Extended Thinking - Anthropic)

### 🎯 智能路由
- **多级路由策略**
  - 精确匹配：直接指定模型到提供商的映射
  - 前缀匹配：支持通配符规则（如 `gpt-*` → OpenAI）
  - 负载均衡：多提供商自动分发
  - 自动检测：根据模型名自动选择提供商
- **灵活的负载均衡**
  - 轮询 (Round Robin)
  - 随机 (Random)
  - 加权轮询 (Weighted Round Robin)
  - 最少连接 (Least Connections)

### 💰 成本管理
- **钱包系统**
  - 用户余额管理
  - 充值/扣费记录
  - 交易历史查询
- **灵活的费率配置**
  - 按模型分别设置输入/输出价格
  - 支持不同用户不同费率
- **详细的使用统计**
  - Token 消耗记录
  - 按用户/模型/时间维度统计
  - 成本分析

### 👥 用户管理
- **完整的认证系统**
  - 用户注册/登录
  - JWT 身份验证
  - 角色权限控制（管理员/普通用户）
- **API Key 管理**
  - 自助创建/删除 API Key
  - Key 权限控制
  - 使用记录追踪

### 🎨 管理后台
- **React + TypeScript 前端**
  - Dashboard 概览
  - 提供商管理
  - 路由规则配置
  - 负载均衡设置
  - 用户管理
  - 费率配置
  - 使用统计报表

## 🚀 快速开始

### 前置要求

- Go 1.24.3+
- MySQL 8.0+
- Node.js 20.19+（20.x）或 22.12+（如需构建前端）

### 1. 克隆项目

```bash
git clone https://github.com/yourusername/ai-gateway.git
cd ai-gateway
```

**⚡ 快速启动流程：**

```bash
# 1. 初始化数据库
mysql -u root -p -e "CREATE DATABASE ai_gateway CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;"

# 2. 配置环境变量
cp .env.example .env
# 编辑 .env，设置数据库连接信息和 JWT_SECRET
# 编辑 .env 文件，设置 DB_PASSWORD 和 JWT_SECRET

# 3. 启动服务
./scripts/start-with-env.sh
```

服务将在 `http://localhost:8081` 启动。访问管理后台进行配置。

### 首次登录管理员

网关首次连接空用户库时自动创建已激活的 `admin`。初始密码随机生成，数据库仅保存 bcrypt 哈希。请在**网关首次启动日志**中查找 `initial_admin_password`。本机运行 Go 时查看终端或 IDE 控制台。网关也在 Compose 中运行时，可执行：

```bash
docker compose logs ai-gateway | grep initial_admin_password
```

用 `admin` 和该密码登录，在「设置 → 修改密码」中立即改密。初始密码在改密前有效。请限制日志访问权限，避免将含有密码的日志转发到共享系统。

密码仅在创建成功时输出一次。重启、升级已有用户的数据库或删除管理员都不会重置密码或重新创建管理员。多实例部署时请查看执行初始化的实例日志。

---

**详细步骤：**

### 2. 初始化数据库

```bash
# 创建数据库
mysql -u root -p -e "CREATE DATABASE ai_gateway CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;"

# 网关启动时自动建表，无需执行历史 SQL 脚本
```

### 3. 配置服务

#### 🔒 方式一: 使用环境变量（推荐）

为了安全性，建议使用环境变量来配置敏感信息，如数据库密码和 JWT 密钥。

```bash
# 1. 创建环境变量配置文件
cp .env.example .env

# 2. 编辑 .env 文件，填入真��值
# 至少需要设置：
#   DB_PASSWORD=你的数据库密码
#   JWT_SECRET=你的JWT密钥（建议使用: openssl rand -base64 32 生成）
```

**支持的环境变量:**
- `DB_HOST`: 数据库主机（默认: localhost）
- `DB_PORT`: 数据库端口（默认: 3306）
- `DB_USER`: 数据库用户（默认: root）
- `DB_PASSWORD`: 数据库密码 ⚠️ **必填**
- `DB_NAME`: 数据库名称（默认: ai_gateway）
- `JWT_SECRET`: JWT 密钥 ⚠️ **必填**

> 💡 **安全提示**: 
> - `.env` 文件已在 `.gitignore` 中，不会被提交到版本控制
> - 生产环境建议使用密钥管理服务（AWS Secrets Manager, HashiCorp Vault 等）
> - 确保 `.env` 文件权限: `chmod 600 .env`

#### 方式二: 直接修改配置文件（仅用于开发测试）

编辑 `config/config.yaml`：

```yaml
# HTTP 服务器
http:
  addr: ":8081"
  readTimeout: 30s
  writeTimeout: 120s

# MySQL 数据库
mysql:
  host: "localhost"
  port: 3306
  user: "root"
  password: ""  # 留空，使用环境变量 DB_PASSWORD
  database: "ai_gateway"
  charset: "utf8mb4"
  maxIdle: 10
  maxOpen: 100

# 身份验证
auth:
  enabled: true
  jwtSecret: ""  # 留空，使用环境变量 JWT_SECRET
```

### 4. 配置提供商

使用 API Key 时从「提供商管理 → 添加 API Key 渠道」创建渠道。使用订阅时从「OAuth 凭据 → 添加订阅」授权或导入。两种渠道都可在「所属供应商分组」中选择可用分组。通过 Admin API 创建时使用 `providerGroupIds`。直接写库的示例只用于初始化，已运行的网关需要重载后才能看到变更。

```sql
-- 添加 OpenAI 提供商
INSERT INTO providers (name, type, api_key, base_url, is_default, enabled)
VALUES ('openai-main', 'openai', 'sk-your-openai-key', 'https://api.openai.com/v1', 1, 1);

-- 添加 Anthropic 提供商
INSERT INTO providers (name, type, api_key, base_url, enabled)
VALUES ('anthropic-main', 'anthropic', 'sk-ant-your-key', 'https://api.anthropic.com', 1);

-- 已完成分组迁移的库还需指定渠道所属组。这里选择默认组。
INSERT IGNORE INTO provider_group_members (group_id, provider_id)
SELECT g.id, p.id FROM provider_groups g CROSS JOIN providers p
WHERE g.is_default = TRUE AND p.name IN ('openai-main', 'anthropic-main');

-- 添加路由规则（可选，默认会自动检测）
INSERT INTO routing_rules (rule_type, pattern, provider_name, priority, enabled)
VALUES ('prefix', 'gpt-', 'openai-main', 10, 1),
       ('prefix', 'claude-', 'anthropic-main', 10, 1);
```

### 5. 启动服务

#### 🚀 推荐: 使用启动脚本（自动加载环境变量）

```bash
# 启动脚本会自动加载 .env 文件并验证必需的环境变量
./scripts/start-with-env.sh
```

#### 其他启动方式

```bash
# 方式一：手动设置环境变量后运行
export DB_PASSWORD="your_password"
export JWT_SECRET="your_jwt_secret"
go run cmd/server/main.go --config=./config/config.yaml

# 方式二：使用 Makefile
make run-config

# 方式三：构建后运行
make build
./bin/ai-gateway --config=./config/config.yaml
```

服务将在 `http://localhost:8081` 启动。

### 6. 创建用户和 API Key

```bash
# 注册普通用户，等待管理员审核通过后再登录
curl -X POST http://localhost:8081/api/auth/register \
  -H "Content-Type: application/json" \
  -d '{
    "username": "your_username",
    "email": "your@email.com",
    "password": "your_password"
  }'

# 登录获取 JWT
curl -X POST http://localhost:8081/api/auth/login \
  -H "Content-Type: application/json" \
  -d '{
    "username": "your_username",
    "password": "your_password"
  }'

# 创建 API Key
curl -X POST http://localhost:8081/api/keys \
  -H "Authorization: Bearer YOUR_JWT_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name": "my-app-key"}'
```

## 📖 API 使用

### 原生转发与协议转换

网关先校验密钥、模型权限和余额，再按路由选定上游。审计日志中的「原生」表示入口与上游协议一致。「转换」显示入口到上游的协议方向。缺少协议字段的记录只展示已知信息。

- 同协议的 Chat Completions、Responses 和 Anthropic Messages 保留原始消息、工具、签名和厂商扩展参数。无须改写时直接复用请求正文。成功的非流式响应返回上游 JSON 原文，流式响应保留事件顺序、多候选和独立用量帧。
- 渠道密钥由网关设置。原生请求可携带 `anthropic-version`、`anthropic-beta` 或 `OpenAI-Beta`。模型别名映射、Responses 存储策略和 Chat 流式用量统计仍然生效。Chat 流式请求会将 `stream_options.include_usage` 设为 `true`，保留其他选项。
- 原生请求在执行结果未知时不会重放。负载均衡组内，网关可在建流前或非流式请求被明确拒绝时切换渠道，例如上游返回 429。网关仍会脱敏错误、检查流式终态、规范 SSE 换行并在需要时补充事件名和心跳。原生计费使用上游报告的用量，不根据分片数量推算 token。
- 仅跨协议时，网关才将消息和工具转换为统一格式再编码。目标协议无法表达的扩展字段可能无法保留。

### 供应商 OAuth 与代理

在「OAuth 凭据 → 添加订阅」选择 ChatGPT 或 Claude。也可以从「提供商管理 → 添加 OAuth 订阅」直达。选择网页登录并粘贴本次回调，或导入 ChatGPT 的 `auth.json`、Claude 的 `.credentials.json` 或 Setup Token。选择分组后提交，网关自动创建并绑定订阅渠道。取消或授权失败不会留下空渠道。未分组的渠道暂时无法供密钥调用。

- 渠道名称参考 CPA，省略文件扩展名。Codex 使用账号短摘要、完整邮箱和套餐，例如 `codex-12ab34cd-alice@example.com-plus`。Claude 优先使用组织短摘要，其次使用账号短摘要，例如 `claude-56ef78ab-bob@example.com`。缺少账号信息时使用邮箱或新绑定标识的摘要，缺少邮箱或套餐时省略对应部分。同名渠道追加 `-2`、`-3` 等序号。渠道名最多 64 个字符，超长时截短。渠道名会出现在调用用户的使用记录中。已有渠道刷新或重新授权时保留名称。
- 默认动态获取模型，超时 60 秒，跟随全局代理，不替换默认渠道。可展开「渠道设置」修改代理、并发和启用状态。模型、名称和其他渠道配置可在「提供商管理」编辑。
- 新增接口仅管理员可用。网页授权先调用 `POST /api/admin/oauth-providers/start` 提交 `type`（`openai` 或 `anthropic`），再调用 `POST /api/admin/oauth-providers` 提交 `type`、`callbackURL`、`state` 和选填的 `providerGroupIds`。导入时直接向创建接口提交 `type` 和 `authInput`。成功响应包含 `id`、`name` 和 `reloaded`。如果重载失败，渠道已经保存，无需重复添加。

在「OAuth 凭据」中查看绑定、刷新和隔离状态。部署时建议使用环境变量 `PROVIDER_ENCRYPTION_KEY`，所有实例使用同一份稳定的密钥。更换加密密钥前需要安排凭据迁移或重新授权。

网关取令牌时从共享数据库读取当前绑定。刷新时使用版本校验和数据库租约，避免旧的刷新结果覆盖解绑或重新授权。配置 Redis 后，多个实例还会通过 Redis 协调刷新。获取 Redis 锁失败或等待超过 2 秒时，该次刷新返回失败。

可在「设置」配置全局代理。保存后的配置持久化到数据库，优先于启动配置。单个渠道可选择跟随全局代理、强制直连或使用独立代理。

默认启动时由 GORM 自动迁移。手工维护数据库时，在已有 017 的基础上，按顺序执行 `scripts/mysql/` 下的 [018](scripts/mysql/018_provider_oauth.sql)、[019](scripts/mysql/019_provider_header_policy.sql)、[020](scripts/mysql/020_provider_oauth_backoff.sql)、[021](scripts/mysql/021_proxy_support.sql) 和 [022](scripts/mysql/022_provider_oauth_revision.sql)。已执行过的脚本无需重跑。

### Codex OAuth 的缓存与轮次状态

原生 Responses 请求会保留 `input` 中的开发者消息，`system` 在原位置改为 `developer`。对 GPT-6.2 和 6.3，缺少指令时将默认指令放在初始工具和配置项之后、首条用户消息之前。客户端显式指定的顶层 `instructions` 保持独立。

- 网关为上游派生稳定的 `Session-Id`、`Thread-Id` 和 `prompt_cache_key`，隔离用户、网关密钥、分组和 OAuth 账号绑定。显式缓存键独立映射，缺失时才根据会话补齐，显式空键保持为空。没有会话、线程或缓存键时不生成全局共享值。即使关闭网关粘性调度，这套逻辑也独立生效。
- HTTP 客户端在同一轮中回带上游的 `X-Codex-Turn-State`。原生 Codex WebSocket 通过 `codex.response.metadata` 接收，并在当前帧的 `client_metadata` 中回带。网关只在同一模型、会话、线程、缓存键及授权范围下转发已发出的状态，客户端开始新轮次时应省略它。归属摘要保留 30 分钟，Redis 跨实例共享，本机有界缓存兜底。状态缺失、过期或无法验证时省略该头并继续推理。
- `aigw_codex_cache_requests_total` 按渠道记录成功建流或完成的请求。`prefix` 比较本机同一会话和线程的工具、缓存键、固定指令及首个交互项，取值 `first`、`same`、`changed`。`turn` 取值 `absent`、`reused`、`dropped`。指标不含原文或摘要。实际命中量以终态上报的 `cached_tokens` 为准。
- Codex 返回 429 时，已耗尽窗口的重置时间优先，其次采用 `usage_limit_reached` 结构化错误的重置字段和普通重试头。仅有错误体时不猜测耗尽窗口。OpenAI HTTP 入口在有等待时间时返回 `Retry-After`，调度前已耗尽时以最早可恢复的候选账号为准。

### Claude OAuth 的缓存与会话

原生 Claude Code 请求保留客户端的系统指令和缓存断点。其他原生 Messages 请求显式设置 `cache_control` 时也保留其布局。网关依次检查工具、系统指令、消息内容和顶层自动断点。总计最多 4 个，1 小时断点必须排在 5 分钟断点前面。超限、时长顺序错误或给思考块设置断点会返回 400，不会静默修改客户端选择的计费时长。

- Chat Completions 或 Responses 转发到 Claude 订阅时，`auth.anthropicOAuth.convertedCacheTTL` 默认是 `"5m"`，可设为 `"1h"` 或 `"off"`。网关在系统指令末尾设置断点，缺少系统指令时选最后一个工具。另标记最后一条可缓存的用户消息或工具结果，至少 4 条消息时再保留前一条可用的用户边界。该设置不影响原生 Messages 或 API Key 渠道。上游可能因前缀过短、过期或内容变化而未命中。
- Messages 入口缺少通用会话头时，依次读取 `X-Claude-Code-Session-Id` 和 `metadata.user_id` 中的 JSON `session_id` 或旧版 `_session_` 后缀。标识用于现有粘性调度，不直接透传客户端会话头。原生请求正文的元数据保持原样。调用详情对比本机最近 30 分钟同一账号绑定和会话的工具及系统前缀，显示首次观测、相同、已变化或缺少会话标识。只存摘要用于比较，审计只记录结果。前缀相同不代表上游一定命中。
- 流式增量中的零值不会覆盖已有的正缓存计数。写入优先采用上游总量，只有总量缺失或为零时才合并 5 分钟和 1 小时明细。Chat 和 Responses 返回的总输入包含普通输入、缓存读取与缓存写入，审计保存各自的原始值。
- Claude 订阅返回 429 时，明确的 5 小时、周额度以及未指明窗口的统一拒绝会按账号和组织共享。明确的 `7d_oi` 专属拒绝仅在当前实例、本渠道和实际模型上冷却，渠道重载会重置这个局部状态。额外用量拒绝与普通限流沿用渠道冷却。能确定等待时间时 HTTP 返回 `Retry-After`。

### OAuth 订阅模型

新增订阅后，如果渠道已启用且网关重载成功，会自动打开「订阅模型」并读取目录。读取失败不影响已完成的授权和创建，无需重复添加。之后在「OAuth 凭据」点击「查看模型」或模型数量可再次打开。点击「刷新模型」或「批量同步模型」可主动更新目录，勾选渠道后只同步选中项。「连通性探测」也会刷新目录并列出模型 ID，这些操作不发送推理请求。

「提供商管理」编辑 OAuth 渠道时读取同一份目录，使用**已保存**的地址和代理配置。刷新不会覆盖手动选择；「全选目录」不会勾选仅供参考的预设或已被上游拒绝的模型。停用渠道不在运行时目录中，编辑时仍可按渠道 ID 单独探测。

Codex 目录查询的 `client_version` 和自动生成的 User-Agent 共用内置版本。可用 `auth.openaiOAuth.clientVersion` 配置，或用 `OPENAI_OAUTH_CLIENT_VERSION` 覆盖。使用旧版 Compose 部署时，需在 `services.ai-gateway.environment` 中补充 `OPENAI_OAUTH_CLIENT_VERSION: ${OPENAI_OAUTH_CLIENT_VERSION:-}` 才能透传 `.env` 中的值。更改后执行 `docker compose up -d --no-deps ai-gateway`，再点「刷新模型」避免复用之前的空目录结果。若仍无可见模型，查看网关日志 `empty codex model directory` 中的 `client_version`、`upstream_count`、`hidden_count` 和 `valid_count`，区分上游空列表与筛选后为空。

- **动态获取**沿用上游返回的完整模型 ID。Codex 读取 `/models?client_version=...` 中可见的 `slug`，兼容标准 `data[].id`。Claude 使用 `/v1/models` 分页获取，兼容 OAuth 和 Setup Token。
- **固定开放**只暴露勾选或手动填写的模型。保存只修改当前渠道的模型配置。即使上游不提供模型列表，固定模型也可参与路由。切回动态模式并保存会清空固定列表。
- **预设候选**参考 [CPA 的分套餐目录](https://github.com/router-for-me/CLIProxyAPI/blob/8dbe34fb595ef135f4b025807eb35d9c857e0dba/internal/registry/models/models.json)。候选不代表实际权限，也不会自动开放。Claude 返回 403 时，可先选定单个候选验证，再勾选保存。
- **验证**须管理员明确确认，会在选定渠道发送一次简短推理请求，消耗真实订阅额度。该管理操作不扣用户余额，不切换其他渠道。验证成功不会改变开放范围。若上游明确拒绝某个模型，网关在该订阅目录中暂停使用它 6 小时，重新验证成功可提前恢复。普通网络故障、429 和目录查询失败不作为模型拒绝。

网关按订阅归属、套餐和连接配置隔离快照，Claude 另区分组织。MySQL 只保存筛选后的模型元数据、时间、错误类别与验证结果，不保存上游原始目录或授权令牌。实例启动与重载时恢复，运行中有请求时每分钟至多一次在后台批量同步数据库。动态目录 6 小时内复用，之后按需在后台刷新。目录查询失败保留上次结果，成功快照最多用于路由 24 小时。超过时限仍可在管理端查看和手动选择。明确的授权失效不会使用旧目录放行推理。上游限制目录查询时至少退避 5 分钟。

| 接口 | 行为 |
| --- | --- |
| `GET /api/admin/oauth-providers/models` | 查看已启用、已绑定渠道的模型概览，不主动访问上游 |
| `POST /api/admin/oauth-providers/:id/models` | `action=load` 按需查询，`refresh` 主动刷新，`test` 需指定 `model` 和 `confirm=true` |
| `PUT /api/admin/oauth-providers/:id/models` | `models` 为固定列表，空数组切回动态模式 |
| `GET /v1/models` | 标准 OpenAI 目录。指定 `client_version` 或 `format=codex` 时返回 Codex 格式 |
| `GET /backend-api/codex/models` | 使用网关 API Key 获取 Codex 目录，遵循分组、别名、密钥模型和 IP 白名单，支持 ETag |

手工迁移环境在 036 后执行 [037_subscription_model_snapshots.sql](scripts/mysql/037_subscription_model_snapshots.sql)。自动迁移环境由 GORM 建表。

### 订阅额度与调度

「OAuth 凭据」在每条已启用并绑定的渠道旁显示 5 小时和 7 天额度的已用比例及重置时间，每 15 秒读取一次网关记录。展开详情可查看采集来源、观测时间和共享该额度的渠道。点击「查额度」可单独更新。点击「批量刷新额度」更新筛选后的账号，勾选渠道后只刷新所选账号。多个渠道指向同一个订阅时只查一次。

MySQL 的 `subscription_quota_snapshots` 按订阅归属摘要及窗口保存最新读数、观测时间、重置时间和来源。响应头观测通常每 2 秒合并写入，正常关停时提交剩余观测。主动查询成功后直接写入。刷新失败保留上次读数，并提示可重试时间。灰色「上次」仅供参考，已重置的窗口会标记为「已重置，待更新」，不会假设当前用量是零。

打开凭据页时，若支持主动查询的账号完全没有记录，或已跨过重置时间且没有更新观测，页面会按需补查。没有重置时间时，按上次采集后经过一个对应窗口判断是否需要补查。普通记录仅超过 15 分钟不会触发补查。页面补查、手动查询和定时任务共用每实例最多 3 个并发查询，以及每账号每分钟 1 次的限制。查询失败从 2 分钟开始退避，连续失败最长 30 分钟。上游返回 429 时至少等待 5 分钟，优先遵循更长的 `Retry-After`，最多 7 天。查询退避仅影响额度接口。

手工迁移环境在 035 后执行 [036_subscription_quota_snapshots.sql](scripts/mysql/036_subscription_quota_snapshots.sql)，自动迁移环境由 GORM 建表。升级前已丢失的观测无法恢复，后续采集会建立快照。

| 上游通用窗口状态 | 默认调度行为 |
| --- | --- |
| 未获取到有效数据 | 沿用原策略，未知额度不按 0% 显示 |
| 5 小时或 7 天已用至少 90% | 已绑定的会话继续使用原渠道。新会话先用其他未预警的候选，其他渠道满载时仍可回到预警渠道 |
| 任一窗口确认耗尽 | 暂停向该账号分配新推理，其他获授权的候选仍可接收请求。没有可用候选时返回 429 |
| 耗尽窗口到达重置时间 | 移除该窗口的限制。其他窗口、并发限制、渠道冷却和凭据隔离仍然生效 |

调度使用的普通样本最多有效 15 分钟，遇到窗口重置会提前失效。已耗尽的窗口保留到明确的重置时间，未返回重置时间时暂停 5 分钟。新样本可以提前更新状态。仅收到普通 429 时沿用原有冷却机制。组内策略、渠道白名单和会话绑定仍生效，固定路由或历史响应不会被改发给其他账号。

同一厂商的相同账号共享订阅额度，Claude 另按组织区分。没有账号 ID 时按渠道和绑定版本隔离。手动共享并发组不改变订阅归属。多个实例通过 Redis 共享调度样本和查询限频，未配置 Redis 时两者仅在本机生效。重启后管理页仍能读取 MySQL 快照，调度不会从历史快照恢复限流状态。Redis 故障时可使用未过期的本地观测，已启用的分布式并发限制仍按原规则执行。

**系统设置 → 粘性会话与调度** 提供两个独立开关，保存在已有的 `system_settings` 中。

- 「按订阅额度调度」默认开启。关闭后只采集与展示，便于先观察账号用量。
- 「定时查询额度」默认关闭。开启后每 5 分钟检查一次，单实例最多同时查询 3 个账号。近期已有完整样本、已耗尽、隔离及冷却中的账号会跳过。关闭定时查询不影响页面补查、手动查询及响应头采集。

网关从正常订阅响应的 `X-Codex-*` 和 `Anthropic-Ratelimit-Unified-*` 头采集 5 小时与 7 天通用窗口。主动查询仅适用于默认官方地址，使用原渠道代理和已绑定的授权，只读访问 Codex `/backend-api/wham/usage` 或 Claude `/api/oauth/usage`。自定义地址仅采集响应头。可用字段与查询权限取决于厂商和套餐，模型专属额度、额外付费额度和普通 API Key 渠道不参与这项判断。

| 管理员接口 | 作用 |
| --- | --- |
| `GET /api/admin/oauth-providers/quota` | 获取账号额度、关联渠道、历史窗口 `lastKnown` 和失败重试时间 `retryAt`，不请求上游 |
| `POST /api/admin/oauth-providers/batch-quota` | `providerIds` 每批 1 至 12 个渠道，`missingOnly=true` 仅补查缺失窗口，返回更新、跳过、限频和失败数量 |
| `POST /api/admin/oauth-providers/:id/quota` | 按渠道 ID 查询一次上游订阅额度 |
| `PUT /api/admin/settings/scheduler` | `quotaMonitorOnly` 设为 `true` 时只监控，`quotaAutoRefresh` 控制定时查询 |

### 供应商分组与密钥权限

在「供应商分组」配置访问类型、成员渠道、模型白名单、计费倍率和并发上限。API Key 渠道与 OAuth 渠道均可加入多个分组。**每把网关密钥只绑定一个分组**，用户可创建多把密钥。

| 账号权限 | 公开分组 `public` | 专属分组 `exclusive` |
| --- | --- | --- |
| 已激活，自动访问公开组 | 自动获得所有已启用公开组，包括以后新增的组 | 仅已明确授权的组 |
| 已激活，仅指定分组 | 只允许明确勾选的公开组 | 仅已明确授权的组 |
| 待审核、已禁用、已删除 | 不可使用 | 不可使用 |

公开组仍需登录、有效密钥和正常账号。只有启用的公开组可设为默认组，默认组只负责新建密钥时的预选。没有默认组权限时，必须明确选组。切换默认组不会修改已有权限或迁移密钥。

「供应商分组」页面默认选中公开类型。专属组保存后，在「管理授权用户」中按用户名或用户 ID 搜索，支持分页、已授权筛选及跨页勾选，只提交有变化的用户。修改访问类型会保留显式授权。公开转专属时，仅自动获得该组的用户将失去访问权。专属转公开时，所有未受限的正常用户都能使用该组。

1. 在「用户管理 → 访问权限」调整单个用户。关闭「自动访问所有公开分组」后可分别勾选允许的公开组和专属组，保存前可预览生效范围。关闭自动访问并清空所有勾选会撤销全部访问权限。
2. 在「我的 API 密钥」创建或编辑密钥时选择已授权的分组。管理员可在「系统密钥管理 → 更换分组」将密钥移到所有者已获授权的组，保留额度、有效期、累计用量和白名单。模型白名单冲突时需由密钥所有者调整。
3. 分组和密钥的模型白名单分别按客户端提交的模型 ID 或别名精确匹配，留空表示该层不限。请求须同时满足两层权限，再按路由改写上游模型。`GET /v1/models` 只展示当前密钥在组内可路由且渠道已列出的模型及其别名。
4. 在「路由规则」或「负载均衡」选择适用分组。同一模型可在不同组配置不同策略。新请求先匹配组内规则，再匹配全局规则，最后选择组内同类型渠道。每层按精确路由、完整模型名策略组、最长匹配策略组前缀、前缀路由的顺序选择。全局规则只能使用当前分组成员。命中精确路由、策略组或前缀路由后，如果没有可用的组内目标，请求会失败。即使策略组最后一个成员已被删除，也不会改走全局或默认渠道。
5. 所有推理路由都按别名转换后的完整模型 ID 精确匹配渠道的「支持的模型」，包括默认路由、手动负载均衡、故障转移和历史响应续接。固定列表仅开放已勾选或手动添加的模型。普通 API Key 渠道动态获取时成功缓存 5 分钟，失败缓存 30 秒。OAuth 渠道采用上述订阅快照。单次路由探测批次最多等待 8 秒。目录可读且无匹配模型时返回 404（`model_not_found`）。订阅目录暂不可读且无可用快照时，可能返回供应商暂不可用。
6. 分组专属策略组可开启「自动继承组内支持该模型的渠道」。开启后清空手动成员，按当前分组成员和渠道模型列表选择可用渠道。
7. 「供应商分组」可查看渠道健康状态、实时并发和近 1、5、24 小时用量。请求按密钥当时的分组归属统计，共享渠道的用量不会重复算进多个分组。审计详情保留当时的分组名称和 ID，可按 `providerGroupId` 筛选。

**查看模型与价格**时，在仪表盘按供应商分组筛选或搜索模型，点击组名可直接切换范围。个人的「系统设置 → 模型及费率」只列出自己获授权的分组。相同模型 ID 在「全部分组」中合并显示。若同一别名在不同组对应不同报价，可展开对比基础价和阶梯价。选定分组后可带入「创建密钥」，原有密钥仍受各自白名单限制。

管理员的仪表盘和「模型费率」覆盖全平台已启用分组。分组旁的数字按调用名称去重，费率规则和待定价清单按路由后的计费目标匹配。选择分组可预览倍率后的单价。编辑模型费率会修改全局基础价格。

#### 计费失败补偿

启用自动迁移的实例会创建 `billing_tasks` 和 `usage_logs.settlement_id` 唯一索引。手工维护数据库时，在 028 后执行一次 [029_billing_tasks.sql](scripts/mysql/029_billing_tasks.sql)。历史记录的结算 ID 保持为空。

普通请求在返回成功前、普通流在转发结束事件前，将已取得的可计费用量、分组倍率、模型价格和工具单价写入任务表。每笔任务使用独立 UUID，客户端请求 ID 仅用于追踪。钱包余额、扣款流水、密钥用量、审计记录与删除任务在同一事务内提交。重复恢复不会重复扣款。后台 Responses 继续由原来的轮询器和终态事务处理。

首次结算异步执行，每个实例最多同时启动 16 笔。服务启动时及之后每 5 秒扫描一次到期任务，每轮最多 100 笔。失败后从 10 秒开始指数退避，累计失败 8 次后停止自动重试，保留任务。管理员可在「审计日志 → 计费补偿」查看失败原因、结算 ID 和下次重试时间，问题处理完毕后点击「重试结算」。该操作只重试原始账务，不会再次请求上游。

MySQL 无法接收入队写入时，网关会在 `billingSpoolDir` 指定的目录暂存快照，默认目录为 `data/billing`。Docker Compose 已为该目录配置持久卷。目录只允许网关进程访问，不同数据库不得共用。恢复时先写入 MySQL 再删除文件。仅存于磁盘的任务需要能访问该目录的实例恢复，恢复前不会出现在管理列表。请监控目录空间及服务日志。

补偿只能覆盖已持久化的用量。上游尚未报告用量、进程在首次持久化前退出或数据库和本地存储同时写入失败时，仍可能缺少账单。双写入失败会记录错误并终止普通请求或流，已发出的流式内容无法收回。无计费用量的审计记录仍异步写入。

#### 缓存读写计费

「模型费率」的基础价和每个上下文阶梯都可以设置 `cacheReadPrice`，单位为美元 / 百万 Token，支持从 models.dev 的 `cache_read` 导入。阶梯留空时继承基础缓存价。API 更新时省略字段保留原值，显式提交 `null` 清空，填 `0` 表示免费。每次请求按含缓存的总上下文选档。旧报价、无效或缺失的缓存样本沿用原计费规则。

- OpenAI 的输入包含缓存读取。有独立读取价时从计费输入中扣除已读缓存，再按缓存价计费。Anthropic 的输入已排除缓存读取，仅在指定读取价时加收缓存读取费。Claude 写入按时长独立配置。
- Claude 可设置 `cacheWrite5mPrice` 和 `cacheWrite1hPrice`，分别对应 models.dev 的 `cache_write` 和 `cache_write_1h`。留空时阶梯继承对应基础价，基础价也留空则该时长不收费。明确为 0 表示免费。只有与总量一致的 1 小时写入才按长缓存价结算，未说明时长或明细冲突时按 5 分钟处理。账单分别显示两类写入的计费数量、单价和费用。
- 审计明细的 `inputTokens` 保留上游值。拆分计费时 `inputCost` 只包含普通输入，`cacheReadUnitPrice`、`cacheReadCost` 分别记录缓存读取单价和倍率前费用。只修改网关结算，订阅额度由上游独立计算。
- 手工迁移的数据库在 032 之后依次执行 [033_cache_read_pricing.sql](scripts/mysql/033_cache_read_pricing.sql) 和 [034_claude_cache_pricing.sql](scripts/mysql/034_claude_cache_pricing.sql)。自动迁移使用已有的 GORM 模型。完成所有实例升级后再设置新费率，历史账单保持原样。

#### 分组计费倍率

管理员在「供应商分组 → 编辑 → 模型计费倍率」设置 `priceMultiplier`，范围为 0.000001 至 100，最多 6 位小数。新建时默认 1×，更新时省略保留原值。倍率只由网关读取，调用方不能通过推理请求指定。倍率不改变渠道并发、粘性会话、原始 Token 统计或近期用量调度分数。

- 先按照实际路由目标匹配全局费率，再按原有上下文阈值选档。分组倍率同时作用于普通输入、缓存读写和输出单价。没有匹配规则的模型费用仍为零。查价服务出错时，请求会在向上游发送之前失败。
- `实际扣费 = (计费输入 Token × 输入单价 + 单独计价的缓存读取 Token × 缓存读取单价 + 各时长写入 Token × 对应写入单价 + 输出 Token × 输出单价) ÷ 1,000,000 × 分组倍率 + 工具费用`。使用十进制计算，合计后四舍五入至美元小数点后 8 位。例如模型基础费用 $0.30、分组 0.6×、工具 $0.01，最终扣费 $0.19。
- 分组倍率在鉴权时确定，基础费率、阶梯和工具单价在确定路由后固定。故障转移和长流沿用本次报价，WebSocket 新一轮会重新取价。后台 Responses 将快照持久化，重启后仍按原价结算。升级前已创建且没有快照的后台任务沿用 1× 和结算时的基础费率。
- 普通请求异步结算。钱包余额、扣费流水、仍存在的密钥累计用量和审计记录同一事务提交，后台任务的终态标记也在同一事务。已删除的 Key 不会重建。审计详情按请求快照展示输入费用、输出费用、基础费用、倍率、工具费用和实际扣费，旧记录不补算。
- 分组卡片的近 1、5、24 小时实际消费从已提交的用量日志汇总，包含工具费用，按入账时间计入 Redis 快照。价格页展示各分组的实际 Token 单价，工具另计。旧接口 `GET /api/user/models-with-pricing?providerGroupId=2` 返回该组报价，未指定组时按模型优先返回已获授权的默认组报价，否则取首个可用组，并返回对应的组 ID 和倍率。

**权限变更**会在下次请求及 WebSocket 下一轮生效。后台登录会话同样复核用户状态和角色。撤销授权或停用分组后，相关密钥返回 403。历史 Responses 和 WebSocket 续接必须仍有原分组、原渠道和模型权限。已开始执行的请求沿用原租约，后台结算沿用原分组。默认组不能停用或删除，有密钥或路由、负载均衡配置引用的组不能删除。

**分组并发**按当前分组所有密钥和模型的在途推理请求合计，0 表示不限。开启 `scheduler.concurrency.enabled` 时，Redis 同时检查用户、网关密钥、供应商分组、渠道和共享上游账号的并发上限，整组满载返回 429。分组间的粘性会话相互隔离。同一渠道加入多个分组后，其渠道和共享账号名额仍跨组共用。

| 接口 | 用途 |
| --- | --- |
| `GET /api/admin/provider-groups`、`POST /api/admin/provider-groups` | 查看或创建分组。`accessMode` 取 `public` 或 `exclusive`。兼容旧客户端，创建时省略此字段按专属组处理。列表只返回人数 `userCount`，不返回全部用户 ID |
| `PUT /api/admin/provider-groups/:id`、`DELETE /api/admin/provider-groups/:id` | 更新或删除。省略 `accessMode` 保留原类型。省略 `allowedModels`、`providerIds` 会保留相应名单，传 `[]` 清空。旧版 `userIds` 全量替换仅适用于专属组 |
| `GET /api/admin/provider-groups/:id/users?q=alice&page=1&pageSize=20&grantedOnly=true` | 按用户名或 ID 分页查询专属组成员，省略 `grantedOnly` 时包含未授权用户 |
| `PATCH /api/admin/provider-groups/:id/users` | 用 `{"addUserIds":[2],"removeUserIds":[3]}` 增量调整专属组授权，单次最多 1024 人 |
| `GET /api/admin/provider-groups/load` | 获取实时并发、健康数、近期用量 |
| `GET /api/admin/users/:id/provider-groups` | 返回账号状态、公开组限制、显式授权 `providerGroupIds` 和实际可用组 `availableGroupIds` |
| `PUT /api/admin/users/:id/provider-groups` | `{"restrictPublicGroups":false,"providerGroupIds":[2]}` 自动开放公开组并授权专属组 2。限制设为 `true` 或省略时，数组表示完整白名单，空数组撤销全部 |
| `PUT /api/admin/api-keys/:id/provider-group` | 用 `{"providerGroupId":2}` 修改单把密钥的分组 |
| `GET /api/user/model-catalog` | 获取按授权分组组织的可用模型及其报价，不含上游渠道和路由目标 |
| `GET /api/admin/model-catalog` | 获取已启用分组内的模型和实际计费目标，供管理员核对费率覆盖 |
| `GET /api/user/provider-groups`、`GET /api/user/models?providerGroupId=2` | 查看个人可用分组及组内模型。省略分组时返回所获授权组的模型并集 |
| `POST /api/user/api-keys`、`PUT /api/user/api-keys/:id` | 通过 `providerGroupId` 选组。创建时省略字段需要拥有默认组授权，编辑时省略则保留原组 |

**升级**时先停止旧版本写入，统一更新所有网关实例及 `web/admin/dist`。启动时自动迁移，手工迁移请在 024 之后依次执行 [025_provider_groups.sql](scripts/mysql/025_provider_groups.sql)、[026_group_pricing.sql](scripts/mysql/026_group_pricing.sql)、[027_group_access.sql](scripts/mysql/027_group_access.sql) 和 [028_request_concurrency.sql](scripts/mysql/028_request_concurrency.sql)，每个脚本只执行一次。026 将存量分组初始化为 1×，Key 已用金额精度升级为 8 位小数。从未启用过分组的库首次升级时，原有渠道、密钥和历史响应引用归入公开默认组。已启用分组的库升级到 027 时，仅原默认组变为公开组，其他组保留专属授权。原来未获默认组授权的用户自动开启公开组限制，继续只使用原有白名单。重启不会恢复已撤销的权限。**升级后新建渠道必须显式加入分组才可供密钥使用**。若要隔离资源，记得从默认组移除专用渠道或撤销相应用户的默认组权限。

### 用户与密钥并发

「用户管理 → 编辑」设置用户总上限。「系统密钥管理 → 并发上限」设置单把密钥的管理员上限。「我的 API 密钥」支持在创建和编辑时设置持有人上限。所有上限取 0 到 1,000,000 的整数，0 仅表示当前这一项不限。升级时这三项默认均为 0。

- 用户并发在同一用户的全部密钥、模型、协议和供应商分组之间共享。单把 Key 按数据库 ID 计数，取管理员与持有人上限中较小的非零值。密钥更名或换组不重置正在使用的名额。
- 例如用户总上限 5，Key A 管理员限 2、持有人限 3，Key B 限 4。A 占用 2 个名额时，B 最多还能用 3 个。各密钥没有预留名额，仍需同时满足分组、渠道和共享账号上限。
- HTTP 鉴权和 WebSocket 每轮从数据库读取配置。推理请求在选定候选渠道后用一次 Redis Lua 操作检查全部限制，任一项满载则不占用其他名额。用户、密钥、分组任一满载立即返回 429，类型为 `rate_limit_error`，审计记录对应原因。渠道或上游共享账号满载可按原策略换渠道。网关本地拒绝没有上游用量，不计费。
- 计数按网关正在执行的上游请求计算，包含转发到上游的输入计数与压缩请求。后台响应的创建请求结束后释放，后续轮询、历史管理、模型目录及空闲 WebSocket 不占名额。同节点重试复用租约，跨渠道重试先释放再申请。降低上限时在途请求继续执行。超限的新请求不会排队，客户端可在名额释放后重试。
- 共用 `scheduler.concurrency.enabled` 总开关。关闭时保留配置和可用的统计。开启且任一必需限制生效时，Redis 不可用返回 503。请求租约按用户和密钥的数字 ID 存储，Redis 键不包含密钥明文。即使配置为 0 也会在 Redis 可用时记录当前占用，便于从不限改为有限。
- 负载面板每 5 秒刷新，统计有短暂延时，实际准入由 Redis 当次检查决定。`available=false` 或 `inFlight=null` 表示不能读取实时占用。多实例部署需先统一升级所有实例，待旧请求结束后再启用新限制。

| 接口 | 作用 |
| --- | --- |
| `PUT /api/admin/users/:id` | `{"maxConcurrency":5}` 设置用户总上限，省略则保留原值 |
| `PUT /api/admin/api-keys/:id/concurrency` | `{"maxConcurrency":2}` 仅修改该密钥的管理员上限 `adminMaxConcurrency` |
| `POST /api/user/api-keys`、`PUT /api/user/api-keys/:id` | 密钥设置中增加 `maxConcurrency`。编辑时省略保留原值，持有人不能改写管理员上限。省略 `quota` 或 `expiresAt` 时保留已有值，显式传 `null` 清除对应限制 |
| `GET /api/admin/users/load`、`GET /api/admin/api-keys/load` | 按 ID 返回用户或密钥自身的并发上限和在途量 |
| `GET /api/user/api-keys/load` | 仅返回当前用户总并发和本人各把密钥并发 |

### 实时请求速率（RPM）

网关提供最近 60 秒的实时请求速率。管理员可查看全网关 RPM，普通用户查看自己所有 API Key 合计的 RPM，用户管理列表也会展示各用户 RPM。RPM 统计进入网关调度的推理轮次，包含调度准入拒绝和上游失败，不会重复计算故障转移或内部重试。模型目录、鉴权失败、Responses 查询与取消、后台轮询及 Token 计数不计入。RPM 用于观测，不作为限流策略。

| 接口 | 作用 |
| --- | --- |
| `GET /api/admin/traffic` | 返回全局 RPM、窗口秒数和可用状态 |
| `GET /api/user/traffic` | 返回当前用户 RPM、窗口秒数和可用状态 |
| `GET /api/admin/users/load` | 用户负载项附带 `rpm`，与用户并发负载一起返回 |

RPM 每 5 秒刷新。Redis 不可用时返回 `available=false` 且 `rpm=null`，不会显示成 0 或中断推理请求。RPM 与历史 Usage 统计和当前在途并发分别表示请求速率、累计用量和正在执行的请求数。

### 单次请求输出速度

「使用记录」「审计日志」和仪表盘近期调用显示**端到端 TPS**（t/s，Token/秒）。`GET /api/user/usage-logs` 和 `GET /api/admin/usage-logs` 按单条记录返回以下指标：

- `outputTokensPerSecond`：`输出 Token 总数 × 1000 ÷ 总耗时（毫秒）`，包含首字等待和推理时间，流式、非流式均可计算。后台任务按记录的耗时计算，可能包含排队、轮询等待。失败、取消、本地拒绝、无有效输出或耗时、仅有分块估算或早期用量（`outputTokensReported: false`）的请求不显示速度。
- `reasoningTokens`：上游明确报告的推理 Token，已包含在总输出中，不重复计费。`0` 表示明确报告为零，未报告或数据异常时省略。
- `decodeTokensPerSecond`：详情中的**流式生成速度（估算）**。有推理明细时，按 `(总输出 − 推理 Token − 1) ÷ 首末非推理输出间隔（秒）` 计算；未拆分时按全部输出和对应的首末间隔估算。首段输出到达时首个 Token 已生成，所以减一。仅使用正常结束的在线流；至少需要两个对应的 Token 和两次有效输出，首末间隔至少 1 毫秒。心跳和结束帧不延长间隔，缓冲等因素仍可能影响估算。

例如，某请求总耗时 100 秒，输出 5,500 个 Token，其中 4,400 个为推理 Token，首末非推理输出相隔 20 秒。端到端 TPS 为 `5500 ÷ 100 = 55 t/s`，生成速度估算为 `(5500 − 4400 − 1) ÷ 20 = 54.95 t/s`。

没有有效样本时接口省略对应字段，详情显示 `—`。历史记录没有 `outputTokensReported` 标记，按已存输出量和耗时估算端到端 TPS，不沿用旧流式速度，也不回填账单。手工迁移环境在 [038_usage_output_speed.sql](scripts/mysql/038_usage_output_speed.sql) 后执行 [039_usage_reasoning_tokens.sql](scripts/mysql/039_usage_reasoning_tokens.sql)；自动迁移环境由 GORM 添加字段。

### 平台用量趋势

管理员在「仪表盘 → 平台概览」查看已入库的请求量、Token 用量和缓存命中率。顶部累计指标覆盖全部历史记录，时间选择器只影响趋势图。点击「查看时段明细」可按相同的起止时间打开审计日志。

`GET /api/admin/dashboard/trend?period=24h` 按请求时间从 MySQL 的 `usage_logs` 聚合。可选时段为 `1h`、`24h`（默认）和 `7d`，分别每 3 分钟、1 小时和 6 小时统计一次。返回的 `points` 按时间升序覆盖 `[from, to)`，每段长度为 `stepSeconds` 秒。延迟结算的请求入库后，刷新即可在原请求时段看到。

时段缓存命中率用各段的 `cacheReadTokens` 总和除以 `cacheInputTokens` 总和。未报告缓存读取量的请求仍计入总用量，无有效输入的时段在缓存率图中留空。平台趋势可独立于 Prometheus 使用。「运行监控」沿用采样数据，适合排查实时故障。

### 渠道用量

管理员可在「提供商管理」和「OAuth 凭据」点击每行的今日用量。列表每分钟批量刷新一次，使用浏览器本地零点至当前时间。详情支持今天、昨天、近 7 天、近 30 天和自定义时段。可按模型、用户、API 密钥或分组查看请求数前 20 项，点击明细项可带着相同的时间和筛选条件打开审计日志。

- **渠道与分组**按请求开始时间及当时的 ID 汇总已入库记录。渠道改名不会拆分历史。请求只计入最终渠道一次，排除未选中渠道和本地准入拒绝。429 表示请求的最终状态，前序失败后切换成功的请求计作成功并标记有切换。调度中的 1h、5h 和 24h 快照沿用入账时间和加权规则，渠道自身与共享并发组分别展示。
- **当前订阅账号**按请求当时记录的订阅归属合并渠道，Claude 同时区分组织。缺少账号 ID 时使用对应渠道的授权绑定。更换绑定不会把历史请求移到新账号。同一账号下的多个渠道会看到相同的账号合计，不能再次相加。上游提供有效重置时间时，可从重置时间分别回推 5 小时或 7 天查看本轮已入库请求。上游额度还可能包括网关外的用量。
- **缓存与费用**按 Token 加权计算命中率。Claude 的缓存读写各计入总输入一次，OpenAI 的读取量已包含在输入中。无法拆分缓存的输入单列。用户费用来自已记录的计费金额。渠道高级设置中的采购倍率可留空，填写后按请求时的标准模型费用乘以采购倍率，再加工具费估算采购成本。仅当所有已计价请求都有估算时才显示采购成本与毛利。固定订阅费可在账号详情中输入所选时段的分摊金额临时测算，不保存、不改变扣费。

「用量排行」支持渠道、分组、用户、API 密钥与客户端 IP，可按请求数、总 Token、普通输入、缓存命中率、用户费用或错误数降序排列。用户、密钥和 IP 维度保留全部审计请求，可能包含本地拒绝。

| 管理员接口 | 用途 |
| --- | --- |
| `GET /api/admin/usage/channels` | 批量返回时段内有请求的渠道 |
| `GET /api/admin/usage/channels/:id` | 汇总，追加 `/trend` 查看分时趋势 |
| `GET /api/admin/usage/channels/:id/breakdown` | 按 `dimension=model`、`user_id`、`api_key_id` 或 `provider_group_id` 分解，账号范围另支持 `channel_id` |
| `GET /api/admin/usage/leaderboard` | 支持 `dimension=channel_id` 和 `provider_group_id`，`sort` 可用 `requests`、`tokens`、`uncached`、`cache`、`cost`、`errors` |

渠道接口可传带时区的 RFC3339 时间 `from` 和 `to`，按 `[from, to)` 查询，最长 366 天。省略时从网关本地零点算起。单渠道接口传 `scope=account` 时按当前绑定的订阅查询。管理员审计列表与汇总支持 `channelId` 精确筛选、`accountChannelId` 解析当前账号和 `attributed=1` 排除未归属的记录。

手工迁移环境在 034 后执行 [035_channel_usage.sql](scripts/mysql/035_channel_usage.sql)。自动迁移环境由 GORM 添加字段和索引。已有渠道 ID 的旧记录可直接查询，历史订阅归属和采购价不回填。

### 服务重启

停机时 `/health/ready` 和新的 `/v1/` 请求返回 503，已有 Responses WebSocket 收到 `1012 Service Restart`。Codex 是否自动重试取决于客户端策略。SSE 和 WebSocket 断线后不能从中断处续传。

### 渠道并发与粘性会话

API Key 和 OAuth 渠道共用调度器。多实例部署应使用同一套 MySQL、Redis 数据库和调度配置。独立部署请使用不同 Redis 数据库。启动时 GORM 自动增加字段和共享并发组表，手工升级请在 022 之后依次执行 [023_channel_scheduler.sql](scripts/mysql/023_channel_scheduler.sql)、[024_sticky_usage.sql](scripts/mysql/024_sticky_usage.sql)、[025_provider_groups.sql](scripts/mysql/025_provider_groups.sql)、[026_group_pricing.sql](scripts/mysql/026_group_pricing.sql)、[027_group_access.sql](scripts/mysql/027_group_access.sql) 和 [028_request_concurrency.sql](scripts/mysql/028_request_concurrency.sql)，再切换所有实例。

管理员可在「系统设置 → 粘性会话与调度」直接管理全局默认值和各策略组开关，地址为 `/settings?tab=scheduler`。「负载均衡」顶部也有快捷入口。组开关立即保存，其他设置需点击「保存设置」。配置保存在 `system_settings`，优先于 YAML 初始值。默认启用全局开关，已有策略组仍需逐组开启。使用内置后台时需部署最新的 `web/admin/dist` 和 Go 服务。

1. 在「提供商管理」设置渠道并发上限。0 表示渠道自身不限，已有渠道默认为 0。Redis 可用时，后台新建订阅渠道会预填 2，保存前可修改。
2. 多个渠道需要共享总额度时，在「负载均衡」创建共享并发组，再在各渠道选择该组。渠道上限和组上限必须同时满足，额度跨模型、跨策略组累计。手动选组会覆盖 OAuth 自动分组。被渠道引用的并发组无法删除。
3. 在「负载均衡」新建或编辑策略组，选择成员、权重和优先级，按需打开粘性会话。需要根据近期消耗分配新会话时，选择「最低近期用量」。模型可填完整名称或以 `*` 结尾的前缀，如 `gpt-4*`。有历史引用时优先回到原渠道，其他请求按上面的分组规则调度。
4. Codex 客户端的 `session-id` 可直接识别。其他调用方可在同一会话的每次推理请求中提供相同的 `X-Gateway-Session-Id`，不同会话使用不同值。浏览器跨域预检允许该头。

```sh
curl http://localhost:8081/v1/chat/completions \
  -H "Authorization: Bearer $AI_GATEWAY_API_KEY" \
  -H "Content-Type: application/json" \
  -H "X-Gateway-Session-Id: project-42-chat-1" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"你好"}]}'
```

会话标识依次读取 `X-Gateway-Session-Id`、`X-Session-Id`、`Session-Id`、`Session_id`、`Conversation_id`，单值最多 256 字节。网关按用户、供应商分组、API Key、入口协议、模型和策略组隔离会话，Redis 使用摘要，审计日志不写原始会话标识，调度头不会传给上游。默认没有标识时走普通调度。可在系统设置中开启 `promptCacheKey` 或 `apiKeyFallback` 作为后备，开启 `prefix` 将粘性用于匹配多个渠道的前缀路由。绑定复用渠道，调用方仍需按协议提供上下文。

| 设置 | 行为 |
| --- | --- |
| `stickyTTL` | 单位秒，0 继承全局时长，默认 30 分钟，最长 7 天。首次请求预占会话，成功或流式有效输出后确认，命中成功后续期 |
| `stickyMaxLifetime` | 单位秒，留空继承全局值，0 不限制，默认 2 小时。从首次成功绑定算起，续期不能越过上限。到期后下一个可迁移请求重新选路，有可能再次选中原渠道 |
| `stickyScope` | 默认 `session`。按线程 `thread` 优先读取 `thread-id` 或 `x-thread-id`，缺失时回退到会话标识。按密钥 `api_key` 在同一用户、密钥、模型、协议、策略组内共享 |
| `stickyMode=soft` | 原渠道满载时借用其他可用渠道，保留原绑定。默认模式 |
| `stickyMode=strict` | 原渠道满载时立即返回 429。渠道不可用或账号变更时允许重新选择 |
| `least-connections` | 优先选择当前并发数较少的渠道，相同时轮询 |
| `least-utilization` | 比较渠道与共享上限的较高占用比例，相同时轮询。无上限渠道用 `当前并发 / (当前并发 + 1)` 参与比较 |
| `least-usage` | 已绑定请求优先沿用原渠道。新会话或需要重新选路时，综合近 5 小时加权用量（50%）、近 1 小时加权用量（30%）和并发使用率（20%），优先使用低分渠道，同分时轮询 |

「最低近期用量」默认按普通输入 × 1、缓存读取 × 0.1、输出 × 4 计算，权重可在系统设置调整。OpenAI 的缓存读取从输入中扣除后单独计算，Anthropic 的缓存写入计入普通输入。每个窗口分别取渠道与其共享组或账号用量的较大值，除以成员权重，再按候选池最大值归一化。调度分数不改变计费，也不代表供应商剩余额度。

每 15 秒由一个实例从已提交的 MySQL 用量记录生成 Redis 快照，按 5 分钟分桶，覆盖当前和上一桶，每小时校准最近 24 小时数据。各窗口含当前未结束的时间桶。首次启动会从数据库重建快照。日志异步写入和快照刷新会造成短暂延迟。快照缺失或超过 45 秒未更新时，回退到最低并发使用率。提供商列表可展开查看近 1、5、24 小时的原始 Token 和有用量的请求次数。

未手动选组的 OAuth 渠道按厂商和账号 ID 自动共享最小的非零上限。无法取得账号 ID 的渠道只使用自身上限，需要共享时请手动选组。Claude 新授权会分开保存组织和账号 ID，历史组织标识可能要在刷新或重新授权后才能更新。

网关用 Redis Lua 原子申请并发名额。租约默认 60 秒，每 20 秒续租，单次 Redis 操作超时默认 100 毫秒。普通请求占用到上游响应读取结束，SSE 占用到终态、超时或取消，WebSocket 按每轮推理计数。后台 Responses 的创建调用占用到上游返回，之后异步生成和轮询不占用推理连接名额。模型探测、凭据刷新和历史资源管理不计入并发。

- 历史会话和固定路由始终遵守原渠道绑定。所有可用渠道满载时返回 429，跳过满载渠道不消耗上游故障转移次数，也不会触发渠道冷却。
- Redis 不可用时，粘性和负载统计降级。没有可用的不限额渠道时，受限请求返回 503。受限长流无法续租时，网关在租约到期前取消上游。进程退出后，未释放名额由租约到期回收。启动时 Redis 不可用且未开启全局限流的实例，恢复 Redis 后需重启以重新接入。
- 「提供商管理」每 5 秒更新并发数、共享用量、会话数和健康状态。审计详情显示粘性命中、调度耗时、跳过满载渠道次数和上游故障转移次数。配置变更对后续请求生效，已执行的请求沿用原租约。
- 管理员可用 `GET/PUT /api/admin/settings/scheduler` 读取和更新全局设置，用 `PUT /api/admin/load-balance-groups/:id/sticky` 单独提交 `{"enabled":true}` 切换组开关。编辑组时 `stickyScope` 传空字符串继承，`stickyMaxLifetime` 传 -1 恢复继承，最大可设为 30 天。
- 管理接口支持 `GET /api/admin/providers/load`、`GET/POST /api/admin/concurrency-groups` 和 `PUT/DELETE /api/admin/concurrency-groups/:id`。提供商使用 `maxConcurrency`、`concurrencyGroupId`，传 0 可清除设置。策略组使用 `stickyEnabled`、`stickyMode`、`stickyTTL` 和 `members`。成员包含 `providerName`、`weight`、`priority`。更新时省略成员会保留原配置。

### 供应商请求头策略

在「提供商管理 → 编辑提供商 → 请求头设置」选择透传策略，保存后网关重新加载渠道。新建渠道默认自动识别，已有渠道继续使用最小透传。使用 GORM 自动迁移的部署会在启动时增加 `providers.header_policy`，手动迁移请执行 [019_provider_header_policy.sql](scripts/mysql/019_provider_header_policy.sql)。

| 策略 | 同协议推理请求的处理 |
| --- | --- |
| 最小透传 `minimal` | 仅保留原有的协议版本和 Beta 头 |
| 自动识别 `auto` | 根据客户端 UA 或 Codex 的 `originator` 选择对应的 Agent 白名单，未识别时采用最小透传 |
| Codex `codex` | 原生 Responses 额外透传已有的 `User-Agent`、`Originator`、`X-Client-Request-Id`、`X-Codex-Beta-Features` 和 `X-OpenAI-Subagent` |
| Claude Code `claude_code` | 原生 Messages 额外透传已有的 `User-Agent`、`X-App`、`X-Client-Request-Id` 和白名单内的 `X-Stainless-*` SDK 信息 |
| 自定义白名单 `custom` | 在最小透传基础上按名称选择客户端请求头，支持非敏感 `X-` 扩展，不支持通配符 |
| 锁定账号标识 `account_lock` | 仅适用于订阅 OAuth 渠道。保留渠道配置的客户端标识，同协议请求可透传协议和功能头 |
| 按客户端标识筛选 `official_only` | 仅适用于订阅 OAuth 渠道。原生协议及请求头符合对应客户端特征时才参与调度。负载均衡组可选择其他可用渠道 |

订阅 OAuth 渠道的 `auto` 策略为未识别的客户端使用渠道默认标识。客户端标识由请求方提供，只能用于路由筛选，不能证明客户端身份。访问控制仍依赖网关密钥和权限配置。

跨协议转换会丢弃客户端协议头和自定义透传头。客户端的密钥、Cookie、来源 IP、原始会话标识及工作区元数据头不会直接传到上游。原生 Codex OAuth 单独校验轮次状态并派生上游会话标识。自定义头策略不作用于 JSON 正文。

管理 API 创建或更新渠道时可以传入以下字段。更新时省略 `headerPolicy` 会保留原配置。

```json
{
  "headerPolicy": {
    "mode": "custom",
    "pass": ["User-Agent", "X-Client-Request-Id"],
    "set": [{"name": "X-App-Name", "value": "AI-Gateway"}]
  }
}
```

固定值 `set` 适用于所有策略，优先于同名客户端头，模型探测也使用固定值。只填写非敏感信息，固定值以明文保存且管理员可见。渠道凭据和传输控制头由网关设置。规则合计最多 32 条，固定值每项最多 2 KB，总计最多 16 KB。

上游 401、403 仍映射为网关 502，避免与本地鉴权失败混淆。审计详情保留上游 HTTP 状态和脱敏分类，不保存上游错误正文。

### OpenAI Responses API

`POST /v1/responses` 与原有入口共用网关密钥、IP 和模型白名单、余额检查、模型别名、负载均衡及用量统计。用网关签发的密钥设置环境变量 `AI_GATEWAY_API_KEY`，再将示例中的模型替换为可用模型或路由别名。

```bash
curl -N http://localhost:8081/v1/responses \
  -H "Authorization: Bearer $AI_GATEWAY_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4o",
    "instructions": "请用中文简短回答。",
    "input": "什么是 AI 网关？",
    "store": false,
    "stream": true
  }'
```

去掉 `stream` 即可获取 JSON 响应。流式调用按 SSE 事件类型读取增量，用 `response.completed` 确认成功，单独处理 `response.incomplete`、`response.failed` 和 `error`。Responses 不发送 Chat 的 `[DONE]`。

#### 配置上游接口

在「提供商管理」中编辑 OpenAI 渠道，Base URL 应包含版本路径（如 `https://api.openai.com/v1`），不要附带接口名。根据上游实际支持的接口选择 `openaiProtocol`。

| 上游接口 | Responses 客户端 | Chat 或 Messages 客户端 |
| --- | --- | --- |
| 自动 `auto`（默认） | 原生 Responses | Chat Completions |
| 仅 Chat Completions `chat_completions` | 转为 Chat Completions | Chat Completions |
| 仅 Responses `responses` | 原生 Responses | 转为 Responses |

Anthropic 渠道始终调用 Messages。自动模式按入口选择协议，不探测上游，也不会在失败后重放到其他接口。审计日志分别显示入口协议和实际调用协议。启动时 GORM 会自动添加字段，不使用自动迁移的旧库可按需依次执行 [016_openai_protocol.sql](scripts/mysql/016_openai_protocol.sql) 和 [017_response_refs.sql](scripts/mysql/017_response_refs.sql)。

#### 压缩上下文、统计输入和查询历史

这三个接口需要上游原生支持对应的 Responses 接口。仅 Chat Completions 和 Anthropic 渠道返回 HTTP 400。模型别名和密钥权限与生成接口一致。

| 接口 | 用法 | 网关计费 |
| --- | --- | --- |
| `POST /v1/responses/compact` | 传入 `model` 和 `input`，也可使用已保存的 `previous_response_id`。将完整的 `output` 按原顺序传给下一次请求 | 仅按本次压缩返回的 `usage` 计费，跳过历史工具调用 |
| `POST /v1/responses/input_tokens` | 返回 `input_tokens`，支持携带工具定义。有限定模型的密钥须提供模型或可访问的历史响应 ID | 只计数，不扣款 |
| `GET /v1/responses/{id}/input_items` | 查询通过本网关保存的响应输入。支持 `after`、`limit`（1–100）、`order`（asc/desc）和重复的 `include[]` | 不重复计费 |

压缩和计数使用非流式 JSON 请求。引用已有响应时，网关检查用户、密钥和模型权限，并回到原渠道。以下示例使用 OpenAI Python SDK，`AI_GATEWAY_MODEL` 为已配置的模型 ID 或别名。

```python
import os
from openai import OpenAI

client = OpenAI(base_url="http://localhost:8081/v1", api_key=os.environ["AI_GATEWAY_API_KEY"])
model = os.environ["AI_GATEWAY_MODEL"]
history = [{"role": "user", "content": "请总结本次项目讨论。"}]
count = client.responses.input_tokens.count(model=model, input=history)
print(count.input_tokens)

# 在历史接近上下文上限前执行压缩
window = client.responses.compact(model=model, input=history)
response = client.responses.create(
    model=model,
    input=[*window.output, {"role": "user", "content": "列出下一步行动。"}],
    store=True,
)
page = client.responses.input_items.list(response.id, limit=10, order="asc")
print(len(page.data))
```

#### 推理超时和 SSE 保活

「提供商管理」里的 `timeoutMs` 按毫秒生效。非流式请求的总等待时间包含连接、重试和读取正文。流式请求分别计时，持续有输出时没有固定的总时长限制。未设置有效渠道超时时回退到 120 秒。示例中的三个字段位于 `config/config.yaml` 已有的 `http` 节点下。

```yaml
http:
  firstTokenTimeout: 0s
  streamIdleTimeout: 0s
  sseHeartbeat: 15s
```

- `firstTokenTimeout` 从发起上游请求起算，包含连接和等待响应头的时间。`streamIdleTimeout` 在有效文本、推理、工具参数等输出后重新计时。两个值为 `0s` 时各自继承渠道的 `timeoutMs`，正值会覆盖所有渠道对应的等待时间。
- Chat Completions、Messages 和 Responses 在收到上游响应头后开始 SSE。下行空闲时默认每 15 秒发送一次 `: keep-alive` 注释帧。心跳不刷新上游的输出计时，也不参与首 token 统计或计费。
- 上游响应头返回前超时会收到 HTTP 504。已开始的流通过协议错误事件结束，审计记录为 504。客户端断开时网关取消本轮转发，已登记的后台任务仍由轮询器接管。
- `http.writeTimeout` 限制下行写入时间。使用反向代理时，关闭 SSE 缓冲，并将代理读超时设为大于首个响应头的预期等待时间和心跳间隔。

#### Codex CLI

在 Codex 的 `config.toml` 中配置自定义提供商。将 `model` 换成网关允许的模型 ID。通过环境变量传入网关密钥，避免将密钥写进配置文件。

```toml
model_provider = "ai_gateway"
model = "gpt-4o"
# 仅 Chat 或 Anthropic 渠道需要禁用 OpenAI 内置搜索
web_search = "disabled"

[model_providers.ai_gateway]
name = "AI Gateway"
base_url = "http://localhost:8081/v1"
env_key = "AI_GATEWAY_API_KEY"
wire_api = "responses"
supports_websockets = true
```

#### 保存响应与后台任务

普通请求默认 `store: false`。仅在原生 Responses 渠道上，显式传入 `store: true` 后可以通过响应 ID 续接或管理。内容保存在上游，网关仅保存归属、渠道、模型和结算所需的元数据。网关默认每小时清理创建已超过 30 天且完成结算的登记记录，上游实际保留时间可能更短。

| 操作 | 请求 |
| --- | --- |
| 保存响应 | `POST /v1/responses`，设置 `store: true` |
| 续接 | 再次创建响应，提供上次的 `previous_response_id` 和本轮 `input`。需继续保存时再次设置 `store: true` |
| 提交后台任务 | 创建时设置 `background: true`，默认开启存储，支持同时设置 `stream: true` |
| 查询结果 | `GET /v1/responses/{id}` |
| 取消后台任务 | `POST /v1/responses/{id}/cancel` |
| 删除已结束的响应 | `DELETE /v1/responses/{id}` |

所有操作使用创建响应时的网关密钥。续接须使用原模型 ID 或原别名。更换上游地址、密钥、协议或停用渠道可能使旧响应无法访问，请先处理未结算的任务。查询和取消不重复计费。默认启动时立即轮询，之后每 5 秒检查一次，每个实例每轮最多领取 16 条到期记录。未结束的任务在 30 秒租约到期后可再次领取。任务终态、钱包扣款、密钥用量和审计日志通过一个数据库事务提交。

```bash
# 将模型名换成支持后台任务的模型
curl http://localhost:8081/v1/responses \
  -H "Authorization: Bearer $AI_GATEWAY_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"YOUR_MODEL","input":"写一份项目计划","background":true}'

# 将 RESPONSE_ID 设置为上一步返回的 id
curl "http://localhost:8081/v1/responses/$RESPONSE_ID" \
  -H "Authorization: Bearer $AI_GATEWAY_API_KEY"
```

#### 周期任务配置

在 [config/config.yaml](config/config.yaml) 顶层调整 `jobs` 和 `responses`，重启服务生效。旧配置未填写的字段使用下表默认值。

| 任务 | 配置项 | 启用 | 启动时执行 | 周期 | 单轮超时 |
| --- | --- | --- | --- | --- | --- |
| 轮询上游并结算 | `jobs.responsePoll` | 是 | 是 | 5s | 25s |
| 清理已结束的响应记录 | `jobs.responseCleanup` | 是 | 否 | 1h | 5m |

每项可配置 `enabled`、`runOnStart`、`interval` 和 `timeout`。两个任务独立运行。同一实例上的同名任务串行执行，上一轮运行期间错过的触发不会补跑。关闭自动轮询后，客户端主动查询和取消仍会尝试结算，建议至少保留一个启用轮询的实例。

- `responses.batchSize` 默认为 16，控制每轮的领取数量和最大查询并发数。
- `responses.leaseDuration` 默认为 30s，不能短于整轮轮询超时。多实例共享数据库租约。
- `responses.queryTimeout` 默认为 15s，限制单个上游查询，仍受整轮超时和渠道超时约束。
- `responses.retention` 默认为 720h，从记录创建时算起。超过保留期后无法通过 API 读取，未结算记录会保留供轮询器继续处理。清理仅删除网关本地元数据。

#### WebSocket

客户端连接 `ws://localhost:8081/v1/responses`，在握手中携带同样的 Authorization 请求头。生产环境使用 `wss://` 并在反向代理上开启 WebSocket 转发。发送文本帧即可创建一轮请求。

```json
{"type":"response.create","model":"gpt-4o","input":"你好","store":false}
```

网关对每轮重新校验密钥和模型权限，复用上游 HTTP 流，逐个转发 JSON 事件。单连接按顺序处理请求，最长 1 小时。未保存时，可在同一连接上用最近一轮的 `previous_response_id` 续接，网关会在内存中拼接历史，历史和单帧上限均为 16 MiB。断线后请重新发送完整历史。暂不支持并行多路复用、断点重放、`conversation` 和 `item_reference`。后台任务请通过 HTTP 提交。

#### 内置工具费用

以下是 `config/config.yaml` 顶层的示例单价，单位为美元/次，按本地定价策略填写。默认未配置的工具单价为零。用 `make run-config` 启动以加载 YAML。

```yaml
responsesToolPrices:
  web_search_call: 0.01
  file_search_call: 0.0025
```

可配置 `web_search_call`、`file_search_call`、`image_generation_call`、`code_interpreter_call` 和 `mcp_call`。按上游最终 `output` 中标为 `completed` 的工具项计次，同一 ID 只算一次。普通函数调用不额外收费。用量 API 返回 `toolCalls` 和 `toolCost`，`cost` 已包含工具费用。固定单价不涵盖供应商按存储时长、容器或图片规格计算的差异。

#### 转换与用量限制

- 跨协议转换支持文本、图片 URL 和 Base64 图片、函数及命名空间工具、并行调用、文本工具结果和常用生成参数。Chat 支持 `text.format` 的 JSON 格式转换。推理档位、严格模式和结构化输出受上游能力限制。历史推理项不会转成普通消息。
- 原生 Responses 保留上游扩展字段。内置搜索等托管工具需要原生渠道，转换渠道遇到不支持的工具会返回 HTTP 400。使用共享上游账号时，应为不同信任范围的用户隔离上游项目及其文件等资源。
- 费用按模型的输入、输出和可选的缓存读写价结算。推理 token 已包含在输出中。流式请求以终态上报的用量为准，未收到用量时不按事件数推算费用。

### OpenAI Chat Completions 接口

```bash
# 访问 GPT 模型
curl http://localhost:8081/v1/chat/completions \
  -H "Authorization: Bearer sk-your-api-key" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4o",
    "messages": [{"role": "user", "content": "Hello!"}]
  }'

# 使用 OpenAI 格式访问 Claude 模型
curl http://localhost:8081/v1/chat/completions \
  -H "Authorization: Bearer sk-your-api-key" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "claude-3-5-sonnet-20241022",
    "messages": [{"role": "user", "content": "Hello!"}]
  }'

# 流式响应
curl http://localhost:8081/v1/chat/completions \
  -H "Authorization: Bearer sk-your-api-key" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4o",
    "stream": true,
    "messages": [{"role": "user", "content": "Tell me a story"}]
  }'
```

### Anthropic 兼容接口

```bash
# 访问 Claude 模型
curl http://localhost:8081/v1/messages \
  -H "x-api-key: sk-your-api-key" \
  -H "anthropic-version: 2023-06-01" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "claude-3-5-sonnet-20241022",
    "max_tokens": 1024,
    "messages": [{"role": "user", "content": "Hello!"}]
  }'

# 使用 Anthropic 格式访问 GPT 模型
curl http://localhost:8081/v1/messages \
  -H "x-api-key: sk-your-api-key" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4o",
    "max_tokens": 1024,
    "messages": [{"role": "user", "content": "Hello!"}]
  }'
```

### 高级功能

#### 工具调用 (Function Calling)

```bash
curl http://localhost:8081/v1/chat/completions \
  -H "Authorization: Bearer sk-your-api-key" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4o",
    "messages": [{"role": "user", "content": "What is the weather in Beijing?"}],
    "tools": [{
      "type": "function",
      "function": {
        "name": "get_weather",
        "description": "Get current weather",
        "parameters": {
          "type": "object",
          "properties": {
            "location": {"type": "string"}
          },
          "required": ["location"]
        }
      }
    }]
  }'
```

#### JSON 模式输出

```bash
curl http://localhost:8081/v1/chat/completions \
  -H "Authorization: Bearer sk-your-api-key" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "gpt-4o",
    "messages": [{"role": "user", "content": "List 3 colors"}],
    "response_format": {"type": "json_object"}
  }'
```

## 🏗️ 架构设计

### 分层架构

```
┌─────────────────────────────────────┐
│      Web Admin (React + TS)        │  前端管理界面
└─────────────────────────────────────┘
              ↓ HTTP
┌─────────────────────────────────────┐
│      API Layer (HTTP Handler)       │  HTTP 请求处理
│  - OpenAI Handler                   │  - 请求验证
│  - Anthropic Handler                │  - 参数解析
│  - Admin Handler                    │  - 响应格式化
└─────────────────────────────────────┘
              ↓
┌─────────────────────────────────────┐
│       Converter Layer               │  协议转换
│  - OpenAI ↔ Domain                  │
│  - Anthropic ↔ Domain               │
└─────────────────────────────────────┘
              ↓
┌─────────────────────────────────────┐
│       Service Layer                 │  业务逻辑
│  - Gateway Service (路由/转发)      │
│  - User Service (用户管理)          │
│  - Auth Service (认证授权)          │
│  - Wallet Service (钱包管理)        │
│  - Usage Service (使用统计)         │
└─────────────────────────────────────┘
              ↓
┌─────────────────────────────────────┐
│      Repository Layer               │  数据访问
│  - DAO ↔ Domain 转换                │
│  - 数据库 CRUD                       │
└─────────────────────────────────────┘
              ↓
┌─────────────────────────────────────┐
│      Providers Layer                │  LLM 提供商
│  - OpenAI Provider                  │
│  - Anthropic Provider               │
└─────────────────────────────────────┘
```

### 核心组件

- **Domain Layer**: 领域模型，协议无关的统一数据结构
- **Converter**: 协议转换器，处理不同 API 格式之间的转换
- **Gateway Service**: 核心路由逻辑，负责选择提供商和转发请求
- **Repository**: 数据访问层，封装数据库操作
- **Provider**: 提供商适配器，封装与 LLM 服务的交互

## 📁 项目结构

```
ai-gateway/
├── cmd/
│   └── server/              # 应用入口
│       └── main.go
├── config/                  # 配置
│   ├── config.go            # 配置结构定义
│   └── config.yaml          # 配置文件
├── docs/                    # 文档
│   ├── design.md            # 设计文档
│   ├── requirements.md      # 需求分析
│   └── template.md          # 代码模板
├── internal/
│   ├── api/http/            # HTTP 层
│   │   ├── ginx/            # 网关错误码与 HTTP 响应映射
│   │   ├── handler/         # 请求处理器
│   │   │   ├── openai.go    # OpenAI 接口
│   │   │   ├── anthropic.go # Anthropic 接口
│   │   │   ├── admin.go     # 管理接口
│   │   │   ├── auth.go      # 认证接口
│   │   │   └── user.go      # 用户接口
│   │   ├── middleware/      # 中间件
│   │   │   ├── api_key_auth.go # 密钥鉴权
│   │   │   ├── jwt.go       # 登录和账号状态校验
│   │   │   ├── cors.go      # CORS
│   │   │   └── logger.go    # 日志
│   │   └── server.go        # HTTP 服务器
│   ├── converter/           # 协议转换器
│   │   ├── openai.go
│   │   └── anthropic.go
│   ├── domain/              # 领域模型
│   │   ├── request.go       # 统一请求模型
│   │   ├── message.go       # 消息模型
│   │   ├── user.go          # 用户模型
│   │   ├── api_key.go       # API Key
│   │   ├── concurrency.go   # 用户与密钥生效上限
│   │   ├── pricing.go       # 请求报价和计费计算
│   │   ├── provider_group.go # 供应商分组与授权
│   │   ├── wallet.go        # 钱包
│   │   └── usage.go         # 使用记录
│   ├── errs/                # 错误定义
│   ├── integration/         # 跨层 MySQL 集成测试
│   ├── ioc/                 # 基础设施初始化
│   ├── job/                 # 周期任务和统一调度器
│   ├── pkg/                 # 内部通用包
│   │   ├── loadbalancer/    # 负载均衡
│   │   ├── redislease/      # 多资源原子租约、续租和会话绑定
│   │   └── upstreamproxy/   # 代理配置和连接池
│   ├── providers/           # LLM 提供商适配器
│   │   ├── provider.go      # Provider 接口
│   │   ├── openai/
│   │   └── anthropic/
│   ├── repository/          # 数据访问层
│   │   ├── cache/scheduling/ # 调度键、配置版本和用量快照
│   │   ├── dao/             # DAO 模型和事务
│   │   ├── user.go
│   │   ├── api_key.go
│   │   ├── wallet.go
│   │   ├── provider.go
│   │   ├── routing_rule.go
│   │   └── load_balance.go
│   └── service/             # 业务逻辑层
│       ├── catalog/         # 授权模型目录与分组报价
│       ├── gateway/         # 选路、粘性会话、准入和执行
│       ├── providergroup/   # 分组管理和授权
│       ├── user/            # 用户服务
│       ├── auth/            # 认证服务
│       ├── wallet/          # 钱包服务
│       └── usage/           # 结算和近期用量聚合
├── scripts/
│   └── mysql/               # 数据库迁移脚本
├── web/
│   └── admin/               # 管理后台前端
│       ├── src/
│       └── package.json
├── examples/                # 示例代码
├── go.mod
├── Makefile
└── README.md
```

## 🗄️ 数据库设计

### 核心表

- **users**: 用户表
- **bootstrap_steps**: 一次性初始化记录
- **api_keys**: API 密钥表
- **wallets**: 钱包余额表
- **wallet_transactions**: 钱包交易记录
- **usage_logs**: 使用记录表
- **providers**: LLM 提供商配置
- **provider_groups** 存储供应商分组、默认组、模型限制和并发上限
- **provider_group_members** 记录渠道所属分组
- **user_provider_groups** 记录专属组授权及受限用户的公开组白名单
- **routing_rules**: 路由规则
- **load_balance_groups**: 负载均衡组
- **load_balance_members**: 负载均衡成员
- **model_rates**: 模型费率配置

详细的表结构请参考 `internal/repository/dao` 中的模型和 `internal/ioc/db.go` 中的迁移列表。

## 🔧 开发

### 依赖管理

```bash
# 安装依赖
make setup
# 或
go mod tidy
```

### 调度和授权测试

`make test` 会运行竞态检测和进程内 Redis 测试。设置 `AI_GATEWAY_TEST_MYSQL_DSN` 后还会执行 MySQL 集成测试。请使用独立的测试实例，测试账号需要建库和删库权限。每个测试创建独立的临时库并在结束时删除。未配置 DSN 时依赖 MySQL 的用例会跳过。

```bash
go test -race -count=1 ./internal/pkg/redislease ./internal/repository/cache/scheduling ./internal/service/gateway ./internal/integration
```

### 代码格式化

```bash
make fmt
```

### 代码检查

```bash
make lint
```

### 构建

```bash
# 构建二进制
make build

# 构建前端
cd web/admin
npm run build
```

### 依赖注入

项目使用 Google Wire 进行依赖注入。新增周期任务时，在 `internal/job` 实现 `Name()` 和单次执行的 `Run(ctx)`，在 `cmd/server/ioc/job.go` 注册并配置调度参数。业务操作放在 Service 层，任务须响应上下文取消并等待本轮子任务结束。修改依赖后执行以下命令。

```bash
go generate ./cmd/server/ioc
```

## 🚢 部署

### 从 Docker Hub 在新服务器上部署

支持 Linux AMD64 和 ARM64。服务器需要 Docker 和支持 `up --wait` 的 Docker Compose v2 或更新版本。以下命令在空目录初始化独立的 MySQL、Redis 和网关，适用于全新安装。需要同时启用 Prometheus、Grafana、Loki 和 Tempo 时，将下方的 `init-compose.sh` 换成 `init-monitoring.sh`。已有实例请跳到「为服务器启用监控」。

```bash
mkdir ai-gateway-prod && cd ai-gateway-prod
image=rermrf/ai-gateway:20261225-6856796-1
docker pull "$image"
docker run --rm --network none --user "$(id -u):$(id -g)" \
  -v "$PWD:/out" "$image" sh /app/init-compose.sh "$image"
docker compose up -d --wait
curl -fsS http://127.0.0.1:8081/health/ready
```

镜像内的[初始化脚本](deploy/init-compose.sh)会写入 [compose.yaml](deploy/compose.prod.yaml) 和权限为 `600` 的 `.env`，遇到已有文件时停止。请安全备份 `.env`、数据库和计费卷。丢失 `PROVIDER_ENCRYPTION_KEY` 会导致已保存的 OAuth 凭据无法解密。首次登录使用 `admin`，在服务器终端执行 `docker compose logs ai-gateway | grep initial_admin_password` 获取初始密码，登录后立即修改。

默认只监听服务器的 `127.0.0.1:8081`，MySQL 和 Redis 不发布端口。可在服务器上配置 HTTPS 反向代理，或在自己的电脑上通过 `ssh -N -L 18081:127.0.0.1:8081 用户名@服务器` 转发，再打开 <http://127.0.0.1:18081>。需要调整监听地址或端口时，修改 `.env` 的 `BIND_ADDR` 和 `PORT`，随后重新执行 `docker compose up -d --wait`。

升级前备份数据，仅修改 `.env` 中的 `AI_GATEWAY_IMAGE` 为目标版本，再运行 `docker compose pull ai-gateway` 和 `docker compose up -d --wait`。不要重新生成密钥或删除数据卷。

#### 为服务器启用监控

在包含 `compose.yaml` 和 `.env` 的服务器部署目录执行一次即可。旧版 `20261225-6856796` 的网关支持同一套监控接口，可以直接加装。启用监控时 Compose 会重建网关容器，建议避开正在处理长请求的时段。

```bash
image=rermrf/ai-gateway:20261225-6856796-1
docker pull "$image"
docker run --rm --network none --user "$(id -u):$(id -g)" \
  -v "$PWD:/out" "$image" sh /app/init-monitoring.sh "$image"
docker compose up -d --wait
docker compose ps
```

[监控初始化脚本](deploy/init-monitoring.sh)写入 [compose.override.yaml](deploy/compose.monitoring.yaml) 和 `monitoring/`，保留已有的 `compose.yaml`、`.env` 和数据卷。部署目录已有这些监控文件时脚本会停止。已有部署仍使用原来 `.env` 指定的网关镜像，如需升级请单独更新 `AI_GATEWAY_IMAGE`。后续直接运行 `docker compose up -d --wait` 即可自动合并这两个文件。显式指定 `-f` 时需要同时传入 `-f compose.yaml -f compose.override.yaml`。

| 服务 | 访问方式 | 数据 |
|---|---|---|
| Prometheus | 服务器 `127.0.0.1:9090` | 每 15 秒抓取网关、评估 15 条告警规则，保留 15 天 |
| Grafana | 服务器 `127.0.0.1:3000` | 自动加载 3 个数据源、运行监控、依赖和日志追踪看板 |
| Loki | 仅 Compose 内网 | 筛选后的结构化日志，保留 7 天 |
| Tempo | 仅 Compose 内网 | 默认采样 10% 的调用链，保留 7 天 |

首次启动后等约一分钟，在网关后台打开 `/admin/monitoring`。要查看 Grafana 和 Prometheus，在自己的电脑执行 `ssh -N -L 13000:127.0.0.1:3000 -L 19090:127.0.0.1:9090 用户名@服务器`，访问 [Grafana 看板](http://127.0.0.1:13000/d/ai-gateway) 和 [Prometheus 抓取状态](http://127.0.0.1:19090/targets)。Grafana 初始账号为 `admin`，随机密码保存在服务器的 `monitoring/.env` 中，请单独备份。端口冲突时在部署目录的 `.env` 中设置 `GRAFANA_PORT`、`PROMETHEUS_PORT` 并调整 SSH 转发目标。告警默认在界面查看，未配置外部通知。

暂停监控并保留数据时，执行 `docker compose stop grafana prometheus loki tempo`，将 `compose.override.yaml` 改名为 `compose.monitoring.disabled.yaml`，再执行 `docker compose up -d --wait` 关闭网关采集和导出。恢复文件名并重新执行启动命令即可启用。

### Docker 部署

```bash
# 构建镜像
docker build -t ai-gateway:latest .

# 运行
docker run -d \
  -p 8081:8081 \
  -e DB_HOST=mysql \
  -e DB_PASSWORD=yourpassword \
  -e JWT_SECRET=yoursecret \
  --name ai-gateway \
  ai-gateway:latest
```

### Docker Compose

```bash
docker-compose up -d
```

### 本机运行 Go 后端，容器运行依赖

只需要数据库和缓存时，在仓库根目录执行 `docker compose up -d mysql redis`，再执行 `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT= OTEL_EXPORTER_OTLP_TRACES_ENDPOINT= make run-config` 关闭日志和追踪导出。配置文件使用本机 MySQL 端口 `13306` 和 Redis 端口 `16379`。

在 macOS OrbStack 上同时运行监控时，首次启动 Grafana 前在根目录的 `.env` 中设置 `GF_SECURITY_ADMIN_PASSWORD`。已有数据卷沿用原密码，修改 `.env` 不会重置管理员密码。

```bash
make dev-deps
make run-config
```

`make dev-deps` 启动 MySQL、Redis、Prometheus、Loki、Tempo 和 Grafana，保留已运行的数据库与缓存容器，跳过网关容器。`make run-config` 等同于 `go run cmd/server/main.go --config=./config/config.yaml`。单独执行 Go 命令不会启动容器。配置文件在进程启动时读取，修改后需要重启后端。使用 IDE 时传入相同的 `--config` 参数即可。

后端业务端口为 `8081`，独立指标端口为 `9091`。Prometheus 从 `host.docker.internal:9091` 抓取。约 15 秒后可在 [Targets](http://127.0.0.1:9090/targets) 检查目标状态，在 [Grafana](http://127.0.0.1:3000/d/ai-gateway) 查看指标。其他容器运行时需要确认容器能访问宿主机回环地址。仅停止监控可执行 `docker compose --profile monitoring stop grafana prometheus loki tempo`。

本机配置会向 Loki 导出筛选后的结构化日志，向 Tempo 导出调用链，开发环境的采样率为 100%。重启网关后，发起一次 API 请求，打开 [Grafana 日志与调用链](http://127.0.0.1:3000/d/ai-gateway-logs-traces)，按响应头 `X-Request-ID` 搜索日志。展开日志，点击 TraceID 旁的链接即可查看对应追踪。TraceQL 列表可能要等约 30 秒才显示新请求。详见[日志与追踪查询](docs/observability-review.md#9-loki-日志与-tempo-调用链)。

### 从网关后台查看运行监控

在 `web/admin` 安装依赖并执行 `npm run build`，从仓库根目录启动新版后端。使用网关管理员账号打开[运行监控](http://127.0.0.1:8081/admin/monitoring)，或从「提供商」点击近 1 小时的质量摘要。原仪表盘继续展示运营数据。该页面使用网关登录态，无需 Grafana 密码。

- 「运行总览」默认展示近 1 小时的请求量与最终成功率，以及实时请求速率、词元速率和并发。点击趋势柱形可查看对应时段的链路。
- [请求链路](http://127.0.0.1:8081/admin/monitoring?view=traces)支持按执行 ID 或追踪 ID 查询。点击记录可查看各阶段耗时、首字等待、重试与切换，并跳转审计日志。
- [告警中心](http://127.0.0.1:8081/admin/monitoring?view=alerts)展示当前告警、等待触发的告警、估算的恢复时间和规则评估状态。详见[数据来源与限制](docs/observability-review.md#11-运行总览请求链路与告警中心)。

「渠道质量」分别展示首试和最终成功率。点击渠道可查看趋势、错误、切换去向和关联审计记录。另有调度与并发、模型性能、账号健康和错误分析。数据来自当前调度快照、Prometheus、Loki 和已入库记录。新指标需要至少两次抓取才能计算，旧的合并指标无法拆回渠道。手工迁移的库在 031 后执行一次 [032_monitoring.sql](scripts/mysql/032_monitoring.sql)，自动迁移的库由 GORM 建索引。详见[渠道监控口径与排障](docs/observability-review.md#10-网关后台运行监控)。

### 网关与监控全部运行在容器中

在首次启动 Grafana 前设置环境变量 `GF_SECURITY_ADMIN_PASSWORD`。执行 `docker compose --profile monitoring up -d --build` 可同时启动 [Prometheus](http://127.0.0.1:9090/targets)、Loki、Tempo 和 [Grafana 运行监控](http://127.0.0.1:3000/d/ai-gateway)。监控端口仅绑定本机，网关指标端口仅供容器网络访问。若只启动网关和数据库，可在 `.env` 显式设置 `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT=` 和 `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=` 关闭导出，`METRICS_ADDR=` 关闭指标监听。

运行 `make test-monitoring` 可单独校验 Loki、Tempo、Prometheus 抓取配置、告警触发和恢复。详见[指标口径、告警与排障](docs/observability-review.md#6-第一阶段的部署与验收)。示例未连接外部通知服务。

[依赖与追踪看板](http://127.0.0.1:3000/d/ai-gateway-dependencies) 展示 Redis、GORM、MySQL 连接池和追踪导出指标。Compose 中网关通过服务名向 `tempo:4318` 和 `loki:3100` 导出，接入外部 OTLP/HTTP 服务时可覆盖上述两个环境变量。手工迁移的数据库在 030 后还需执行 [031_trace_links.sql](scripts/mysql/031_trace_links.sql)。详见[第二阶段配置和排障](docs/observability-review.md#8-第二阶段的依赖指标与分布式追踪)。

### 系统服务

```bash
# 复制服务文件
sudo cp scripts/systemd/ai-gateway.service /etc/systemd/system/

# 启动服务
sudo systemctl enable ai-gateway
sudo systemctl start ai-gateway
```

## 🛡️ 安全建议

1. **配置安全**
   - 不要在配置文件中使用明文密码
   - 使用环境变量或密钥管理服务
   - 定期轮换 JWT 密钥和 API Keys

2. **网络安全**
   - 使用 HTTPS (反向代理如 Nginx)
   - 配置防火墙规则
   - 启用速率限制

3. **数据库安全**
   - 使用专用数据库用户，限制权限
   - 启用 SSL 连接
   - 定期备份

4. **监控和审计**
   - 启用访问日志
   - 监控异常请求
   - 定期审查 API Key 使用情况

## 📊 性能优化

- **数据库连接池**: 根据负载调整 `maxIdle` 和 `maxOpen`
- **缓存**: 考虑使用 Redis 缓存热点数据（提供商配置、路由规则）
- **负载均衡**: 使用多个提供商实例分散请求
- **限流**: 实现请求限流和熔断机制

## 🤝 贡献

欢迎提交 Issue 和 Pull Request！

## 📄 License

MIT License - 详见 [LICENSE](LICENSE) 文件

## 🔗 相关链接

- [OpenAI API 文档](https://platform.openai.com/docs/api-reference)
- [Anthropic API 文档](https://docs.anthropic.com/claude/reference)
- [项目设计文档](docs/design.md)

---

**如有问题或建议，欢迎提交 Issue！**

