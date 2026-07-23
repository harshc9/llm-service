# overview
what project is these models /home/harsh/omniverse/llm-service/gemini-models.md are having rate limits to bypass them we can do is change the model as soon as the model reaches its limit. and another feature will be that the it will support multiple api keys upto 100. and another feature will be using priority models, like we are using gemini 3 and it is going to reach its limit then it will switch to another api key, and same goes on and lastly add tracker service that will record all api usage as api key usage, models usage having info on each models usage and can show it to a static page served by backend

## Sys design
Use a clean DDD-ish Go layout:
```
cmd/
  api/
internal/
  domain/
    keypool/
    modelcatalog/
    routing/
    quota/
    usage/
    session/
  app/
    generation/
    live/
    embeddings/
    grounding/
    admin/
  infra/
    gemini/
    postgres/
    cache/
    telemetry/
  transport/
    http/
    ws/
    middleware/
web/
  dashboard/
```

**Responsibilities**
domain holds pure business rules: model priority, quota state, key health, failover policies, usage events.
app contains use cases: generate text, stream, live session, embeddings, admin reports.
infra/gemini is the provider adapter for Gemini REST and raw WebSocket Live API.
infra/postgres uses GORM and AutoMigrate.
transport/http and transport/ws expose your public API.
web/dashboard serves the static admin page from the backend.

## Core runtime components
A. Model Catalog Sync Service

At startup and on a schedule, call Gemini’s models endpoint to refresh the available models and metadata. Google’s docs say the models API exposes available models plus metadata such as context window sizing and supported functionality.

Store this in a model_catalog table and use it as the source of truth for routing decisions.

B. Key Pool Manager

Store up to 100 API keys, but model them as:

provider
google_project_id
api_key_ciphertext
priority
enabled
last_used_at
health_state
fail_count
cooldown_until

This matters because the quota is per project. If you want real quota expansion, your pool should support multiple Google projects, not just multiple keys on one project.

C. Quota/Health Engine

Keep two layers of quota intelligence:

Hard signals from Gemini responses: 429, RESOURCE_EXHAUSTED, quota-related errors.
Soft signals from your own usage tracker: preemptive warnings at 70%, 80%, 90% of expected RPM/TPM/RPD.

When a model or key crosses a soft threshold, mark it as degraded and move traffic to the next candidate before the provider rejects requests.

D. Request Router

This is the heart of the system. It should choose in this order:

Feature type: text, live, embeddings, grounding
Model capability support
Priority order
Remaining quota headroom
Key health
Project health
Cooldown state

If the current model hits its limit, the router should:

try the next key in the same project only if you are just load-balancing, not expecting extra quota,
then try the next project/key combination,
then try the next lower-priority model,
then fail gracefully with retry_after and a clear reason.

## Priority model strategy

For the free lane, I would define model groups like this:

Text/chat

Primary: gemini-3.1-flash-lite-preview
Fallback 1: gemini-3-flash
Fallback 2: gemini-2.5-flash-lite
Fallback 3: gemini-2.5-flash

Realtime voice / streaming

Primary: gemini-3.1-flash-live-preview
Fallback: gemini-2.5-flash-native-audio-preview-12-2025

Embeddings

Primary: gemini-embedding-2
Fallback: gemini-embedding-001

Search-grounded requests

Use only for models and routes where the docs show free grounding quota and the current policy has headroom. Google’s pricing docs show some Gemini 3 / 3.1 routes include free grounding quotas, but preview models and some model families are more restrictive.

## Public API surface

I would expose a small but complete set of endpoints.

Text generation

POST /v1/generate
Normal chat/completion request. Supports JSON output, function calling, system prompt, model override, and fallback policy.

Streaming text

POST /v1/generate/stream
Server-sent events or chunked HTTP streaming for normal text output.

Live realtime

WS /v1/live
Bidirectional session proxy to Gemini Live API. Google documents the Live API as a stateful WebSocket-based API for real-time streaming use cases, and also provides a raw WebSockets path.

Embeddings

POST /v1/embeddings
Batch text embeddings, useful for search, memory, clustering, and retrieval.

Grounded generation

POST /v1/generate/grounded
Text generation with search grounding, only when allowed by the current model/quota policy.

Model discovery

GET /v1/models
Returns the normalized internal catalog, not just the raw Gemini list.

Usage/admin

GET /v1/admin/usage/summary
GET /v1/admin/usage/models
GET /v1/admin/usage/keys
GET /v1/admin/usage/errors

Dashboard

GET /dashboard
Serves a static admin page from the backend.

Ops

GET /healthz
GET /readyz

## Data model with GORM

I would keep the schema simple and auditable.
```go
type ApiProject struct {
    ID          uuid.UUID `gorm:"type:uuid;primaryKey"`
    Name        string
    Provider    string // "google"
    Enabled     bool
    CreatedAt   time.Time
    UpdatedAt   time.Time
}

type ApiKey struct {
    ID              uuid.UUID `gorm:"type:uuid;primaryKey"`
    ProjectID       uuid.UUID `gorm:"type:uuid;index"`
    Alias           string
    SecretCiphertext string
    Priority        int
    Enabled         bool
    HealthState     string // healthy, degraded, cooldown, disabled
    LastUsedAt      *time.Time
    FailCount       int
    CooldownUntil   *time.Time
    CreatedAt       time.Time
    UpdatedAt       time.Time
}

type ModelCatalog struct {
    ID             uuid.UUID `gorm:"type:uuid;primaryKey"`
    ModelName      string `gorm:"uniqueIndex"`
    Capability     string // text, live, embeddings, grounding
    Provider       string
    IsPreview      bool
    IsFreeEligible bool
    Priority       int
    Enabled        bool
    MetaJSON       datatypes.JSON
    CreatedAt      time.Time
    UpdatedAt      time.Time
}

type RoutingPolicy struct {
    ID            uuid.UUID `gorm:"type:uuid;primaryKey"`
    Feature       string // generate, live, embed, grounded
    Strategy      string // priority, round_robin, cost_aware
    ModelChainJSON datatypes.JSON
    Enabled       bool
    CreatedAt     time.Time
    UpdatedAt     time.Time
}

type UsageEvent struct {
    ID           uuid.UUID `gorm:"type:uuid;primaryKey"`
    RequestID    uuid.UUID `gorm:"index"`
    ProjectID    uuid.UUID `gorm:"index"`
    ApiKeyID     uuid.UUID `gorm:"index"`
    ModelName    string `gorm:"index"`
    Feature      string `gorm:"index"`
    Endpoint     string
    StatusCode   int
    ErrorCode    string
    InputTokens  int
    OutputTokens int
    LatencyMs    int
    RetryCount   int
    CreatedAt    time.Time `gorm:"index"`
}

type DailyUsageAggregate struct {
    ID           uuid.UUID `gorm:"type:uuid;primaryKey"`
    Day          time.Time `gorm:"index"`
    ProjectID    uuid.UUID `gorm:"index"`
    ApiKeyID     uuid.UUID `gorm:"index"`
    ModelName    string `gorm:"index"`
    Feature      string `gorm:"index"`
    Requests     int
    InputTokens  int
    OutputTokens int
    Errors       int
    CreatedAt    time.Time
    UpdatedAt    time.Time
}
```
Run AutoMigrate at boot for these tables, then use a background aggregator to roll up UsageEvent into daily stats.

## Tracking and dashboard plan

The tracker service should record every request as an event with:

request ID
project
API key
model
feature
prompt size / token count
response token count
latency
success/failure
retry count
fallback path used
quota state at request time

From that, generate:

key usage page
model usage page
per-feature page
failure heatmap
quota exhaustion timeline
top fallback chains

The static dashboard can be a tiny embedded SPA or server-rendered HTML served by the same backend. It should read only aggregated tables, not raw provider secrets.

## Routing logic in practice

A good request flow looks like this:

Validate auth and tenant.
Classify the request as text, live, embed, or grounded.
Resolve the model chain from policy.
Pull candidate keys for the project pool.
Check local quota cache.
Dispatch the request.
On success, write UsageEvent.
On quota error, mark the current model/key degraded and try the next candidate.
On final failure, return a structured error:
reason
failed_model
failed_key_alias
retry_after
fallbacks_attempted

## What I would not do

I would not hardcode one static model list. The docs expose the models catalog exactly so your service can discover supported models and metadata dynamically.

I would not treat multiple API keys in the same project as extra quota, because the docs explicitly say the limits are per project.

I would not put paid-only image/video/music models into the free lane, because the pricing docs show those are not available on the free tier.

10) Recommended MVP order

Build it in this sequence:

Model catalog sync
Key/project registry
Text generation endpoint
Streaming endpoint
Live WebSocket endpoint
Embeddings endpoint
Usage tracker
Dashboard
Routing/failover engine
Grounding support
Paid-mode media lanes later

That gives you a working, observable core first, and then you can expand to more models as your quota and product needs grow.