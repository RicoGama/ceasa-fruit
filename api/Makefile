# Carrega as variáveis do .env se existir (o "-" na frente ignora se não existir).
-include .env
export

.PHONY: help tools db-setup-local db-up db-down run build test test-integration sqlc migration db-fresh seed seed-demo import-products import-customers set-password openapi worker mailpit fmt lint

help: ## Mostra os comandos disponíveis
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-17s\033[0m %s\n", $$1, $$2}'

tools: ## Instala as CLIs de desenvolvimento (sqlc, goose)
	go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
	go install github.com/pressly/goose/v3/cmd/goose@latest

db-setup-local: ## Cria usuário e bancos num Postgres instalado na máquina (sem Docker)
	sudo -u postgres psql < ../scripts/db-setup-local.sql

db-up: ## Sobe o PostgreSQL via Docker (alternativa ao db-setup-local)
	docker compose -f ../docker-compose.yml up -d

db-down: ## Para o PostgreSQL
	docker compose -f ../docker-compose.yml down

run: ## Roda a API (aplica as migrations ao subir)
	go run ./cmd/api

build: ## Compila o binário em bin/api
	go build -o bin/api ./cmd/api

test: ## Roda os testes unitários (não precisam de banco), com o detector de corridas
	go test -race ./...

TEST_DATABASE_URL ?= postgres://ceasa:ceasa@localhost:5432/ceasa_test?sslmode=disable
test-integration: ## Roda todos os testes, inclusive os de integração com o Postgres
	# -p 1: um pacote por vez, porque todos usam o mesmo banco de teste.
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -race -count=1 -p 1 ./...

sqlc: ## Regenera o código Go a partir de internal/db/queries/*.sql
	sqlc generate

migration: ## Cria uma migration nova: make migration name=create_customers
	goose -dir internal/postgres/migrations create $(name) sql

# $(if $(x),...) só passa a opção quando a variável foi informada.
db-fresh: ## APAGA TUDO e recria o banco do zero (dev): make db-fresh [force=1] [seed=1 [email=...] [password=...]]
	go run ./cmd/db-fresh $(if $(force),-yes)
	$(if $(seed),$(MAKE) seed && $(MAKE) seed-demo)

seed: ## Cria a empresa e cria/atualiza um admin (senha aleatória): make seed [email=...] [password=...]
	go run ./cmd/seed $(if $(email),-email '$(email)') $(if $(password),-password '$(password)')

import-products: ## Produtos do sistema antigo (2 PDFs de mercadorias): make import-products r1=MERCADORIAS.PDF r2=MERCADORIAS_2.PDF [apply=1]
	go run ./cmd/import-products -r1 '$(r1)' -r2 '$(r2)' $(if $(apply),-apply) $(if $(report),-report '$(report)')

import-customers: ## Clientes do sistema antigo (2 PDFs): make import-customers r1=FORNECEDORES_E_CLIENTES.PDF r2=PRAZOS_DE_VENCIMENTO.PDF [apply=1]
	go run ./cmd/import-customers -r1 '$(r1)' -r2 '$(r2)' $(if $(apply),-apply) $(if $(report),-report '$(report)')

seed-demo: ## Dados de exemplo (5 fornecedores, 5 clientes, 50 produtos LFV); não duplica: make seed-demo [only=suppliers|customers|products]
	go run ./cmd/seed-demo $(if $(only),-only '$(only)')

set-password: ## Redefine a senha de um usuário: make set-password email=... [password=...]
	go run ./cmd/set-password -email '$(email)' $(if $(password),-password '$(password)')

worker: ## Roda só os workers da fila (opcional: a API já roda os workers)
	go run ./cmd/worker

# O Mailpit NÃO pode ser instalado com "go install": essa versão ("dev") vem
# sem a interface web e a página fica em branco. Use o binário oficial.
MAILPIT_INSTALL = sudo bash < <(curl -sL https://raw.githubusercontent.com/axllent/mailpit/develop/install.sh)

mailpit: ## SMTP de desenvolvimento: e-mails em http://localhost:8025
	@if ! command -v mailpit >/dev/null; then \
		echo "Mailpit não encontrado. Instale com:"; \
		echo '  $(MAILPIT_INSTALL)'; exit 1; \
	elif mailpit version 2>/dev/null | grep -q " dev "; then \
		echo "Este Mailpit foi instalado com 'go install' e vem sem a interface web."; \
		echo "Apague o binário (veja onde está com: which mailpit) e instale o oficial:"; \
		echo '  $(MAILPIT_INSTALL)'; exit 1; \
	fi
	mailpit --smtp 127.0.0.1:1025 --listen 127.0.0.1:8025

openapi: ## Gera openapi.json (o front gera os tipos TypeScript a partir dele)
	go run ./cmd/openapi > openapi.json

fmt: ## Formata o código
	gofmt -w .

lint: ## Verificações estáticas
	go vet ./...
