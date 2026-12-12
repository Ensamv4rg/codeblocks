# Journey

How codeblocks got to where it is: what changed at each step, and why. Most steps came from running it on real projects and finding what it got wrong.

## The idea

**The goal:** a graphical view of a codebase showing its modules, how data flows between them, and where the bottlenecks are. You should be able to zoom in and out, and simulate what happens when something fails or slows down.

**The decisions made before writing code:**
- **No AI in the core.** Call graphs, links to databases and APIs, and Big-O can all be read from the syntax tree. A deterministic scanner gives the same answer every time and can explain each link. AI would only ever be an optional extra for the cases the rules can't settle.
- **Exact Big-O, including recursion.** Instead of guessing a function's cost, solve its recurrence from how the recursive call's argument shrinks, using the master theorem for divide-and-conquer.
- **Tree-sitter for parsing**, so one walker can handle many languages: six at first (Python, Java, C#, C++, JavaScript, TypeScript), Go, Rust and Dart later.
- **Go for the scanner** (fast, one binary, good tree-sitter bindings). **React and TypeScript for the viewer**: the simulation is simple arithmetic per node, and running it in a Web Worker keeps the UI smooth. A game engine was considered and dropped, because it had to run on the web anyway.
- **One file format**, `graph.json`, between the scanner and the viewer, so either can change without the other, and graphs can be written by hand.

## 1. The viewer and the simulator

*Commit `656347c`*

- **A zoomable map.** Services contain modules, modules contain classes, classes contain functions. ELK lays out expanded groups as boxes around their children.
- **Animated links.** Dots travelling along a link show traffic and latency.
- **A simulation** with queueing, timeouts, retries and fallbacks, running in a Web Worker. Values move one hop per tick, so a cascade can be watched as it spreads instead of appearing all at once.
- **Experiments:** sliders for traffic, input size *n* and cost per operation, plus per-node and per-link overrides.

**Why:** the point is to *explain* behaviour, not to measure it: why a slow database makes the gateway time out, or why retries make an outage worse.

## 2. The scanner

*Commit `fc4efd1`*

**What it does:**
- **`codeblocks-scan`** reads a repository and writes `graph.json`.
- **Services** are directories with build manifests.
- **Calls** are resolved through classes, imports and declared types.
- **HTTP calls** are matched to other services' routes.
- **Databases, caches, queues and SDKs** are recognised from tables of known clients.
- **Complexity** comes from loops and recurrences.

**Why:** a map you have to draw by hand isn't useful for a real codebase.

## 3. Real projects: wrappers, branches, large graphs

*Commit `54eaca0`*

Running the scanner on real backends showed what synthetic examples hadn't:
- **HTTP wrappers.** Real code calls its own `ApiClient.GetAsync(path)`, which calls `SendAsync`, which calls `HttpClient`. The scanner now finds wrapper functions and follows the URL from the original caller through the whole chain.
- **Branches.** Calls in different branches of an `if` or `switch` were being added up as if all of them ran. Now only one branch counts.
- **Large graphs froze the browser.** The fixes were caching rollups, indexing edges by id, merging snapshots that arrive while React is busy, and capping particles on big maps.
- **Unreadable files.** OneDrive "online-only" files made the scanner silently find nothing. It now warns and says how to fix it.

## 4. Import from GitHub, and deployment

*Commits `cdbb82b`, `0a5d60a`*

**What it does:**
- **`codeblocks-server`** downloads a repository's tarball (source, manifests and config only, within size limits), runs the same analysis in-process, and caches public results per commit.
- **`?repo=owner/name` links** open a map directly.
- **`deploy/deploy.sh`** puts it all on an Ubuntu server behind Caddy with automatic HTTPS.

**Why:** scanning shouldn't require installing Go and a C compiler. Pasting a repository name is enough.

## 5. Themes

*Commit `b4c19b6`*

**What changed:**
- **Themes:** Aurora, Blueprint and Circuit, each in light and dark. The original look stayed as **Legacy**.
- **Link effects:** halos, flowing light, lightning on failing links, and a lasso around the selection. They are CSS animations that can be turned down or off on big maps.

**Why:** the first version looked blocky, and a tool people stare at while debugging should be pleasant to look at.

## 6. Outages, focus and data models

*Commit `6dfd07c`*

- **Links drew over cards.** Fixed by layering links below cards.
- **Every unknown HTTP destination was one "External HTTP" node,** so taking it down broke everything. External services are now named individually, from their host or the config key that holds it.
- **Focus.** On large projects you need to look at one area. The focus filter shows a path, service or module, optionally with its neighbours, while the rest keeps simulating.
- **Data models and change impact.** "What breaks if I change this field?" Models (entities, DTOs, dataclasses) now appear with their fields. Selecting fields lists the code that reads, writes or creates them, its callers, and the entrypoints that reach them. **Simulate as broken** shows the cascade.
- **A database that didn't recover after a restart.** Investigating it showed the simulation was missing real effects: requests that pile up during an outage come back all at once, and a restarted service starts cold. The fix added **pent-up demand**, **warm-up** and **thundering-herd** detection, with an Events list that reports them.

## 7. Finding external services correctly

*Commits `b4108d2`, `4e318a1`, `95eb469`*

**The HTTP detector was wrong.** It searched loosely for anything URL-like, and often picked up a URL field of a data model. That made it point calls at the wrong service. It was rebuilt as an exact chain: from the call's argument, through locals, parameters (bound at each call site), fields, constructor arguments, returned values, settings classes and config, with nothing guessed from names elsewhere. Generated SDKs that pass `{ url, headers }` objects are handled too.

**Not knowing the value is fine.** Often the URL lives in an environment variable or a secret store, so its value isn't in the code. What matters is *which* variable it comes from: calls through `settings.payments_url` reach one service, and calls through `settings.ledger_url` reach another. Services are now identified by that source symbol when the value is unknown.

Two more things in this round:
- **Step dependencies.** A function's calls happen in an order: some need another's result, some run in parallel. Def-use dataflow now works this out deterministically. In the simulation, a call doesn't run when the call it depends on fails.
- **Sign in with GitHub.** Importing private repositories needed a personal token, which is painful and risky to hand over. A GitHub App now lets people pick repositories directly, with read-only access to only the ones they choose. Tokens live only in server memory.

The **TVA theme** arrived in the same round.

## 8. Damage that outlasts the outage

*Commit `beb29c5`*

The restart model was too optimistic: once a service came back, everything recovered within seconds. Real systems keep hurting after the service is back. Three effects were added:
- **Users retry failures** a few seconds later, and those retries can fail again, which compounds load.
- **Stale connection pools.** Callers' pools still hold connections to the old process. Each one fails the first time it's used, or hangs until the timeout. A link can stay broken after its target is healthy, and quiet links stay broken longest.
- **Circuit breakers.** The scanner detects them in code (Polly, resilience4j, Hystrix, opossum, pybreaker), and they can be switched on per link. An open breaker protects the target, but it also stops the traffic that would flush a stale pool. So a breaker can keep reopening after the target is back, which shows up in practice and is now visible in the simulation.

## 9. Factories, options classes and SDKs

*Commit `73fbf38`*

A real C# backend showed no links to its payment provider, even though it clearly called it. Three things were missing:
- **Factories.** Controllers reached the provider through `factory.Resolve(provider).Charge(...)`. The scanner didn't know what `Resolve` returns. It now reads return types, and especially what a method asks a service locator for (`GetRequiredService<PaymentService>()`).
- **Options classes.** The client's base address came from `_settings.BaseUrl`, an options class bound with `Configure<PaymentSettings>(GetSection("Payments"))`, whose value lives in a secret store. The section name now names the service ("Payments (Payments:BaseUrl)"), and a client's base address beats the variable holding a relative path. Empty defaults like `string.Empty` no longer count as values.
- **SDKs.** A media service was used through its SDK object, not raw HTTP. Cloudinary, Supabase, Auth0, Mailchimp and Mapbox were added to the known SDKs.

## 10. Interfaces with several implementations

*Commit `a52dea6`*

A call through an interface with several implementations (a production service and a test double, for example) linked to all of them, and the simulation sent full traffic to each. That double-counts load.

Splitting the traffic between them was considered and rejected. codeblocks is meant to be usable for error detection and debugging, and "a bit of load on both" describes no real environment. Instead:
- **Every implementation stays on the map,** as an *alternative*.
- **One is in use.** The scanner picks it from the dependency-injection registrations (`AddScoped<IX, X>()`, providers, `bind().to()`, `@Primary`/`@Profile`), and registrations under `if (IsDevelopment())` lose to the others.
- **The others carry no traffic** and are drawn faded.
- **You choose** which implementation runs.

## 11. Making large projects navigable

*Commit `6ae094d`*

Switching implementations one link at a time was painful, and finding a function on a large map was worse.

- **Implementations panel.** It lists every interface with its implementations and the environment each is registered for. The scanner reads this from the condition around the registration ("Development", "not Development"). Switching an implementation applies to every call through that interface, and **Where it's called** jumps to the callers. There is deliberately no global "switch environment" button: it would hide what changes, and real systems often mix choices.
- **Find and focus.** The search box suggests services, modules, classes and functions as you type. Picking one shows its **data path** (everything upstream that leads to it and everything downstream it calls) and opens its details, with no need to find it on the map first.

## 12. Controllers aren't alternatives to services

*Commit `98f31c5`*

The implementations list showed a controller and a service as two options for the same call, as if they belonged to different environments. They didn't: the scanner couldn't type a receiver, matched the method by name, and found both. Two fixes:
- **Request handlers are never name-matched.** HTTP clients call them; other code doesn't.
- **The receivers are typed now:**
  - C# primary-constructor parameters (`class Jobs(IOrderService orders)`) count as fields.
  - Locals assigned from a call take the type the call returns.
  - Fields declared in another part of a partial class are found.

## 13. Documentation

*Commit `ea6e771`*

The README became a short introduction. This folder now holds the setup instructions, the user guide (also shown on the site under **Guide**), the architecture, how the scanner works, and this history.

## 14. Entrypoints beyond HTTP

Traffic only started at HTTP routes, at client functions that called another service's API in the same repository, and at `main`. A mobile app talking to a backend elsewhere, a scheduled job, a background service or a SignalR hub produced no traffic at all.

**Can the scanner tell what's an entrypoint?** "Nothing calls this function" isn't enough on its own: dead code and functions reached by reflection look the same. But frameworks require markers, and those are reliable: `@Scheduled(fixedRate = 300000)`, `RecurringJob.AddOrUpdate`, `: BackgroundService`, `: Hub`, `[RelayCommand]`, an `EventArgs` handler, `OnAppearing`, a React Native screen with `useEffect`, `if __name__ == "__main__"`.

**Detection.** The scanner now finds eight kinds this way, each with the reason it was picked. A schedule's period is read from its cron or interval. Rules keep noise out:
- UI handlers only count if they lead to I/O.
- Constructors only count for screens.
- Hub methods must be public instance methods.
- `main` doesn't count in servers.

**Traffic patterns.** Real traffic isn't flat. Each entrypoint now has a pattern: steady, a daily wave, bursts, or a batch every period for jobs. Every pattern keeps the same average rate, so changing the shape doesn't change the volume.

**Users decide.** Anything can be made an entrypoint, and any entrypoint can be switched off or have its kind, rate and pattern changed. This covers what no scanner can know: a webhook called by a third party, a job started by another system, an app in a language that isn't parsed. Changes are saved per graph in the browser, and downloading the map includes them.

Two findings on real projects:
- A Flutter app scanned as empty, because Dart isn't parsed. Its generated platform folders, which had produced a meaningless `main`, are now skipped.
- A backend's Hangfire jobs are enqueued from requests rather than scheduled, so they rightly aren't entrypoints.

## 15. Go, Rust and Dart

A Flutter app scanned as empty, so Dart support came first, with Go and Rust alongside.

**What didn't fit the generic walker:**
- **Go** declares methods outside their type, with a receiver.
- **Go interfaces are implicit:** they get their implementations by matching method sets, since nothing says "implements".
- **Rust** puts methods in `impl` blocks, its attributes are siblings of the function, and macros like `sqlx::query!` are calls.
- **Dart** is the most unusual: a method's body is a sibling of its signature, and there are no call nodes at all. `api.items()` is an expression followed by selectors, so calls are rebuilt from those chains.

**Testing on a real Flutter app** found more:
- **Wrapper detection:** an API client that builds an `http.Request(method, uri)` and sends it later with `client.send` follows the same built-then-sent pattern as Go's `NewRequest` and `Do`. Recognising it found the wrapper chain.
- **Path constants:** each path constant had become its own "service". A relative path names an endpoint, not a service; now the client's base address names the service, followed through the constructor to `String.fromEnvironment(...)` and its default value.
- **False matches:** `context.select(...)` looked like a database call (a receiver named `context` is EF Core's `DbContext` in C#), and `FlutterSecureStorage.delete` looked like a REST call because "securestorage" contains "rest". Both are fixed.
- **Double counting:** a widget's `build` no longer counts as an entrypoint when it only reaches the API through a handler that's already one.

Rescanning other projects found two new, correct links: an SQLite store's queries, and a mobile client's call matched to its backend's route.

## 16. The Forest theme

A theme where links are branches. Each link is drawn as bark with the health colour running through it as sap. Twigs sprout along it, and their leaves show the link's state:

| Link state | Leaves |
|---|---|
| Healthy | green |
| Struggling | autumn gold |
| Failing | red, swaying faster as if in a storm |
| Target down | none: the branch is bare |

Requests are fireflies, cards are bark slabs with a moss cap, and services are clearings. The twigs are placed along the same curve React Flow draws, seeded by the link's id so a branch keeps its shape, and they're skipped on very large maps to keep the map smooth.

## 17. A large backend: generated code and scan speed

A large C# backend failed to import from GitHub and didn't finish scanning locally even after 20 minutes. Two causes:
- **Generated code:** most of its size was EF Core migrations, each with one enormous generated method. Generated code (migrations, model snapshots, designer files, `*.g.cs`, protobuf and Dart codegen) is now skipped.
- **Repeated whole-text work:** profiling the rest found work that grew with the size of the code:
  - each database call re-read every file of its service, and re-matched seven regexes, to find the database flavour
  - each call re-scanned its whole file for timeouts, retries and breakers
  - model references matched one regex alternating over every model name against every call

  Each fact is now computed once per service or per file, and model names are looked up per identifier.

The scan went from not finishing to seconds, with the same nodes, links and entrypoints. Model references are now deterministic: a word that names two models (say `Orders`, a model of its own and the plural of `Order`) credits both, where the old regex picked one arbitrarily. `CODEBLOCKS_PROFILE` writes a CPU profile for the next slow scan.

## 18. Retries and database queries aren't loops

Ranking a large backend's endpoints by database round trips put a few endpoints far ahead of the rest. Reading the code showed two overestimates:
- **Retry loops.** Generating a unique code with `do { code = New(); } while (!seen.Add(code))`, or a function that calls itself again when the code already exists, runs about once. The scanner counted each as n iterations, and nested them. Retry-until-unique loops, loops capped by a retry count, and self-calls that pass their own parameters unchanged now count once.
- **EF Core LINQ.** `_db.Orders.Where(...).SelectMany(o => o.Lines.Where(...)).GroupBy(...).ToListAsync()` is one SQL query, but its lambdas counted as loops and an inner `.Select` as a second database call. Calls inside a query chain are now part of that query.

Rescanning, the top endpoints' counts fell several-fold, and what remained matched the code: one query per item where the code really loops. Real N+1 sites were all kept; the ones that disappeared were single queries with nested projections. Many functions dropped to O(1), mostly queries whose `OrderBy` and `Sum` run in the database.

## 19. Navigating a large codebase

A large backend made the map hard to use: one service held hundreds of modules in a flat row, and isolating a data path was the only way in. Starting from flows turned out to be the natural way to move around:
- **Flows and hotspots.** An explorer lists every entrypoint with what one request costs it (database round trips, N+1 sites, external calls), grouped by controller, and ranks the hotspots. Any function or module lists the flows that reach it, with **Show all** and a capped **Map them all**.
- **Folders.** Crowded services are grouped by source directory, a level between services and modules.
- **Search and history.** Search finds routes, filters by kind, and every jump can be undone with back and forward.
- **Traffic mix.** Real request counts from logs or an APM tool set each entrypoint's rate, matched to route templates.

**Layout was the real bottleneck.** Focusing a flow through 40 modules froze the page for over a minute: ELK's joint hierarchical layout grows steeply with links that cross boxes. Boxes that hold only cards are now laid out directly in columns, ELK arranges only the boxes above them, and it runs in a web worker. The same flow lays out in about a second, and a huge view stays responsive because snapshots are spaced by how long a redraw takes.

## What's next

- **More languages**: Kotlin, Swift, PHP, Ruby. Also service URLs from Kubernetes manifests.
- **Background jobs as asynchronous links**: work enqueued with Hangfire, Celery or BullMQ should run off the request, not inside it.
- **Saving experiments**, including implementation choices, and comparing two runs side by side.
- **A WebGL renderer** for very large graphs.
- **An optional AI pass**, only for what the rules can't settle: `?` costs, unknown wrappers, naming.
