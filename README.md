# codeblocks

A zoomable map of a codebase, showing its services, modules, functions and the data flowing between them, with a what-if simulator on top. Slow a dependency down, take a database offline, double the traffic or grow the input size, and watch queues build up, timeouts fire, retries multiply load, and failures spread to the callers.

The numbers are **estimates for explanation, not measurements**. Each function's cost comes from its Big-O complexity and the kind of I/O it does, and you can override any of them.

## Run it

```bash
npm install
npm run dev        # http://localhost:5173
npm run build      # static site in dist/ (works from any path, e.g. GitHub Pages)
```

It opens with an example shop: five services in four languages, Postgres, Redis, Kafka, Stripe and SendGrid. Load your own map with **Open graph.json**.

## Using it

- **Zoom:** the *Services / Modules / Functions* buttons set the level for the whole map. Double-click a box (or press its `+`) to open just that one in place.
- **Links:** dots are requests. More dots means more traffic, slower dots mean higher latency. Green is healthy, amber is saturated, slow or degraded, red is failing. Dashed links are async (queues). Dotted links are calls the scanner couldn't resolve for certain.
- **Experiments:** click a node to add latency, change its concurrency or take it down. Click a link to change its timeout, retries, link latency or fallback. The sliders at the top change traffic, input size *n* and cost per operation. The preset experiments come from the graph file.
- **`?` complexity:** code whose complexity couldn't be proven, for example a loop bounded by data. It uses an assumed cost that you can override.

## The model

Each tick, values propagate one hop along the graph, which is what makes a cascade visible:

1. **Arrivals:** a node's request rate = entry traffic + Σ (caller's processed rate × calls per request × attempts).
2. **Hold time:** a request holds a node for its own service time plus the time spent waiting on synchronous calls, including timeouts and retries.
3. **Capacity:** concurrency ÷ hold time. Above 100% utilization a backlog grows, and a full queue sheds load as errors. Below 100%, queueing delay follows an M/M/c approximation.
4. **Timeouts:** latency is treated as roughly exponential, so P(timeout) = e^(−timeout / latency). Timed-out calls are retried, which adds load downstream.
5. **Errors:** downstream failures propagate to the caller unless the call has a fallback, in which case the caller is marked *degraded*.

A node's own service time = base I/O cost + ops(*n*) × ns per operation + added latency.

| I/O class | default base cost |
|---|---|
| cpu | 0.05 ms |
| cache | 0.8 ms |
| db | 6 ms |
| http | 80 ms |
| queue | 2 ms |
| disk | 3 ms |

Functions without a `concurrency` run on their caller's thread, so they add time but have no capacity limit of their own. Entry handlers, workers and datastores should set one.

## graph.json

```jsonc
{
  "version": 1,
  "name": "My system",
  "entrypoints": [{ "name": "Checkout", "target": "orders.api.createOrder", "rps": 25 }],
  "nodes": [
    // service > module > class > function, linked by "parent"
    { "id": "orders", "name": "Orders", "kind": "service", "language": "Java" },
    { "id": "orders.api", "name": "OrderController", "kind": "module", "parent": "orders" },
    {
      "id": "orders.api.createOrder", "name": "createOrder", "kind": "function", "parent": "orders.api",
      "src": "orders/OrderController.java:51",
      "cost": { "complexity": "O(n^2)" },   // or "?" with unknownReason + assumedMs
      "concurrency": 32
    },
    { "id": "postgres", "name": "PostgreSQL", "kind": "datastore",
      "cost": { "complexity": "O(1)", "io": "db", "baseMs": 6 }, "concurrency": 40 }
  ],
  "edges": [
    // edges connect leaf nodes; the viewer rolls them up when zoomed out
    { "from": "orders.api.createOrder", "to": "postgres", "kind": "db",
      "timeoutMs": 1000, "retries": 1, "fallback": false, "callsPerRequest": 1 }
  ],
  "scenarios": [
    { "name": "DB outage", "nodeOverrides": { "postgres": { "killed": true } } }
  ]
}
```

- **Node kinds:** `service`, `module`, `class`, `function`, `datastore`, `external`, `queue`
- **Edge kinds:** `call`, `http`, `grpc`, `db`, `cache`, `queue`. Set `"sync": false` for async delivery and `"confidence": "maybe"` for unresolved calls.
- **Complexity:** products of `1`, `n`, `n^k`, `log n` and `2^n`, e.g. `O(n log n)`, or `?`.

The full types are in [`src/model/types.ts`](src/model/types.ts), and a complete example is in [`src/samples/shop.graph.json`](src/samples/shop.graph.json).

## Project layout

```
src/
  model/      graph.json types, hierarchy and rollup, complexity evaluator
  sim/        simulation engine + Web Worker (runs off the UI thread)
  layout/     ELK layout (expanded groups contain their children)
  components/ React Flow canvas, nodes, animated links, side panel
  state/      zustand store
```

## Roadmap

- **Scanner** (Go + tree-sitter): generates `graph.json` from a repository for Python, Java, C#, C++, JavaScript and TypeScript. It would cover:
  - calls and imports from the syntax tree
  - cross-service links from lookup tables of known clients (HTTP, ORM, queues)
  - complexity from loop nesting, known library costs and recurrences, with `?` and a reason when unprovable
- **Optional AI pass:** only for `?` markers, unknown wrapper functions and naming.
- **Viewer:** saved scenarios and side-by-side comparison, and a WebGL renderer for very large graphs.
