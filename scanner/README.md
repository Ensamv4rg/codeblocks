# codeblocks-scan

Reads a repository and writes the `graph.json` the codeblocks viewer opens. It parses code with [tree-sitter](https://tree-sitter.github.io/) and uses no AI: the same code always gives the same graph.

**Languages:** Python, Java, C#, C++, JavaScript, TypeScript (including TSX).

## Build and run

You need Go 1.24+ and a C compiler, because the tree-sitter grammars are C compiled through cgo. On Windows, MinGW-w64 (for example from MSYS2) works. The first build compiles the six grammars and takes a few minutes; later builds are cached.

```bash
cd scanner
go build -o codeblocks-scan ./cmd/codeblocks-scan
./codeblocks-scan -o graph.json /path/to/repo
```

Then open the file in the viewer with **Open graph.json**, or serve it and use `?graph=<url>`.

| Flag | Default | Meaning |
|---|---|---|
| `-o` | `graph.json` | output file (`-` for stdout) |
| `-name` | folder name | graph name |
| `-rps` | 10 | request rate given to each HTTP route nothing in the repo calls |
| `-client-rps` | 1 | request rate given to each client-app action (see Entrypoints) |
| `-concurrency` | 32 | concurrency given to each request handler |
| `-n` | 20 | default input size for evaluating complexities |
| `-include-tests` | off | include test files and folders |
| `-max-file-kb` | 1024 | skip larger source files |

## What it finds

**Structure.** Each directory with a build manifest (`package.json`, `requirements.txt`, `pyproject.toml`, `pom.xml`, `build.gradle`, `*.csproj`, `CMakeLists.txt`, `go.mod`...) is a service. Below that come files (modules), classes and functions. A file holding a single class is shown as that class.

**Calls between functions.** Calls are resolved from the syntax tree using:

- the enclosing class and its base classes
- the same file, then imports (Python, ES modules, CommonJS)
- the declared types of parameters, fields and locals, including constructor injection (`this.repo = repo`, `self.repo = repo`, C# fields)

A call through an interface with several implementations becomes a *maybe* link to each. If the receiver's type is unknown, a distinctive method name that matches one to three methods in the service also gives a *maybe* link.

**Links between services.** HTTP client calls are matched to routes in other services by path and method. A host or environment-variable name (`CATALOG_URL`, `http://catalog:8000`) narrows the match to that service.

- **Routes recognised:** Flask/FastAPI decorators, Spring `@*Mapping` (with the class-level `@RequestMapping`), ASP.NET `[Http*]` with `[Route]`, NestJS decorators, and Express/Fastify/cpp-httplib/minimal-API registrations such as `app.get('/x', handler)`.
- **Clients recognised:** `fetch`, axios, requests/httpx, `RestTemplate`/`WebClient`, `HttpClient`, cpr and libcurl.
- **Your own HTTP wrappers:** a function that sends a request to a URL it receives as a parameter (`path`, `url`, `endpoint`...) is a wrapper, and so is a function that passes its own parameter on to one. A call such as `_api.GetAsync("/api/sessions")` that goes through `ApiClient.GetAsync(path)`, then `SendAsync(HttpMethod.Get, path)`, then `HttpClient` is followed to the route it reaches. The method comes from the wrapper's name or its `HttpMethod` argument, and the timeouts and retries come from the innermost wrapper.

**Real-time pushes and mail.** SignalR `Clients.All/Group(...).SendAsync("Event")` and Socket.IO `io.emit("event")` become channels, and `hubConnection.On("Event")` / `socket.on("event")` handlers consume them. MailKit, `SmtpClient`, smtplib and nodemailer link to an SMTP server node.

**Which external service a call reaches.** The URL argument is followed from its leading term (the base of `{base}/path` or `base + "/x"`) along an exact chain:
- local variables
- parameters, bound to the arguments at each call site, constructors included
- `self.x` and fields, followed in the method that assigned them
- typed members such as `self.settings.api_base`, including dataclass and property defaults and the arguments where the object is constructed
- the value a method returns (`self._url("send")`)
- module constants and imports
- environment and config keys

A relative URL takes the base address of the client it's called on: `HttpClient.BaseAddress`, `AddHttpClient<T>(...)`, `axios.create({ baseURL })`, `httpx.Client(base_url=)`. Nothing is guessed from names elsewhere in the code. Set `CODEBLOCKS_TRACE_URLS=1` to print each resolution step.

Earlier sources of values covered by this:
- local variables, fields and properties, including their initialisers (`string SiteUrl { get; } = "https://..."`) and object initialisers
- module constants and imported settings
- environment and config lookups (`os.environ`, `process.env`, `IConfiguration["X"]`, `@Value("${x}")`, `getenv`), whose values are looked up in `.env.example`, compose files, `appsettings*.json` and `application.properties/yml`

Each destination becomes its own node:
- **a host:** "Infisical", "Stripe API", "Example (maps.example.com)"
- **a config key without a value:** "Keepalive (KEEPALIVE_URL)"
- **nothing to go on:** a node per calling class, "External HTTP · Foo"

Taking one down doesn't take the others with it.

**Step dependencies.** Within a function, def-use dataflow shows which calls need another call's result. A call depends on another when its receiver, its arguments or the `if` conditions around it read a variable that holds the other's result, directly or through other assignments. Calls passed to `Promise.all`, `asyncio.gather` or `Task.WhenAll`, or started first and awaited together, form a parallel group. Each function node gets `steps: [{ to, after, group, conditional }]`. This is exact for local variables. Data passed through mutated object fields, globals or callbacks isn't seen.

**Data models.** Classes that are mostly data become `model` nodes with their fields:
- entities (`@Entity`, `[Table]`), records, dataclasses, pydantic/SQLModel/Django models, TS interfaces
- classes with fields and no behaviour

`refs` record which functions read or write each field, create the model, or use it whole (as a parameter or variable, or in a query such as `session.query(Order)` or `_db.Orders`), and which models contain other models. Untyped lambda parameters (`t => t.User`) are attributed to a model when only one model the function works with has that field.

**Databases, caches, queues, external APIs.** These come from tables of known client calls: cursors, JDBC, JPA/Spring Data repositories, EF Core, Dapper, Prisma, Django ORM, SQLAlchemy, Mongo, pqxx, Redis clients, Kafka/RabbitMQ/SQS producers and consumers (`@KafkaListener`, `consumer.subscribe`), Celery tasks, and SDKs such as Stripe and SendGrid. The flavour (PostgreSQL, MySQL, Kafka...) comes from the service's manifest, its imports, and `docker-compose`/config files.

**Resilience settings.**
- **Timeouts:** `timeout=` (Python), `{ timeout }` (axios), `HttpClient.Timeout`, `Duration` timeouts.
- **Retries:** tenacity, Spring `@Retryable`, resilience4j `@Retry`, Polly, axios-retry, `max_retries`.
- **Fallbacks:** a call inside a `try` whose handler doesn't re-throw, and `fallbackMethod`.

**Entrypoints.** There are two kinds:
- **HTTP routes** that nothing in the repository calls.
- **Client-app actions:** in an app that calls another service's API (a MAUI, React or CLI client in the same repo), each function that nothing calls but that leads to an API call, such as a page load or a button handler.

Queue consumers get a worker pool.

**Calls per request.** Calls inside `if`/`else`, `switch`, ternaries and `catch` count once at most, because only one branch runs. Calls in different branches don't add up.

## Complexity

Each function gets the Big-O of its own work, in terms of a single input size *n*. Its calls are separate links, and the simulator adds their cost.

- **Loops:** iterating a collection is O(n), and a literal or constant range is O(1). A counter that halves or doubles gives O(log n). Nesting multiplies, and an iterable is evaluated once, outside its loop.
- **Callbacks:** `map`, `filter`, `reduce`, `forEach`, LINQ and stream callbacks count as loops.
- **Library calls:** known costs, such as `sort` O(n log n), `indexOf`/`contains` O(n) and `bisect` O(log n).
- **Recursion:** the recurrence is solved from how the recursive call's argument shrinks:

  | Pattern | Example | Result |
  |---|---|---|
  | halving | `n / 2`, `mid` | master theorem (binary search O(log n), merge sort O(n log n), three half-size calls O(n^1.58)) |
  | decrement, one call | `n - 1` | O(n) × the work per call |
  | decrement, two or more calls | `fib(n-1) + fib(n-2)` | O(2^n) |
  | walking a structure | `node.left`, `children` | O(n) |

  Recursive calls in different `return` statements are alternatives, so only one of them counts.
- **Unprovable bounds** get complexity `?` and a reason. Examples are `while True`, a loop that runs until values converge, and recursion inside a loop. Background loops (`while (!token.IsCancellationRequested)`, `timer.WaitForNextTickAsync`) are labelled as such and modelled as one tick per request.
- **Overloads** are told apart by argument count, so `Create(id)` calling `Create(id, label)` is not recursion.

A call inside a loop becomes a link with `callsComplexity` (for example `O(n)` calls per request). The viewer multiplies traffic along it, which makes N+1 query and N+1 HTTP patterns show up as bottlenecks.

## Limits

These are static estimates.

- **Reflection, dependency-injection containers and dynamic imports** can hide links.
- **URLs built at runtime from non-literal parts** can't be matched; they become an external node, or "service (no matching route found)".
- **A single *n*** stands for every input size.

The summary the scanner prints says how many calls were resolved, how many were left out as library calls, and how many functions got `?`.

## Layout

```
cmd/codeblocks-scan   the CLI
cmd/tsdump            prints a file's syntax tree (development aid)
cmd/irdump            prints what the extractor found (development aid)
internal/lang         extension -> tree-sitter grammar
internal/extract      generic syntax-tree walker + per-language node kinds
internal/discover     finds files and services, parses in parallel
internal/analyze      call resolution, routes, external links, complexity, graph.json
testdata/             a six-language example system and complexity cases
```

Run the tests with `go test ./...`.
