# 部署选项

默认安装只用 [compose.yaml](../compose.yaml)。需要支持 `docker compose up --wait` 的 Compose 插件。网关镜像包含管理后台、初始化程序和监控配置，不需要宿主机安装 Go、Node 或其他脚本。首次安装时 `init` 生成独立密钥，运行结束显示 `Exited (0)` 是正常的。

## 访问和端口

默认访问地址为 `http://127.0.0.1:8081`。如果部署在服务器，从自己的电脑执行 `ssh -N -L 18081:127.0.0.1:8081 用户名@服务器`，然后访问 `http://127.0.0.1:18081`。正式对外访问建议用 HTTPS 反向代理，数据库和 Redis 不需要映射端口。

在 `compose.yaml` 旁创建可选的 `.env`，仅填需要覆盖的项，修改后执行 `docker compose up -d --wait`。例如：

```dotenv
PORT=8082
LOG_LEVEL=info
```

更多选项见 [.env.example](../.env.example)。需要固定版本时设置 `AI_GATEWAY_IMAGE=rermrf/ai-gateway:发布标签`，使用包含 `/app/init.sh` 的新版本镜像。首次管理员密码只在创建管理员时写入日志，重启不会重置。

## 开启监控

在 `.env` 中加入 `COMPOSE_PROFILES=monitoring`，再执行 `docker compose up -d --wait`。网关同步开启采集和查询，额外运行 Prometheus、Grafana、Loki、Tempo。不要仅在命令行指定 `--profile monitoring`，这不会向网关传递开关。首次启动后等两轮抓取，再查看「运行监控」。Loki 启动时可能需要一两分钟才会就绪。

Prometheus 和 Grafana 仅绑定本机 `9090` 和 `3000`，可用 `PROMETHEUS_PORT` 和 `GRAFANA_PORT` 修改。Grafana 管理员为 `admin`，在本机执行 `docker compose exec grafana cat /run/keys/password` 查看初始密码，登录后改密。看板和采集配置由镜像提供，`data/monitoring/config` 不是用户配置目录，初始化时会同步覆盖。

关闭：先执行 `docker compose stop grafana prometheus loki tempo`，从 `.env` 移除 `COMPOSE_PROFILES=monitoring` 后再运行 `docker compose up -d --wait`。监控关闭时，使用记录、审计及计费照常工作。

## 数据与备份

```text
compose.yaml
.env                  # 可选
data/
  app/                # 计费补偿等应用数据
  keys/               # 数据库、Redis、JWT、OAuth 和 Grafana 密钥
  mysql/              # MySQL 数据
  redis/              # Redis 数据
  monitoring/         # 仅启用监控后产生
```

使用本地文件系统，确保 Docker 可以在部署目录创建文件、设置权限及所有者。不要删除、单独重建或公开 `data/keys`，否则无法解密 OAuth 凭据。备份整套部署时先用 `docker compose stop` 停止写入，保留目录的所有者和权限，备份完成后再 `docker compose up -d --wait`。直接复制运行中的 MySQL 数据目录不能保证一致性。备份包含敏感信息，请加密后另存。不要将部署目录作为静态网站目录。

## 日常管理

```bash
docker compose ps                   # 状态
docker compose logs -f ai-gateway   # 日志
docker compose stop                 # 停止
docker compose up -d --wait         # 启动
docker compose pull ai-gateway      # 拉取新版本；然后执行上一条启动命令
```

可选的 [gateway.sh](../deploy/gateway.sh) 适合需要额外运维功能的用户，下载后放在 `compose.yaml` 旁，执行 `bash gateway.sh doctor`、`bash gateway.sh backup`、`bash gateway.sh update` 或 `bash gateway.sh rollback`。`backup` 包含 MySQL 逻辑备份、密钥和计费目录，不含 Redis、监控历史。应用回滚不回退数据库。升级前应备份并选择低流量时段。
