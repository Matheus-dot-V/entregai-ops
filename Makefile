GO ?= go
BINARY ?= bin/bot
SEED_BINARY ?= bin/seed

.PHONY: all build seed run dev dev-seed test test-race test-security test-chat vet lint fmt fmt-check tidy clean openapi-check docker-build docker-up docker-down

all: build

build:
	@mkdir -p bin
	$(GO) build -trimpath -o $(BINARY) ./cmd/bot

seed:
	@mkdir -p bin
	$(GO) build -trimpath -o $(SEED_BINARY) ./cmd/seed

run: build
	./$(BINARY)

dev:
	$(GO) run ./cmd/bot

# Cria o banco e popula dados de demonstração (admin, cardápio, áreas).
dev-seed:
	$(GO) run ./cmd/seed

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

# Suíte de segurança T1–T7 (sistema real, SQLite temporário, fake messenger).
test-security:
	$(GO) test ./securitysuite -count=1

# Suíte de chat com mocks locais + relatório para /admin/testes.html.
test-chat:
	$(GO) test ./chatsuite -count=1

vet:
	$(GO) vet ./...

lint: vet fmt-check

fmt:
	$(GO) fmt ./...

fmt-check:
	@files="$$(gofmt -l .)"; if [ -n "$$files" ]; then \
		echo "Arquivos fora do gofmt:"; echo "$$files"; exit 1; \
	fi

tidy:
	$(GO) mod tidy

openapi-check:
	@test -s api/openapi.yaml && echo "api/openapi.yaml ok"

clean:
	$(GO) clean
	rm -rf bin

docker-build:
	docker compose build

docker-up:
	docker compose up -d --build

docker-down:
	docker compose down
