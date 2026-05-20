# Source Asia — Backend Assignment

A single Go HTTP service implementing a sliding-window rate limiter and a
product catalogue with per-endpoint media handling.

---

## Quick start

```bash
# requires Go 1.22+
git clone <repo>
cd backend-assignment

go run .          # starts on :8080
PORT=9000 go run . # custom port
```

Run the test suite:

```bash
go test ./...
```

Seed 1 000 products for load testing:

```bash
# server must already be running
go run ./cmd/seed
go run ./cmd/seed -n 5000 -addr http://localhost:8080
```

---

## Part 1 — Rate-limited request ingestion

### Algorithm: sliding-window log

Each `Allow` call:
1. Acquires the per-user mutex.
2. Evicts timestamps older than 60 seconds from an in-memory slice.
3. If `len(slice) < 5` → appends `now`, returns **accepted**.
4. Otherwise → increments a cumulative rejected counter, returns **rejected**.

This is the most accurate approach (no boundary inaccuracy), at the cost of
O(accepted) memory per active user per window.  A leaky-bucket or token-bucket
would use O(1) per user but can over-admit at window boundaries.

### Concurrency model

```
Limiter
├── sync.RWMutex  ← guards the entries map only
│     readers: any Allow/Stats call that already found its entry
│     writers: first Allow for a new user_id
└── entries map[string]*userEntry
      └── userEntry.sync.Mutex  ← guards accepted timestamps + rejected count
```

Two users **never contend** with each other.  Parallel `Allow("alice")` calls
for the same user serialise only on `alice`'s own mutex, not a global lock.

### POST /request

```
POST /request
Content-Type: application/json

{
  "user_id": "alice",
  "payload": { "any": "json value" }
}
```

**Success — 201 Created**

```json
{
  "accepted": true,
  "user_id": "alice",
  "accepted_in_window": 1,
  "remaining_in_window": 4
}
```

**Rate limited — 429 Too Many Requests**

```json
{
  "error": {
    "code": "RATE_LIMIT_EXCEEDED",
    "message": "rate limit exceeded: maximum 5 accepted requests per 60-second rolling window for this user_id"
  },
  "user_id": "alice",
  "accepted_in_window": 5,
  "remaining_in_window": 0
}
```

Response headers set on every call:

| Header | Value |
|---|---|
| `X-RateLimit-Limit` | `5` |
| `X-RateLimit-Window` | `60s` |
| `X-RateLimit-Remaining` | remaining accepts in the current window |

**Status code choice:** `201 Created` — the request is a new resource (an
accepted event) being written into the system.  `200 OK` would also be
defensible; the important thing is the distinction from `429`.

**Validation errors — 400 Bad Request**

| Condition | Error code |
|---|---|
| Body is not valid JSON | `INVALID_JSON` |
| `user_id` absent or empty string | `MISSING_USER_ID` |
| `payload` absent or JSON `null` | `MISSING_PAYLOAD` |

---

### GET /stats

Returns per-user statistics and global aggregates for all users seen since
server start.

```
GET /stats
```

```json
{
  "window_seconds": 60,
  "max_per_window": 5,
  "algorithm": "sliding_window_log",
  "users": {
    "alice": {
      "accepted_in_window": 3,
      "remaining_in_window": 2,
      "rejected_total": 1
    }
  },
  "global": {
    "unique_users": 1,
    "total_accepted_in_window": 3,
    "total_rejected_all_time": 1
  }
}
```

**`rejected_total` is cumulative** (never resets while the server runs).  
**`accepted_in_window`** reflects the live rolling window at the moment of the
call — stale timestamps are excluded.

---

### Example curl commands

```bash
BASE=http://localhost:8080

# Send a valid request
curl -s -X POST $BASE/request \
  -H "Content-Type: application/json" \
  -d '{"user_id":"alice","payload":{"order":1}}'

# Trigger the rate limit (run 6 times in < 60 s)
for i in $(seq 1 6); do
  echo -n "req $i: "
  curl -s -o /dev/null -w "%{http_code}\n" -X POST $BASE/request \
    -H "Content-Type: application/json" \
    -d "{\"user_id\":\"bob\",\"payload\":$i}"
done
# Expected: 201 201 201 201 201 429

# View stats
curl -s $BASE/stats | jq .

# Validation — missing user_id
curl -s -X POST $BASE/request \
  -H "Content-Type: application/json" \
  -d '{"payload":42}'
```

---

### Production limitations (Part 1)

| Limitation | Impact | Mitigation in production |
|---|---|---|
| Single process | No horizontal scaling | Centralise rate-limit state in Redis with atomic Lua scripts or use a distributed rate-limit sidecar |
| In-memory state | Restart loses all counters | Redis with TTL-based keys; rate limit state is inherently ephemeral so this is acceptable |
| Per-user mutex | Contention for extremely hot single user | Shard the user namespace across N mutexes (consistent hash); in practice rarely needed |
| No persistence | Rejected counts reset on restart | Write periodic snapshots to a store if audit trails are required |
| Memory growth | O(5) timestamps per active user per minute | Acceptable unless user cardinality is in the millions; a bounded LRU map evicts cold users |

---

## Part 2 — Product catalogue

### Data model

```
Store
├── products  map[string]*Product   id → full product (including URL slices)
├── skuIndex  map[string]string     sku → id           (O(1) duplicate check)
└── order     []string              insertion-ordered id list (for pagination)
```

**List vs detail query difference**

| | List (`GET /products`) | Detail (`GET /products/{id}`) |
|---|---|---|
| Lock | `RLock` | `RLock` |
| Iterates | Only the page slice (`order[offset:end]`) | Single map lookup |
| Media URLs | Never read; only `len(p.ImageURLs)` and `len(p.VideoURLs)` | Fully copied and returned |
| Serialised | `ProductSummary` (no URL arrays) | Full `Product` |

With 1 000 products × 10 images, `GET /products?limit=20` reads 20 products'
length fields — not 10 000 URL strings.  The remaining 980 products' memory is
not touched at all.

### Validation rules

| Rule | Limit |
|---|---|
| `name` / `sku` | required, non-empty after trimming whitespace |
| URL scheme | `http` or `https` only |
| URL max length | 2 048 characters |
| URLs per field per request | max 20 |
| Duplicate SKU | 409 Conflict |

---

### POST /products

```bash
curl -s -X POST $BASE/products \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Widget A",
    "sku": "SKU-001",
    "image_urls": [
      "https://cdn.example.com/products/sku-001/img-1.jpg",
      "https://cdn.example.com/products/sku-001/img-2.jpg"
    ],
    "video_urls": ["https://cdn.example.com/products/sku-001/demo.mp4"]
  }'
```

**201 Created**

```json
{
  "product": {
    "id": "prod_0000001",
    "name": "Widget A",
    "sku": "SKU-001",
    "image_urls": ["https://cdn.example.com/products/sku-001/img-1.jpg", "..."],
    "video_urls": ["https://cdn.example.com/products/sku-001/demo.mp4"],
    "created_at": "2024-01-15T10:00:00Z"
  }
}
```

Duplicate SKU → **409 Conflict** (`DUPLICATE_SKU`).

---

### GET /products

```bash
curl -s "$BASE/products?limit=20&offset=0"
curl -s "$BASE/products?limit=10&offset=40"
```

| Parameter | Default | Max |
|---|---|---|
| `limit` | 20 | 100 |
| `offset` | 0 | — |

**200 OK**

```json
{
  "products": [
    {
      "id": "prod_0000001",
      "name": "Widget A",
      "sku": "SKU-001",
      "image_count": 2,
      "video_count": 1,
      "thumbnail_url": "https://cdn.example.com/products/sku-001/img-1.jpg",
      "created_at": "2024-01-15T10:00:00Z"
    }
  ],
  "total": 42,
  "limit": 20,
  "offset": 0,
  "has_more": true
}
```

`thumbnail_url` is the first element of `image_urls` (omitted if none).

---

### GET /products/{id}

```bash
curl -s $BASE/products/prod_0000001
```

Returns the full product with all `image_urls` and `video_urls`.  
Unknown id → **404 Not Found**.

---

### POST /products/{id}/media

```bash
curl -s -X POST $BASE/products/prod_0000001/media \
  -H "Content-Type: application/json" \
  -d '{
    "image_urls": ["https://cdn.example.com/products/sku-001/img-3.jpg"],
    "video_urls": ["https://cdn.example.com/products/sku-001/v2.mp4"]
  }'
```

At least one of `image_urls` or `video_urls` must be non-empty — **400** otherwise.  
Returns the updated full product.

---

### What would change with PostgreSQL + CDN

| Concern | In-memory approach | PostgreSQL + CDN |
|---|---|---|
| **Media storage** | URL strings in the product row | Separate `product_media` table with `(product_id, type, url, position, created_at)`; supports ordering, soft-delete, individual metadata |
| **List query** | Slice of summaries; O(page) | `SELECT id, name, sku, image_count, video_count FROM products ORDER BY created_at LIMIT $1 OFFSET $2` — a covering index makes this a heap-free index scan |
| **Detail query** | Map lookup + slice copy | `SELECT * FROM products WHERE id = $1` + `SELECT url FROM product_media WHERE product_id = $1 ORDER BY position` |
| **Thumbnail** | `image_urls[0]` | Dedicated `thumbnail_url` column or `SELECT url FROM product_media WHERE product_id = $1 AND type = 'image' ORDER BY position LIMIT 1` |
| **CDN URLs** | Caller-supplied strings | Stored as CDN paths; the API layer resolves to signed or public URLs on read |
| **Concurrency** | `sync.RWMutex` (single process) | Postgres MVCC + `ON CONFLICT` for duplicate SKU; advisory locks for media append ordering |
| **Pagination** | Offset (simple, good enough) | Keyset (`WHERE created_at < $cursor`) for stable pagination at scale |

---

## Project layout

```
.
├── main.go                         entry point, HTTP server, graceful shutdown
├── go.mod
├── cmd/
│   └── seed/main.go                optional: seeds N products for load testing
└── internal/
    ├── ratelimit/
    │   ├── limiter.go              sliding-window rate limiter
    │   └── limiter_test.go         unit + concurrency tests
    ├── catalog/
    │   ├── store.go                in-memory product store
    │   └── store_test.go           unit tests
    └── api/
        ├── server.go               route registration, health endpoint
        ├── helpers.go              writeJSON, writeError, decodeJSON
        ├── middleware.go           structured logging, X-Request-ID injection
        ├── request_handler.go      POST /request, GET /stats
        └── product_handler.go      all /products endpoints
```

---

## Operational endpoints

```bash
GET /health   → {"status":"ok","time":"..."}
```

Every response includes `X-Request-ID` for distributed tracing.

---

## AI tools used

GitHub Copilot was used for boilerplate completion (struct tags, standard error
wrapping patterns).  All design decisions, concurrency model, and data model
were authored by hand.
