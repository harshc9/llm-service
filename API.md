# API Bootstrapping & Usage Guide

Follow this sequence to set up the Gemini LLM Service from scratch.

## 1. Authentication Strategy
All endpoints under `/v1/admin` are currently open (secure these in production via IP whitelisting or an admin secret).  
All endpoints under `/v1/` (except `/healthz`) require a **Bearer Token** in the `Authorization` header.

---

## 2. Bootstrapping Sequence (Admin)

### Step 1: Create a Project
Google's quotas are per project. You must register at least one.
- **POST** `/v1/admin/projects`
- **Payload:**
  ```json
  {
    "name": "My Primary GCP Project",
    "provider": "google"
  }
  ```
- **Note:** Save the returned `id` (UUID) for the next step.

### Step 2: Add API Keys
Add one or more keys to the project you just created.
- **POST** `/v1/admin/keys`
- **Payload:**
  ```json
  {
    "project_id": "UUID-FROM-STEP-1",
    "alias": "primary-key",
    "api_key": "AIzaSy...", 
    "priority": 1
  }
  ```
- **Note:** The `api_key` is encrypted using your `AES_MASTER_KEY` before storage.

### Step 3: Create a Client
Create a tenant/user who will use the service.
- **POST** `/v1/admin/clients`
- **Payload:**
  ```json
  {
    "name": "Main Application"
  }
  ```
- **Note:** This is the **ONLY** time you will see the `api_token`. Copy it to use in your `Bearer` header.

### Step 4: Sync Model Catalog
Initialize the list of available models.
- **POST** `/v1/admin/sync-models`
- **Response:** `{"message": "sync complete"}`
- **Note:** This fetches model names, token limits, and capabilities from Google and stores them in your local DB.

---

## 3. Standard Usage (Client API)

Once bootstrapped, use your `api_token` to make requests.

### Text Generation (REST)
- **POST** `/v1/generate`
- **Header:** `Authorization: Bearer YOUR_CLIENT_TOKEN`
- **Payload:**
  ```json
  {
    "prompt": "Explain quantum physics to a 5-year old",
    "model": "models/gemini-1.5-flash"
  }
  ```

### Streaming Text (SSE)
- **POST** `/v1/generate/stream`
- **Header:** `Authorization: Bearer YOUR_CLIENT_TOKEN`
- **Payload:** `{"prompt": "Write a long story..."}`
- **Response:** A stream of `data: {...}` chunks.

### Grounded Generation (Search)
- **POST** `/v1/generate/grounded`
- **Header:** `Authorization: Bearer YOUR_CLIENT_TOKEN`
- **Payload:** `{"prompt": "Who won the game last night?"}`

### Embeddings
- **POST** `/v1/embeddings`
- **Header:** `Authorization: Bearer YOUR_CLIENT_TOKEN`
- **Payload:**
  ```json
  {
    "text": "The quick brown fox",
    "model": "models/text-embedding-004"
  }
  ```

### Live Realtime (WebSocket)
- **GET** `ws://localhost:8080/v1/live`
- **Header:** `Authorization: Bearer YOUR_CLIENT_TOKEN`
- **Note:** Proxies raw bidirectional frames to Gemini's BidiGenerateContent API.

---

## 4. Monitoring

### Usage Dashboard
- **GET** `/dashboard`
- View real-time stats, error rates, and model distribution.

### Raw Stats API
- **GET** `/v1/admin/stats`
- Returns JSON used by the dashboard for programmatic monitoring.

### Swagger Documentation
- **GET** `/swagger/index.html`
- Full interactive API reference.
