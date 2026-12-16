# Configuration

falcon reads one [TOML](https://toml.io/) file, given with `-config`. The smallest useful one is in the [README](../README.md#configuration). [`bin/config/config.toml`](../bin/config/config.toml) is a longer example: it expects backends on ports 3001 to 3004 and returns 502 for its routes until they are running.

## Settings

| Field | Meaning |
| --- | --- |
| `core.listen` | Proxy listen port (default 80) |
| `core.apiport` | Management API port (default 9900) |
| `core.apihost` | Address the management API listens on (default `127.0.0.1`) |
| `core.readHeaderTimeout` | Seconds a client has to send its request headers (default 10) |
| `core.idleTimeout` | Seconds an idle client connection is kept open (default 120) |
| `core.responseHeaderTimeout` | Seconds a backend has to start answering before the client gets a 504 (default 60) |
| `core.readTimeout` / `writeTimeout` | Seconds for a whole request / response, body included (default off; they cut off long uploads and streams) |
| `core.limitMaxConn` | Maximum open client connections (default no limit) |
| `core.enableServerStats` | Track in-flight requests; exposes `GET /apiStatus/reqCount` |
| `core.enablePprof` | Serve `/debug/pprof/` on the management port (default false) |
| `core.healthIntervalMs` / `healthTimeoutMs` | Time between health checks and how long each may take (defaults 5000 and 2000) |
| `limitReq.enable` / `interval` / `frequency` | Turn rate limiting on, the window in ms, and the most requests allowed per client IP and path |
| `proxy.routes[].endpoint` | Path or regex to match (required) |
| `proxy.routes[].match` | `0` exact (default), `1` prefix, `2` regex |
| `proxy.routes[].balancer` | `0` round-robin (default), `1` random, `2` weighted round-robin |
| `proxy.routes[].backends[].url` | Backend address, starting with `http://` or `https://` (required) |
| `proxy.routes[].backends[].weight` | Weight for balancer `2` (default 1) |
| `proxy.routes[].backends[].varName` | Unique name used to change the URL while falcon runs |
| `proxy.routes[].backends[].healthPath` | Path to check on the backend, such as `/health`. Without it the backend is always treated as up |

## Route matching

Routes are checked in config order and the **first** matching route wins (put more specific routes first). Regex endpoints are compiled once at startup; an invalid regex makes falcon fail at load with an error naming the route.

Prefix routes match plain text, so `/api` also matches `/apiary`. Use `/api/` to avoid that.

## Startup checks

An unknown setting or a value falcon cannot act on (for example a backend URL without `http://`) stops it at startup with an error naming the problem.

## Rate limiting

Clients over the limit get a 429. The limiter uses a fixed window, so a client can send up to twice `frequency` across a window boundary. Client IPs come from the connection, not from `X-Forwarded-For`.

## Forwarded headers

The client IP is appended to `X-Forwarded-For`, and `X-Forwarded-Host` and `X-Forwarded-Proto` are set from the incoming request. `Host` is set to the backend's address. Earlier `X-Forwarded-For` entries come from the client and can be forged.

## Health checks

Every backend with a `healthPath` is checked once before falcon accepts traffic, then every `healthIntervalMs`. A 2xx answer counts as healthy. If falcon starts before its backends are ready, it returns 502 until the next check passes.

## WebSocket and streaming

WebSocket connections and streamed responses are passed through to the backend.

## Management API

It has no authentication, so it listens on `127.0.0.1` by default. Anyone who can reach it can redirect your traffic: if you set `core.apihost` to open it up, restrict the port to a private network.

**Change a backend URL** (`POST /apiStatus/backendChange`):

```json
{"varName": "hello_a", "url": "http://127.0.0.1:3009"}
```

The change is lost when falcon restarts. Failures answer:

| Status | Reason |
|---|---|
| 400 | The body is not valid JSON, or the URL is not `http://` or `https://` |
| 404 | No backend has that `varName` |
| 405 | The request was not a POST |
| 415 | `Content-Type` was not `application/json` |

**In-flight requests** (`GET /apiStatus/reqCount`, only if `enableServerStats=true`):

```json
{"code":0,"msg":"success","body":{"inFlight":2,"count":2}}
```

`count` is an alias of `inFlight` (concurrent open proxy requests, not lifetime totals).
