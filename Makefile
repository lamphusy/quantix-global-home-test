.PHONY: test test-race run down logs

test:
	go test ./...

test-race:
	go test -race ./...

run:
	docker compose up --build

down:
	docker compose down

logs:
	docker compose logs -f api worker
