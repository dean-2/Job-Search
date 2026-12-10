.PHONY: infra up down verify verify-go verify-python verify-frontend smoke

infra:
	docker compose up -d --wait

up:
	docker compose --profile full up -d --build --wait

down:
	docker compose --profile full down

verify: verify-go verify-python verify-frontend

verify-go:
	cd backend && go vet ./... && go test ./...

verify-python:
	cd ai-worker && python -m ruff check . && python -m ruff format --check . && python -m pytest

verify-frontend:
	cd frontend && npm run typecheck && npm test && npm run build

smoke:
	python deploy/docker/smoke.py
