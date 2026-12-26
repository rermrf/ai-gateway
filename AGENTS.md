# AI Gateway - Agent 指南 (AGENTS.md)

本文件面向在本仓库中自动编写/修改代码的智能体（agentic coding agents）。目标：
- 让你能快速跑起来（build/lint/test/dev）。
- 让你写出的代码符合本项目既有风格与约定。
仓库概览：
- Go 后端：`cmd/server/main.go` + `internal/` 分层（api/http -> service -> repository -> dao）。
- 管理后台：`web/admin`（React + TS + Vite + Tailwind）。
备注（Cursor/Copilot 规则）：
- 未发现 `.cursor/rules/`、`.cursorrules` 或 `.github/copilot-instructions.md`；如后续新增，请把关键约束同步到本文。

---

## 1) 常用命令 (Build/Lint/Test)

### 后端 (Go)
依赖与初始化：
- `make setup`（`go mod download` + `go mod tidy`）

格式化：
- `make fmt`（`gofmt -w .` + `go mod tidy`）
- 只格式化单个文件：`gofmt -w path/to/file.go`

Lint：
- `make lint`（`golangci-lint run ./...`）
- 需要本机安装 `golangci-lint`（未看到仓库内的 `.golangci.yml`，因此使用默认规则集）。

测试：
- `make test`（等价于 `go test -race -shuffle=on -short -failfast ./...`）

运行单个包测试：
- `go test ./internal/service/user -race -count=1`

运行单个测试函数（推荐写法：正则加锚点 + 禁用缓存）：
- `go test ./internal/service/user -run '^TestRegister$' -count=1 -race`

运行单个测试用例/子测试：
- `go test ./internal/service/user -run '^TestRegister$/^case_name$' -count=1`

运行服务：
- `make run`（默认配置）
- `make run-config`（指定 `config/config.yaml`）
- `make dev-deps` + `make dev-run`（宿主机开发，`make dev-stop` 停止依赖）
- `compose.yaml` 是唯一正式部署模板，改动后运行 `./scripts/sync-compose-readme.py` 和 `make test-compose`。

构建：
- `make build`（输出：`bin/ai-gateway`）

代码生成：
- `make gen`（`go generate ./...`）
- 项目内有 `//go:generate mockgen ...`（例如 `internal/service/user/user.go`），改动接口后记得重新生成 mocks。

### 前端 (web/admin)
安装依赖：
- `cd web/admin && npm ci`

开发：
- `cd web/admin && npm run dev`

构建：
- `cd web/admin && npm run build`

Lint：
- `cd web/admin && npm run lint`
- 修复（eslint 默认脚本不带 `--fix`）：`cd web/admin && npm run lint -- --fix`
（前端当前未看到测试脚本；如需新增，优先考虑 `vitest` + `@testing-library/react`。）

---

## 2) 代码风格与约定 (Go)
### 2.1 工程结构与职责边界

采用模块化单体。参考 [notification-platform](https://github.com/flycash/notification-platform) 按能力拆分服务，参考 [webook](https://github.com/rermrf/webook) 划分业务边界。HTTP 和 Job 是平级入口，共用 Service 实例。依赖方向为 `Handler / Job → Service → Repository → DAO / Cache`。

- `internal/api/http` 负责鉴权、入参校验、协议和错误映射。按业务组织 Handler，共用路由组的鉴权中间件。持久化、热更新和业务事务交给 Service，Handler 不直接访问 DAO。
- `internal/job` 中的具体任务实现 `Job`，构造函数返回具体指针，直接注入已有 Service。任务在 `Run(ctx)` 中调用业务方法，传递上下文及错误。Scheduler 管理周期、超时、异常恢复和停机。跨实例协调沿用各业务的租约和幂等机制。
- `internal/service` 负责用例编排、领域校验、事务和业务日志。按独立业务能力分包，保持依赖单向。避免引入 Gin、SQL 细节或为单个调用重复声明已有接口。
- `internal/domain` 放领域模型、状态判断、价格计算等规则，保持独立于 HTTP、Redis 和 GORM。`internal/errs` 集中管理错误码和 `AppError`。
- `internal/repository` 组合 DAO 与缓存，封装持久化格式，对外返回领域数据。`dao` 负责 GORM 模型与数据库操作，未找到通常返回 `(nil, nil)`。`cache` 负责缓存读写及过期策略。调度状态存储封装 Redis 操作，业务决策放在服务层。
- `internal/providers` 负责上游协议实现、网络请求与响应解析。`internal/service/providerfactory` 负责依认证方式和供应商配置创建上游实例，供探测与推理共用，并组合 OAuth 凭据服务。`internal/converter` 负责协议数据转换，不发起网络请求。`internal/pkg` 放日志、租约、重试等可复用技术组件。
- `internal/ioc` 初始化数据库、Redis、日志等基础设施。`cmd/server/ioc` 按业务模块组织 Wire Provider Set，装配共享依赖和任务注册表。修改装配后在仓库根目录运行 `go generate ./cmd/server/ioc`，检查生成的 `wire_gen.go`。

#### 业务边界与回归检查

- Chat 负责推理用例和 Responses 生命周期，Gateway 负责请求执行、流式生命周期及故障转移。路由负责规则匹配，调度负责渠道选择、容量、并发准入、健康与会话亲和性，订阅额度负责采样和刷新策略。重载时原子替换路由快照，保持分组隔离和租约释放语义。
- 供应商管理、OAuth 授权刷新和实例创建各自独立。模型探测与推理共用 Provider Factory，保留各场景的校验差异。推理获取或刷新凭据时校验绑定和账号，Anthropic 还要校验组织。
- Billing 负责任务持久化、结算与失败补偿，Usage 负责用量记录、统计和审计查询。ModelRate 管理费率，Wallet 管理余额与流水。扣款、密钥用量更新及审计写入共享事务，保留请求时的价格快照与后台 Responses 幂等结算。
- Traffic 负责实时请求速率观测，`internal/repository/cache/traffic` 使用 Redis 秒级窗口统计全局 RPM 和按用户聚合的 RPM。它与 Usage 历史用量、Concurrency 在途请求数分别维护，Redis 不可用时指标标记不可用且不影响推理请求。
- 重构优先保持现有 API、错误语义和调度配置。覆盖相关失败路径、并发和事务测试，再运行后端测试和 lint。

### 2.2 imports 与格式化

- 使用 `gofmt`（仓库已通过 `make fmt` 强制）。
- import 分组保持三段（标准库 / 第三方 / 本项目），组间空行；本仓库大量使用 `ai-gateway/internal/...` 作为本项目导入前缀。

### 2.3 命名规范

- 包名：全小写、短、单数（如 `user`, `apikey`, `middleware`）。
- 接口：通常命名为 `Service`、`Repository`、`DAO`（本项目大量使用 `type Service interface { ... }`）。
- 实现结构体：小写 `service`（避免导出实现，利于替换），构造函数 `NewService`。
- context 变量统一叫 `ctx`，并作为函数第一个参数（除 receiver 外）。

### 2.4 错误处理

- 对外（HTTP）不要直接暴露底层错误细节；对内要记录原始错误（logger fields）。
- 业务错误尽量复用 `internal/errs` 里的预定义错误（例如 `errs.ErrUserNotFound`）。
- 新增错误时：
  - 能用已有错误码/错误实例就不要新增。
  - 需要新语义时在 `internal/errs/error.go` 增加 `ErrorCode` + 对应 `ErrXXX`（保持错误码分段含义）。
- 判断错误：优先 `errors.Is/As`（例如 `errors.Is(err, errs.ErrUserNotFound)`）。

### 2.5 日志

- 统一使用 `internal/pkg/logger` 的接口（底层是 zap）。
- 建议在构造函数里用 `l.With(...)` 固定组件字段（例：`logger.String("service", "user")`）。
- 避免在热路径打印大对象；流式/大响应只打 request_id、模型名、耗时、状态码等关键信息。

### 2.6 数据库与事务

- DAO 层使用 GORM：`db.WithContext(ctx)`；查询不到记录一般返回 `(nil, nil)`（见 `internal/repository/dao/user.go`）。
- 上层 service/repository 再把 `(nil, nil)` 映射成领域错误（例如 `errs.ErrUserNotFound`）。
- 新增表/字段：优先修改 `internal/repository/dao` 模型 + `internal/ioc/db.go` 的 `AutoMigrate(...)` 列表，并补充 `scripts/mysql/*.sql`（如项目需要兼容手工迁移）。

### 2.7 HTTP Handler 约定 (Gin)

- 入参校验：`c.ShouldBindJSON(&req)` 失败返回 `400`。
- 中间件：`internal/api/http/middleware` 已提供 `Recovery` / `Logger` / `Cors` / `RequestID` / `JWTAuth` / `APIKeyAuth` / `RateLimiter`。
- 鉴权：
  - 用户 API：`JWTAuth`；管理员 API：额外 `RequireAdmin()`。
  - OpenAI/Anthropic 兼容接口：`APIKeyAuth`。

---

## 3) 代码风格与约定 (前端 web/admin)
### 3.1 技术栈与约束

- Vite + React + TypeScript（`strict: true`，并启用 `noUnusedLocals/noUnusedParameters`）。
- ESLint：`eslint.config.js` 使用 recommended + typescript-eslint + react-hooks + react-refresh。
- 路径别名：`@/*` -> `web/admin/src/*`（见 `vite.config.ts` / `tsconfig.app.json`）。

### 3.2 imports

- 外部依赖优先，其次别名 `@/...`，最后相对路径。
- 类型导入使用 `import type { ... } from '...'`（仓库已有示例：`web/admin/src/contexts/AuthContext.tsx`）。

### 3.3 命名与组件组织

- React 组件：`PascalCase` 文件名与导出名一致（例：`pages/Login.tsx` 导出 `Login`）。
- hooks：`useXxx`。
- 类型：可用 `interface`（当前仓库 `types/index.ts` 以 `interface` 为主）。

### 3.4 API 调用与错误处理

- 统一走 `web/admin/src/api/client.ts`（axios instance + token 注入 + 401 自动跳转）。
- 页面层捕获错误时，显示对用户友好的文案；调试信息用 `console.error` 即可（必要时再引入更系统的上报）。

---

## 4) 智能体工作方式建议

- 优先跑 `make test` / `make lint` 验证后端变更；前端跑 `npm run lint` + `npm run build`。
- 不要提交或打印真实密钥：`.env`、provider apiKey、JWT secret 等属于敏感信息。
- 生成代码（mocks 等）属于仓库的一部分：如果接口变了导致编译失败，记得 `make gen`。
