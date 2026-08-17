# URL Shortener

## What it is

`POST` a long URL, get back a 7-character code. `GET` the code, get redirected
to the long URL. Postgres is the source of truth for links; Redis sits in
front of it as a read cache so a redirect that has already been served once
does not have to touch the database again.

## Running it

```
docker compose up --build
```

This starts three containers: `db` (Postgres 17), `cache` (Redis 7), and
`app` (the Go binary). The app waits for both healthchecks before it starts.

Once it's up, on `localhost:8080`:

```
$ curl -i -XPOST localhost:8080/api/shorten -d '{"url":"https://example.com/hello"}'
HTTP/1.1 201 Created
Content-Type: application/json
Content-Length: 63

{"code":"eDbpqw6","short_url":"http://localhost:8080/eDbpqw6"}

$ curl -i localhost:8080/eDbpqw6
HTTP/1.1 302 Found
Content-Type: text/html; charset=utf-8
Location: https://example.com/hello
Content-Length: 48

<a href="https://example.com/hello">Found</a>.

$ curl -i localhost:8080/healthz
HTTP/1.1 200 OK
Content-Length: 2

ok
```

A few more, to show the edges:

```
$ curl -i localhost:8080/zzzzzzz              # well-formed code, never issued
HTTP/1.1 404 Not Found
{"error":"code not found"}

$ curl -i localhost:8080/favicon.ico          # not a valid code at all
HTTP/1.1 404 Not Found
{"error":"code not found"}

$ curl -i -XPOST localhost:8080/api/shorten -d '{"url":"ftp://nope"}'
HTTP/1.1 400 Bad Request
{"error":"bad url"}

$ curl -i localhost:8080/api/shorten          # GET on a POST-only route
HTTP/1.1 405 Method Not Allowed
Allow: POST
```

All of the above is real output, run against the compose stack.

## How a code is made

There is no `code` column. A code is computed from the row's `id` and can be
turned back into that `id` without looking anything up.

```
code   = base62(id * 2176357826647 mod 62^7)
id     = base62_decode(code) * 3314817421031 mod 62^7
```

`62^7 = 3521614606208` is `MaxID` — the number of distinct 7-character base62
strings there are. `2176357826647` is prime and bigger than 31, so it shares
no factor with `62^7 = 2^7 · 31^7` (being prime alone isn't enough — 2 and 31
are prime too). That means multiplying by it mod `62^7` is a bijection: every
id from 1 to `MaxID-1` maps to a different code, and `3314817421031` is that
multiplier's modular inverse, so multiplying by it undoes the first step
exactly. The multiply itself needs 128 bits — both operands get close to
`62^7`, and the product needs about 85 bits — so it goes through
`math/bits.Mul64` and `Div64` rather than a plain `*`.

Worked through for `id = 1`:

```
1 * 2176357826647 mod 3521614606208 = 2176357826647
```

Peel that off in base62, least significant digit first:

```
2176357826647 -> digits (low to high): 5 b E H A j C
```

read high to low, that's `CjAHEb5` — `encode(1) == "CjAHEb5"`, and
`decode("CjAHEb5") == 1`.

Because the code is derived, not stored, there is nothing to index. A row
only needs `id`, `url`, and `created_at` — no `code` column, no unique index
on it, no extra write when a link is created.

## Decisions

**Codes derived from the id, not a `code` column.**
What I did: compute the code from `id` with the multiply-mod scheme above,
both directions, and store nothing extra.
What I did instead of: a `code TEXT UNIQUE` column, generated randomly or
sequentially at insert time.
What it costs: the code space is exactly `MaxID` ids, no more; and, covered
below, the scheme is reversible by anyone who works out the multiplier.

**Ids handed out in blocks of 1000, not one `nextval` per insert.**
What I did: an in-process allocator that reserves a block of 1000 ids with a
single `SELECT nextval('link_id_seq')` and serves the rest from memory under
a mutex, so most calls to `Shorten` never touch the sequence.
What I did instead of: calling `nextval` on every insert.
What it costs: a restart throws away whatever is left of the current block,
so ids have gaps. That's fine — ids are opaque, nothing depends on them
being contiguous. It does mean two app instances must never disagree about
the block size, which is why `CheckBlockSize` refuses to start the process
if the sequence's `INCREMENT BY` doesn't match the allocator's constant.

**Cache-aside, not write-through.**
What I did: `Shorten` writes only to Postgres. `Resolve` checks Redis first,
falls back to Postgres on a miss, and backfills Redis with what it found.
What I did instead of: writing to Redis at the same time as Postgres on
every `Shorten` call.
What it costs: the first `GET` of a fresh link is always a cache miss and
pays the Postgres round trip. In exchange, links that are created and never
visited (which, on a shortener, is most of them) never occupy space in
Redis.

**`302`, not `301`.**
What I did: redirect with `302 Found`.
What I did instead of: `301 Moved Permanently`.
What it costs: browsers won't cache the redirect, so every visit to a code
hits this service instead of being served straight from browser cache after
the first visit. In exchange, a link can still be changed or revoked later —
a `301` would get cached by the browser forever and this service would never
see that code again even if the row changed.

**`/healthz` checks nothing but the process.**
What I did: `/healthz` returns `200 ok` unconditionally — it does not ping
Postgres or Redis.
What I did instead of: checking both dependencies before answering healthy.
What it costs: a healthcheck that says "ok" while the database is down. That
trade is deliberate: restarting this process would not fix a broken
database, and a redirect served from cache is a working response even when
Postgres is unreachable, so tying the process's liveness to a dependency's
liveness would cause restarts that fix nothing.

## Codes are guessable

The code is not a secret. It's an affine function of the id — `code = f(id)`
where `f` is "multiply by a fixed constant mod 62^7, then encode in base62."
Affine functions are linear once you know two points, and you don't even
need to know an id to get one. Ids come from a single shared allocator that
only ever counts up, so two links shortened back to back will almost
certainly land on consecutive ids `n` and `n+1` — not guaranteed, since
another instance or another user shortening in between shifts the gap, but
close enough to routine. Take the two codes you get back, read each one
through the base62 alphabet into a plain integer (that's the decode step
before the inverse multiply, call the results `v1` and `v2`), and subtract:
`v2 - v1 ≡ (n+1)·m - n·m ≡ m (mod 62^7)`. That difference is the multiplier
itself — no id ever had to be known. From there the modular inverse falls
out and every code this service has ever issued or ever will issue is
computable directly — no requests needed, no guessing, no brute force.

This scheme was never meant to keep links private. Its only job is to stop
codes from reading as `0000001`, `0000002`, `0000003` — sequential ids in
plain sight, which is a worse and more obvious problem. It does that job
and no other. If a link actually needed to be unguessable, this whole
approach would have to go: random codes, generated and checked for
collisions, stored in an actual `code` column with a unique index. That's
more storage and an extra index-maintaining write on every insert — which
is exactly the cost this design chose not to pay, because until now nothing
needed the guarantee.

## Not built

- **Click analytics** — nothing records who followed a link or when. Adding
  it means a write on every redirect, and every redirect is currently on the
  hot path to keeping latency low; that's a real cost for a feature nobody
  asked this project to have.
- **Custom aliases** — codes are derived from ids, not chosen. Letting a
  caller pick their own code means a real `code` column, a uniqueness check,
  and a second path for resolving codes that didn't come from the derivation.
  That's the same shape of cost as the guessability fix above, for a
  different reason.
- **Expiry** — links live forever. Expiring them means a column, a check on
  every read, and a decision about what an expired link returns; none of
  that exists because nothing has needed a link to go away yet.
- **Rate limiting** — anyone can call `/api/shorten` as fast as they like.
  Nothing has abused it yet, and it wasn't part of what this project set out
  to demonstrate — but see below, it's the first gap I'd close.
- **Metrics** — no Prometheus endpoint, no request counters, nothing beyond
  the `slog` lines already written for errors and cache warnings.
- **URL dedup** — shortening the same URL twice makes two different codes
  for it. Deduping means either a unique index on `url` (URLs can be close
  to 2KB, so that index is not free) or a lookup before every insert, and
  nothing today depends on two shortens of the same URL collapsing to one
  code.

Of these, rate limiting and negative caching (caching that a code does not
exist, not just that it does) are the first two I'd actually add. Right now
`/api/shorten` has no cost to calling it repeatedly, and a repeated request
for a code that was never issued does a full Postgres lookup every single
time — both are the kind of gap that a real user hitting this service would
find in the first five minutes, unlike the others on this list.

## Numbers

Redirect latency, measured against the running compose stack
(`docker compose up --build`, then `curl -w '%{time_total}'`), one link
created via `/api/shorten` and then requested repeatedly:

```
docker compose exec -T cache redis-cli FLUSHALL   # empty the cache first

cold (cache miss):  0.005586s

warm (cache hit), 5 runs:
0.001163s
0.001274s
0.001111s
0.000921s
0.000977s
```

The first request after a flush pays a Postgres round trip; the next five,
served from Redis, land consistently under 1.3ms. This is one measurement
on one machine talking to containers on localhost, not a load test — it
shows the cache is doing its job, not a throughput number.

Codec benchmarks (`go test -bench=. ./internal/link/`), Apple M1
(darwin/arm64), Go 1.26.6:

```
BenchmarkEncode   20.33 ns/op    8 B/op   1 allocs/op
BenchmarkDecode   25.30 ns/op    0 B/op   0 allocs/op
```

Encode allocates once, for the output byte slice it turns into a string.
Decode only reads bytes out of a fixed alphabet string, so it allocates
nothing.
