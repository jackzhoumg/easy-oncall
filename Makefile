.PHONY: test db-up
test:
	EASYONCALL_DATABASE_URL=postgres://easyoncall:easyoncall@127.0.0.1:5432/easyoncall?sslmode=disable go test ./...
db-up:
	docker compose -f deploy/compose/docker-compose.yml up -d postgres
