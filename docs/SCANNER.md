# How the scanner works

`codeblocks-scan` turns a repository into `graph.json` without running it and without AI. It parses every source file with [tree-sitter](https://tree-sitter.github.io/), records what each function does in a small intermediate representation (IR), then analyses the whole project at once. The same code always gives the same graph, and every link can be traced back to a rule in this document.

**Languages:** Python, Java, C#, C++, JavaScript, TypeScript (including TSX), Go, Rust and Dart (Flutter).

All paths below are relative to `scanner/`. Functions are named as they appear in the code, so you can search for them.

## The pipeline

```
repository
   │  1. discover   internal/discover    which files, which services; parse in parallel
   ▼
syntax trees
   │  2. extract    internal/extract     walk each tree once → IR (internal/ir)
   ▼
IR per file: classes, functions, calls, loops, values, imports
   │  3. analyze    internal/analyze     whole-project analysis
   │     a. index the project                       resolve.go   newProject
   │     b. build the hierarchy                     build.go     hierarchy
   │     c. find routes                             links.go     collectRoutes
   │     d. resolve every call                      resolve.go   resolve
   │     e. classify the rest (DB, HTTP, queues…)   links.go     classify
   │     f. find HTTP wrappers, follow URLs         build.go, urls.go
   │     g. make links, match routes                build.go     links, httpEdge
   │     h. compute costs (Big-O, recursion)        complexity.go, build.go applyCosts
   │     i. remove cycles, finish links             build.go     finishEdges
   │     j. step dependencies                       deps.go
   │     k. data models and their references        models.go
   │     l. entrypoints and scenarios               entries.go, build.go
   ▼
graph.json  (internal/graph)
```

The entry point is `analyze.Build` in `internal/analyze/build.go`, which runs steps b to l in that order. The command-line tool (`cmd/codeblocks-scan/main.go`) and the server (`internal/server/server.go`, `run`) both call `discover.Scan` and then `analyze.Build`.

---

## 1. Discovery: `internal/discover/discover.go`

| Function | What it does |
|---|---|
| `Scan(root, opt)` | Walks the repository, picks source files, groups them into services, parses them, and reads config files. Returns the services and the root config text. |
| `Keep(rel, size, max, includeTests)` | Decides whether a file is worth keeping: a source file of a known language, a manifest or a config file, within the size limit. The server uses the same function to filter GitHub tarballs, so it never extracts anything else. |
| `isTestFile(rel)` | Test files and folders (`test`, `tests`, `__tests__`, `spec`, `e2e`, `fixtures`, `*_test.go`, `*.spec.ts`…) are skipped unless `-include-tests`. |
| `parseAll(root, paths)` | Parses files in parallel, one tree-sitter parser per CPU, and returns the files it couldn't read so the CLI can warn about them. |
| `parseOne` | Reads one file, picks the grammar (`internal/lang`), and runs the extractor on it. |
| `readConfig(root, dir)` | Collects a service's config text: `.env.example`, compose files, `appsettings*.json`, `application.properties/yml`, `settings.py`. Later steps look config keys up in it. |
| `dominantLanguage` | The language most of a service's files are written in. |

**Services.** Every directory holding a build manifest (`package.json`, `requirements.txt`, `pyproject.toml`, `pom.xml`, `build.gradle`, `*.csproj`, `CMakeLists.txt`, `go.mod`…) is a service. Each file belongs to its nearest manifest directory. The repository root only counts as a service when nothing deeper does.

**Skipped folders:** `node_modules`, `.git`, `dist`, `build`, `bin`, `obj`, `target`, virtual environments, `vendor`, caches and IDE folders.

`internal/lang/lang.go` maps file extensions to languages (`ForPath`) and languages to compiled tree-sitter grammars (`Grammar`).

---

## 2. Extraction: `internal/extract/`

The extractor walks each syntax tree once and writes what it finds into the IR. It is **one generic walker for all nine languages**. The differences between languages are mostly tables of node kinds, plus a few constructs handled in `newlangs.go` (below).

### `spec.go`: node kinds per language

A `spec` lists which tree-sitter node kinds play each role in a language: class, interface, function, lambda, call, `new`, the loop kinds, try/catch, decorator, string, import, parameter, field, local, assignment, and base-class list (`heritage`). For example, a function is `function_definition` in Python, `method_declaration` in Java and C#, and `function_declaration` / `method_definition` in JavaScript. Adding a language mostly means adding a spec.

### `extract.go`: the walker

| Function | What it records |
|---|---|
| `File(p, f, src)` | Entry point: parses `src` and walks the tree into `ir.File` `f`. |
| `visit(n, ctx)` | The dispatcher. It switches on the node's role (from the spec) and carries a context: the current class, the current function, and the loop multiplier around the node. |
| `visitClass` | A class or interface: its name, decorators, base classes and interfaces (`typeNames` on the heritage nodes), and C# primary-constructor parameters as typed fields. |
| `visitFunc` | A function or method: name and owner (`funcName`, including C++ `Foo::bar`), parameters with types (`params`), declared return type (`retType`), and an expression body (`=> expr`) as its return value. |
| `params` | Parameter names in order, and their types in `Vars`. TypeScript `constructor(private repo: Repo)` also becomes a field. |
| `visitField`, `recordField`, `addField`, `recordFieldOrder` | Fields and properties with their types and initialisers (`string BaseUrl { get; } = "https://…"`), in declaration order (data models need the order). |
| `visitLocal`, `recordLocal` | Local variables: their type (declared, or inferred from the value by `valueType`) and the expression assigned (`Consts`), which URL resolution follows later. |
| `visitAssign`, `recordAssign`, `assignTargets` | Assignments: `self.x = …`, `this.x = …`, `_http.BaseAddress = …` (a client's base address), and dataflow (`Flows`: which variables a value was computed from). |
| `visitImport`, `requireImport` | Imports: ES modules, CommonJS `require`, Python `import`/`from`, with aliases and imported names. |
| `visitCall`, `callParts`, `argNodes` | Every call: name, receiver text, argument texts, the string literals in each argument, whether it sits in a loop (`Mult`), a branch (`Conditional`), a `try` that swallows errors (`Fallback`), or a `return`. It also records the variables the call reads (`Uses`, `CondUses`) and assigns (`Assigns`) for step dependencies, plus inline route registrations such as `app.get('/x', handler)`. |
| `visitTry` | Marks calls inside a `try` whose `catch` doesn't re-throw as having a fallback. |
| `recordAccess` | Member reads and writes on variables and fields (`order.status = …`), for data-model references. |
| `strings`, `unquote` | String and template literals. |
| `normType`, `normRecv`, `lastSegment` | Normalise type names (`Task<List<Order>>` → `Order`, `const Foo&` → `Foo`) and receivers (`await x?.y!` → `x.y`). |
| `isConsumerCall`, `topics` | Queue subscriptions (`consumer.subscribe(["orders"])`, `hub.On("Event")`). |

### `loops.go`: loops and their cost

| Function | What it does |
|---|---|
| `visitLoop` | Walks a loop body with the context's multiplier multiplied by the loop's factor, so a call inside two nested loops over collections has multiplier O(n²). |
| `loopFactor` | The cost of one loop. Iterating a collection is O(n). A literal or constant range (`range(10)`, `i < 3`, `i < MAX`) is O(1). A counter that halves or doubles (`i /= 2`, `i <<= 1`) is O(log n). `while True` and loops until something converges are unknown (`?`), with a reason. A background loop (`while (!token.IsCancellationRequested)`, `WaitForNextTickAsync`) is labelled as such. |
| `constantConjunct` | `i < n && i < 10` is bounded by the constant. |
| `iterableFactor` | What a `for x in <expr>` iterates: a literal list is O(1), anything else O(n). Callbacks passed to `map`, `filter`, `forEach`, LINQ and streams count as loops too, except inside a database query (below). |
| `whileFactor` | Retry loops run about once, so they're O(1): retry until unique (`while (!seen.Add(code))`, `while (await CodeExists(code))` around a freshly generated value) and loops capped by a retry count (`while (attempts < MaxRetries)`). |

**Database queries aren't loops.** In C#, a call that builds or runs an EF Core query starts a query: one on the `DbContext` (`_db.Orders`), on a `DbSet` or `IQueryable` variable, after a queryable method (`Set<T>()`, `AsNoTracking()`, `Include(...)`, `ListAll()`), or ending in an EF async terminal (`ToListAsync`, `SumAsync`, `ExecuteUpdateAsync`...). The rest of its chain and every lambda in it, nested ones included, is translated to SQL. Those calls are marked `InQuery`: they get no loop multiplier and no library cost, and they aren't links of their own, so `_db.Orders.Where(...).GroupBy(...).Select(...).ToListAsync()` is one database call at O(1). In-memory LINQ (`list.Where(...).ToList()`) is still a loop.

### `newlangs.go`: Go, Rust and Dart

Most of these languages fit the generic walker through their specs (registered in `init`). `langHook` handles the rest:

| Language | Construct | Handled by |
|---|---|---|
| Go | Structs and interfaces are `type_spec` nodes: fields, embedded types (as bases), and an interface's method names | `goType` |
| Go | Methods are declared outside their type, with a receiver: `func (s *Server) Get()` belongs to `Server`, and `s.` is treated like `self.` | `goReceiver`, `funcName`, `emitCall` |
| Go | One `for_statement` covers range loops, C-style loops, `for cond {}` and `for {}` | `goLoopFactor` |
| Go | `x := v`, `var x T = v`, and `&Server{db: d}` composite literals (which type the variable and record field values) | `goLocals`, `goVarSpec`, `goInit` |
| Rust | Methods live in `impl Type` / `impl Trait for Type` blocks; the trait is a base | `rustImpl` |
| Rust | Attributes (`#[get("/x")]`) are siblings of their item, kept for the next definition | `langHook` |
| Rust | Macros: `sqlx::query!("...")` becomes a call named after the macro; formatting and logging macros are ignored | `rustMacro` |
| Rust | `let x = Client::new()` types the variable; `mod pricing;` imports `pricing.rs` | `rustLet`, `langHook` |
| Dart | A method is a signature followed by a sibling body | `dartMembers`, `dartFunc`, `dartSig` |
| Dart | A call is an expression followed by selectors: `api.items()` is `api`, `.items`, `()` | `dartChain` |
| Dart | Fields and locals (`final api = ShopApi();`), body-less constructors (`Api(this.base);`) | `dartField`, `dartLocals` |
| Dart | `for (final x in xs)` and C-style `for` | `dartLoopFactor` |

`emitCall` is the half of `visitCall` that records a call. Dart selector chains and Rust macros use it directly.

Go's interfaces are implicit: no type says it implements one. `newProject` (in `resolve.go`) gives an interface every type whose methods include all of the interface's methods.

`filesFor` maps each language's imports to files:
- **Go:** a package is a directory, so `example.com/shop/api/store` → the files in `store/`.
- **Rust:** `crate::store::save` → `store.rs` or `store/mod.rs`.
- **Dart:** `package:app/x.dart` → `lib/x.dart`, and relative paths.

The new languages' frameworks and clients:
- **Routes:** Go `net/http` (including Go 1.22 `"GET /x"` patterns), gin, echo, chi and gorilla; Rust actix and rocket attributes and axum's `.route("/x", get(h))`.
- **HTTP:** Go `http.Get` and `http.NewRequest`; Rust reqwest; Dart `http`, Dio, and `http.Request(method, uri)` sent later.
- **Databases:** Go `database/sql`, sqlx, pgx and gorm (with the driver from `sql.Open("postgres", ...)`); Rust sqlx and diesel; Dart sqflite and Firestore.
- **URLs:** `fmt.Sprintf("%s/x", base)`, `format!("{}/x", base)`, `Uri.parse(...)`, `Uri.https(host, path)`, Dart's `'$base/x'`, and env lookups (`os.Getenv`, `env::var`, `String.fromEnvironment`, flutter_dotenv, viper).
- **Entrypoints:**
  - Flutter: `initState`, `onPressed: handler`, and a widget's `build` when its own inline handlers lead to I/O. A `main` that only calls `runApp` is left out.
  - Go cron: robfig `AddFunc("@every 1h", job)` and gocron.

### The IR: `internal/ir/ir.go`

- **`File`:** language, path, text, imports, module-level constants, classes, functions, routes registered by reference.
- **`Class`:** name, base types, decorators, fields with types, field initialisers, client base addresses, whether it is an interface.
- **`Func`:** name, class, parameters, local types (`Vars`), local values (`Consts`), declared return type, returned expressions, member accesses, objects constructed, dataflow, loops, calls, and reasons a cost couldn't be bounded.
- **`Call`:** name, receiver, arguments, string literals, loop multiplier, branch and fallback flags, and dataflow.

`ir/cost.go` holds `Cost`, a complexity term n^a · log^b n (or 2^n), with `Mul`, `Max`, `Less` and `String` ("O(n log n)").

---

## 3. Analysis: `internal/analyze/`

### a. Project indexes: `resolve.go`, `newProject`

The `project` type holds lookups across all files:
- classes by name (C# partial classes and C++ out-of-line methods merged)
- methods by class and name
- top-level functions per file and per service
- methods by name alone (for the last-resort name match)
- subclasses of every base type (`impls`)
- after resolution: who calls each function with which arguments (`callers`), and where each type is constructed with which arguments (`constructs`)

### b. The hierarchy: `build.go`, `hierarchy`

Creates service → module (file) → class → function nodes with stable ids (`uniqueID`). A file that holds a single class is shown as that class, to save a level.

### c. Routes: `links.go`, `collectRoutes`

Finds every HTTP route a service exposes, with its method and path:
- Flask and FastAPI decorators
- Spring `@GetMapping` etc., combined with the class-level `@RequestMapping`
- ASP.NET `[HttpGet]` with `[Route]` (including the `[controller]` token)
- NestJS decorators
- Express, Fastify, cpp-httplib and minimal-API registrations: `app.get('/x', handler)`, inline or by reference

Paths are split into segments (`segments`), with parameters (`{id}`, `:id`, `<int:id>`) as wildcards.

### d. Call resolution: `resolve.go`, `resolve`

For every call, `resolve` finds the project functions it reaches, or nothing for library calls. In order:

| Receiver | How it is resolved |
|---|---|
| none: `foo()` | a method of the current class (and its bases), the same file, an imported name, or a unique top-level function in the service |
| `self`/`this`/`base`/`super` | the current class or its base classes |
| a variable or field: `repo.save()` | its declared type (`Vars`, fields in every part of a partial class, file-level variables), or, for a local without a declared type, the type of the value assigned to it (`typeOfAssigned`) |
| a class name: `Settings.load()` | a static call |
| an import alias: `utils.parse()` | the imported module's function |
| a call: `Resolve(p).Charge()` | the types the inner call returns (`innerCall`, `resolveOnResult`) |

Then:
- **`method`** looks a method up on a class and its base classes.
- **`pick`** chooses among overloads by argument count, so `Create(id)` calling `Create(id, label)` isn't mistaken for recursion.
- **`dispatch`** handles calls on an interface or base class. One implementation gives a certain link. Several give **alternatives** (see below).
- **`returnTypes`** gives the types a function returns: what it asks a service locator for (`GetRequiredService<T>()`, `GetService<T>()`, `getBean(T.class)`, `inject(T)`), what it constructs (`new T()`), or else its declared return type. A `switch` returning different services gives several.
- **`typeOfAssigned`** types `var x = GetProvider()`, `var x = sp.GetRequiredService<IX>()` and `var x = new X()`. It is guarded against cycles (`x = x.Next()`).
- **Name match.** When the receiver's type is unknown, a distinctive method name (not a generic one like `get`, `Update` or `send`) that matches one to three methods in the service gives *maybe* links. Request handlers are never name-matched (`guessable`, `isHandler`): clients call them, not other code.

### Alternatives and environments: `resolve.go` `alternatives`, and `prefer.go`

When a call can reach several implementations but only one runs, its links share an `alt` group. One of them is the default (`altDefault`) and the others start inactive in the viewer. `alternatives` asks `preference` to score each candidate:

| Evidence | Score |
|---|---|
| registered outside any condition: `AddScoped<IX, X>()`, `{ provide: IX, useClass: X }`, `bind(IX).to(X)` | +8 |
| Spring `@Primary` | +8 |
| registered in a branch that isn't a test/development one | +6 |
| registered only in a test/development branch, or `@Profile("test")` | −4 |
| a name containing Test, Mock, Fake, Stub, InMemory… | −2 |

| Function | What it does |
|---|---|
| `registrationsOf(svc)` | Reads all DI registrations once per service and caches them. |
| `enclosingCondition(text, at)` | Finds the `if`/`else` around a registration, with or without braces, and whether it is the `else` branch. |
| `testBranch` | Decides whether a branch only runs in a test/dev setup. `if (env.IsDevelopment()) {here}` is one, and so is `if (!IsDevelopment()) {} else {here}`. A condition that names no environment decides nothing. |
| `whenOf` | Names the branch's environment: `IsEnvironment("Staging")` → `Staging`, `IsDevelopment()` → `Development`, `NODE_ENV === 'production'` → `production`. The `else` branch gets `!Development` (every other environment). Other conditions are named after their own text (`useMocks`). |
| `when` | The environment for one implementation: its registration's branch, or Spring `@Profile`. |

Groups with only one link left are dissolved at the end (`finishEdges`).

### e. The outside world: `links.go`, `classify`

A call that resolved to nothing in the project might reach a database, a cache, a queue or an external service. `classify` recognises these from tables of known client calls and receiver types:

- **Databases:** cursors, JDBC, JPA/Spring Data repositories (`isRepository`), EF Core (`_db.Orders`, `SaveChanges`), Dapper, Prisma, Django ORM, SQLAlchemy, Mongo, pqxx.
- **Caches:** cache operations (`get`, `set`, `GetAsync`…) on a receiver named or typed like a cache: Redis clients, `IMemoryCache`, `IDistributedCache`, memcache.
- **Queues:** Kafka, RabbitMQ, SQS producers. Celery `task.delay()` and `apply_async` go through a broker node.
- **Real-time channels:** SignalR `Clients.All.SendAsync("Event")`, Socket.IO `emit`.
- **Mail:** MailKit, `SmtpClient`, smtplib, nodemailer → an SMTP node.
- **SDKs** (`sdks`, `sdkMatch`): Stripe, SendGrid, Twilio, OpenAI, Anthropic, Mailgun, PayPal, Braintree, GitHub (Octokit), Slack, Firebase, AWS S3/boto3, Algolia, Cloudinary, Supabase, Auth0, Mailchimp, Mapbox. A call matches when the receiver is the SDK object, its type starts with the SDK's name (`Cloudinary`, `StripeClient`), or it was imported from the SDK's package.
- **HTTP clients:** `fetch`, axios, requests, httpx, `RestTemplate`, `WebClient`, `HttpClient`, cpr, libcurl. The URL comes from the argument (`urlFromArg` also reads `{ url: … }` options objects).

The database or broker flavour (PostgreSQL, MySQL, Kafka…) comes from the service's manifest, imports and config (`pickFlavor`, `serviceText`).

**Resilience settings** on each link:
- **`timeoutMs`:** `timeout=`, `{ timeout }`, `HttpClient.Timeout`, `Duration` values.
- **`retries`:** tenacity, `@Retryable`, resilience4j `@Retry`, Polly `RetryAsync(n)`, axios-retry, `max_retries`.
- **`breaker`:** Polly `CircuitBreaker`, `AddCircuitBreaker`, `AddStandardResilienceHandler`, resilience4j, Hystrix, opossum, pybreaker.
- **`fallback`:** a `try` that swallows the error, or `fallbackMethod`.

### f. HTTP wrappers: `build.go`, `findWrappers`

Most code doesn't call `HttpClient` directly. It calls its own `ApiClient.GetAsync(path)`, which calls `SendAsync(method, path)`, which calls `HttpClient`. `findWrappers` finds every function that sends an HTTP request to a URL taken from one of its parameters (named like `path`, `url`, `endpoint`), and every function that passes its own parameter on to one, until nothing changes. The `wrapper` records:
- which parameter holds the URL and which holds the method (or the method from the wrapper's name, like `PostAsync`)
- the innermost wrapper, where timeouts and retries are read
- the client it calls, for its base address
- the wrapper's own URL expression (`f"{self.base}{path}"`)

A call to a wrapper with a concrete URL (`wrapperLink`) then becomes an HTTP request from the caller.

### Which service an HTTP call reaches: `urls.go`

This is the most involved step. `urlTarget(fn, link, call)` works out where a request goes, as one of three things, best first:
1. **a host:** `api.stripe.com`
2. **a config key:** `PAYMENTS_URL`, `Payments:BaseUrl`
3. **a symbol:** the variable, field or setting the URL comes from, even when its value can't be known (`Settings.payments_url`)

Calls that share a symbol reach the same service, and different symbols are different services.

It tries, in order:
1. the call's URL argument
2. the wrapper's own URL expression, unless that is just the path parameter
3. the base address of the client the call is made on (`clientBase`)
4. URL-looking locals in the function

| Function | What it does |
|---|---|
| `resolveExpr(fn, expr, depth)` | One expression: a config lookup (`os.environ["X"]`, `process.env.X`, `IConfiguration["X"]`, `@Value("${x}")`, `getenv`), `new Uri(…)`, a string literal (absolute host, relative path, or the leading part of an interpolation such as `{base}/x`), or the leading term of a concatenation, which `resolvePath` follows. A literal default (`x ?? "https://…"`) is used when nothing better is found. |
| `resolvePath(fn, term, depth)` | Follows a name along an exact chain: method calls to what they return; locals; parameters, bound at every call site (`bindParam`, `argFor`); members of the current class (`classMember`); module constants; imports (`importedType`, `filesFor`); `self.x.y` through declared types (`typeOfChain`); and the arguments where an object was constructed (`constructedMember`). When the type is unknown, the expression itself becomes the symbol. |
| `classMember(fn, type, member)` | A field, property or method on a type: its initialiser, the method that assigns it, or what a property returns. Empty defaults (`string.Empty`, `""`, `null`, `None`) don't count as values. If the class is bound to a config section, the member becomes that config key (`sectionOf`, `sectionValue`). |
| `sectionOf(svc, type)` | Options classes bound to a section: `Configure<PaymentSettings>(GetSection("Payments"))`, `AddOptions<T>().BindConfiguration("X")`, Spring `@ConfigurationProperties("x")`. |
| `clientBase(fn, recv)` | The base address of the client a call is made on: `_http.BaseAddress = new Uri(x)`, `axios.create({ baseURL })`, `httpx.Client(base_url=)`, `AddHttpClient<T>(c => c.BaseAddress = …)`, or a named client (`CreateClient("payments")`). A base address beats the variable holding a relative path. With none, the client field itself identifies the service (`PaystackService._httpClient`). |
| `configValue(fn, key)` | Looks a key up in the service's config text and the root config. |
| `externalNode(fn, target)` | Turns the result into a node. A known host gets its product name (`knownHosts`): "Stripe API". Other hosts get a readable name: "Example (maps.example.com)". A config key becomes "Payments (Payments:BaseUrl)", and a symbol "Payments (Settings.payments_url)". A URL built from an SDK object belongs to that SDK. With nothing at all to go on, the node is "External HTTP · ClassName". |
| `humanizeKey`, `hostName` | Readable names: `KEEPALIVE_URL` → "Keepalive", `MTN:BaseUrl` → "MTN". Acronyms stay upper-case. |

The depth limit is 16 hops. Set `CODEBLOCKS_TRACE_URLS=1` to print every step.

### g. Links and route matching: `build.go`, `links`, `httpEdge`; `links.go`, `matchRoute`

For every resolved call, `links` adds a `call` link to each target, and for classified calls a `db`, `cache`, `queue` or `http` link. Links between the same two nodes are merged (`edge`, `edgeAgg`), counting:
- calls per request (calls in different branches of an `if` don't add up)
- calls inside loops (`callsComplexity`, which makes N+1 patterns visible)
- whether every call was uncertain, or had a fallback

`httpEdge` matches an HTTP call to the routes of the project's other services (`matchRoute`, `pathScore`):
- by method and path segments, with parameters as wildcards
- narrowed by a host or variable that names a service (`CATALOG_URL`, `http://catalog:8000`)

A match becomes a link to the handler function. Otherwise the call goes to an external node, named as described above.

### h. Costs: `complexity.go`, and `build.go` `applyCosts`

Each function's own work (`ownCost`) is the most expensive of:
- its loops
- library calls with known costs (`libCost`): `sort` O(n log n), `contains`/`indexOf` O(n), `bisect` O(log n), and so on. `max(a, b)` compares two values and is O(1) (`scalarMinMax`).
- its recursion, if it calls itself

`recurrence` solves T(n) = a · T(shrink(n)) + f(n) from how the recursive call's argument shrinks:

| Argument | Example | Solution |
|---|---|---|
| halving | `n / 2`, `mid`, `xs[:mid]` | the master theorem with a = number of recursive calls: binary search O(log n), merge sort O(n log n), three half-size calls O(n^1.58) |
| decrement, one call | `n - 1`, `xs[1:]`, `node.next` | O(n) × the work per call |
| decrement, two or more calls | `fib(n-1) + fib(n-2)` | O(2^n) |
| walking a structure | `node.left`, `children` | O(n) |
| recursion inside a loop, or anything else | | `?`, with the reason |

Recursive calls in different `return` statements are alternatives, so only one of them counts.

A function that calls itself under a condition with exactly its own parameters (`if (await Exists(code)) return await NewCode(prefix)`) is a retry, not recursion over the data: its input doesn't shrink, so it only runs again when an outside check fails. Its cost is its own body (`retriesItself`).

`applyCosts` writes the result into each function node. It also writes the **inclusive** cost (the function together with everything it calls) into the description. A function's own I/O is CPU: the time it spends waiting on databases or other services comes from its links, which the simulator adds up.

### i. Finishing links: `build.go`, `finishEdges`

- **Cycles.** The simulator needs a call graph without loops, so a depth-first search drops every link that closes a cycle. The CLI lists them.
- **Counts and notes.** Each merged link gets its calls per request (or `callsComplexity`), confidence, fallback and notes (for example "URL from Payments:BaseUrl" or "called inside a loop").
- **Alternatives.** Groups with fewer than two links are dissolved, and every group is given a default.

### j. Steps inside a function: `deps.go`

`stepsOf` uses def-use dataflow from the extractor:
- A call **depends on** another when its receiver, its arguments, or the conditions of the branches around it read a variable holding the other's result, directly or through other assignments.
- Calls passed together to `Promise.all`, `asyncio.gather` or `Task.WhenAll`, or started first and awaited together, form a **parallel group** (`gatherCall`).
- Calls inside branches are **conditional**.

The result is each function's `steps: [{ to, after, group, conditional }]`. It is exact for local variables. It doesn't see data passed through mutated object fields, globals or callbacks.

### k. Data models: `models.go`

`isModel` decides whether a class is mostly data:
- entity, table and record markers (`@Entity`, `[Table]`, `@dataclass`, pydantic `BaseModel`, SQLModel, Django `models.Model`)
- names like `OrderDto` or `CreateUserRequest`
- classes with fields and only trivial methods (`ToString`, equality, and accessors such as `getName()` or `isEmpty()` that call nothing; a `GetAccount` that calls a service or handles a route is behaviour)
- TypeScript interfaces

A class whose fields are mostly injected collaborators (`IOrderService`, `ILogger<T>`, a repository, a client, a `DbContext`) is code wired to services, a controller or a service, not data, unless it carries an explicit model marker. Collection and upload interfaces (`IEnumerable<T>`, `IFormFile`) count as data.

Models get their fields in order (`fieldsOf`). `modelRefs` then records which functions:
- **read**, **write** or **create** each field
- **use** a model whole: as a parameter, a variable, or in a query (`session.query(Order)`, `_db.Orders`)

It also records which models **contain** others. An untyped lambda parameter (`t => t.User`) is attributed to a model when only one of the models the function works with has that field.

### l. Entrypoints: `entries.go`, `entrypoints`

Entrypoints are where traffic starts. "Nothing calls this function" alone would also catch dead code and functions reached through reflection, so entrypoints are found by the **markers frameworks require**. Each one gets a **kind**, the **reason** it was picked, and a starting rate and traffic pattern.

| Kind | Found from | Starting traffic |
|---|---|---|
| `http` | routes (see step c) that no other service in the repository calls | `-rps`, steady |
| `rpc` | GraphQL resolvers (`@Query`, `@Mutation`, `@QueryMapping`…), gRPC service classes (`…ImplBase`, `…Servicer`, `…Base` with Grpc) | `-rps`, steady |
| `realtime` | public instance methods of a SignalR `Hub`; Socket.IO `socket.on('event', handler)` | 2 × `-client-rps` |
| `schedule` | Spring `@Scheduled(fixedRate/cron)`, Hangfire `RecurringJob.AddOrUpdate`, Quartz `IJob`, node-cron and `CronJob`, `setInterval`, Python `schedule.every(…).do`, APScheduler, Azure timer triggers | one run per period (`interval`), the period read from the cron or interval |
| `queue` | a consumer whose topic nothing in the repository publishes to | 1 message/s |
| `background` | `BackgroundService.ExecuteAsync`, `IHostedService.StartAsync` | 1 tick/s |
| `ui` | mobile, desktop and web clients: `[RelayCommand]`, handlers with an `…EventArgs` parameter, Android `onClick(View)`, lifecycle methods (`OnAppearing`, `OnNavigatedTo`, `OnInitializedAsync`, `ngOnInit`, `componentDidMount`, `onCreate`…), React and React Native screen components with handlers or data hooks (`useEffect`, `useQuery`…), and functions nothing calls that lead to another service's API | `-client-rps` |
| `cli` | `if __name__ == "__main__"`, click/typer commands, commander `.action()`, and `main` in programs with no routes | `-client-rps` ÷ 10 |

Rules that keep noise out:
- **UI entries only count when they lead to I/O** (a database, cache, queue or external call). A button that only changes what's on screen isn't traffic.
- **Constructors** only count as "the screen opens" for pages, windows and view models, not for services created by dependency injection.
- **Hub and RPC methods** must be public instance methods (`clientCallable` reads the declaration), so helpers aren't counted.
- **`main`** in a server only starts it, so it only counts in programs without routes.
- **When one function matches several kinds**, the first in the table wins.

| Function | What it does |
|---|---|
| `entrypoints(routes)` | Collects candidates from every rule, keeps the strongest kind per function, filters UI entries by reachability to I/O, and writes `graph.Entrypoint`s with their rate and pattern. |
| `fileEntries(svc, file)` | The per-file rules: decorators, parameter types, lifecycle names, base classes, and registrations found in the file text (Hangfire, cron, `setInterval`, `schedule.every`, Socket.IO, `__main__`). |
| `periodOfCron(expr)` | How often a cron expression fires: `*/5 * * * *` is 300 s, `0 * * * *` 3600 s, a fixed time once a day; with six fields, the first is seconds. |
| `reachability` | Whether a function leads to something (I/O, another service's API) along the links. |
| `clientCallable` | Whether a method is public and not static, from its declaration line. |

The viewer lets users change any of this: add entrypoints, switch them off, and change their kind, rate and pattern (see the [user guide](USER_GUIDE.md#where-traffic-comes-from)).

### Scenarios: `build.go`, `scenarios`

Request handlers get `-concurrency`. `scenarios` adds ready-made experiments: each datastore and external service *goes down* or *slows down* (800 ms per call), *Traffic ×5*, and *Large inputs* (*n* × 10).

---

## Output: `internal/graph/graph.go`

The Go types of `graph.json`: `Graph`, `Node`, `Edge`, `Step`, `Ref`, `Field`, `Entrypoint`, `Scenario`. The format is described in [ARCHITECTURE.md](ARCHITECTURE.md#graphjson).

## Tests and examples: `testdata/`

`go test ./...` scans each example and checks the result (`internal/analyze/analyze_test.go`):

| Folder | What it exercises |
|---|---|
| `polyglot-shop/` | six services, one per language (Python, TypeScript, JavaScript, Java, C#, C++): routes, cross-service HTTP, databases, caches, Kafka, Stripe, SendGrid, timeouts, retries, a circuit breaker. It is also the example in `public/examples/`. |
| `algorithms/` | complexity: loops, logarithmic counters, library calls, every recursion pattern |
| `client-server/` | a C# client app calling an API through wrapper chains, SignalR, mail, named external services |
| `chains/` | URL resolution across settings classes, constructor arguments, returned values, typed clients and env vars |
| `symbols/` | services identified by the variable a URL comes from when its value is unknown |
| `steps/` | step dependencies and parallel groups in several languages |
| `factory/` | calls through a factory and through interfaces, DI registrations per environment, options sections, primary constructors, Cloudinary |
| `newlangs/` | a Go API, a Rust worker and a Flutter app that calls the Go API: implicit interfaces, routes in each framework, sqlx, reqwest, Dio, env-based URLs, Flutter entrypoints, and recursion in Go and Rust |
| `models-vs-code/` | controllers and services with `Get…` methods and injected fields (not models) next to an entity with behaviour, DTOs, a paged result and a Java bean (models) |
| `retries/` | retry loops and retry recursion (O(1)), EF Core query chains with nested lambdas (one call), a query finished later, a real N+1 and in-memory LINQ |
| `entries/` | every kind of entrypoint: a MAUI page, a React Native screen, Spring `@Scheduled` and a Kafka listener, Hangfire, a background service, a SignalR hub, Python `schedule` and `__main__` |

`internal/server` and `internal/github` have their own tests for the API, sign-in and safe tarball extraction.

## Debugging a result

- **`go run ./cmd/tsdump FILE`** prints the syntax tree, to see which node kinds a construct uses.
- **`go run ./cmd/irdump REPO`** prints what the extractor recorded for each file.
- **`CODEBLOCKS_TRACE_URLS=1`** prints each step of URL resolution.
- **Link notes** in graph.json, and in the viewer's link panel, explain uncertain links: "dynamic dispatch on IX: one of 2 implementations", "receiver type unknown; matched by method name", "URL from Settings.payments_url (value unknown)".

## Limits

- **Reflection, dynamic imports and runtime configuration** can hide calls.
- **URLs built from values that only exist at runtime** become a node named after their source variable, or "External HTTP · Class".
- **Data passed through mutable object fields or callbacks** isn't followed by step dependencies.
- **A single input size *n*** stands for every collection.
- **Languages:** Kotlin, Swift, PHP, Ruby and others aren't parsed yet. A Flutter app's generated platform folders (`android/`, `ios/`, `linux/`…) are skipped. Adding a language means a grammar in `internal/lang`, a spec in `internal/extract`, and handlers for whatever doesn't fit the generic walker (see `newlangs.go`).
