.PHONY: up down logs dev dev-down dev-logs api-test frontend-build backend-build dns-reliability dns-test check-blocklists

up:
	docker compose -f docker-compose.yml -f docker-compose.build.yml up -d --build

down:
	docker compose down

logs:
	docker compose logs -f

dev:
	docker compose -f docker-compose.dev.yml up --build

dev-down:
	docker compose -f docker-compose.dev.yml down

dev-logs:
	docker compose -f docker-compose.dev.yml logs -f

api-test:
	go test ./...

check-blocklists:
	FARO_CHECK_LIVE_FEEDS=1 go test -v -count=1 -parallel=3 ./internal/blocklists -run TestLiveCatalog
	cd frontend && FARO_CHECK_LIVE_FEEDS=1 node --test tests/packettale.test.mjs

dns-reliability:
	bash tools/dns-reliability.sh

dns-test:
	go run ./cmd/faro-dns-test $(ARGS)

backend-build:
	go build ./cmd/faro-api

frontend-build:
	cd frontend && npm run build
