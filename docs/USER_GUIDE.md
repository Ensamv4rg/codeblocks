# User guide

codeblocks shows a codebase as a map you can zoom into, from services down to single functions, with requests flowing along the links between them. A simulator runs on top of it: slow something down, take it offline or send more traffic, and watch what happens to everything else.

The numbers are **estimates for explanation, not measurements**. They come from each function's complexity and the kind of I/O it does, and you can change any of them.

## Open a map

There are three ways to get a map:

- **Import from GitHub.** Press **Import from GitHub**, type `owner/name` or paste a repository URL (a branch or commit in the URL is used too), and wait for the scan. Public repositories need nothing else.
- **Sign in with GitHub** in the same dialog to pick from your own repositories, private ones included. codeblocks only sees the repositories you choose to share with it, and only reads them.
  - **Sign in with access to all your repositories**, if the site offers it, reaches every repository you can read, including ones you only collaborate on, with no installs. GitHub asks for read *and write* access to your private repositories for this (it has no read-only option here); codeblocks only reads.
  - **Someone else's private repository** with the first sign-in: being able to read it isn't enough. The codeblocks app must be installed on the owner's account or organisation, with that repository selected, and only an owner or admin can install it. The import dialog links to the install page (organisation members can *request* the install there), or you can use an access token instead (below). Public repositories always work.
- **Open a graph.json file** that you made with the command-line scanner, with the **Open** button.

After an import, the address bar holds a link pinned to that commit (`?repo=owner/name&ref=<commit>`). Anyone with the link sees the same map, as long as they can read the repository.

The example that opens first is a small shop: five services in four languages, with Postgres, Redis, Kafka, Stripe and SendGrid.

## Find your way around

**Zoom.** The *Services / Modules / Functions* buttons set the level for the whole map. When a service holds many modules, they are grouped into **folders** by source directory (`Controllers/V1`, `Services`), so opening the service shows a handful of folders instead of hundreds of cards; a *Folders* button then sits between *Services* and *Modules*. Double-click a box, or press its **+**, to open just that one in place. Scroll to zoom the view, and drag to pan. The mini-map in the corner shows where you are.

**Cards.** Each card shows the requests per second it receives, the latency its callers see, its error rate, and its utilisation (how busy it is compared with its capacity). Cards turn amber when they are saturated, slow or degraded, and red when they fail.

**Links.** Dots travelling along a link are requests. More dots means more traffic, and slower dots mean higher latency.
- Green is healthy, amber is slow or saturated, red is failing.
- **Dashed** links are asynchronous (queues and events): the caller doesn't wait.
- **Dotted** links are calls the scanner couldn't resolve for certain.
- **Faded, finely dotted** links are implementations that are not in use (see [Interfaces and environments](#interfaces-and-environments)).

**Select** a card or a link to see its details in the side panel on the right.

**`?` complexity.** A `?` marks code whose cost couldn't be proven, for example a loop that runs until data runs out. It uses an assumed cost of a few milliseconds; its panel says why it couldn't be proven, and **Added latency** models a different cost.

## Explore flows and hotspots

On a large codebase, start from a **flow**: one entrypoint (a route, a job, a screen) and everything one request to it touches. Press **Explore** in the top bar to open the explorer on the left. On narrow windows it slides over the map.

**Flows** lists every entrypoint, grouped by controller or class. Each shows its database round trips per request, **N+1 ×k** when its path makes database calls inside loops, **↗** when the count grows with the input size, and calls to external services. While the simulation runs, it also shows each flow's latency and success. Search by route or name, show one kind, and sort by database calls, by what's slowest or failing right now, or by name. Click a flow to show only its path on the map; Shift+click to add more flows next to it.

**Hotspots** ranks where database load comes from, from the code alone:
- **Most database calls per request:** the heaviest flows. *Uncertain* marks counts that rely on calls matched by name only.
- **Database calls inside loops:** N+1 candidates, the most costly first, with how many flows reach each.
- **Queries the most flows depend on:** shared lookups worth caching or indexing.
- **Right now, in the simulation:** what is failing or slowest at this moment.

The counts are estimates, with loops counted at the **Input size** n from the Simulation section. They point at where to look; real row counts, indexes and query plans aren't in the code.

**Flows through here.** Select any function, module or folder to see which flows reach it, costliest first. **Show all** lists every one, and **Map them all** puts them on the map together (the 40 costliest, when there are more, so the map stays readable).

**Back and forward.** The ‹ › buttons in the search box, or Alt+← and Alt+→, step through what you looked at, like a browser.

## Find something and see its data path

Type in the search box at the top left. It suggests routes (as flows), services, folders, modules, classes, functions, databases and data models as you type, with where each one lives. Several words narrow it down: `orders create` finds `POST /orders/Create`. The chips above the suggestions limit it to one kind. Use the arrow keys or the mouse, then press Enter or click; Shift adds the pick to what's shown instead of replacing it.

Picking a suggestion shows its **data path**: everything that leads to it and everything it leads to, all the way to the entrypoints and the databases. Its details open in the side panel.

You can add several items. The row under the search box sets what the focus shows:
- **Only these**: just what you picked.
- **+ neighbours**: also what calls them and what they call directly.
- **Data path**: the whole chain in both directions.

Ctrl+Enter (Cmd+Enter on a Mac) adds the text itself as a filter instead, which matches every name or path containing it, for example a folder. **Clear** shows everything again. The rest of the system keeps simulating while you focus.

A node's panel also has **Focus here**.

## Run experiments

The simulation runs all the time. **Pause** stops it and **Restart** starts it over.

**Global settings**, at the top of the side panel:
- **Traffic** multiplies the request rate of every entrypoint.
- **Input size *n*** is the size of the data each request works on. It drives every complexity: an O(n²) function gets four times slower when *n* doubles.
- **Cost per operation** is how long one basic operation takes.
- **Sim speed** is how many simulated seconds pass per real second.

**On a node** (select it):
- **Added latency** makes it slower.
- **Concurrency** is how many requests it handles at once.
- **Take down** turns it off (on a service or module, everything inside it). Turn it back on to restart it.

**On a link** (select it):
- **Timeout** is how long the caller waits.
- **Retries** is how many times it tries again after a failure or timeout.
- **Added link latency** slows the network between the two.
- **Fallback if it fails** means the caller carries on without the result, so it is *degraded* instead of failing.
- **Circuit breaker** is described in [Outages, restarts and lasting damage](#outages-restarts-and-lasting-damage).

Changed values are marked, and **Clear all changes** undoes them. **Experiments** lists ready-made scenarios from the graph file, such as a database outage or a traffic spike.

**Entrypoints** lists every way traffic comes in, worst first, with latency and success rate over time (see [Where traffic comes from](#where-traffic-comes-from)). **Events** reports what happened and when.

## Outages, restarts and lasting damage

Take something down and bring it back to see how the system recovers. Several effects are modelled, and the sliders for them are under **Outages and restarts**:

- **Retry after outage:** while a node is down, a share of the failed requests waits and comes back when it restarts.
- **Warm-up after restart** and **Capacity when cold:** a restarted node starts with reduced capacity (cold caches, JIT, connection setup) and reaches full speed over the warm-up time. Pent-up requests arriving at a cold node cause a **thundering herd**.
- **Users retry failures:** people and client apps send failed requests again a few seconds later, and those retries can fail too, which adds load right when the system is weakest.
- **Stale pool connections:** when a dependency restarts, its callers' connection pools still hold connections to the old process. Each one fails the first time it is used, and hangs until the timeout if the link has none. A link can stay broken after its target is healthy again. Busy links flush their pools quickly, and quiet links stay damaged longer. Set it to "validated" for pools that test connections before use.
- **Circuit breakers:** the scanner marks links guarded by a breaker in the code (Polly, resilience4j, Hystrix, opossum, pybreaker). You can also switch a breaker on for one link, or for every network link. A breaker opens when more than half of its calls fail for 5 seconds, then fails calls immediately. After its **cool-down** it lets 10% of calls through as probes, and closes again if they succeed. An open breaker protects the target, but it also stops the traffic that would flush a stale pool. That is why a breaker can keep reopening after the target is back.

**Events** tells the story: when something went down, how many requests were waiting, thundering herds, stale connections, breakers opening and closing, and when everything recovered. If a node is still in trouble a minute after restarting, the event says why: still overloaded (retries and timeouts keep it saturated), or still failing calls (stale connections, open breakers).

## Interfaces and environments

When code calls an interface that has several implementations, only one of them runs. A typical case is `IPaymentService`, implemented by `PaymentService` in production and `FakePaymentService` in development. The map shows a link to each, as **alternatives**:

- The one in use is drawn normally and carries the traffic.
- The others are faded and carry none.

The scanner picks the default from the dependency-injection setup: `AddScoped<IPaymentService, PaymentService>()`, NestJS providers, `bind().to()`, Spring `@Primary` and `@Profile`. A registration inside `if (env.IsDevelopment())` belongs to Development, and its `else` to every other environment. If nothing decides, a name with Test, Mock or Fake in it loses.

**Implementations** in the side panel lists every interface with its implementations. Each one shows:
- the environment it is registered for (for example *Development* or *not Development*)
- a **default** tag on the one in use
- a switch, which applies to every call through that interface

**Where it's called** lists the callers, and clicking one focuses the map on it. **Back to defaults** undoes your choices.

To switch a single call only, select its link and use the switches in its panel, or **Use only this one**.

Your choices last until you reload the page.

## Where traffic comes from

Traffic starts at **entrypoints**. The scanner finds them from the markers frameworks use, and each has a kind:

| Kind | Examples |
|---|---|
| HTTP route | `[HttpPost]`, `@GetMapping`, `app.get('/x')` |
| User action | a tap, click or screen opening in a mobile, desktop or web app: `[RelayCommand]`, `OnAppearing`, a button's click handler, a React Native screen with `useEffect` |
| Scheduled job | `@Scheduled`, Hangfire recurring jobs, cron, `setInterval` |
| Incoming messages | a queue consumer whose messages come from outside the code |
| Real-time | SignalR hub methods, Socket.IO events |
| RPC / GraphQL | gRPC services, GraphQL resolvers |
| Background service | a loop that runs for as long as the process does |
| Command line | a script's `main`, CLI commands |

The **Entrypoints** list shows each one with its kind and how its traffic arrives. Use the chips at the top to show one kind. Entrypoints you switched off are faded at the end.

**Change an entrypoint.** Select it, by clicking its name in the list or its card on the map. Its panel shows why the scanner picked it, and lets you change:
- **Sends traffic:** switch it off or on.
- **Kind:** what starts it.
- **Average rate:** requests per second on average.
- **Arrives:** how the traffic is spread over time:
  - **Steady:** the same rate all the time.
  - **Daily wave:** quiet, then busy, then quiet again. A day is squeezed into the period you set, so you can watch a peak hour without waiting a day. **Busiest vs quietest** sets how much bigger the peak is.
  - **Bursts:** short spikes once per period, for flash sales or retry storms from clients.
  - **Every period:** a batch at once, then nothing until the next run. This is how scheduled jobs arrive: a nightly import or a report every 5 minutes.

Every pattern keeps the average rate you set, so switching patterns changes the shape of the traffic, not its volume.

**Add an entrypoint.** Select any function, with the search box or on the map, and press **Make this an entrypoint**. Use this for whatever the scanner can't know: a function called by a third-party webhook, a job started by another system, or a screen in a language the scanner doesn't read.

### The traffic mix

Some endpoints get far more traffic than others. The **Traffic** tab of the explorer sets the mix for all entrypoints at once:
- **All traffic** scales every entrypoint together and keeps the mix.
- **Same for every route** and **Mostly reads** (GETs four times as often as writes, same total) are quick starting points.
- **From real counts:** paste request counts per route, or open a file, from access logs, an APM tool or your API gateway. One per line (`GET /orders 1200`, or `1200 GET /orders` as `uniq -c` prints it), CSV or TSV with method, route and count, or JSON (`{"GET /orders": 1200}` or a list of objects with `route`/`path`, `method` and `count`/`hits`). Say what period the counts cover, and each entrypoint's rate becomes its count divided by that period. Concrete paths match their route templates: `/api/v2/orders/42` counts for `/api/v{version}/orders/{id}`, and prefers the version-2 controller when versions share a route. Routes not in the counts are switched off, or keep their rate if you choose. Scheduled jobs and background services are left alone, since they don't appear in request logs. Lines that matched nothing are listed so you can check them.
- **Each entrypoint** shows its share of all traffic, and its rate can be typed in directly (0 switches it off).

**Your changes are remembered** for that graph in this browser. **Reset to scanned** undoes them all. The download button in the top bar saves the map as graph.json, with your entrypoints included, so you can share it or open it elsewhere.

## Steps inside a function

A function's panel lists its calls in order:
- which ones need another call's result
- which run in parallel
- which only run on some paths (inside an `if`)
- how often each one runs right now

In the simulation, a call doesn't run when a call it depends on fails, and calls started together cost their slowest member, not the sum.

## Data models and change impact

The layers button in the top bar shows data models: entities, DTOs, records and dataclasses. They carry no traffic, so they are hidden by default.

Select a model and pick the fields you would change. **Change impact** then lists:
- the functions that read, write or create those fields
- the ones that pass the model around
- everything that calls them
- the entrypoints that can reach them

**Show only affected** narrows the map to that set. **Simulate as broken** makes the directly affected code fail, so you can watch the failure spread.

## Appearance

The palette button in the top bar sets:
- **Theme:** Aurora, Blueprint, Circuit, TVA, Forest, or the original Legacy look. In **Forest**, links are branches:
  - healthy ones are green with leaves
  - struggling ones turn autumn gold
  - failing ones turn red
  - a branch whose target is down is bare

  Requests travel as fireflies.
- **Mode:** Light, Dark, or System to follow your computer's setting.
- **Effects:** Full (glow, flowing light, lightning on failing links), Lite (glow only), Off (plain links, fastest), or Auto, which uses full effects and scales them down on big maps.

The tag button hides or shows link labels.

## How the simulation works

Each tick, values move one hop along the graph, which is what makes a cascade visible:

1. **Arrivals:** a node receives its entry traffic plus, from each caller, the caller's processed rate × calls per request × attempts.
2. **Hold time:** a request holds a node for its own service time plus the time spent waiting on the calls it makes, including timeouts and retries.
3. **Capacity:** concurrency ÷ hold time. Above 100% utilisation a backlog grows, and a full queue turns new requests into errors. Below 100%, queueing delay follows a standard M/M/c approximation.
4. **Timeouts:** call latency is treated as roughly exponential, so the chance of a timeout is e^(−timeout ÷ latency). Timed-out calls are retried, which adds load downstream.
5. **Errors:** failures travel up to the callers, unless the call has a fallback, in which case the caller is *degraded*.

A node's own service time is its base I/O cost, plus the operations its complexity gives for *n* × the cost per operation, plus any added latency.

| Kind of work | Base cost |
|---|---|
| CPU only | 0.05 ms |
| cache | 0.8 ms |
| database | 6 ms |
| HTTP call | 80 ms |
| queue | 2 ms |
| disk | 3 ms |

Functions without a concurrency of their own run on their caller's thread: they add time but have no limit of their own. Request handlers, workers and datastores have one.

## Limits

The map comes from reading the code, not from running it. What it can't see:
- **Calls hidden behind reflection, dynamic imports or runtime configuration** can be missing.
- **URLs built at runtime** from values that aren't in the code become a service named after the variable they come from, or "External HTTP".
- **A single *n*** stands for every input size in the system.
- **Languages:** the scanner reads Python, Java, C#, C++, JavaScript, TypeScript, Go, Rust and Dart (Flutter). Apps in other languages, such as Kotlin or Swift, can't be scanned yet. Their backends can, and you can add their entrypoints by hand.

If a number looks wrong, change it in the panel: latency, concurrency, timeouts, retries and fallbacks can all be overridden.
