.PHONY: setup fmt tidy lint test test-monitoring run build clean dev-deps

# 初始化项目依赖
setup:
	@go mod download
	@go mod tidy

# 格式化代码
fmt:
	@gofmt -l -w .
	@go mod tidy

# 整理依赖
tidy:
	@go mod tidy -v

# 运行 lint
lint:
	@golangci-lint run ./...

# 运行测试
test:
	@go test -race -shuffle=on -short -failfast ./...

# 独立校验部署配置和告警，不启动网关或业务数据库。
PROMTOOL = docker run --rm --entrypoint /bin/promtool -v "$(CURDIR)/deploy/monitoring:/rules:ro" -w /rules prom/prometheus:v3.5.0

test-monitoring:
	@docker compose --profile monitoring config -q
	@docker run --rm -v "$(CURDIR)/deploy/monitoring/loki.yml:/etc/loki/aigw.yml:ro" grafana/loki:3.7.11 -config.file=/etc/loki/aigw.yml -verify-config=true
	@docker run --rm -v "$(CURDIR)/deploy/monitoring/tempo.yml:/etc/tempo.yml:ro" grafana/tempo:3.1.2 -target=all -config.file=/etc/tempo.yml -config.verify=true
	@$(PROMTOOL) check config prometheus.yml
	@$(PROMTOOL) check config prometheus-host.yml
	@$(PROMTOOL) test rules ai-gateway-rules.test.yml

# 本机运行 Go 后端时，单独启动依赖与监控，避免 Compose 自动拉起网关。
dev-deps:
	@docker compose up -d --no-recreate mysql redis
	@AIGW_PROMETHEUS_CONFIG=./deploy/monitoring/prometheus-host.yml docker compose --profile monitoring up -d --no-deps prometheus loki tempo grafana

# 运行服务器
run:
	@go run cmd/server/main.go

# 使用配置文件运行
run-config:
	@go run cmd/server/main.go --config=./config/config.yaml

# 编译二进制文件
build:
	@go build -o bin/ai-gateway cmd/server/main.go

# 清理构建产物
clean:
	@rm -rf bin/

# 生成代码（如果使用 go generate）
gen:
	@go generate ./...

# Docker 构建
docker-build:
	docker build -t ai-gateway:latest .

# Docker 运行 (使用 compose)
docker-up:
	docker-compose up -d

# Docker 停止
docker-down:
	docker-compose down


# 帮助
help:
	@echo "可用目标："
	@echo "  setup      - 下载并整理依赖"
	@echo "  fmt        - 格式化代码"
	@echo "  tidy       - 整理 go.mod"
	@echo "  lint       - 运行 lint"
	@echo "  test       - 运行测试"
	@echo "  run        - 使用默认配置运行服务器"
	@echo "  run-config - 使用配置文件运行服务器"
	@echo "  dev-deps   - 本机运行后端时启动 MySQL、Redis、Prometheus、Loki、Tempo 和 Grafana"
	@echo "  build      - 编译二进制文件"
	@echo "  clean      - 清理构建产物"
	@echo "  docker-build - 构建 Docker 镜像"
	@echo "  docker-up    - 启动 Docker 服务"
	@echo "  docker-down  - 停止 Docker 服务"
