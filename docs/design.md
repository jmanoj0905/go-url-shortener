# URL Shortener — Design

Date: 2026-08-17

A URL shortener in Go. Postgres is the source of truth, Redis is a read cache,
short codes are derived from a counter rather than stored.

The governing constraint is in `CLAUDE.md`: the implementation stays small, and
every line must be explainable out loud, including why the obvious alternative
was not chosen.

## 1. Scope

**In:**

- `POST /api/shorten` — create a short code for a URL
- `GET /{code}` — redirect
- `GET /healthz` — liveness, unconditional `200`

**Out, deliberately:** click analytics, custom aliases, expiry, rate limiting,
metrics, URL deduplication, user accounts, a frontend. Section 9 records why.

**Not a goal: unguessable codes.** Codes are enumerable (§4). Anyone who can
guess a code can follow the link. This is stated up front because two other
decisions depend on it, and because pretending otherwise would be the single
easiest thing for an interviewer to disprove.

## 2. Architecture

```
POST /api/shorten                     GET /{code}
      |                                    |
      v                                    v
  httpapi.API ---------------------> link.Service
                                     /     |     \
                              allocator  codec   store
                                  |               /   \
                            link_id_seq      redis   postgres
                             (Postgres)      (cache) (truth)
```

Dependency direction is one-way: `cmd` wires everything; `httpapi` depends on
`link`; `store` depends on `link` (for the sentinel error in §6); `link` depends
on neither.

**Decision: four packages rather than one flat `main`.** The split exists so the
two units with non-obvious correctness — `codec` and `allocator` — can be tested
with no database, no HTTP server, and no build tags. That is a problem that
exists today: build-order steps 2 and 3 (§11) run before any store code is
written, and they can only do that if the arithmetic does not import a driver.

- *Rejected:* a flat `main` package. Genuinely simpler to read, and it would
  remove `store`'s otherwise-odd import of `link` (§6). It was rejected because
  test targets in `package main` cannot be reached without pulling the whole
  wiring graph into the test binary.
- *Cost:* an import graph a reader must hold in their head, and one import
  (`store` → `link`) that exists solely to reach an `error` value.
- *Constraint this places on the design:* nothing may be added to `httpapi` that
  needs a driver handle. This is why `/healthz` is unconditional (§7) rather than
  a dependency check — a deep health check would force `httpapi` to import
  `store` and both drivers, inverting the arrows above.

### Files

| File | Reason to exist |
|---|---|
| `cmd/shortener/main.go` | Read env, open pools, wire, serve, shut down cleanly |
| `internal/link/service.go` | Shorten and Resolve, including cache-aside ordering |
| `internal/link/codec.go` | id ⟷ code, bijectively |
| `internal/link/allocator.go` | Hand out IDs without a DB round-trip per write |
| `internal/store/postgres.go` | Insert and read a link row; fetch a sequence block |
| `internal/store/redis.go` | Get and set a cached code→url mapping |
| `internal/httpapi/api.go` | Routes, JSON encoding, status codes |
| `migrations/001_init.sql` | Schema |

Plus `codec_test.go`, `allocator_test.go`, `service_test.go`, `docker-compose.yml`,
`Dockerfile`, `README.md`, `go.mod`, `.gitignore`.

## 3. Data model

```sql
CREATE SEQUENCE link_id_seq INCREMENT BY 1000 START WITH 1;

CREATE TABLE links (
  id         BIGINT PRIMARY KEY,
  url        TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

Three columns, one index (the primary key).

**Decision: the short code is not stored.** The code is a pure bijective function
of `id` (§4), so it is derived on write and inverted on read. Resolving a code
decodes it to an `id` and does a primary-key lookup.

- *Rejected:* a `code TEXT UNIQUE` column. That is the conventional design, and it
  costs a second index that must be kept in sync and cached, for information
  already recoverable from the primary key.
- *Cost:* the codec becomes load-bearing. If the multiplier or its inverse were
  ever wrong, existing codes would resolve to the wrong row, silently — the worst
  failure mode in the system, because it returns `200` and sends the user
  somewhere they did not ask to go. This is why `codec_test.go` asserts the
  bijection over hundreds of thousands of values rather than spot-checking a few,
  and why the constants are pinned in the spec rather than chosen at the keyboard.
- *Cost:* custom aliases become impossible without reintroducing the column (§9).

**Decision: migrations are applied by mounting `migrations/` into the Postgres
container's `docker-entrypoint-initdb.d`.**

- *Rejected:* `golang-migrate` or `goose`. A migration tool earns its place when
  there is a second migration and a deployed database. There is one file.
- *Cost:* schema changes after first run require recreating the volume. Acceptable
  at this size, and stated in the README.

## 4. Short codes — `codec.go`

Alphabet is 62 characters (`0-9a-zA-Z`), code length is fixed at 7, so the space
is `62^7 = 3,521,614,606,208` — about 3.5 trillion codes.

```
MOD  = 62^7            = 3_521_614_606_208
MULT = 2_176_357_826_647
INV  = 3_314_817_421_031

encode(id)   = base62( (id * MULT) mod MOD ), left-padded to 7 chars
decode(code) = ( base62⁻¹(code) * INV ) mod MOD
```

All three constants are verified, not asserted: `62^7 = 2^7 · 31^7`,
`gcd(MULT, MOD) = 1`, and `MULT · INV ≡ 1 (mod MOD)`.

**Coprimality.** `62^7 = 2^7 · 31^7`, so the multiplier must avoid both 2 and 31.
Primality alone does *not* imply coprimality here — 2 and 31 are themselves prime.
What makes `MULT` valid is that it is prime **and greater than 31**, which leaves
`gcd(MULT, 2^7 · 31^7) = 1` as the only possibility. `codec_test.go` asserts
`MULT · INV ≡ 1 (mod MOD)` directly rather than trusting this reasoning.

**Decision: multiply by a constant coprime to the modulus.** Multiplication by a
unit is a bijection on `[0, MOD)`, so codes never collide and invert exactly —
which is what lets §3 drop the `code` column. `MULT` is chosen near `0.618 · MOD`
so the leading base62 digit turns over between consecutive ids; a small multiplier
technically works but makes the first several thousand codes share a leading
character, which looks broken.

**This is cosmetic, not security. Codes are enumerable.** The map is affine, so
`encode(id+1) − encode(id) ≡ MULT (mod MOD)` is a *constant*: shortening two URLs
back to back and subtracting the two codes recovers `MULT`, and from `MULT` the
inverse and therefore every code in the table. Recovery costs two API calls and
one subtraction. The multiply is here so codes do not read as `0000001`,
`0000002` — nothing more, and the README says exactly this.

- *Rejected:* a 4-round Feistel permutation with cycle-walking over `[0, 62^7)`.
  It is also a bijection, also needs no `code` column, and is not breakable from
  known plaintexts — but it costs ~30 lines and a hash per round to defend a
  property (§1) that is not a goal.
- *Rejected:* random codes with a unique index and retry-on-conflict. This is the
  design that genuinely delivers unguessable codes, and it is the right answer if
  that ever becomes a requirement. It costs the `code` column, a second index, and
  a collision-retry path.
- *Consequence, carried into §9:* because enumeration is cheap by construction,
  negative caching and rate limiting are the first two things to add if this ever
  faced real traffic.

**Overflow.** `id · MULT` exceeds 64 bits: both operands approach `MOD ≈ 3.5e12`,
and `(MOD−1) · INV ≈ 1.167e25` against a `uint64` ceiling of `1.845e19`. The
multiply is therefore done in 128 bits with `math/bits`:

```go
func mulmod(a, b, m uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi%m, lo, m)
	return rem
}
```

`hi % m` is required: `bits.Div64` panics when the high word is not less than the
divisor. Standard library, three lines.

- *Rejected:* `math/big`. It allocates on every redirect for arithmetic that fits
  in two machine words.

**Validation.** `decode` rejects any input that is not exactly 7 characters drawn
from the alphabet. It does **not** meaningfully filter valid-looking codes: since
`encode` is onto `[0, MOD)`, every well-formed 7-character string decodes to some
id in range, and only `0000000` (id 0, never issued) is rejected on range. So the
guard stops malformed paths — `/favicon.ico`, `/robots.txt` — and nothing else.
Everything else reaches Postgres. Stated plainly here because the earlier draft of
this document overclaimed it.

**Upper bound.** `encode` is injective only for `id < MOD`. `Shorten` returns an
error if the allocator ever hands out `id >= MOD`. At 3.5 trillion creates this is
unreachable, but §3's stated cost is *silently* serving the wrong row, so the one
condition that would cause it gets an explicit check rather than a comment.

## 5. ID allocation — `allocator.go`

```go
type Allocator struct {
	mu    sync.Mutex
	next  int64          // next id to hand out
	end   int64          // one past the end of the current block
	fetch func(context.Context) (int64, error)
}

func (a *Allocator) Next(ctx context.Context) (int64, error)
```

`Next` returns `next` and increments it, under the mutex. When `next == end` it
calls `fetch`, which runs `SELECT nextval('link_id_seq')`. Because the sequence is
declared `INCREMENT BY 1000`, a single `nextval` reserves `[v, v+999]` for this
process — no other instance can be handed the same range, with no coordination
between instances beyond the sequence itself.

**Error path is specified, not left to implementation.** If `fetch` fails, `next`
and `end` are left untouched and the error is returned. The next call retries the
refill from a consistent state. Getting this wrong — advancing `next` past a
failed refill — would hand out ids from a block nobody reserved.

**`fetch` is called while holding `mu`.** Concurrent writers therefore serialize
behind one database round-trip, once per 1000 creates. Accepted: the alternative
(refill outside the lock) admits two concurrent refills and wastes a block for no
measurable gain on the write path, which is not the hot path.

**Decision: hi/lo allocation rather than one `nextval` per write.** One database
round-trip per 1000 creates instead of one per create.

- *Rejected:* `INSERT ... RETURNING id` with a plain serial. Simpler, and correct,
  but puts a round-trip on every write for an ID that does not need to be dense.
- *Cost:* a restart abandons the unused remainder of the current block — up to a
  full block of 1000 ids. This is invisible: ids are opaque, gaps have no meaning,
  and even one discarded block per restart leaves the 3.5-trillion space untouched.

**Decision: `fetch` is a function field, not a database handle or an interface.**
The allocator needs a source of numbers, not a database. This is what lets
`allocator_test.go` make concurrency assertions with no Postgres.

- *Note on consistency:* §6 solves the same testability problem with interfaces
  rather than function fields. The rule applied in both places is to take the
  narrowest thing that works — the allocator needs exactly one function, the
  service needs two related methods on each of two collaborators. A single-method
  interface here, or four loose function fields there, would both be worse.

**Decision: block size is a constant, not configuration.** The allocator's block
size must equal the sequence's `INCREMENT BY`. So `blockSize` is a `const` in
`allocator.go` carrying a comment that names `migrations/001_init.sql`, and the
migration carries the reciprocal comment. It is deliberately not an environment
variable: exposing it creates only a way to misconfigure it.

- *What actually goes wrong if they disagree:* two processes are handed
  overlapping ranges and collide on `id BIGINT PRIMARY KEY`, so the second
  `INSERT` fails with a duplicate-key error. This is a **loud** failure — visibly
  failing writes, not silent corruption. The constraint is still worth enforcing,
  but by fail-fast, not by fear.
- *Considered:* a startup check —
  `SELECT increment_by FROM pg_sequences WHERE sequencename = 'link_id_seq'` —
  refusing to boot on mismatch. Three lines, and it enforces the invariant that
  two comments merely describe. Include it.

## 6. Service — `service.go`

```go
type Links interface {
	Insert(ctx context.Context, id int64, url string) error
	URLByID(ctx context.Context, id int64) (string, error)
}

type Cache interface {
	Get(ctx context.Context, code string) (string, error)
	Set(ctx context.Context, code, url string) error
}

var ErrNotFound = errors.New("link not found")
```

**Shorten:** validate the URL (`url.Parse`, require scheme `http`/`https`, a
non-empty host, and length ≤ 2048) → `allocator.Next(ctx)` → reject `id >= MOD`
(§4) → `Insert` → `encode(id)` → return the code. The cache is not written on
create; a link nobody visits never occupies cache.

**Resolve:** `decode(code)` → **then** `cache.Get(code)` → hit returns
immediately. On miss, `URLByID(id)` → `cache.Set` → return. Decoding first means a
malformed path never becomes a Redis key and never costs a network round-trip.
(The earlier draft had these reversed, which made `/favicon.ico` a cache lookup.)

**Cache errors are logged and treated as a miss, never propagated** — on `Get` and
on `Set` alike. Redis being down makes redirects slow, not broken. `Set` returns an
`error` purely so the service can log it; no caller branches on it.

**Decision: cache-aside, not write-through.** Cache-aside keeps the cache entirely
off the write path, so a cache failure has exactly one consequence — latency.

- *Rejected:* write-through. Adds a failure mode to writes and pre-populates
  entries for links that may never be resolved.
- *Cost:* the first read of any link always misses.
- *Honest note on why Redis is here at all:* there is no measured traffic and no
  latency requirement — this project has no users. The cache is in scope because
  demonstrating a read-through path on a read-dominated workload is a stated goal
  of the project, not because a benchmark demanded it. The README says this rather
  than inventing a traffic ratio. If that justification does not persuade, the
  honest alternative is to cut Redis entirely; §1 would still be satisfied.

**Decision: the two interfaces live here, in the consumer, not in `store`.** They
exist for one stated present reason: without fakes, `go test ./...` requires
Postgres and Redis running. They are not there in anticipation of a second
database. Consumer-declared interfaces are also why `store` exports plain structs
and no abstraction of its own.

**Decision: `ErrNotFound` is declared in `link`.** The sentinel is part of the
contract `link` requires from its dependencies, so it belongs with the interfaces
that define it. `store/postgres.go` imports `link` to return it.

- *Rejected:* leaking `pgx.ErrNoRows` upward, which would couple the service to
  the driver.

## 7. HTTP — `api.go` and `main.go`

Routing uses `net/http.ServeMux` with Go's method-and-wildcard patterns
(`POST /api/shorten`, `GET /{code}`, `GET /healthz`). Verified: the literal
`/healthz` wins over the `/{code}` wildcard, and registering both does not panic.
No third-party router: three routes.

**No middleware layer.** Three handlers log one `slog` line each. A middleware
chain solves having many handlers with shared concerns.

| Case | Status |
|---|---|
| Created | `201` + `{"code":"...","short_url":"..."}` |
| Malformed JSON, missing/invalid URL, body over 8 KiB | `400` |
| Resolve hit | `302` + `Location` |
| Unknown or malformed code | `404` |
| Wrong method on a known path (`GET /api/shorten`) | `405` — emitted by `ServeMux` |
| Postgres unreachable or query deadline exceeded | `503` |
| Anything else unexpected | `500` |

`GET /healthz` returns `200` unconditionally.

**Decision: `/healthz` checks nothing.** It answers "is this process alive and
serving", which is what a liveness probe is for.

- *Rejected:* pinging Postgres and Redis. Under liveness semantics that restarts a
  pod which may be serving cached redirects perfectly well, and it directly
  contradicts §6's position that Redis being down is not a failure. It is also
  unbuildable without breaking §2: `httpapi` has no driver handles, and giving it
  any would invert the dependency arrows.
- *Cost:* no readiness signal. If one is ever needed it belongs at `/readyz`,
  pinging Postgres only, and §2's dependency line changes accordingly.

**Decision: `302`, not `301`.** A `301` is cached by browsers indefinitely, so
every future visit skips the server — the redirect can never be changed, revoked,
or counted. `302` keeps the server in the path.

- *Cost:* every visit is a round-trip; a `301` would be faster for the user and
  cheaper for us. That trade is only worth taking once links are known to be
  immutable, which is not stated anywhere in §1.

**Request limits.** `http.MaxBytesReader` caps the create body at 8 KiB, and the
URL itself is capped at 2048 characters (§6) — `url` is `TEXT` and otherwise
unbounded. Every store call runs under a `context.WithTimeout` of 2 seconds, which
is what makes the `503` row above real: without a deadline, a Postgres that drops
packets rather than refusing connections hangs the handler and the client never
sees a status at all.

**Server timeouts.** `&http.Server{ReadHeaderTimeout: 5s, ReadTimeout: 10s,
WriteTimeout: 10s, IdleTimeout: 60s}`. A bare `http.Server` with only `Addr` and
`Handler` has no timeouts at all and is trivially held open.

**Configuration** is five environment variables read in `main.go`: `PORT`,
`DATABASE_URL`, `REDIS_ADDR`, `BASE_URL`, `CACHE_TTL`. A three-line
`env(key, def string) string` helper covers four of them; `CACHE_TTL` additionally
goes through `time.ParseDuration` and **exits with a clear error on a malformed
value** rather than defaulting — a silently-zero TTL would disable caching
invisibly. `BASE_URL` has any trailing slash trimmed at startup, so `short_url` is
never built with a doubled separator.

- *Rejected:* Viper, or a config struct with tags. Five variables, one default each.
- *Rejected:* `ID_BLOCK_SIZE` as a variable. It must match the migration's
  `INCREMENT BY` (§5), so exposing it only creates a way to break allocation.

**Shutdown:** `signal.NotifyContext` for `SIGINT`/`SIGTERM` → `srv.Shutdown` with a
10-second timeout so in-flight redirects finish → close both pools.

## 8. Testing

Three test files. Each asserts a property that could actually be wrong.

**`codec_test.go`**
- `decode(encode(id)) == id` across `1..400_000` and a sample near `MOD`, with all
  outputs exactly 7 characters from the alphabet
- `MULT · INV ≡ 1 (mod MOD)` and `gcd(MULT, MOD) == 1`
- `mulmod` agrees with `math/big` over random inputs including
  `(2^64−1, 2^64−1, 2^64−1)` — the 128-bit path is the subtlest code in the repo,
  so it is checked against an implementation known to be correct
- injectivity: no two ids in the sampled range produce the same code
- `decode` rejects wrong length, out-of-alphabet characters, and `"0000000"`
- `TestCodesAreNotVisuallySequential`: over 200k consecutive ids, no adjacent pair
  shares a leading character. **This is a cosmetic assertion and the test comment
  says so** — it is not an anti-enumeration claim, which §4 explicitly disclaims.
- `BenchmarkEncode` / `BenchmarkDecode`

**`allocator_test.go`**
- 100 goroutines × 100 allocations against a fake `fetch`: 10,000 distinct ids, and
  `fetch` called exactly 10 times at a block size of 1000 — proving both
  correctness and that batching actually happens
- a failing `fetch` returns its error and leaves the allocator reusable: the next
  call with a working `fetch` continues without skipping or repeating an id
- run under `-race`

**`service_test.go`** — fake `Links` and `Cache`
- cache hit does not touch `Links`
- cache miss reads through and writes the cache
- a `Cache` error on `Get` degrades to a miss and still resolves
- a `Cache` error on `Set` does not fail the request
- a malformed code returns `ErrNotFound` without touching either collaborator
- `Shorten` rejects non-HTTP schemes, host-less URLs, and over-length URLs

No mocking framework: two fakes, roughly forty lines, written by hand.

## 9. Deliberately not built

| Not built | Why |
|---|---|
| Click analytics | An async pipeline is a genuinely interesting component, but it is a second subsystem in a repo whose goal is to be small. Cut on purpose. |
| URL deduplication | Requires an index on `url`, and is arguably wrong — two users shortening the same link may want distinct URLs. |
| Custom aliases | Breaks the derived-code design: an alias has no `id` to invert to, so it forces back the `code` column that §3 removed. |
| Expiry / TTL on links | Adds a column, a sweep job, and a second not-found path. No requirement asks for it. |
| Rate limiting | The honest first thing to add: §4 makes enumeration cheap, and §7's per-request deadline bounds one request's cost but not a scanner's rate. Out of scope because it is middleware plus a Redis token bucket, and the repo already demonstrates Redis. |
| Negative caching of 404s | Second thing to add, for the same reason — right now every scanned miss is a Postgres round-trip the cache is structured not to absorb. Costs a tombstone state on every read. |
| Prometheus metrics | Two endpoints and a benchmark communicate the performance story more directly at this size. |
| Unguessable codes | See §4. Would mean random codes plus a `code` column and unique index. The right change if private links ever became a requirement; not one today. |

## 10. Build and run

`docker-compose.yml` runs Postgres, Redis, and the app; `migrations/` is mounted
into the Postgres init directory. The `Dockerfile` is multi-stage — build on
`golang:1.26`, run a static binary on `gcr.io/distroless/static`.

Dependencies, in full: `jackc/pgx/v5` and `redis/go-redis/v9`. Everything else is
the standard library.

## 11. Build order

Each step is explained and approved before it is written, per `CLAUDE.md`.

1. `go.mod`, `migrations/001_init.sql`, `docker-compose.yml`
2. `codec.go` + `codec_test.go` — no dependencies, and the riskiest code
3. `allocator.go` + `allocator_test.go`
4. `service.go` + `service_test.go` — against fakes only
5. `store/postgres.go`, `store/redis.go`
6. `httpapi/api.go`
7. `cmd/shortener/main.go`, `Dockerfile`
8. `README.md`, with benchmark numbers measured rather than estimated

## Appendix: review history

This spec was reviewed adversarially before any code was written. The review
found that the original multiplier (`1_500_450_271`) left 97.4% of adjacent codes
sharing a leading character and the first 2,347 codes in strictly increasing
order, and that the anti-enumeration property the design claimed was recoverable
from two known codes by subtraction. The claim was dropped (§4), the multiplier
replaced, and the test that asserted the false property rewritten. The review also
found `/healthz` unbuildable against §2's package graph, `Resolve` performing the
cache lookup before validation, and §5 misdescribing a loud duplicate-key failure
as silent corruption. All are corrected above.
