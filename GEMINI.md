# Gemini LLM Service

High-availability Gemini API proxy with multi-project routing, failover, and multi-tenant authentication.

## Project Architecture
- **Domain Driven Design (DDD):** Decoupled logic for routing, quota, and keys.
- **Failover Logic:** Automatically detects 429 errors and switches to the next available Google Cloud project.
- **Distributed Coordination:** Uses Redis for cross-instance RPM/TPM tracking.
- **Security:** AES-256 encrypted API keys at rest.

## Core Mandates
- **Quota is per Google Project:** Always group keys by `ProjectID`.
- **Horizontal Scaling:** Never store quota state purely in-memory; always sync with Redis.
- **Strict Typing:** Adhere to the Go 1.25 type system and GORM conventions.

## Local Development
1. `cp .env.example .env` (Update with your settings)
2. `docker-compose up -d`
3. `go run cmd/api/main.go`

## Key Endpoints
- **Swagger Docs:** `http://localhost:8080/swagger/index.html`
- **Dashboard:** `http://localhost:8080/dashboard`
- **API:** `/v1/generate`, `/v1/generate/stream`, `/v1/live`, `/v1/embeddings`

## Maintenance
- **Sync Models:** Periodically call `POST /v1/admin/sync-models` to refresh the model catalog.
- **Database:** Auto-migrations are enabled by default on start.
