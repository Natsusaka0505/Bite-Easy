.PHONY: help dev infra down build run tidy migrate migrate-url logs clean

# 所有 docker compose 指令統一從 .env.local 讀環境變數
COMPOSE := docker compose --env-file .env.local

help:
	@echo "biteEasy 常用指令："
	@echo "  make tidy     — 下載 / 整理 Go dependencies"
	@echo "  make infra    — 只起 postgres + redis（本地開發用）"
	@echo "  make dev      — 本地開發：起 infra + go run"
	@echo "  make build    — 建 Docker image"
	@echo "  make run      — docker-compose up（完整棧）"
	@echo "  make down     — docker-compose down"
	@echo "  make migrate     — 對本地 docker postgres 跑 migration"
	@echo "  make migrate-url — 對 DATABASE_URL 指向的 DB 跑 migration（Supabase 等遠端 DB 用這個）"
	@echo "  make logs     — 看 app 容器 log"

tidy:
	go mod tidy

infra:
	$(COMPOSE) up -d postgres redis

dev: infra
	go run ./cmd/server

build:
	$(COMPOSE) build

run:
	$(COMPOSE) up -d

down:
	$(COMPOSE) down

# 讀 .env.local 找到 POSTGRES_USER / DB，再 psql 進容器跑每支 migration。
# 注意：docker-compose.yml 把 migrations 掛到 /docker-entrypoint-initdb.d，
# 第一次初始化資料庫時會自動跑一次，這個指令適合「重跑」或「新增 migration」時用。
migrate:
	@set -a; . ./.env.local; set +a; \
	for f in internal/database/migrations/*.sql; do \
		echo "→ $$f"; \
		docker exec -i biteeasy_postgres psql -U $$POSTGRES_USER -d $$POSTGRES_DB < $$f; \
	done

# 對 .env.local 的 DATABASE_URL 跑 migration（Supabase / 任何外部 Postgres 都適用）。
# 需要本機有裝 psql：brew install libpq && brew link --force libpq
migrate-url:
	@set -a; . ./.env.local; set +a; \
	if [ -z "$$DATABASE_URL" ]; then echo "DATABASE_URL 未設定"; exit 1; fi; \
	for f in internal/database/migrations/*.sql; do \
		echo "→ $$f"; \
		psql "$$DATABASE_URL" -v ON_ERROR_STOP=1 -f $$f; \
	done

logs:
	$(COMPOSE) logs -f app

clean:
	$(COMPOSE) down -v
