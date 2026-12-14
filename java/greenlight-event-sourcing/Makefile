.PHONY: help test package run db-up db-down db-logs db-reset db-seed clean

help: ## show available targets
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z0-9_-]+:.*?## / {printf "\033[36m%-12s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

test: ## run unit and integration tests (Docker required for integration tests)
	mvn test

package: ## build the executable jar
	mvn package

run: ## run the API on port 4000
	mvn spring-boot:run

db-up: ## start PostgreSQL on port 55432
	docker compose up -d

db-down: ## stop PostgreSQL
	docker compose down

db-logs: ## follow PostgreSQL logs
	docker compose logs -f postgres

db-reset: ## remove the database volume and start fresh
	docker compose down -v
	docker compose up -d

db-seed: ## insert the example movies
	docker compose exec -T postgres psql -U greenlight -d greenlight < scripts/seed.sql

clean: ## remove Maven build output
	mvn clean
