.PHONY: build test run compose-up compose-down opa-test clean

build:
	go build -o bin/beaverd ./cmd/beaver

test:
	go test ./...

run: build
	BEAVER_PG_DSN=$${BEAVER_PG_DSN:-postgres://beaver:beaver@localhost:5432/beaver?sslmode=disable} ./bin/beaverd

compose-up:
	docker compose up -d --build

compose-down:
	docker compose down -v

opa-test:
	opa test policies/decide.rego test/policy_test.rego -v

clean:
	rm -rf bin
