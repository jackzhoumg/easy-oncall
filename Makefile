.PHONY: test db-up
test:
	go test ./...
db-up:
	docker compose -f deploy/compose/docker-compose.yml up -d postgres
