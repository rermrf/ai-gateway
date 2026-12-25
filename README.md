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
- Node.js 18+ (如需构建前端)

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

推荐从「提供商管理」创建渠道，并在「所属供应商分组」中选中至少一个分组。通过 Admin API 创建时使用 `providerGroupIds`。直接写库的示例只用于初始化，已运行的网关需要重载后才能看到变更。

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

在「提供商管理」选择 ChatGPT 或 Claude 订阅认证方式，保存渠道后完成授权。在「OAuth 凭据」中查看绑定、刷新和隔离状态。部署时建议使用环境变量 `PROVIDER_ENCRYPTION_KEY`，所有实例使用同一份稳定的密钥。更换加密密钥前需要安排凭据迁移或重新授权。

网关取令牌时从共享数据库读取当前绑定。刷新时使用版本校验和数据库租约，避免旧的刷新结果覆盖解绑或重新授权。配置 Redis 后，多个实例还会通过 Redis 协调刷新。获取 Redis 锁失败或等待超过 2 秒时，该次刷新返回失败。

可在「设置」配置全局代理。保存后的配置持久化到数据库，优先于启动配置。单个渠道可选择跟随全局代理、强制直连或使用独立代理。

默认启动时由 GORM 自动迁移。手工维护数据库时，在已有 017 的基础上，按顺序执行 `scripts/mysql/` 下的 [018](scripts/mysql/018_provider_oauth.sql)、[019](scripts/mysql/019_provider_header_policy.sql)、[020](scripts/mysql/020_provider_oauth_backoff.sql)、[021](scripts/mysql/021_proxy_support.sql) 和 [022](scripts/mysql/022_provider_oauth_revision.sql)。已执行过的脚本无需重跑。

### 订阅额度与调度

「OAuth 凭据」在每条已启用并绑定的渠道旁显示 5 小时和 7 天额度的已用比例及重置时间，每 15 秒读取一次网关缓存。展开渠道详情可查看采集来源、观测时间和共享该额度的渠道。额度统计按订阅账号去重，筛选和批量操作的对象仍是渠道。点击「查额度」可主动查询上游，同一账号的渠道同步更新。

| 上游通用窗口状态 | 默认调度行为 |
| --- | --- |
| 未获取到有效数据 | 沿用原策略，未知额度不按 0% 显示 |
| 5 小时或 7 天已用至少 90% | 已绑定的会话继续使用原渠道。新会话先用其他未预警的候选，其他渠道满载时仍可回到预警渠道 |
| 任一窗口确认耗尽 | 暂停向该账号分配新推理，其他获授权的候选仍可接收请求。没有可用候选时返回 429 |
| 耗尽窗口到达重置时间 | 移除该窗口的限制。其他窗口、并发限制、渠道冷却和凭据隔离仍然生效 |

普通样本最多保留 15 分钟，遇到窗口重置会提前失效。已耗尽的窗口保留到明确的重置时间，未返回重置时间时暂停 5 分钟。新样本可以提前更新状态。仅收到普通 429 时沿用原有冷却机制。组内策略、渠道白名单和会话绑定仍生效，固定路由或历史响应不会被改发给其他账号。

同一厂商的相同账号共享订阅额度，Claude 另按组织区分。没有账号 ID 时按渠道和绑定版本隔离。手动共享并发组不改变订阅归属。多个实例通过 Redis 共享数据，未配置 Redis 时仅在本机生效。Redis 故障时可使用未过期的本地观测，已启用的分布式并发限制仍按原规则执行。

**系统设置 → 粘性会话与调度** 提供两个独立开关，保存在已有的 `system_settings` 中，无需新增表。

- 「按订阅额度调度」默认开启。关闭后只采集与展示，便于先观察账号用量。
- 「定时查询额度」默认关闭。开启后每 5 分钟检查一次，单实例最多同时查询 3 个账号。近期已有完整样本、已耗尽、隔离及冷却中的账号会跳过。管理员也可以点击「查询额度」。定时和手动查询共享每账号每分钟一次的限制。

网关从正常订阅响应的 `X-Codex-*` 和 `Anthropic-Ratelimit-Unified-*` 头采集 5 小时与 7 天通用窗口。主动查询仅适用于默认官方地址，使用原渠道代理和已绑定的授权，只读访问 Codex `/backend-api/wham/usage` 或 Claude `/api/oauth/usage`。自定义地址仅采集响应头。可用字段与查询权限取决于厂商和套餐，模型专属额度、额外付费额度和普通 API Key 渠道不参与这项判断。

| 管理员接口 | 作用 |
| --- | --- |
| `GET /api/admin/oauth-providers/quota` | 获取已去重的账号额度与关联渠道，不请求上游 |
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
5. 分组专属策略组可开启「自动继承组内支持该模型的渠道」。手动成员会清空。实际请求按完整模型 ID 匹配渠道配置，未配置模型时查询上游目录。成功缓存 5 分钟，失败缓存 30 秒，单次探测批次最多等待 8 秒。未确认支持的渠道不参与自动继承。
6. 「供应商分组」可查看渠道健康状态、实时并发和近 1、5、24 小时用量。请求按密钥当时的分组归属统计，共享渠道的用量不会重复算进多个分组。审计详情保留当时的分组名称和 ID，可按 `providerGroupId` 筛选。

**查看模型与价格**时，在仪表盘按供应商分组筛选或搜索模型，点击组名可直接切换范围。个人的「系统设置 → 模型及费率」只列出自己获授权的分组。相同模型 ID 在「全部分组」中合并显示。若同一别名在不同组对应不同报价，可展开对比基础价和阶梯价。选定分组后可带入「创建密钥」，原有密钥仍受各自白名单限制。

管理员的仪表盘和「模型费率」覆盖全平台已启用分组。分组旁的数字按调用名称去重，费率规则和待定价清单按路由后的计费目标匹配。选择分组可预览倍率后的单价。编辑模型费率会修改全局基础价格。

#### 计费失败补偿

启用自动迁移的实例会创建 `billing_tasks` 和 `usage_logs.settlement_id` 唯一索引。手工维护数据库时，在 028 后执行一次 [029_billing_tasks.sql](scripts/mysql/029_billing_tasks.sql)。历史记录的结算 ID 保持为空。

普通请求在返回成功前、普通流在转发结束事件前，将已取得的可计费用量、分组倍率、模型价格和工具单价写入任务表。每笔任务使用独立 UUID，客户端请求 ID 仅用于追踪。钱包余额、扣款流水、密钥用量、审计记录与删除任务在同一事务内提交。重复恢复不会重复扣款。后台 Responses 继续由原来的轮询器和终态事务处理。

首次结算异步执行，每个实例最多同时启动 16 笔。服务启动时及之后每 5 秒扫描一次到期任务，每轮最多 100 笔。失败后从 10 秒开始指数退避，累计失败 8 次后停止自动重试，保留任务。管理员可在「审计日志 → 计费补偿」查看失败原因、结算 ID 和下次重试时间，问题处理完毕后点击「重试结算」。该操作只重试原始账务，不会再次请求上游。

MySQL 无法接收入队写入时，网关会在 `billingSpoolDir` 指定的目录暂存快照，默认目录为 `data/billing`。Docker Compose 已为该目录配置持久卷。目录只允许网关进程访问，不同数据库不得共用。恢复时先写入 MySQL 再删除文件。仅存于磁盘的任务需要能访问该目录的实例恢复，恢复前不会出现在管理列表。请监控目录空间及服务日志。

补偿只能覆盖已持久化的用量。上游尚未报告用量、进程在首次持久化前退出或数据库和本地存储同时写入失败时，仍可能缺少账单。双写入失败会记录错误并终止普通请求或流，已发出的流式内容无法收回。无计费用量的审计记录仍异步写入。

#### 分组计费倍率

管理员在「供应商分组 → 编辑 → 模型计费倍率」设置 `priceMultiplier`，范围为 0.000001 至 100，最多 6 位小数。新建时默认 1×，更新时省略保留原值。倍率只由网关读取，调用方不能通过推理请求指定。倍率不改变渠道并发、粘性会话、原始 Token 统计或近期用量调度分数。

- 先按照实际路由目标匹配全局费率，再按原有上下文阈值选档。分组倍率同时作用于输入和输出单价，缓存的计量方式不变。没有匹配规则的模型费用仍为零。查价服务出错时，请求会在向上游发送之前失败。
- `实际扣费 = (输入 Token × 输入基础单价 + 输出 Token × 输出基础单价) ÷ 1,000,000 × 分组倍率 + 工具费用`。使用十进制计算，合计后四舍五入至美元小数点后 8 位。例如模型基础费用 $0.30、分组 0.6×、工具 $0.01，最终扣费 $0.19。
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

### 平台用量趋势

管理员在「仪表盘 → 平台概览」查看已入库的请求量、Token 用量和缓存命中率。顶部累计指标覆盖全部历史记录，时间选择器只影响趋势图。点击「查看时段明细」可按相同的起止时间打开审计日志。

`GET /api/admin/dashboard/trend?period=24h` 按请求时间从 MySQL 的 `usage_logs` 聚合。可选时段为 `1h`、`24h`（默认）和 `7d`，分别每 3 分钟、1 小时和 6 小时统计一次。返回的 `points` 按时间升序覆盖 `[from, to)`，每段长度为 `stepSeconds` 秒。延迟结算的请求入库后，刷新即可在原请求时段看到。

时段缓存命中率用各段的 `cacheReadTokens` 总和除以 `cacheInputTokens` 总和。未报告缓存读取量的请求仍计入总用量，无有效输入的时段在缓存率图中留空。平台趋势可独立于 Prometheus 使用。「运行监控」沿用采样数据，适合排查实时故障。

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

会话标识依次读取 `X-Gateway-Session-Id`、`X-Session-Id`、`Session-Id`、`Session_id`，单值最多 256 字节。网关按用户、供应商分组、API Key、入口协议、模型和策略组隔离会话，Redis 使用摘要，审计日志不写原始会话标识，调度头不会传给上游。默认没有标识时走普通调度。可在系统设置中开启 `promptCacheKey` 或 `apiKeyFallback` 作为后备，开启 `prefix` 将粘性用于匹配多个渠道的前缀路由。绑定复用渠道，调用方仍需按协议提供上下文。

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

跨协议转换会丢弃客户端协议头和自定义透传头。客户端的密钥、Cookie、来源 IP、会话状态及工作区元数据头不会传到上游。此策略只处理 HTTP 头，不会清理 JSON 正文中的扩展字段。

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
- 费用沿用模型的输入、输出 token 费率。缓存命中单独记录，推理 token 已包含在输出中。流式请求以终态上报的用量为准，未收到用量时不按事件数推算费用。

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

