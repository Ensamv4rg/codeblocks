# codeblocks

**See how your code fits together, and what happens when part of it breaks.**

codeblocks turns a repository into a map you can zoom into, from services down to single functions. Requests flow along the links between them as moving dots. On top of the map runs a simulator: slow a database down, take a payment provider offline, or send five times the traffic, and watch queues build up, timeouts fire, retries multiply the load, and failures spread to the callers.

## What it shows

- **Structure:** services, modules, classes and functions, and the calls between them, across Python, Java, C#, C++, JavaScript, TypeScript, Go, Rust and Dart (Flutter).
- **Connections:** databases, caches, queues, real-time channels, and the external APIs each service calls, named from the hosts, settings and variables their URLs come from.
- **Cost:** each function's Big-O, including recursion solved with the master theorem. Calls made inside loops are flagged, so N+1 patterns stand out as bottlenecks.
- **Resilience:** timeouts, retries, fallbacks and circuit breakers found in the code.
- **Behaviour under stress:**
  - cascading failures
  - thundering herds after a restart
  - connection pools still holding dead connections
  - users retrying failed requests
  - circuit breakers that keep reopening
- **Environments:** calls through interfaces with several implementations (production and test doubles, say). The implementation in use is picked from your dependency-injection setup, and you can switch it.
- **Change impact:** pick fields of a data model to see every piece of code, and every endpoint, that a change would affect.

Every number is an estimate made by reading the code, not by running it. Every estimate can be changed, and every link can be traced to a rule.

## Try it

- **Online:** open the site and press **Import from GitHub**. Paste a public repository, or sign in to pick one of yours.
- **Locally:** `npm install && npm run dev`, then open http://localhost:5173. To scan code on your machine, build the scanner: see [docs/SETUP.md](docs/SETUP.md).

The app opens with an example shop to explore. Its **Guide** button explains everything on screen.

## How it works

A Go scanner parses the code with tree-sitter and writes `graph.json`, with no AI involved: the same code always gives the same map. A React app draws the graph and simulates traffic through it in a Web Worker. A small Go server lets the app scan GitHub repositories directly.

## Documentation

| Document | What's in it |
|---|---|
| [User guide](docs/USER_GUIDE.md) | how to use the map, the experiments, environments and the simulation (also in the app, under **Guide**) |
| [Setup](docs/SETUP.md) | running, building, the scanner's options, the server, GitHub sign-in, deployment |
| [Architecture](docs/ARCHITECTURE.md) | how the project is structured, the viewer, the server, and the `graph.json` format |
| [How the scanner works](docs/SCANNER.md) | each stage of the analysis, function by function, and where to find it |
| [Journey](docs/JOURNEY.md) | the changes made so far, and why |
