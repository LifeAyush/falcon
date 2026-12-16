# Falcon

Falcon is a small HTTP reverse proxy and load balancer in Go, built to learn how one works.

It routes requests by path, spreads them across backends, skips backends that fail health checks, and can switch a backend's URL without a restart.

**Status: finished.** It does what I set out to build, and I don't plan to add features. It is not meant for production. For real traffic, use nginx, Caddy or Envoy.

On my laptop, falcon handled about 45% of nginx's requests per second at 50 connections and about 61% at 200. [Benchmarks](#benchmarks) has the numbers and the setup.

## Try it

You need Docker. This starts falcon in front of three small backends:

```bash
git clone https://github.com/LifeAyush/falcon
cd falcon/demo
docker compose up --build -d
sleep 3
for i in 1 2 3 4 5 6; do curl -s http://localhost:8000/; done
```

The backends take turns:

```text
backend-a
backend-b
backend-c
backend-a
backend-b
backend-c
```

Now stop one, and give the next health check time to notice:

```bash
docker compose stop backend-b
sleep 3
for i in 1 2 3 4; do curl -s http://localhost:8000/; done
```

Only `backend-a` and `backend-c` answer. Next, point backend `a` at `backend-c` while falcon is running:

```bash
curl -s -X POST http://localhost:9900/apiStatus/backendChange \
  -H 'Content-Type: application/json' \
  -d '{"varName":"a","url":"http://backend-c:8080"}'
```

Every request now goes to `backend-c`. Run `docker compose down` when you are done.

To install the binary instead (Go 1.26 or later):

```bash
go install github.com/LifeAyush/falcon@latest
falcon -config=config.toml
```

A config file is required. [Configuration](#configuration) has a small one to start from.

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/request-path-dark.svg">
  <img src="docs/images/request-path-light.svg" alt="A request passes the rate limit, route matching, backend choice and a pooled connection before it reaches a backend">
</picture>

For each request, falcon:

1. Checks the client's rate limit, if one is set.
2. Takes the first route in the config that matches the path, by exact match, prefix or regex.
3. Picks a backend that is up, using round-robin, random or weighted round-robin.
4. Forwards the request over a pooled connection and streams the reply back.

Health checks run in the background and mark backends up or down. The management API changes a backend's URL, and the next request uses it.

## What I found building it

### The first benchmark broke the proxy

At 50 connections, 81% of requests failed. At 200, 99% did.

Go's default HTTP transport keeps only 2 idle connections per backend. Almost every request opened a new TCP connection, and the closed ones piled up until macOS ran out of ports. Falcon then answered 502.

The fix was one shared transport that keeps up to 256 idle connections per backend. The same benchmark then ran with no errors. ([fix](https://github.com/LifeAyush/falcon/commit/af80896), [full numbers](docs/benchmarks.md#the-connection-bug-the-first-run-found))

### The balancer failed with a healthy backend available

With one of two backends down and 50 clients, 117 of 5,000 requests got a 502, even though the other backend was fine.

Round-robin moved a shared counter and gave up after one try per backend. Under load, other requests moved the counter too, so a request could land on the dead backend every time. Balancers now choose only from backends that are up, and the same check had no failures. ([fix](https://github.com/LifeAyush/falcon/commit/d30dd5e))

### Three optimisations changed nothing I could measure

I stopped route matching at the first match, compiled regexes once, and reused proxy objects. On a 4-vCPU Linux machine, throughput moved by about 2%, which is within the noise. A CPU profile showed the time going to memory allocation, system calls and `net/http`, not to falcon's own code. ([details](docs/benchmarks.md#three-optimisations-that-made-no-measurable-difference))

## Benchmarks

v1.0.0 on an Apple M4 Pro (12 cores), macOS, Go 1.27 and nginx 1.29.4. Each figure is the median of three 10-second runs.

| Target | Connections | req/s | p50 ms | p99 ms | Errors |
|---|---|---|---|---|---|
| Direct to backend | 50 | 133,549 | 0.31 | 1.38 | 0 |
| nginx | 50 | 72,321 | 0.61 | 2.35 | 0 |
| **falcon** | 50 | **32,784** | 1.37 | 4.13 | 0 |
| Direct to backend | 200 | 145,297 | 1.05 | 5.94 | 0 |
| nginx | 200 | 79,650 | 1.99 | 12.70 | 0 |
| **falcon** | 200 | **48,479** | 3.64 | 11.99 | 0 |

The load generator, proxy and backend shared the laptop, and other programs were running. Falcon's three runs at 200 connections ranged from 41,816 to 49,886. Use the table to compare the proxies, not to judge capacity.

Run it yourself with `./bench/run.sh` (needs nginx). [Method and earlier results](docs/benchmarks.md).

## Configuration

```toml
[core]
listen = 8000

[[proxy.routes]]
endpoint = "/"
match = 1        # prefix
balancer = 2     # weighted round-robin

[[proxy.routes.backends]]
url = "http://127.0.0.1:3001"
weight = 1
healthPath = "/health"

[[proxy.routes.backends]]
url = "http://127.0.0.1:3002"
weight = 2
healthPath = "/health"
```

[docs/configuration.md](docs/configuration.md) lists every setting, including rate limits and timeouts, and describes the management API.

## Limitations

- **The management API has no login.** It listens on `127.0.0.1` by default. Keep it there or on a private network.
- **Clients connect over plain HTTP.** Put something that handles TLS in front.
- **Failed requests are not retried.** Requests to a backend that just went down get a 502 until the next health check. Backends without a `healthPath` are never skipped.
- **No config reload.** Only backend URLs can change while it runs, and a restart undoes those changes.
- **Rate limits live in memory**, so each falcon process counts separately.
- **Shutdown waits up to 5 seconds** for open requests. WebSocket connections are cut off without waiting.

## Tests and code

```bash
go test -race ./...
```

The tests in [`e2e`](e2e/e2e_test.go) build falcon and run it against real backends, including failover and shutdown with a request in flight. To read the code, start with [`pkg/proxy/proxy.go`](pkg/proxy/proxy.go), then [`pkg/loader/loadConfig.go`](pkg/loader/loadConfig.go) and [`pkg/balancer`](pkg/balancer).

Bug reports are welcome; I'm not adding features. Questions about falcon? [Book 30 minutes](https://cal.com/ayush-patil-s2zg3v/30min).

## License

[MIT](License.md)
