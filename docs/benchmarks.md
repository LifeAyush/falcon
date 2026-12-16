# Benchmarks

The [README](../README.md) shows only the v1.0.0 results. This page has the method, the earlier runs and what they showed.

## Method

`./bench/run.sh` builds a tiny Go backend, starts falcon and nginx in front of it, and load-tests all three with a Go load generator (`bench/loadgen`, standard library only). Requests use keep-alive. nginx runs with upstream keep-alive and access logs off ([config](../bench/nginx.conf)).

Two things to keep in mind when reading the numbers:

- **Everything shares one machine.** The load generator, proxy and backend compete for the same CPU, so the tables compare falcon with nginx. They do not show absolute capacity.
- **The load generator is closed-loop.** Each worker waits for a reply before it sends the next request, so a slow proxy also receives less load. That can hide latency spikes, so treat the p99 figures as rough.

To run it yourself, with nginx installed:

```bash
./bench/run.sh                      # 10s per run, concurrency 50 and 200
DUR=30s CONCS="50 200 500" ./bench/run.sh
```

## v1.0.0

Apple M4 Pro (12 cores), macOS, Go 1.27, nginx 1.29.4 from Homebrew. 10 s per run after a 2 s warmup. Each figure is the median of three runs.

| target | concurrency | req/s | p50 ms | p90 ms | p99 ms | errors |
|---|---|---|---|---|---|---|
| direct to backend | 50 | 133,549 | 0.31 | 0.68 | 1.38 | 0 |
| nginx | 50 | 72,321 | 0.61 | 1.06 | 2.35 | 0 |
| **falcon** | 50 | **32,784** | 1.37 | 2.64 | 4.13 | **0** |
| direct to backend | 200 | 145,297 | 1.05 | 2.83 | 5.94 | 0 |
| nginx | 200 | 79,650 | 1.99 | 5.33 | 12.70 | 0 |
| **falcon** | 200 | **48,479** | 3.64 | 7.56 | 11.99 | **0** |

Other programs were running on the laptop, and falcon's three runs at concurrency 200 ranged from 41,816 to 49,886. To see whether the v1.0.0 fixes cost any speed, I alternated these runs with the code from before them (commit `443f85d`). Its medians were 34,356 at concurrency 50 and 48,285 at 200, and the ranges overlap. A slowdown of a few percent could be hidden in that noise.

## First benchmark

Measured earlier on the same laptop, at commit `5fe30b4`. This is the version that fixed the connection pool described in the next section.

| target | concurrency | req/s | p50 ms | p90 ms | p99 ms | errors |
|---|---|---|---|---|---|---|
| direct to backend | 50 | 140,743 | 0.30 | 0.62 | 1.18 | 0 |
| nginx | 50 | 75,242 | 0.64 | 0.92 | 1.51 | 0 |
| **falcon** | 50 | **38,210** | 1.21 | 2.25 | 3.25 | **0** |
| direct to backend | 200 | 154,237 | 1.02 | 2.62 | 4.87 | 0 |
| nginx | 200 | 81,590 | 2.41 | 3.36 | 5.01 | 0 |
| **falcon** | 200 | **54,605** | 3.28 | 6.68 | 10.37 | **0** |

## The connection bug the first run found

Before this benchmark existed, falcon proxied every request through `http.DefaultTransport`, which keeps only **2 idle connections per backend**. Under concurrent load, almost every request dialed a new TCP connection. Closed connections piled up in `TIME_WAIT` (16.5K of them, the whole macOS ephemeral port range) until dials failed with `can't assign requested address` and falcon answered 502.

Measured on the same M4 Pro laptop:

| falcon | concurrency | req/s | errors |
|---|---|---|---|
| before fix | 50 | 368 | 15,572 (81% of requests) |
| before fix | 200 | 19 | 17,899 (99%) |
| after fix | 200 | 54,605 | 0 |

The fix is one shared transport with a real connection pool (`MaxIdleConnsPerHost = 256`) in [`pkg/proxy/proxy.go`](../pkg/proxy/proxy.go).

## Three optimisations that made no measurable difference

A second round of work removed three per-request costs:

- Route matching stops at the first matching route instead of scanning all of them.
- Regex routes are compiled once at startup instead of calling `regexp.MatchString` on every request.
- One `httputil.ReverseProxy` is built per backend instead of one per request.

**These numbers come from a different machine, so do not compare them with the M4 Pro tables above.** They were measured in this environment, back to back, with `./bench/run.sh` (10 s per run, one run each): 4 vCPU Intel Xeon @ 2.1 GHz, 15 GB RAM, Linux 6.18, Go 1.24.7, nginx 1.24.0 (Ubuntu). The load generator, proxy, backend and nginx all share those 4 vCPUs.

| target | concurrency | req/s | p50 ms | p99 ms | errors |
|---|---|---|---|---|---|
| direct to backend | 50 | 62,124 | 0.56 | 4.02 | 0 |
| nginx | 50 | 37,542 | 0.97 | 5.72 | 0 |
| **falcon, after** | 50 | **12,937** | 3.52 | 10.56 | **0** |
| falcon, before (commit `5fe30b4`) | 50 | 12,697 | 3.55 | 10.85 | 0 |
| direct to backend | 200 | 67,486 | 2.27 | 11.94 | 0 |
| nginx | 200 | 39,801 | 3.81 | 20.04 | 0 |
| **falcon, after** | 200 | **17,985** | 10.04 | 29.60 | **0** |
| falcon, before (commit `5fe30b4`) | 200 | 17,539 | 10.38 | 29.41 | 0 |

The "before" rows are the older code run through the same script right before the "after" rows. falcon improved by about 2% at both concurrency levels, which is the size of run-to-run noise on a shared 4-vCPU box, so treat it as "no measurable change in throughput" rather than a win. With a single backend and a single `/` route there was little route scanning or regex work to remove in the first place. falcon is still at about 45% of nginx's throughput at concurrency 200 on this machine.

## Where the remaining gap to nginx is

This profile was taken on the Linux machine from the previous section, before the v1.0.0 fixes. A 10 s CPU profile of falcon at concurrency 200 (via the opt-in pprof endpoint below; 18.6 s of samples across 4 vCPUs) shows that the time is not in falcon's own code. `Proxy.ServeHTTP` is 26.6% of samples cumulatively and `httputil.ReverseProxy.ServeHTTP` inside it is 26.4%, so route matching and balancing cost very little in this setup, which had one route and one backend. Percentages are cumulative and overlap.

1. **Allocation and GC: 30.7% in `runtime.mallocgc`**, of which 19.9% is GC assist, i.e. request goroutines doing garbage-collection work because they allocate faster than the collector runs.
2. **Socket syscalls: 16.6% in `Syscall6`**; `net.Conn.Write` is 12.1% and `net.Conn.Read` 10.3%. Each proxied request is two reads and two writes, one pair per hop.
3. **Header copying: 6.3% in `copyHeader`**, with 6.0% in map growth (`growToSmall` / `newGroups`) from building a fresh `http.Header` map per request and response.
4. **Request parsing and response finishing in `net/http`: 7.9% in `readRequest`, 8.8% in `finishRequest`**.
5. **Upstream round trip and body copy: 7.9% in `Transport.RoundTrip`, 7.0% in `copyResponse`** (the `copyBuffer` path).

Reducing 1 and 3 (a pooled copy buffer via `ReverseProxy.BufferPool`, fewer header allocations) would be the place to start for anyone taking this further. nginx avoids most of this work by not allocating per request, which falcon, built on `net/http`, can only approach.

## Profiling falcon

pprof is **off by default**. Set `enablePprof = true` under `[core]` to serve `/debug/pprof/` on the management API port (`core.apiport`) only, never on the proxy port. It exposes process internals, so keep the management port private. Management API responses time out after 15 s, so use a profile length under that:

```bash
go tool pprof -top "http://127.0.0.1:9900/debug/pprof/profile?seconds=10"
```
