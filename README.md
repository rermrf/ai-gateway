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

通过 Admin API 或直接插入数据库：

```sql
-- 添加 OpenAI 提供商
INSERT INTO providers (name, type, api_key, base_url, is_default, enabled)
VALUES ('openai-main', 'openai', 'sk-your-openai-key', 'https://api.openai.com/v1', 1, 1);

-- 添加 Anthropic 提供商
INSERT INTO providers (name, type, api_key, base_url, enabled)
VALUES ('anthropic-main', 'anthropic', 'sk-ant-your-key', 'https://api.anthropic.com', 1);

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
│   │   ├── handler/         # 请求处理器
│   │   │   ├── openai.go    # OpenAI 接口
│   │   │   ├── anthropic.go # Anthropic 接口
│   │   │   ├── admin.go     # 管理接口
│   │   │   ├── auth.go      # 认证接口
│   │   │   └── user.go      # 用户接口
│   │   ├── middleware/      # 中间件
│   │   │   ├── auth.go      # 认证中间件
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
│   │   ├── wallet.go        # 钱包
│   │   └── usage.go         # 使用记录
│   ├── errs/                # 错误定义
│   ├── ioc/                 # 基础设施初始化
│   ├── job/                 # 周期任务和统一调度器
│   ├── pkg/                 # 内部通用包
│   │   ├── loadbalancer/    # 负载均衡
│   │   └── hash/            # 哈希工具
│   ├── providers/           # LLM 提供商适配器
│   │   ├── provider.go      # Provider 接口
│   │   ├── openai/
│   │   └── anthropic/
│   ├── repository/          # 数据访问层
│   │   ├── dao/             # DAO 模型
│   │   ├── user.go
│   │   ├── api_key.go
│   │   ├── wallet.go
│   │   ├── provider.go
│   │   ├── routing_rule.go
│   │   └── load_balance.go
│   └── service/             # 业务逻辑层
│       ├── gateway/         # 网关服务
│       ├── user/            # 用户服务
│       ├── auth/            # 认证服务
│       ├── wallet/          # 钱包服务
│       └── usage/           # 使用统计
├── scripts/
│   └── migrations/          # 数据库迁移脚本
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

