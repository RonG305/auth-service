# Load .env into every command below (ignored if .env is missing).
-include .env
export

.PHONY: help run build vet test tidy check db-shell db-status db-reset

## help: list commands
help:
	@grep -E '^## ' Makefile | sed 's/## //'

## run: start the service (go run)
run:
	go run ./cmd/authd

## build: compile to bin/authd
build:
	go build -o bin/authd ./cmd/authd

## vet: static checks
vet:
	go vet ./...

## test: run tests with the race detector
test:
	go test -race ./...

## tidy: sync go.mod / go.sum with imports
tidy:
	go mod tidy

## check: tidy + vet + test, run before every commit
check: tidy vet test

## db-shell: open psql on the service database
db-shell:
	psql "$(DATABASE_URL)"

## db-status: show applied migrations
db-status:
	psql "$(DATABASE_URL)" -c "SELECT version, applied_at FROM schema_migrations ORDER BY version;"

## db-reset: DEV ONLY, wipe all tables; next `make run` re-migrates
db-reset:
	@read -p "Wipe every table in the database? [y/N] " ok && [ "$$ok" = "y" ]
	psql "$(DATABASE_URL)" -c "DROP SCHEMA public CASCADE; CREATE SCHEMA public;"