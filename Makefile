include .env
export

# /bin/sh e dash pe Debian/Ubuntu, iar dash nu suportă `read -s` (citire fără ecou),
# folosit de sonar-token pentru parolă. Forțăm bash ca să funcționeze corect.
SHELL := /bin/bash

DB_URL=postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)?sslmode=$(DB_SSLMODE)
# Baza testelor de integrare: ștearsă și recreată din migrații la fiecare `make test-db`
TEST_DB_URL=postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)_test?sslmode=$(DB_SSLMODE)
MIGRATE=migrate -path ./migrations -database "$(DB_URL)"

.PHONY: run seed-accounts seed-farm migrate-up migrate-down migrate-status migrate-create fmt lint swagger test test-cover test-db \
        docker-infra docker-dev docker-prod docker-build seed admin tunnel \
        sonar-up sonar-down sonar-token sonar sonar-api sonar-front sonar-check

## Pornește serverul cu live-reload
run:
	air

## Aplică toate migrațiile noi
migrate-up:
	$(MIGRATE) up

## Rollback ultima migrație
migrate-down:
	$(MIGRATE) down 1

## Afișează statusul migrațiilor
migrate-status:
	$(MIGRATE) version

## Creează o migrație nouă: make migrate-create name=nume_migratie
migrate-create:
	migrate create -ext sql -dir ./migrations -seq $(name)

## Formatează tot codul Go
fmt:
	go fmt ./...

## Rulează linter-ul
lint:
	golangci-lint run ./...

## Generează documentația Swagger
swagger:
	swag init -g cmd/api/main.go --output docs

## ─── Docker ───────────────────────────────────────────────────────────────────

## Pornește doar infrastructura locală (postgres + redis) — pentru dev cu air
docker-infra:
	docker compose up -d

## Oprește infrastructura locală
docker-infra-down:
	docker compose down

## Stack complet dev (app + infra) cu build
docker-dev:
	docker compose -f infrastructure/compose/docker-compose.dev.yml up --build

## Stack producție (detached)
docker-prod:
	docker compose -f infrastructure/compose/docker-compose.prod.yml up -d --build

## Construiește imaginea Docker a aplicației
docker-build:
	docker build -t agri-api:latest .

## ─── Seed ────────────────────────────────────────────────────────────────────

## Populează baza de date cu date de test (rulează manual, nu la migrate-up). Rulează într-o singură
## tranzacție: la prima eroare nu se schimbă nimic.
seed:
	docker exec -i agri_postgres psql -U $(DB_USER) -d $(DB_NAME) -v ON_ERROR_STOP=1 --single-transaction < seeds/seed.sql
	$(MAKE) seed-accounts

## Ferma simulată pe un sezon întreg (T66): recreează baza $(FARM_DB) (implicit agri_farm, separată de
## baza principală), aplică migrațiile și încarcă conturile de test și ferma (seeds/farm/ferma.sql).
## Lucrează direct pe $(DB_HOST):$(DB_PORT), nu prin docker exec. API-ul pe fermă: make run DB_NAME=agri_farm.
## Peste baza principală (o șterge!): make seed-farm FARM_DB=agri_db FORCE=1.
## Fișierul se regenerează cu `python3 seeds/farm/generate.py`.
FARM_DB ?= agri_farm
seed-farm:
	go run ./cmd/seedfarm -db $(FARM_DB) -recreate -migrate $(if $(FORCE),-force) seeds/test_accounts.sql seeds/farm/ferma.sql

## Conturi de test pentru fiecare rol, cu parola din seeds/README.md (T67). Nu golește nimic.
seed-accounts:
	docker exec -i agri_postgres psql -U $(DB_USER) -d $(DB_NAME) -v ON_ERROR_STOP=1 --single-transaction < seeds/test_accounts.sql

## Expune aplicația (frontend + API prin proxy-ul Vite, portul 3000) pe internet prin ngrok.
## Prima dată: ngrok config add-authtoken <token>. Cu NGROK_DOMAIN în .env (domeniul static
## gratuit din dashboard-ul ngrok), adresa rămâne aceeași la fiecare pornire.
NGROK ?= $(shell command -v ngrok 2>/dev/null || echo $(HOME)/.local/bin/ngrok)
tunnel:
	@test -x "$(NGROK)" || { echo "ngrok nu e instalat (https://ngrok.com/download)"; exit 1; }
	$(NGROK) http $(if $(NGROK_DOMAIN),--url=$(NGROK_DOMAIN)) 3000

## Dă rolul admin unui cont existent: make admin email=ana@exemplu.ro
## Rolurile și permisiunile vin din migrații (000054), iar înregistrarea dă mereu viewer.
admin:
	@test -n "$(email)" || { echo "Folosește: make admin email=adresa@exemplu.ro"; exit 1; }
	echo "UPDATE users SET role_id = (SELECT id FROM roles WHERE code = 'admin') WHERE LOWER(email) = LOWER(:'email');" \
		| docker exec -i agri_postgres psql -U $(DB_USER) -d $(DB_NAME) -v ON_ERROR_STOP=1 -v email="$(email)"

## Ferma pe cinci sezoane (T85, T93) în baza $(DB_NAME): 2022/2023 – 2025/2026 complete și 2026/2027 în curs,
## pe ~1.980 ha în jurul satului Lingura (terenurile vechi, împrăștiate prin raion, se scot; cele care există
## deja rămân cum sunt). Conturile rămân; utilajele, echipamentele, resursele, template-urile,
## pachetele, sezoanele, lucrările, stocurile, notificările și istoricul meteo se refac de la zero.
## Lucrează direct pe $(DB_HOST):$(DB_PORT). Fișierul se regenerează cu `python3 seeds/seasons/generate.py`.
seed-seasons:
	go run ./cmd/seedfarm -db $(DB_NAME) seeds/test_accounts.sql seeds/seasons/sezoane.sql

## ─── Teste ───────────────────────────────────────────────────────────────────

# Doar pachetele care au fișiere de test. Celelalte sunt instrumentate prin -coverpkg
# și apar cu 0% în raport, fără să fie nevoie de unealta `covdata` (lipsește din
# toolchain-ul Go descărcat automat).
TEST_PKGS=$(shell go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' ./...)

## Rulează testele unitare (nu au nevoie de Postgres, Redis sau SMTP)
test:
	go test $(TEST_PKGS)

## Rulează testele de integrare pe Postgres real (cere `make docker-infra`). Baza $(DB_NAME)_test
## e ștearsă și recreată din migrații la fiecare rulare; baza de dezvoltare nu e atinsă. Limita de
## autentificări se verifică pe Redis, în baza 15, cu chei proprii.
test-db:
	TEST_DATABASE_URL="$(TEST_DB_URL)" go test -count=1 ./internal/repository/postgres/test/
	TEST_REDIS_ADDR="$(REDIS_ADDR)" go test -count=1 ./internal/auth/test/

## Rulează testele și generează coverage.out + test-report.json (citite de SonarQube)
test-cover:
	@go test $(TEST_PKGS) -coverpkg=./... -covermode=atomic -coverprofile=coverage.out -json > test-report.json \
		|| { echo "Teste eșuate — rulează 'make test' pentru detalii"; exit 1; }
	@echo "Coverage total (toate pachetele, inclusiv cele excluse din Sonar):"
	@go tool cover -func=coverage.out | tail -1

## ─── SonarQube ───────────────────────────────────────────────────────────────

# Scanner-ul rulează în rețeaua containerului SonarQube, deci vede serverul pe localhost:9000
# (funcționează la fel pe Docker Desktop și pe Linux nativ).
SONAR_URL=http://localhost:9000
# $(call sonar_scan,<director proiect>) — directorul trebuie să conțină sonar-project.properties.
sonar_scan=docker run --rm --network container:agri_sonarqube \
	-e SONAR_HOST_URL=$(SONAR_URL) -e SONAR_TOKEN=$(SONAR_TOKEN) \
	-v "$(1):/usr/src" sonarsource/sonar-scanner-cli:latest

## Pornește SonarQube și așteaptă să fie gata (http://localhost:9000)
sonar-up:
	docker compose --profile sonar up -d --wait sonarqube

## Oprește SonarQube (datele rămân în volume)
sonar-down:
	docker compose --profile sonar stop sonarqube

## Generează un token de analiză și îl scrie în .env (o singură dată; cere parola de admin)
sonar-token:
	@read -p "Utilizator SonarQube [admin]: " user; user=$${user:-admin}; \
	read -s -p "Parola: " pass; echo; \
	token=$$(curl -fs -u "$$user:$$pass" -X POST \
		"$(SONAR_URL)/api/user_tokens/generate?name=local-scanner-$$(date +%s)&type=GLOBAL_ANALYSIS_TOKEN" \
		| sed -n 's/.*"token":"\([^"]*\)".*/\1/p'); \
	if [ -z "$$token" ]; then echo "Nu am putut genera token-ul (parolă greșită sau SonarQube oprit?)"; exit 1; fi; \
	sed -i -e '/^SONAR_TOKEN=/d' -e '$$a\' .env; echo "SONAR_TOKEN=$$token" >> .env; \
	echo "Token salvat în .env"

## Analizează API-ul și frontend-ul
sonar: sonar-api sonar-front

## Analizează doar API-ul (Go); rulează întâi testele cu coverage
sonar-api: sonar-check test-cover
	$(call sonar_scan,$(CURDIR))

## Analizează doar frontend-ul (TypeScript); rulează întâi testele cu coverage
sonar-front: sonar-check
	cd ../agri-front && npm run test:coverage
	$(call sonar_scan,$(abspath $(CURDIR)/../agri-front))

sonar-check:
	@if [ -z "$(SONAR_TOKEN)" ]; then echo "Lipsește SONAR_TOKEN în .env — rulează: make sonar-token"; exit 1; fi
	@if [ "$$(docker inspect -f '{{.State.Health.Status}}' agri_sonarqube 2>/dev/null)" != "healthy" ]; then \
		echo "SonarQube nu rulează — pornește-l cu: make sonar-up"; exit 1; fi
