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
