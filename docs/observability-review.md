# AI Gateway 可观测性评估与实施建议

评估基线为 `97fc81d`。检查范围包括 Go 请求路径、调度与计费、后台任务、React 管理端和仓库内的部署文件。第 1 至 5 节保留评估时的静态审阅与建议。部署方式和采集范围见[第一阶段](#6-第一阶段的部署与验收)、[第二阶段](#8-第二阶段的依赖指标与分布式追踪)、[日志和调用链](#9-loki-日志与-tempo-调用链)与[网关后台运行监控](#10-网关后台运行监控)。未访问生产数据，未跑压测，无法据此推断线上故障率，也无法确认仓库外是否已有监控。

建议先回答三个值班问题。

1. 过去 15 分钟有多少次生成真正完成了？哪些模型首个有效输出变慢了？
2. 用户最终成功时，前面失败了几次，在哪个渠道、哪个阶段花掉了时间？
3. 已产生用量的请求，哪些还没有结算，最老一笔等了多久？

## 1. 同类项目有哪些可借鉴的做法

链接指向本次核对的官方仓库快照。表中比较实现思路，具体版本、插件、默认开关和授权范围可能不同。Helicone 作为 LLM 观测产品补充参考。

| 项目与证据 | 核对到的能力 | 本项目可以直接采用的设计 |
| --- | --- | --- |
| [Sub2API 运维页](https://github.com/Wei-Shaw/sub2api/blob/7c874acaf2f58dda0652ede6d23d3a707f2a5554/frontend/src/views/admin/ops/OpsDashboard.vue) · [查询类型](https://github.com/Wei-Shaw/sub2api/blob/7c874acaf2f58dda0652ede6d23d3a707f2a5554/frontend/src/api/admin/ops.ts) | 并发、吞吐、延迟分布、TTFT 分位数、请求错误与上游错误、告警事件、慢请求排序 | 最适合作为管理端参考。按分组和模型查看异常，点击异常时间段进入请求明细 |
| [Bifrost 指标](https://github.com/maximhq/bifrost/blob/1c061d1482ac5392adba2014a88d07049c4e1938/docs/features/telemetry.mdx) · [OTel](https://github.com/maximhq/bifrost/blob/1c061d1482ac5392adba2014a88d07049c4e1938/docs/features/otel.mdx) | 上游耗时、排队、网关开销、流式首 token 与间隔、重试和逐次尝试的 span | 最适合作为 Go 埋点参考。当前的准入有扫描、租约和拒绝，先测这些阶段，只有实际排队时才报排队耗时 |
| [LiteLLM 指标定义](https://github.com/BerriAI/litellm/blob/14c84da3231dbf9818bada36d25192b7fe48bdd2/litellm/types/integrations/prometheus.py) · [采集实现](https://github.com/BerriAI/litellm/blob/14c84da3231dbf9818bada36d25192b7fe48bdd2/litellm/integrations/prometheus.py) | 区分代理请求和部署调用，有切换成败、冷却、用量、费用更新队列与日志回调失败指标 | 把最终成功率、渠道首试表现、重试放大和结算积压放在一起看 |
| [Envoy AI Gateway 指标](https://github.com/envoyproxy/ai-gateway/blob/82b909cf4f416a9afac0795a52ca75b7d5cb44a7/site/docs/capabilities/observability/metrics.md) · [Tracing](https://github.com/envoyproxy/ai-gateway/blob/82b909cf4f416a9afac0795a52ca75b7d5cb44a7/site/docs/capabilities/observability/tracing.md) | GenAI 指标包含总时长、TTFT、每输出 token 耗时和用量，区分原始模型、请求模型、响应模型 | 明确入口别名、路由目标和上游实际回报模型，跨协议排查时保留转换方向 |
| [New API 日志](https://github.com/QuantumNous/new-api/blob/b373c5feed4867f920b82c325d2a5cbe8bea603e/model/log.go) · [结果分类](https://github.com/QuantumNous/new-api/blob/b373c5feed4867f920b82c325d2a5cbe8bea603e/pkg/perf_metrics/outcome.go) · [性能汇总](https://github.com/QuantumNous/new-api/blob/b373c5feed4867f920b82c325d2a5cbe8bea603e/pkg/perf_metrics/types.go) | 本地与上游请求 ID、模型性能汇总、按业务拒绝和流终态筛选健康样本 | 给支持人员双向查单能力，区分用户取消、正常截断和真实渠道故障 |
| [Apache APISIX 导出器](https://github.com/apache/apisix/blob/ad292f2aa5cf92206e13206daf2d29e688809196/apisix/plugins/prometheus/exporter.lua) | LLM 活跃连接、延迟、输入输出 token 分布及请求模型与实际模型维度 | 大请求与长连接单独看，判断慢请求是否由上下文长度或流式占用引起 |
| [Helicone 会话](https://github.com/Helicone/helicone/blob/e50da43d7689a41fb3f51998591656d2b9fd3577/docs/features/sessions.mdx) · [告警](https://github.com/Helicone/helicone/blob/e50da43d7689a41fb3f51998591656d2b9fd3577/docs/features/alerts.mdx) | 按会话路径聚合请求，按时间窗口筛选错误、成本、用量、延迟 | 后续支持跨轮次定位异常消耗，按租户授权查询，默认仅保留必要的元数据 |

## 2. 仓库现状与容易误判的地方

| 现有实现 | 证据 | 值班时的盲区 |
| --- | --- | --- |
| Zap 访问日志、请求 ID、存活与就绪探针 | [中间件注册](../internal/api/http/server.go#L50)、[访问日志](../internal/api/http/middleware/logger.go#L14)、[健康检查](../internal/api/http/handler/health.go#L33) | 访问日志只有 HTTP 结果。外层 Recovery 捕获 panic 时，内层 Logger 的 `c.Next()` 后代码可能不会执行。DB、Redis 可达也无法说明某个模型能生成 |
| Redis 最近 60 秒全局和用户 RPM，后台有并发、会话、额度与渠道状态 | [计数点](../internal/service/gateway/dispatch.go#L20)、[Traffic](../internal/service/traffic/traffic.go#L35)、[分组负载](../internal/service/gateway/groups.go#L17)、[渠道健康](../internal/service/gateway/health.go#L21) | RPM 从 dispatch 开始，排除了输入计数、前置鉴权和余额拦截，包含调度拒绝，重试不重复计数。渠道冷却与隔离是实例内状态，分组可用数未计算某个具体模型此刻还有几个空位 |
| Usage 有首字、延迟、模型、协议、费用快照相关字段、缓存 token、工具、调度耗时、粘性命中、跳过次数与切换次数 | [数据模型](../internal/domain/usage.go#L8)、[审计详情](../web/admin/src/pages/AuditLogs.tsx#L531)、[汇总 SQL](../internal/repository/dao/usage_log.go#L170)、[首页](../web/admin/src/pages/Dashboard.tsx#L158) | 主要汇总是已入库记录的累计请求数、2xx 比例和平均延迟。普通请求在结算任务持久化前计算延迟，后台 Responses 按引用创建到结算计算。两种时长混合后难以判断在线体验 |
| 建流返回成功时即可反馈渠道成功，之后由协程转发，SSE 提前写响应头 | [dispatch](../internal/service/gateway/dispatch.go#L77)、[流定时器](../internal/service/gateway/timeouts.go#L49)、[Chat 转发](../internal/service/chat/chat.go#L219)、[SSE 写出](../internal/api/http/handler/stream.go#L83) | HTTP 200 之后可能发生首输出超时、空闲超时、租约丢失、客户端离开或写出失败。Chat 对部分错误已记 502/503/504/499，但最后一次 Flush 错误会被忽略。建流成功率不足以衡量流完成率 |
| 不同上游解析器结束条件有差异 | [OpenAI 转换路径](../internal/providers/openai/openai.go#L260)、[Anthropic 转换路径](../internal/providers/anthropic/anthropic.go#L257)、[原生流](../internal/providers/native/stream.go#L83)、[Chat 默认状态](../internal/service/chat/chat.go#L70) | 非 Responses 转换流若在没有明确终态时关闭，Chat 可能保留默认 200，而 SSE 会合成 error。先按协议补测试并标记异常 EOF，避免把合法结束也一并判错 |
| 非流同节点重试和同组切换是两层机制 | [同节点重试](../internal/service/gateway/gateway.go#L535)、[同组切换](../internal/service/gateway/dispatch.go#L61)、[准入](../internal/service/gateway/admission.go#L143)、[路由字段](../internal/service/chat/chat.go#L96) | 最终记录会覆盖模型和渠道，`Failovers` 看不到同节点重试。`CapacitySkips` 还可包含组并发拒绝。`Provider` 在部分路径表示上游协议，不能直接用于识别供应商 |
| 入口与持久化请求 ID、WS 轮次 | [入口 ID](../internal/api/http/middleware/request_id.go#L13)、[用量写入](../internal/repository/dao/usage_log.go#L128)、[账单](../internal/repository/dao/billing.go#L29)、[响应引用](../internal/repository/dao/response_ref.go#L43)、[查询条件](../internal/api/http/handler/usage_log.go#L38)、[WS](../internal/api/http/handler/responses_ws.go#L251) | 入口接受最长 128 字节，三个写入点都按 64 的限制处理，长 ID 可能查不全。客户端重试可复用 ID。后台能复制请求 ID，列表 API 缺少该筛选。WS 每轮另生成 ID，与握手需关联 |
| 普通计费有持久化任务、磁盘兜底、重试和人工补偿，后台 Responses 有独立轮询与幂等提交 | [普通结算](../internal/service/billing/billing.go#L36)、[失败列表与去重](../internal/repository/dao/billing.go#L40)、[后台结算](../internal/service/chat/responses.go#L188)、[人工补偿](../web/admin/src/components/BillingFailures.tsx#L17) | 失败列表只查 `attempts > 0`。尚未首次尝试的积压、仅写到本机的任务、长期 pending 的 Responses 都可能不在列表。结算推迟还会推迟 Usage 可见时间 |
| 定时任务有日志和超时恢复 | [任务调度](../internal/job/scheduler.go#L115)、[计费恢复](../internal/service/billing/billing.go#L103)、[额度采样](../internal/service/gateway/quota_refresh.go#L85)、[重载](../internal/service/gateway/reload.go#L36) | 单笔结算失败或部分额度查询失败时，整轮仍可能返回 nil。版本同步失败时可继续使用旧快照。只看任务报错日志会漏掉这些情况 |

仪表盘通过 `GET /api/admin/dashboard/trend` 获取平台分时用量。[GetGlobalTrend](../internal/service/usage/usage.go) 按请求时间查询 MySQL 已入库记录，支持最近 1 小时、24 小时和 7 天。空时段的请求数和 Token 数为零，无有效缓存样本时命中率留空。延迟结算的请求归入原请求时段。

[模板](template.md#L1695)提到了 Prometheus 和 OpenTelemetry。仓库的 [Go 依赖](../go.mod)、HTTP 路由和 [Compose](../docker-compose.yml) 中没有发现对应的完整采集、导出、看板或告警配置。

## 3. 第一批改动建议

### P0 · 让一次请求的结果可核对

**三个独立计数单位**

- 入口按 HTTP 请求计。覆盖鉴权、参数、限流、排空和 panic。WS 握手与连接时长单列。将路由分成固定的接口类别，排除健康检查、静态资源和抓取流量。
- 生成按一次推理或一个 WS 生成轮次计。每轮唯一终态，区分 `completed`、`rejected`、`failed`、`cancelled`、`incomplete`。流中断时同时记录上游结果和下行写出结果。后台提交成功单列为 `accepted`，后台终态另计。查询、取消操作、输入计数、WS 预热不进入生成分母。
- 上游按真正发出的推理调用计。标明 `initial`、`retry`、`failover`，记录实际渠道、HTTP 状态、失败阶段和耗时。覆盖供应商内部可能发生的再发送。扫描候选、获取凭据、协议转换失败、刷新凭据、模型探测、后台轮询单独计数。若先按 Provider 方法埋点，明确命名为方法调用次数，避免把它当成网络请求数。

例如，A 返回 429，随后 B 建流成功但首个有效输出后空闲超时。应看到入口 200、一次生成失败、两次上游尝试、一次切换、一次空闲超时。A 记录 429，B 记录流中断。若 B 正常结束则生成成功，A 的 429 仍保留。保留建流后的禁止重放规则，观测先独立于现有健康反馈。

**查单与最小采集**

1. 保留现有 `X-Request-ID` 兼容语义，新增网关生成的唯一 `execution_id`。明确外部 ID 字节上限和存储编码，统一 Usage、BillingTask、ResponseRef 及手工迁移。外部 ID 用非唯一索引，结合用户和时间筛选。历史截断值无法可靠还原。
2. 访问日志、Chat、Gateway、Provider、Billing 共用关联字段，记录 `request_id`、`execution_id`、`attempt_no`、上游返回的 `upstream_request_id`、`trace_id`（启用追踪时）、`billing_task_id` 或 `response_id`。WS 关联连接与轮次。不要将客户端请求 ID 用作结算幂等键。
3. 在管理端和用户端现有查询增加请求 ID 精确检索，保留用户归属过滤。上游 ID、内部渠道错误和完整尝试序列仅供授权管理员。结算前查单可先用结构化运行日志，后续按需接入日志查询或短期明细表。
4. [访问日志](../internal/api/http/middleware/logger.go#L17)当前写入 RawQuery，[OAuth 回调](../internal/api/http/handler/oauth.go#L96)读取 code 和 state。接入集中日志前删除原始查询串，按白名单记录字段。使用路由模板，限制 ID 长度和字符，按权限掩码 IP。严禁采集密钥、认证头、Cookie、原始会话标识、正文、思考内容、工具参数及未经清洗的上游错误。公开探针只返回必要状态，依赖错误留在内部。

**现有代码可以复用的点**

- [用量写入时间](../internal/repository/dao/usage_log.go#L133) 已有 `RecordedAt`。它与 `CreatedAt` 的差值包含请求执行时间，能够衡量从请求到写入的总时长。若要单独测结算排队时间，从普通计费任务的 `CreatedAt` 算到首次尝试，另测事务提交耗时。
- [调度评分](../internal/service/gateway/scoring.go#L42) 在读不到并发数据时返回 nil，缺少近期用量快照时可以采用其他评分依据。为这两条路径增加独立降级计数，保留现有选路行为。
- [OAuth 状态校验失败日志](../internal/api/http/handler/oauth.go#L104) 也需要去掉原始参数。覆盖成功与失败两类回调的日志脱敏测试。

### P0 · 接入指标并建立首批告警

以下为建议的新指标名。指标名中的时间单位统一用秒。每个指标只选择需要的标签。

| 指标 | 类型与推荐维度 | 采集时机 |
| --- | --- | --- |
| `aigw_http_requests_total`、`aigw_http_request_duration_seconds` | Counter / Histogram，route、method、status_class | 最外层 HTTP 收尾，确保能看到 Recovery 的结果。WS 连接时长单独统计 |
| `aigw_generations_total`、`aigw_generation_duration_seconds` | Counter / Histogram，protocol、transport、model，结果只给 Counter | 在线请求写出结束或异常退出，每轮一次。后台提交与后台执行各用独立指标 |
| `aigw_upstream_attempts_total`、`aigw_upstream_duration_seconds` | Counter / Histogram，provider、channel，Counter 加 kind、result | 真正上游调用边界，流式持续到读完或中断。HTTP 状态与流终态可同时保留在日志 |
| `aigw_first_output_seconds`、`aigw_stream_terminations_total` | Histogram / Counter，model、protocol，Counter 加 reason | 首个有效输出仅记录一次。终止原因区分正常、首输出超时、空闲超时、提前 EOF、上游错误、租约丢失、客户端取消、写出失败 |
| `aigw_admission_total`、`aigw_schedule_duration_seconds` | Counter / Histogram，scope、decision 或 strategy | 区分用户、密钥、分组、渠道、共享组。记录限流失效放行、调度拒绝和降级。每次扫描与最终拒绝分开 |
| `aigw_tokens_total`、`aigw_usage_reports_total` | Counter，model、token_type 或 source | 按生成最终用量记一次，区分上游报告、估算、缺失，缓存读写与输入包含关系按协议明确 |
| `aigw_billing_persist_total`、`aigw_billing_settlement_total` | Counter，path、result | 区分入库、本机落盘、持久化失败，以及实际提交、失败、跳过。后台 Responses 在独立事务完成后计 |
| `aigw_billing_tasks`、`aigw_billing_oldest_age_seconds`、`aigw_responses_pending`、`aigw_responses_oldest_age_seconds` | Gauge，按 state 或存储位置拆分 | 普通任务分待首次、到期、退避、待人工。本地 spool 按实例观测。后台按创建年龄与轮询超期分别观察 |
| `aigw_job_runs_total`、`aigw_job_last_success_timestamp_seconds`、`aigw_job_items_total` | Counter / Gauge / Counter，job、result | 分别在调度器和单项处理点采集，区分整轮异常、局部失败、无工作及被其他实例领取 |

**计量细节**

- TTFT 先沿用 [Chat 首次有效输出](../internal/service/chat/chat.go#L232) 并注明含思考和工具事件，另测上游发出到首次有效输出、入口到首次有效内容成功 Flush。首个响应头、空 chunk、心跳均不算输出。写出成功仅表示网关完成本地写入。无首输出的请求计入超时或无输出率，不能记为 0 秒。
- [超时判断](../internal/service/gateway/timeouts.go#L90)将不同等待阶段归为 TimedOut，且向下游通道发送受阻也可能触发定时器。建议在触发处记录等待阶段。分开记录等待响应头、首输出、后续输出和下游阻塞，避免误判供应商。
- [Chat](../internal/service/chat/chat.go#L244) 在部分流缺少 usage 时按有文本的 delta 累加。分片量无法等价为 token 数。只用有可靠输出 token 数、输出大于 1、时间边界一致的样本计算每输出 token 耗时，公式为 `(最后有效输出时间 - 首个有效输出时间) / (输出 tokens - 1)`。另报最大分片间隔衡量卡顿。
- [后台结算](../internal/service/chat/responses.go#L199)重建 UsageLog，无法直接继承 Chat 已测的首字。另存首输出事件或在流上直接观测。`cancelled` 当前仅设置错误文案，2xx 汇总仍可能计成功。单列取消和 incomplete 原因。
- 普通结算和后台结算都可能幂等跳过。以事务确认新增为准，不能用方法返回 nil 直接累加收入。扣款、上游估算费用、工具费、价格倍率分别展示。金额对账以 MySQL 已提交记录与钱包流水为准，监控指标用于趋势与异常发现。

**建议告警试运行参数**（未根据生产基线校准）

| 触发条件 | 优先排查 |
| --- | --- |
| 任一计费任务同时无法入库和落盘，或出现待人工处理任务 | 分别通知值班和账务负责人。检查 MySQL、磁盘与补偿列表，避免重复扣款 |
| 到期未处理的最老计费任务逾期超过 5 分钟，持续 3 分钟 | 检查恢复 Job、数据库锁、每批处理能力、本机 spool。退避中的任务以 next_attempt_at 判断到期 |
| 5 分钟有效在线生成至少 100 次且系统失败率超过 2%，持续 5 分钟 | 按协议、模型、时间段筛查。关联合格请求的准入失败、上游错误、流中断和网关写出异常 |
| 关键模型有需求，所有服务实例都没有健康且符合路由的候选渠道，持续 2 分钟 | 分开看配置缺失、冷却、隔离、额度耗尽与临时满载，核对采样是否可用 |
| 近 10 分钟首输出 P95 超过同模型同模式基线 2 倍，且样本至少 100 次 | 对比调度、上游和下行写出。独立观察首输出超时比例，防止只剩成功样本 |
| 单渠道上游 429 或切换率显著上升，最终成功率仍正常 | 先发预警，查看备用渠道余量、凭据和订阅额度。低流量渠道采用更长窗口 |

可用性指标建议以完成和系统失败的在线有效生成作为分母，系统失败为分子。已确认的用户取消、无效参数、鉴权拒绝和约定配额超限单列。合规请求因内部容量耗尽、调度异常或上游不可用而失败应计入系统失败。语义截断按原因归类，原因未知单列并跟踪占比。并列展示全部请求的结果分布，防止排除项掩盖真实体验。

## 4. 第二批和后续工作

| 顺序 | 内容 | 可以解答的问题 |
| --- | --- | --- |
| P1 | 分阶段耗时与 OpenTelemetry。HTTP 或 WS 单轮 → 鉴权、余额预检、路由、报价、准入、转换、每次上游尝试、写出、计费入队。后台轮询和结算通过 span link 和持久化 ID 串联。选用并锁定 [GenAI 语义约定](https://opentelemetry.io/docs/specs/semconv/gen-ai/)，记录模型和 token 元数据 | 慢在网关、重试退避、上游连接、模型生成还是慢客户端？ |
| P1 | 渠道/分组看板。展示首试成功率、切换挽回率、上游尝试数与实际发起过上游调用的生成数之比、候选淘汰原因、健康状态迁移、共享组占用、租约丢失、粘性命中与临时借用 | 哪个渠道在拖慢请求？哪组备用容量在持续消耗？ |
| P1 | OAuth 刷新成功/失败/退避、即将过期账号，5 小时和 7 天额度样本年龄、耗尽数、预计重置、仅监控模式，调度用量快照年龄与降级次数。按实例记录重载成败、上次成功时间、版本同步待重试 | 账号不可用是凭据、额度、旧配置还是采集失败？ |
| P1 | Go 进程、GC、goroutine、MySQL 连接池占用与等待、Redis 操作错误/延迟、磁盘容量、WS 活跃连接与断开原因、任务耗时和超期、观测数据丢弃计数 | 问题起于上游还是本地依赖？观测链路有没有停止上报？ |
| P1 | 管理操作审计。记录操作人、时间、对象、结果、变更字段名和配置版本。重点覆盖调度/渠道、费率、额度、钱包调整、授权状态和人工重试。敏感字段只记录是否变更 | 异常开始前是否有人改过配置？哪些实例已生效？ |
| P2 | 模型和分组的费用趋势、缓存读写占比、每千次成功生成的费用、用量缺失率、费用突增。按需增加脱敏会话聚合、低频合成探测和长期 SLO | 费用增长来自请求量、模型切换、上下文增长、缓存变化还是倍率调整？ |

### 接入方式和边界

- 在 `internal/pkg` 放技术采集组件，由 `cmd/server/ioc` 装配。Gin 负责入口和下行写出，Chat 负责生成用例与 Responses，Gateway 负责准入与调度，Providers 记录真实上游调用，Billing 和 Repository 确认事务结果，Job 记录执行情况。保持 domain 不依赖 SDK。
- 优先在内网独立监听器暴露 Prometheus `/metrics`，避免受公共限流、鉴权和访问日志影响。用 Grafana 加告警规则快速验证，已有平台可直接复用。OTLP 通过 Collector 送往现有追踪后端。结构化日志走已有管道。无需第一期就引入专用分析数据库。
- 所有实例的本地事件计数先取 rate 再聚合。直方图先按 le 和目标维度聚合桶再算 P95/P99。Redis 全局 RPM、分组并发、MySQL 队列等共享快照用单采集者或按来源去重。实例内冷却不能直接当成集群状态。采集失败时报告不可用和最后成功时间，避免填零。
- 指标仅使用受控枚举与有限模型目录。未知模型归 other，渠道数大时对标签设上限。禁止把用户、Key、IP、原始模型字符串、请求 ID、会话、错误文本、任意工具名放进指标标签。逐请求字段进入受控日志与追踪。采样时保留全量低基数计数，通过 Collector 尾采样优先保留错误、慢请求和切换样本。
- 数据库和磁盘快照定时采集，避免每次抓取全表扫描。运行遥测使用有界缓冲、批量导出和超时，导出失败不得阻塞请求。维持现有计费持久化、租约释放、价格快照和幂等语义。
- 后台保留现有运营首页、Usage 和失败补偿入口。新增「运行监控」查看 15 分钟、1 小时、24 小时的生成结果、首输出、吞吐、渠道和积压。详情支持按异常时间、模型、渠道和请求 ID 查询。Prometheus 由后端受控查询，用户侧继续按归属隔离。没有监控栈的部署可先提供受限时间段的 Usage 汇总，清楚标明入库延迟和样本范围。

### 建议交付顺序

| 批次 | 可独立交付的改动 | 完成标准 |
| --- | --- | --- |
| 1 | 日志脱敏、统一 ID 长度、按 ID 检索、结构化终态与尝试事件 | 能从一次反馈定位多次尝试、流式错误和关联账务，无需启用追踪服务 |
| 2 | 进程内计数器与直方图、结算与后台任务积压、内网抓取、告警与基础看板 | 可复现下表场景，故障时指标有变化、恢复后告警可解除 |
| 3 | 管理端运行监控与异常明细，分阶段追踪、渠道和账号历史 | 从异常曲线可以进入同一时间窗的相关请求，再定位到慢阶段或失败渠道 |
| 4 | 按真实流量设置 SLO、成本异常和会话汇总 | 高低流量模型各有适用的窗口与告警阈值，有明确的值班处理人及处理步骤 |

## 5. 上线验收清单

| 模拟场景 | 预期 |
| --- | --- |
| 无效密钥、IP 限流、余额不足、用户并发拒绝、全部渠道满载 | 分别可定位到鉴权、限流、预检、准入或容量。没有发出的上游请求保持零次，原 RPM 语义不变 |
| A 同节点重试一次后切到 B 成功 | 1 次生成、3 次实际尝试、1 次同节点重试、1 次切换、1 次挽回，能查到各次耗时，账务不重复 |
| SSE 仅心跳后超时、首输出后卡住、缺终态 EOF、最后 Flush 失败、客户端取消 | 入口状态与业务终态并列，各轮仅一个最终结果。心跳不产生 TTFT，写出失败与上游故障可区分 |
| WS 同连接预热后两轮生成，第二轮失败 | 1 个握手、2 轮生成、2 个执行 ID，失败定位到第二轮 |
| 后台 Responses 提交后断线，主动查询与轮询同时看到终态 | 提交与执行时长分开，后台终态与实际结算各计一次，查询不算新生成 |
| MySQL 故障触发落盘，恢复后重复消费同任务 | 能看到本地积压和恢复时长，重复处理不重复累加已结算金额 |
| Redis 或遥测出口不可用、两副本共享同一 Redis 与数据库 | 保留既有限流与准入策略，统计不可用有标识，导出失败可见，共享快照不翻倍 |
| 同一外部 ID 被复用、长 ID、不同用户使用同一 ID、OAuth 回调 | 执行可区分，用户无法查看别人的请求，日志与追踪中没有回调参数或凭据 |

实现阶段分批验证，可先覆盖相关包的竞态测试，再执行 `make test` 和 `make lint`。涉及后台界面时在 `web/admin` 执行 `npm run lint` 与 `npm run build`。部署前对比开启和关闭遥测的吞吐、首输出 P95、内存和时间序列数量。

## 6. 第一阶段的部署与验收

### 运行和检查

1. 自动迁移部署由 GORM 更新表结构。手工管理的库在 029 之后依次执行一次 [030_observability.sql](../scripts/mysql/030_observability.sql)、[031_trace_links.sql](../scripts/mysql/031_trace_links.sql) 和 [032_monitoring.sql](../scripts/mysql/032_monitoring.sql)。两种方式择一，旧记录中已截断的 ID 无法还原。
2. 使用仓库的 `--config=./config/config.yaml` 时，指标端点为 `http://127.0.0.1:9091/metrics`。在 macOS OrbStack 上先执行 `make dev-deps`，让容器内的 Prometheus 抓取 `host.docker.internal:9091`。不传配置文件时监听默认关闭。环境变量 `METRICS_ADDR` 优先，显式设空可关闭监听和积压快照任务。独立监听器无应用层鉴权，只允许可信网络访问。
3. Compose 示例默认在容器内监听 `:9090`，未发布到宿主机。使用内置抓取配置时保持该地址。首次启动前通过环境变量设置 `GF_SECURITY_ADMIN_PASSWORD`，执行 `docker compose --profile monitoring up -d --build`。Grafana 管理员为 `admin`，已有数据卷沿用原密码。Prometheus 保留 15 天数据，每 15 秒抓取及评估一次。
4. 在 [Targets](http://127.0.0.1:9090/targets) 检查 `ai-gateway:9090`，确认 `up{job="ai-gateway"}` 为 1。检查 `aigw_snapshot_available` 的 billing、responses、spool 三个来源。无请求时生成和用量序列可能尚未创建。
5. 查看 [Grafana 运行监控](http://127.0.0.1:3000/d/ai-gateway) 和 [Prometheus 告警](http://127.0.0.1:9090/alerts)。看板由仓库中的 [JSON](../deploy/monitoring/grafana/dashboards/ai-gateway.json) 自动加载。阈值供试运行，按实际流量调整。未接入 Alertmanager，不会主动发送消息。

`metricsModels` 和 `metricsChannels` 分别接受最多 64 个有效模型名和正整数渠道 ID。仓库的本机配置启用了 `monitoring.discoverChannels`。仅当渠道清单为空时，网关在成功载入调度配置时按 ID 升序登记有效渠道。非空清单优先。进程保留已登记的 ID，达到上限后不再登记新 ID。模型仍只按显式清单区分。清单外的值在上游尝试指标中归为 `other`，无法单独计算渠道质量。示例中网关进程与 Prometheus 使用不同网络命名空间。

```yaml
metricsModels: ["model-a", "model-b"]
metricsChannels: [1, 2]
```

### 从一条反馈定位故障

- 客户端可复用 `X-Request-ID`，也可使用 `X-Client-Request-Id`。去除首尾空白后仅接受 1 至 128 字节无空格可打印 ASCII。无效值重新生成。HTTP 返回 `X-Execution-ID`，WebSocket 每轮独立生成执行 ID，连接日志和每轮日志共用 `connection_id`。
- 在审计页按请求 ID 或执行 ID 精确查询。用户只能查本人记录，管理员可按最终上游请求 ID 查询。用 `execution_id` 查结构化日志，按 `attempt_no` 查看各次渠道、上游 ID、状态、耗时和终态。通过 `billing_task_id` 或 `response_id` 关联结算。任务结算前审计列表可能还没有数据。
- HTTP 200 仅表示 HTTP 状态。生成结果以网关下行交付为准，首输出以 Chat 首次观察到文本、推理或工具等有效输出为准。输入计数、查询、预热不进入生成或上游推理尝试计数。上游重发按实际发出的请求计数。后台提交和异步执行分开统计，任务终态只在首次成功提交结算后计一次。
- 在线失败率分母取 `completed` 和 `failed`。拒绝、取消、未完成单独展示。上游没有报告用量时，只记录估算或缺失的来源，避免将分片数加入 Token 吞吐。请求量按完成时间计算，与调度入口的实时 RPM 存在时间差。

### 告警与排障

| 触发情况 | 排查方法 |
| --- | --- |
| 抓取失败持续 1 分钟，或快照失败持续 2 分钟 | 核对监听地址、网络与对应的数据库或本机目录。采样失败会移除该来源的队列值，并保留上次采样成功时间 |
| 入库且落盘失败，或出现待人工处理任务 | 按执行 ID 核对账务，检查 MySQL、目录可写性和磁盘容量。补偿沿用原任务 ID |
| 本地文件年龄超过 2 分钟持续 1 分钟，或到期结算、轮询逾期超过 5 分钟持续 3 分钟 | 检查本机落盘目录、恢复任务和响应轮询。退避期间不会按创建时间误报逾期 |
| 任务从上次成功或启用起超过 3 个周期且至少 2 分钟未成功，并持续 1 分钟 | 按实例及 task 查调度器日志和单项失败计数。未启用的任务不参与 |
| 在线失败率或上游 429 持续 5 分钟超阈值 | 对照生成、尝试和流终态，检查渠道余量和重试。5 分钟在线样本至少 100 次且失败率超过 2%，或 10 分钟上游样本至少 20 次且 429 比例超过 10% |

[规则](../deploy/monitoring/ai-gateway-rules.yml)假设同一抓取任务对应一套共享数据库。共享队列按 job 取最大值，本地落盘按实例看。待首次、到期重试、退避和人工处理互斥，`due` 是另一个包含已到期首次任务和重试任务的视图，不能再与这些状态相加。使用不同数据库的集群应分别配置抓取任务并对应调整规则和看板的选择器。

执行 `make test-monitoring` 可使用固定版本的 promtool 检查抓取配置和[告警用例](../deploy/monitoring/ai-gateway-rules.test.yml)。执行 `make test` 覆盖流式终态、故障转移和请求归属。设置指向专用测试库的 `AI_GATEWAY_TEST_MYSQL_DSN` 后还会执行迁移、积压采样、重复结算和价格快照集成测试。测试账号需要在测试实例创建和删除独立数据库的权限。

## 7. 与 notification-platform 的采集方式对照

核对版本为 [flycash/notification-platform 的 a61b0bd](https://github.com/flycash/notification-platform/tree/a61b0bdd49cc18509f39c61dc6f388d4d94e596f)。

| 参考实现 | AI Gateway 的做法 |
| --- | --- |
| [gRPC 拦截器](https://github.com/flycash/notification-platform/blob/a61b0bdd49cc18509f39c61dc6f388d4d94e596f/internal/api/grpc/interceptor/metrics/metrics.go#L67) 记录入口次数、错误和时长 | [Gin 中间件](../internal/api/http/middleware/logger.go)按路由模板收尾，覆盖鉴权和 panic。WS 连接时长单列 |
| [MetricsSender](https://github.com/flycash/notification-platform/blob/a61b0bdd49cc18509f39c61dc6f388d4d94e596f/internal/service/sender/metrics_sender.go#L85) 用装饰器统计一次业务发送 | [Chat](../internal/service/chat/observation.go) 开始一轮生成，[下行写出](../internal/api/http/handler/stream.go)决定交付结果，覆盖 HTTP 建流后发生的错误 |
| [Provider 装饰器](https://github.com/flycash/notification-platform/blob/a61b0bdd49cc18509f39c61dc6f388d4d94e596f/internal/service/provider/metrics/provider.go#L84) 按供应商与渠道记录一次 Send | [实际 HTTP 发送](../internal/pkg/metrics/execution.go)与[流终态](../internal/service/gateway/timeouts.go)配对。一次 Provider 调用内部的 OAuth 重发也可见 |
| [Wire 装配](https://github.com/flycash/notification-platform/blob/a61b0bdd49cc18509f39c61dc6f388d4d94e596f/cmd/platform/ioc/wire.go#L164) 和 Sender、Provider 的全局注册及 Summary | [Wire](../cmd/server/ioc/wire.go) 为各应用创建独立注册表，通过 HTTP 和任务上下文传递。延迟使用 Histogram，先按桶汇总多个实例，再计算 P95 |
| [Redis Hook](https://github.com/flycash/notification-platform/blob/a61b0bdd49cc18509f39c61dc6f388d4d94e596f/internal/pkg/redis/metrics/metrics.go#L108) 和 [GORM 插件](https://github.com/flycash/notification-platform/blob/a61b0bdd49cc18509f39c61dc6f388d4d94e596f/internal/pkg/database/metrics/metrics.go#L104) | [网关的 Hook 和插件](../internal/pkg/metrics/dependencies.go)同时采集操作次数、耗时与追踪。Redis 命令使用白名单，GORM 仅保留操作类型。未命中、取消和超时单独分类 |

## 8. 第二阶段的依赖指标与分布式追踪

### 开关与迁移

- 指标复用第 6 节的 `METRICS_ADDR`。启用后无需另配 Redis 和 MySQL 采集器。指标和追踪均关闭时不安装 Hook 和插件，日志导出可独立启停。
- 手工管理数据库时，已执行 030 的环境还需执行一次 [031_trace_links.sql](../scripts/mysql/031_trace_links.sql)。即使暂不开追踪也要升级，写入 ResponseRef 时会使用新列。自动迁移部署由 GORM 处理。旧的待结算记录保留原处理方式。
- 追踪通过 OTLP/HTTP Protobuf 发往 Tempo。环境变量 `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` 覆盖下方 YAML，显式设空可关闭。只提供主机和端口时自动补上 `/v1/traces`。全容器部署时 Compose 使用 `http://tempo:4318/v1/traces`。

```yaml
tracing:
  endpoint: "http://127.0.0.1:4318/v1/traces"
  sampleRatio: 1
  trustIncoming: false
  propagateUpstream: false
```

仓库的开发配置使用 100% 采样，便于逐条查询。部署到生产环境前应按流量和存储容量下调 `tracing.sampleRatio`，范围为 0 到 1。省略比例时按根追踪采样 10%，未配置地址时关闭追踪。仅在入口代理可信且会校验请求头时开启 `trustIncoming`，此时继承合法 W3C `traceparent` 和父级采样决定。仅在上游允许关联时开启 `propagateUpstream`，每次推理尝试使用自己的父子关系，默认不向上游注入追踪头。

### 排查一次慢请求

1. 在响应头或访问日志中找到 `X-Trace-ID` 或 `trace_id`，在追踪后端按服务名 `ai-gateway` 查询。未采样的请求也能获得 ID，但不会导出 Span。可用执行 ID 回查审计和结构化日志。
2. 对比鉴权 `gateway.auth`、余额检查 `gateway.balance`、路由 `gateway.route`、报价 `gateway.pricing`、准入 `gateway.admission` 和转换 `gateway.convert`。依赖调用以 `redis.*` 和 `mysql.*` 显示。只在实际执行某阶段时记录。
3. 在 `gateway.generation` 查看终态、尝试次数和首次有效输出事件 `first_output`。每次 `gateway.upstream` 标注尝试类型、序号、渠道和响应头事件。SSE 的 `gateway.sse.delivery` 覆盖接收和写出期间，与上游区间重叠，不能直接相加。WebSocket 每个有效生成轮次独立采样，使用链接关联采样过的连接。
4. 查看 `billing.enqueue` 和 `billing.settle`。普通计费快照与后台 Responses 引用只为已采样的请求保存 55 字节的追踪关联值。异步补偿、`responses.poll` 和 `responses.settle` 在不同追踪间使用 Span Link。原始请求和后续任务分别采样，可能只看到其中一侧。实际扣款与幂等仍由原事务控制。

使用 OpenTelemetry Go SDK 1.41 和语义约定 v1.39.0。模型和渠道使用第 6 节的白名单，未安装指标采集器时统一显示 `other`。只给上游明确报告的用量写入 `gen_ai.usage.input_tokens` 和 `gen_ai.usage.output_tokens`。新增指标与追踪均不采集 SQL 文本、表名、Redis 键值、请求正文、提示词、认证信息、原始错误正文或 Baggage。

### 指标与告警

[Grafana 依赖与追踪](http://127.0.0.1:3000/d/ai-gateway-dependencies) 的 [8 个面板](../deploy/monitoring/grafana/dashboards/dependencies.json) 展示各类调用量、P95、依赖故障、连接池占用与等待、追踪导出。使用原有数据源和看板自动加载目录。

| 指标 | 口径 |
| --- | --- |
| `aigw_dependency_operations_total` | 按 system、operation、result 计数。Redis 连接、命令和管道分别记录，管道按批次统计。忽略 HELLO、CLIENT 协商。GORM 统计 create、query、update、delete、row、raw 回调。嵌套加载会单列，行迭代阶段发生的错误可能在回调结束后才可见 |
| `aigw_dependency_duration_seconds` | 按依赖和操作类型记录客户端耗时分布，包含连接等待。Redis 首次 EVALSHA 缺少脚本、空结果和 GORM 未找到记录归为 miss |
| `go_sql_*` | 从本机连接池读取连接数、连接等待次数与等待总时长。连接数未设上限时不显示占用率 |
| `aigw_trace_export_spans_total` | 按批次导出结果累计 Span 数。队列最多 2048 个 Span，每批最多 256 个，最长 1 秒发起一批，单批超时 3 秒。导出失败不重试。队列满时丢弃新 Span，未入队的 Span 不计入导出计数 |

新增告警按实例评估。每种依赖近 5 分钟非取消调用至少 100 次且错误和超时比例超过 5%，持续 3 分钟时告警。MySQL 连接池使用率超过 90% 且最近 5 分钟有等待，持续 5 分钟时告警。OTLP 日志和追踪分别在最近 5 分钟有导出失败时告警，恢复后等失败样本移出窗口再解除。告警留在 Prometheus，外部消息通知需另行配置。

执行 `make test-monitoring` 校验规则。执行 `go test -race ./internal/pkg/logexport ./internal/pkg/metrics ./internal/pkg/tracing ./internal/api/http/handler ./internal/integration` 验证采集、关联、脱敏和故障降级。GORM 与手工升级测试需要第 6 节所述的专用测试数据库。

## 9. Loki 日志与 Tempo 调用链

### 启动与验证

在仓库根目录执行 `make dev-deps`，按原方式在宿主机启动或重启 Go 网关。网关直接通过 OTLP/HTTP 发送日志和追踪，宿主机进程无需挂载日志目录或开放 Docker 套接字。后端不读取 Compose 的 `.env`，手动启动时请使用 `--config=./config/config.yaml` 或在命令行设置环境变量。

| 信号 | 宿主机开发配置 | Compose 内网地址 | 覆盖环境变量 |
| --- | --- | --- | --- |
| 日志 | `log.endpoint` 为 `http://127.0.0.1:3100/otlp/v1/logs` | `http://loki:3100/otlp/v1/logs` | `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` |
| 追踪 | `tracing.endpoint` 为 `http://127.0.0.1:4318/v1/traces` | `http://tempo:4318/v1/traces` | `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` |

显式设空可单独关闭任一导出。只给出日志接收端的主机和端口时默认使用 Loki 路径，标准 Collector 需显式填写 `/v1/logs`。单机示例使用独立数据卷，Loki 和 Tempo 的保留期均设为 7 天。两个服务都未开启用户鉴权，宿主机端口只绑定回环地址，Tempo 查询端口 3200 仅在容器网络内可用。请限制 Grafana 和容器网络的访问权限。

以下命令能在不调用上游模型时产生一条可查询的请求。未附带 API 密钥，预期返回 401。

```bash
curl -si http://127.0.0.1:8081/v1/models | grep -Ei '^(HTTP/|X-(Trace|Request|Execution)-ID:)'
```

1. 打开 [Grafana 日志与调用链](http://127.0.0.1:3000/d/ai-gateway-logs-traces)，输入返回的请求 ID。展开日志，点击 TraceID 旁的链接进入 Tempo。也可在 [Explore](http://127.0.0.1:3000/explore) 选择 **AI Gateway Tempo**，直接按 Trace ID 查询。新请求进入 TraceQL 搜索列表可能延迟约 30 秒。
2. 从 Tempo 的 Span 反查日志时，Grafana 将资源属性 `service.name` 映射到 Loki 的 `service_name`，再按 Trace ID 过滤。长流的访问日志在请求结束后写入，建议从根 Span 反查。健康检查和静态资源没有入口 Span。
3. 在 **AI Gateway Loki** 用 `{service_name="ai-gateway"} | json | status >= 400` 查询异常响应，或用 `{service_name="ai-gateway"} |= "替换成实际执行ID"` 关联生成、尝试和计费。在 **AI Gateway Tempo** 用 `{ resource.service.name = "ai-gateway" && kind = server }` 查入口追踪。若没有数据，先核对时间范围、后端是否已重启、配置覆盖及采样率，再检查两个导出计数的 `failed` 标签。

### 数据范围与降级

- [Zap 导出通道](../internal/pkg/logexport/core.go) 只接受指定的访问、认证与限流、生成、上游请求、计费、后台任务和进程事件。日志等级沿用 `log.level`，本地格式由 `log.format` 控制。集中日志是 JSON，不复制控制台输出、启动密码、认证头、查询串、原始错误、SQL、堆栈或请求正文。
- 请求 ID、执行 ID、Trace ID 等只出现在日志正文中，不作为 Loki 索引标签。集中日志中的外部请求 ID 限 1 至 128 个 ASCII 字母、数字、点、下划线、冒号或连字符，排除 `sk-`、`eyJ` 前缀。请勿把任何凭据放入请求 ID。不符合格式时可用网关返回的执行 ID 查询。
- `aigw_log_export_records_total{result=~"success|failed"}` 按批次结果累计日志条数。日志队列容量 2048 条，满时淘汰最旧记录，每批最多 256 条，常规刷新间隔 1 秒，导出超时 3 秒。队列淘汰不计入导出计数。日志和追踪异步导出，失败不重试，停机分别限时刷新。未采样、队列溢出或接收端不可用时可能缺少对应数据，账务审计以业务库为准。

## 10. 网关后台运行监控

使用网关管理员账号访问 [运行监控](http://127.0.0.1:8081/admin/monitoring)，默认打开近 1 小时的「运行总览」。可选 15 分钟、1 小时、6 小时、24 小时、7 天。切换到「渠道质量」后点击渠道名称打开详情，或从「提供商」的质量摘要进入。保留当前地址可直接返回对应渠道和时间范围。原仪表盘和 Grafana 设置均可保持不变。

### 部署与数据源

- 更新管理前端产物并重启 Go 进程。按第 6 节运行本机依赖。前端由网关提供时，从仓库根目录启动 Go，确保存在 `web/admin/dist/index.html`。
- 本机查询地址为 `monitoring.prometheusURL` 和 `monitoring.lokiURL`。Compose 使用 `http://prometheus:9090` 和 `http://loki:3100`。环境变量 `MONITORING_PROMETHEUS_URL`、`MONITORING_LOKI_URL` 优先，显式设空可关闭各自的查询。查询地址与日志和追踪的 OTLP 写入地址分开配置。
- 后端仅向配置的内网服务发送固定表达式，不转发用户凭据。渠道与模型页面使用有管理员权限校验的 `/api/admin/monitoring/channels`、`/api/admin/monitoring/channels/:id` 和 `/api/admin/monitoring/models`。参数 `period` 只接受 `15m`、`1h`、`6h`、`24h`、`7d`。
- 同一抓取任务下的网关须共享渠道编号和业务库。多实例建议使用一致的显式渠道清单。Prometheus 按实例处理计数器重置，再合并渠道数据。趋势分别以 1 分钟、3 分钟、15 分钟、1 小时、6 小时为间隔，增量计算多读一个默认抓取间隔（15 秒）以覆盖相邻时间段的边界。次数为采样估算值。
- 当前调度快照不受时间选择影响。并发和粘性会话来自调度存储，隔离与冷却取处理本次管理请求的网关实例。满载、禁用、冷却、隔离、未授权、未参与调度和额度耗尽分别展示。额度预警仍可调度。实际分配还受模型、分组与路由规则约束。

### 指标口径

渠道事件使用 `aigw_channel_events_total{channel,event}`。只计算发起过实际上游调用的在线生成。输入计数、后台轮询、纯调度跳过不计入。

| 页面指标 | 如何计算 |
| --- | --- |
| 尝试成功率 | 所有完成的上游尝试数除以全部尝试数，包含同渠道重发与切换接入。流式请求看上游终态 |
| 首试成功率 | 首次尝试完成数除以首次尝试数，按首次尝试结束时间统计 |
| 最终成功率 | 首选该渠道的请求中，最终交付成功数除以成功与失败数之和。排除拒绝、取消和未完成。切换后成功仍归属首选渠道 |
| 渠道切换率 | 发生过跨渠道切换的请求数除以有实际尝试的已结束请求数。两者在同一请求结束时计数，每个请求至多计一次切换。同渠道重试另计 |
| 平均首字 | 从实际发出本次上游请求到首段有效流式输出的平均时间。模型页则从入库记录读取请求级首字耗时，忽略缺失值 |
| 渠道生成速度（估算） | 仅统计上游报告最终用量的在线流。上游拆分推理用量时，扣除推理 Token，取首末非推理输出时间；否则取总输出和全部有效输出时间。各流匹配的 Token 数减一后求和，除以对应的总秒数。排除少于两个 Token、首末间隔不足 1 毫秒的样本，不含首字等待和收尾时间 |
| 单次请求端到端 TPS | 使用记录、审计日志和仪表盘按输出 Token 总数除以请求总秒数，包含首字等待和推理。流式与非流式均可计算，不使用渠道生成速度。详见[单次请求输出速度](../README.md#单次请求输出速度) |
| 模型性能 | 按所选时段的已入库记录汇总请求量前 100 的模型。2xx 占比按响应状态码计算，流中断可能发生在返回 200 之后 |

例如首试渠道 A 返回 429，切换到 B 后完成。A 记一次限流、一次首试、一次切换、一次切换成功和一次最终交付成功。B 记一次承接切换和一次尝试成功。该请求不会再增加 B 的首试数或最终交付数。

### 排查与告警

1. 新进程启动后先等 Prometheus 采集基线，再发测试请求并等待下一次抓取。检查 [Targets](http://127.0.0.1:9090/targets) 和 `aigw_channel_events_total{event="attempt"}`。缺少有效样本时显示横线。历史上已合并到 `other` 的数据无法回填。
2. 渠道详情展示 Loki 最近 40 条相关尝试。箭头表示切换方向。OAuth 刷新另取最近 40 条，只记录实际获得刷新租约后的结果。额度显示订阅账号当前快照，趋势只展示该渠道上报且在采样时有效的用量。
3. 入库请求只取最终渠道的最近 20 条。可由尝试记录或入库请求按执行 ID 跳转审计日志。尚未结算或未入库时可能没有对应记录。追踪编号可按第 9 节在 Tempo 中查询。
4. Prometheus 不可用时仍能看当前调度状态、日志和入库数据。Loki 不可用时仍能看趋势和入库请求。调度快照读取失败时，不将缺失的并发数视为零。渠道目录本身依赖业务库或可用缓存。
5. 新增 `AIGatewayChannelSwitchRateHigh` 试运行规则。近 10 分钟首选某渠道且已结束的请求至少 50 次，切换率高于 20% 持续 5 分钟时触发。更新规则后需让 Prometheus 重新加载规则。检查[告警列表](http://127.0.0.1:9090/alerts)，再对照该渠道的限流、超时和切换去向。未接入外部通知。

## 11. 运行总览、请求链路与告警中心

这三个页面共用网关管理员登录态。下表的接口均以 `/api/admin/monitoring` 开头。查询由后端直接访问内网数据源，不使用推理请求的 `HTTP_PROXY` 或 `HTTPS_PROXY`。单次数据源查询限制为 4 秒、2 MiB，超出限制时对应区域提示不可用。缺少数据的指标显示横线。

| 页面 | 接口 | 数据来源和刷新间隔 |
| --- | --- | --- |
| 运行总览 | `GET /live`、`GET /summary` | 实时数据每 10 秒读取调度存储和 Prometheus。趋势与汇总每 30 秒更新，7 天视图每 2 分钟更新 |
| 请求链路 | `GET /traces`、`GET /traces/:traceId` | Tempo 查询已采样的网关请求，列表刷新间隔同趋势 |
| 告警中心 | `GET /alerts` | 每 30 秒读取 Prometheus 的当前规则和历史触发样本 |

### 运行总览

- 每分钟请求数来自全局 60 秒滑动窗口，按进入调度的请求计数。当前并发是各渠道在途请求数之和，共享并发不会再加一次。两项均为当前值，切换历史时段不影响它们。
- 每分钟词元数按最近一分钟 `aigw_tokens_total` 的输入和输出增量估算。缓存分类可能与输入重叠，单独的缓存计数不再累加。上游未报告用量时无法补算。
- 在线请求按生成结束时间计入 `aigw_online_requests_total`，包括进入生成后、发起上游调用前就结束的请求。重试和渠道切换只记一次，后台提交不计入。成功率为成功数除以成功数与失败数之和。未采集新指标的实例回退到 `aigw_generations_total{mode="online"}`。短时窗口及低流量下，采样和取整可能导致趋势之和与汇总略有差异。

### 缓存命中率

- 命中率为有效请求的缓存读取 Token 总和除以这些请求的总输入 Token 总和。OpenAI Chat 和 Responses 的输入已包含缓存读取。Anthropic 的总输入为普通输入、缓存读取与缓存写入之和。上游协议由最终渠道决定。输出和工具调用不参与计算。
- 缓存读取明确为零且总输入为正时记作未命中。上游未返回读取量、无法判断上游协议、计数异常或总输入为零时显示横线，此类记录仍保留在日志和总用量中。命中请求占比按请求数计算。命中与未命中的平均首字耗时分别取有首字耗时的样本，不能据此单独判断缓存带来的加速。
- 仪表盘累计指标、平台趋势、个人每日趋势、模型性能及使用记录使用已入库数据。使用记录和审计日志的查询参数 `cache=hit|miss|unknown` 分别筛选有命中、未命中和无有效样本的记录。增加 `summary=1` 可按相同权限和筛选条件获取跨页统计。原始输入字段与计费口径不变，`contextTokens` 表示总输入，`cacheReadTokens / cacheInputTokens` 表示汇总命中率。
- 运行总览和渠道质量使用 `aigw_channel_tokens_total`。按实例计算增量，再合并 `cache_read` 与 `cache_input`。归属最终上游渠道，未单独跟踪的渠道并入 `other`。后台 Responses 完成结算时计入。新指标从升级后的抓取开始，无法从旧的原始输入计数器回填。短时段的采样估算可能与数据库统计不同。

### 请求链路

本机 OrbStack 示例将 `monitoring.tempoURL` 设为 `http://ai-gateway-tempo-1.orb.local:3200`，Compose 内使用 `http://tempo:3200`。更换 Compose 项目名或容器运行环境时，可用 `MONITORING_TEMPO_URL` 指定后端能直连的 Tempo 查询地址，显式设空可关闭查询。追踪导出使用独立的 OTLP 地址，默认指向 4318 端口。修改配置后重启 Go 进程。

1. 点击「运行总览」中的柱形查看该时间段，或在「请求链路」筛选失败、多次尝试和生成耗时至少 5 秒的请求。每次最多显示 50 条采样记录。列表还包含后台提交，采样范围和统计时间与请求量趋势可能不同。
2. 执行 ID 使用响应头 `X-Execution-ID`，在所选时段内搜索。追踪 ID 使用 `X-Trace-ID`，可直接查详情。新请求进入搜索列表可能需要约 30 秒。未采样、导出失败或超过保留期时无法还原。示例 Tempo 保留 7 天。
3. 点击一条记录可查看入口鉴权、调度、上游状态码与响应头等待、首字、交付和计费。竖虚线标记首次有效输出。阶段可能并行，异步结算可能晚于响应结束。写出成功只代表网关已写出响应，生成结果单独展示。仅显示 `metricsModels` 清单中单独采集的模型。
4. 可从渠道详情或审计日志打开链路，再按执行 ID 返回审计日志。后台结算、重试补偿可能在独立链路。账务核对以业务库为准。

### 告警中心

「触发中」和「等待触发」来自 Prometheus 的 `ai-gateway` 规则组。可按规则名称、渠道或实例搜索，点击渠道编号可查看对应的质量详情。「告警规则」列出持续时间要求、当前状态和最近一次评估情况。

时间范围仅影响「时段内已恢复」。后端按规则和影响范围合并连续的 `ALERTS{alertstate="firing"}` 样本，取最后一个有样本的时间段末尾估算恢复时间。6 小时以内按 15 秒分组，24 小时按 1 分钟，7 天按 5 分钟。短暂停顿可能被合并，采集空档可能造成误差。标记为「≤」的记录可能早于查询起点。当前仍在触发的区间、已删除或评估异常的规则不计作恢复。页面只读，不发送外部通知。
