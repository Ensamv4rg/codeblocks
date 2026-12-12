package analyze

import (
	"math"
	"strings"
	"testing"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/discover"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/graph"
)

func scan(t *testing.T, dir string) *graph.Graph {
	t.Helper()
	svcs, cfg, err := discover.Scan(dir, discover.Options{MaxFileBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	g, _ := Build(svcs, cfg, Options{Name: "test", EntryRps: 10, ClientRps: 1, Concurrency: 32, N: 20})
	return g
}

func nodeBySuffix(t *testing.T, g *graph.Graph, suffix string) *graph.Node {
	t.Helper()
	for _, n := range g.Nodes {
		if strings.HasSuffix(n.ID, suffix) {
			return n
		}
	}
	t.Fatalf("no node ending in %q", suffix)
	return nil
}

func findEdge(g *graph.Graph, fromSuffix, toSuffix string) *graph.Edge {
	for _, e := range g.Edges {
		if strings.HasSuffix(e.From, fromSuffix) && strings.HasSuffix(e.To, toSuffix) {
			return e
		}
	}
	return nil
}

func TestComplexity(t *testing.T) {
	g := scan(t, "../../testdata/algorithms")
	cases := map[string]string{
		"algos.py.fib":           "O(2^n)",
		"algos.py.depth":         "O(n)",
		"algos.py.binary_search": "O(log n)",
		"algos.py.pairs":         "O(n^2)",
		"algos.py.poll":          "?",
		"algos.py.fixed":         "O(1)",
		"algos.py.factorial":     "O(n)",
		"algos.ts.total":         "O(n)",
		"algos.ts.sortAll":       "O(n log n)",
		"algos.ts.grid":          "O(n^2)",
		"algos.ts.bits":          "O(log n)",
		"Algos.power":            "O(log n)",
		"Algos.karatsuba":        "O(n^1.58)",
	}
	for id, want := range cases {
		n := nodeBySuffix(t, g, id)
		if got := n.Cost.Complexity; got != want {
			t.Errorf("%s: complexity %s, want %s", id, got, want)
		}
	}
	if r := nodeBySuffix(t, g, "algos.py.poll").Cost.UnknownReason; !strings.Contains(r, "infinite loop") {
		t.Errorf("poll: unexpected reason %q", r)
	}
}

func TestPolyglotLinks(t *testing.T) {
	g := scan(t, "../../testdata/polyglot-shop")

	type want struct {
		from, to, kind string
		check          func(*graph.Edge) string
	}
	wants := []want{
		// TypeScript gateway -> Python catalog, matched by route.
		{"server.GET /browse", "main.get_products", "http", nil},
		// TypeScript -> C++ inline lambda route, with the axios timeout.
		{"server.GET /browse", "server.GET /recommendations", "http", func(e *graph.Edge) string {
			if e.TimeoutMs != 300 {
				return "timeout should be 300ms"
			}
			return ""
		}},
		// TypeScript -> Java Spring controller (class-level @RequestMapping + @PostMapping).
		{"server.handleCheckout", "OrderController.createOrder", "http", nil},
		// Java -> Python, inside a loop: an N+1 call.
		{"CartValidator.validate", "main.get_product", "http", func(e *graph.Edge) string {
			if e.CallsComplexity != "O(n)" {
				return "should be O(n) calls per request, got " + e.CallsComplexity
			}
			return ""
		}},
		// Java -> C# ASP.NET controller ([Route] + [HttpPost]).
		{"HttpPaymentGateway.charge", "PaymentsController.Charge", "http", func(e *graph.Edge) string {
			if e.Retries != 2 {
				return "resilience4j @Retry should give 2 retries"
			}
			return ""
		}},
		// Interface with two implementations: both are "maybe".
		{"OrderController.createOrder", "FakePaymentGateway.charge", "call", func(e *graph.Edge) string {
			if e.Confidence != "maybe" {
				return "dispatch through an interface should be maybe"
			}
			return ""
		}},
		{"OrderController.createOrder", "db:postgres", "db", nil},
		{"OrderController.createOrder", "queue:order-events", "queue", nil},
		{"queue:order-events", "consumer.start", "queue", func(e *graph.Edge) string {
			if e.Sync == nil || *e.Sync {
				return "queue delivery should be async"
			}
			return ""
		}},
		{"main.get_products", "cache:redis", "cache", func(e *graph.Edge) string {
			if !e.Fallback {
				return "the try/except around the cache read should make it a fallback"
			}
			return ""
		}},
		{"auth.verifyToken", "cache:redis", "cache", nil},
		{"StripeClient.CreateChargeAsync", "ext:stripe", "http", func(e *graph.Edge) string {
			if e.TimeoutMs != 3000 || e.Retries != 2 {
				return "HttpClient timeout 3s and Polly RetryAsync(2) expected"
			}
			if !e.Breaker {
				return "Polly CircuitBreakerAsync should mark the link as guarded by a breaker"
			}
			return ""
		}},
		{"LedgerRecorder.Record", "db:postgres", "db", func(e *graph.Edge) string {
			if e.Breaker {
				return "no circuit breaker guards the ledger's database calls"
			}
			return ""
		}},
		{"email.sendOrderEmail", "ext:sendgrid", "http", nil},
		{"repo.query_products", "db:postgres", "db", func(e *graph.Edge) string {
			if e.CallsComplexity != "" {
				return "the query runs once, not once per row"
			}
			return ""
		}},
	}
	for _, w := range wants {
		e := findEdge(g, w.from, w.to)
		if e == nil {
			t.Errorf("missing edge %s -> %s", w.from, w.to)
			continue
		}
		if e.Kind != w.kind {
			t.Errorf("%s -> %s: kind %s, want %s", w.from, w.to, e.Kind, w.kind)
		}
		if w.check != nil {
			if msg := w.check(e); msg != "" {
				t.Errorf("%s -> %s: %s", w.from, w.to, msg)
			}
		}
	}
	if e := findEdge(g, "CartValidator.validate", "main.get_products"); e != nil {
		t.Errorf("/products/{id} should not also match /products")
	}

	entries := map[string]bool{}
	for _, ep := range g.Entrypoints {
		entries[ep.Name] = true
	}
	for _, name := range []string{"GET /browse (gateway)", "POST /checkout (gateway)"} {
		if !entries[name] {
			t.Errorf("missing entrypoint %s (have %v)", name, entries)
		}
	}
	if len(g.Entrypoints) != 2 {
		t.Errorf("routes called by other services must not be entrypoints: %v", entries)
	}

	complexity := map[string]string{
		"search.rank_results":          "O(n log n)",
		"search.find_price_bucket":     "O(log n)",
		"PricingEngine.applyDiscounts": "O(n^2)",
		"similarity.mergeSort":         "O(n log n)",
		"Recommender.rank":             "O(n^2)",
		"similarity.loadItems":         "O(1)",
		"FraudScorer.Score":            "?",
	}
	for id, want := range complexity {
		if got := nodeBySuffix(t, g, id).Cost.Complexity; got != want {
			t.Errorf("%s: complexity %s, want %s", id, got, want)
		}
	}
}

func TestEveryEdgeConnectsLeaves(t *testing.T) {
	g := scan(t, "../../testdata/polyglot-shop")
	parents := map[string]bool{}
	ids := map[string]bool{}
	for _, n := range g.Nodes {
		ids[n.ID] = true
		if n.Parent != "" {
			parents[n.Parent] = true
		}
	}
	for _, n := range g.Nodes {
		if n.Parent != "" && !ids[n.Parent] {
			t.Errorf("node %s has unknown parent %s", n.ID, n.Parent)
		}
	}
	for _, e := range g.Edges {
		if !ids[e.From] || !ids[e.To] {
			t.Errorf("edge %s -> %s references an unknown node", e.From, e.To)
		}
		if parents[e.From] || parents[e.To] {
			t.Errorf("edge %s -> %s must connect leaf nodes", e.From, e.To)
		}
		if e.From == e.To {
			t.Errorf("self edge on %s", e.From)
		}
	}
}

func TestClientServer(t *testing.T) {
	g := scan(t, "../../testdata/client-server")

	get := findEdge(g, "ItemPage.OnLoad", "main.get_item")
	if get == nil || get.Kind != "http" {
		t.Fatalf("a call through the ApiClient wrapper should reach GET /items/{item_id}: %+v", get)
	}
	if get.TimeoutMs != 10000 {
		t.Errorf("the wrapper's HttpClient timeout should apply, got %d", get.TimeoutMs)
	}
	if e := findEdge(g, "ItemPage.Submit", "main.create_order"); e == nil {
		t.Errorf("_api!.PostAsync should reach POST /orders")
	}
	if e := findEdge(g, "ItemPage.OnLoad", "main.create_order"); e != nil {
		t.Errorf("GET must not match the POST route")
	}
	for _, e := range g.Edges {
		if strings.HasSuffix(e.From, "ApiClient.SendAsync") && strings.HasPrefix(e.To, "ext:") {
			t.Errorf("the wrapper itself should not link to an external host: %s", e.To)
		}
	}

	entries := map[string]bool{}
	for _, ep := range g.Entrypoints {
		entries[ep.Target] = true
	}
	if !entries[nodeBySuffix(t, g, "ItemPage.OnLoad").ID] || !entries[nodeBySuffix(t, g, "ItemPage.Submit").ID] {
		t.Errorf("the client's actions should be entrypoints: %v", g.Entrypoints)
	}
	if entries[nodeBySuffix(t, g, "main.get_item").ID] {
		t.Errorf("a route the client calls is not an entrypoint")
	}

	// Overloads: Create(id) calls Create(id, label); that's not recursion.
	if e := findEdge(g, "Helpers.Create", "Helpers.Create~2"); e == nil {
		t.Errorf("the one-argument overload should call the two-argument one")
	}
	for _, n := range g.Nodes {
		if strings.Contains(n.ID, "Helpers.Create") && n.Cost.Complexity == "?" {
			t.Errorf("%s: overload call mistaken for recursion", n.ID)
		}
	}

	if e := findEdge(g, "Helpers.Notify", "queue:signalr:StatusUpdated"); e == nil {
		t.Errorf("SignalR Clients.All.SendAsync should publish to a SignalR channel")
	}
	if e := findEdge(g, "Helpers.Mail", "ext:smtp"); e == nil {
		t.Errorf("MailKit SmtpClient.SendAsync should link to the SMTP server")
	}
	for _, n := range g.Nodes {
		if strings.Contains(n.Name, "status changed") {
			t.Errorf("an Rx Subscribe callback is not a queue: %s", n.Name)
		}
	}
	if c := nodeBySuffix(t, g, "Helpers.Retry").Cost.Complexity; c != "O(1)" {
		t.Errorf("round < 50 && more() is capped at 50: got %s", c)
	}
}

func TestExternalServicesAreNamed(t *testing.T) {
	g := scan(t, "../../testdata/client-server")
	want := map[string]struct{ to, name string }{
		"GeoClient.Lookup": {"ext:maps.example.com", "Example (maps.example.com)"},      // property initialiser via a local
		"KeepAlive.Ping":   {"ext:cfg:keepalive_url", "Keepalive (KEEPALIVE_URL)"},      // config key, no value
		"weather.today":    {"ext:api.weather.example.org", ""},                         // env var resolved in .env.example
		"Mystery.Call":     {"ext:sym:client/mystery._http", "Mystery (Mystery._http)"}, // only the client field
	}
	names := map[string]string{}
	for _, n := range g.Nodes {
		names[n.ID] = n.Name
	}
	for from, w := range want {
		e := findEdge(g, from, w.to)
		if e == nil {
			var got []string
			for _, e := range g.Edges {
				if strings.HasSuffix(e.From, from) {
					got = append(got, e.To)
				}
			}
			t.Errorf("%s: want a link to %s, got %v", from, w.to, got)
			continue
		}
		if w.name != "" && names[w.to] != w.name {
			t.Errorf("%s: node name %q, want %q", w.to, names[w.to], w.name)
		}
	}
	if _, ok := names["ext:http"]; ok {
		t.Error("there should be no catch-all External HTTP node")
	}
}

func TestModels(t *testing.T) {
	g := scan(t, "../../testdata/client-server")
	nodes := map[string]*graph.Node{}
	for _, n := range g.Nodes {
		nodes[n.ID] = n
	}
	order := nodeBySuffix(t, g, "#Order")
	if order.Kind != "model" {
		t.Fatalf("Order should be a model, got %s", order.Kind)
	}
	var fields []string
	for _, f := range order.Fields {
		fields = append(fields, f.Name+":"+f.Type)
	}
	if strings.Join(fields, ",") != "id:int,customer:str,items:list[LineItem],total:float" {
		t.Errorf("Order fields: %v", fields)
	}
	if nodeBySuffix(t, g, "#ItemDto").Kind != "model" {
		t.Error("ItemDto should be a model")
	}
	if n := nodeBySuffix(t, g, "#Catalog"); n.Kind == "model" {
		t.Error("Catalog has behaviour; it is not a model")
	}

	type want struct{ from, to, kind, fields string }
	for _, w := range []want{
		{"orders.checkout", "#Order", "writes", "total"},
		{"orders.checkout", "#Order", "reads", "id,total"},
		{"orders.receipt", "#Order", "reads", "customer,total"},
		{"orders.price", "#Order", "reads", "items"},
		{"#Order", "#LineItem", "has", "items"},
		{"Catalog.Label", "#ItemDto", "reads", "Name,Price"},
		{"Catalog.Make", "#ItemDto", "creates", ""},
	} {
		found := false
		for _, r := range g.Refs {
			if strings.HasSuffix(r.From, w.from) && strings.HasSuffix(r.To, w.to) && r.Kind == w.kind {
				found = true
				if got := strings.Join(r.Fields, ","); got != w.fields {
					t.Errorf("%s -%s-> %s: fields %q, want %q", w.from, w.kind, w.to, got, w.fields)
				}
			}
		}
		if !found {
			t.Errorf("missing ref %s -%s-> %s", w.from, w.kind, w.to)
		}
	}
	for _, e := range g.Edges {
		if nodes[e.From] != nil && nodes[e.From].Kind == "model" || nodes[e.To] != nil && nodes[e.To].Kind == "model" {
			t.Errorf("models must not carry traffic: %s -> %s", e.From, e.To)
		}
	}
}

func TestURLFromOptionsObject(t *testing.T) {
	arg := `{ responseType: 'json', url: '/api/v1/users/', headers: { 'Content-Type': 'application/json' } }`
	if got := urlFromArg(arg, []string{"json", "/api/v1/users/", "Content-Type", "application/json"}); got != "/api/v1/users/" {
		t.Errorf("got %q", got)
	}
	if got := urlFromArg("BASE + '/a' + '/b'", []string{"/a", "/b"}); got != "/a/b" {
		t.Errorf("got %q", got)
	}
}

func TestURLChains(t *testing.T) {
	g := scan(t, "../../testdata/chains")
	names := map[string]string{}
	for _, n := range g.Nodes {
		names[n.ID] = n.Name
	}
	want := map[string]string{
		// self.settings.api_base -> Settings dataclass default / from_env default
		"air_client.search": "ext:booking.example-air.com",
		// self._url(...) returns f"{self.base}/..." ; self.base from __init__ param api_url,
		// passed as settings.chat_api_url at the call site
		"chat.send": "ext:chat.example.com",
		// relative path on a typed HttpClient registered with AddHttpClient<GeoClient> + appsettings
		"GeoClient.Lookup": "ext:geo.example.net",
		// axios instance with a baseURL from an env var
		"api.pay": "ext:cfg:vite_payments_url",
	}
	for from, to := range want {
		var got []string
		ok := false
		for _, e := range g.Edges {
			if strings.HasSuffix(e.From, from) && e.Kind == "http" {
				got = append(got, e.To)
				ok = ok || e.To == to
			}
		}
		if !ok {
			t.Errorf("%s: want a link to %s, got %v", from, to, got)
		}
	}
	for id := range names {
		if strings.Contains(id, "decoy") {
			t.Errorf("a model's URL field was taken for a call's destination: %s", id)
		}
	}
}

func TestSteps(t *testing.T) {
	g := scan(t, "../../testdata/steps")
	stepsOf := func(suffix string) map[string]graph.Step {
		n := nodeBySuffix(t, g, suffix)
		out := map[string]graph.Step{}
		for _, s := range n.Steps {
			out[s.To[strings.LastIndexAny(s.To, "./")+1:]] = s
		}
		return out
	}
	short := func(ids []string) string {
		var out []string
		for _, id := range ids {
			out = append(out, id[strings.LastIndexAny(id, "./")+1:])
		}
		return strings.Join(out, ",")
	}

	py := stepsOf("flow.checkout")
	want := map[string]string{"get_token": "", "quote": "get_token", "check_fraud": "get_token,quote", "charge": "get_token,quote", "notify": ""}
	for to, after := range want {
		s, ok := py[to]
		if !ok {
			t.Errorf("checkout: missing step %s (have %v)", to, py)
			continue
		}
		if got := short(s.After); got != after {
			t.Errorf("checkout: %s after %q, want %q", to, got, after)
		}
	}
	if !py["check_fraud"].Conditional {
		t.Error("check_fraud runs only when total > 100")
	}

	ts := stepsOf("page.load")
	if ts["getUser"].Group == "" || ts["getUser"].Group != ts["getOrders"].Group {
		t.Errorf("getUser and getOrders run in parallel: %+v", ts)
	}
	if got := short(ts["save"].After); got != "getOrders,getUser" && got != "getUser,getOrders" {
		t.Errorf("save needs both results, after = %q", got)
	}

	cs := stepsOf("Report.Build")
	if cs["A"].Group == "" || cs["A"].Group != cs["B"].Group {
		t.Errorf("A and B are awaited together: %+v", cs)
	}
	if got := short(cs["Upload"].After); got != "A,B" {
		t.Errorf("Upload needs A and B, after = %q", got)
	}
}

func TestServicesBySymbol(t *testing.T) {
	g := scan(t, "../../testdata/symbols")
	to := func(from string) []string {
		var out []string
		for _, e := range g.Edges {
			if strings.HasSuffix(e.From, from) && e.Kind == "http" {
				out = append(out, e.To)
			}
		}
		return out
	}
	charge, refund, book := to("billing.charge"), to("billing.refund"), to("billing.book")
	if len(charge) != 1 || len(refund) != 1 || len(book) != 1 {
		t.Fatalf("want one link each, got %v %v %v", charge, refund, book)
	}
	if charge[0] != refund[0] {
		t.Errorf("calls through settings.payments_url should reach one service: %s vs %s", charge[0], refund[0])
	}
	if charge[0] == book[0] {
		t.Errorf("payments_url and ledger_url are different services, both went to %s", book[0])
	}
	if !strings.Contains(charge[0], "payments_url") {
		t.Errorf("the service should be named after its variable, got %s", charge[0])
	}
}

func TestFactoryAndOptions(t *testing.T) {
	g := scan(t, "../../testdata/factory")
	// Resolve(provider).Charge(): the factory returns GetRequiredService<PayService>().
	if e := findEdge(g, "PaymentsFactory.Charge", "PayService.Charge"); e == nil {
		t.Errorf("a call on what Resolve() returns should reach PayService.Charge")
	} else if e.Confidence == "maybe" {
		t.Errorf("the factory names PayService exactly: the link should be certain")
	}
	// The client's BaseAddress comes from PaySettings, bound to the "Pay" section.
	var to []string
	for _, e := range g.Edges {
		if e.Kind == "http" && strings.Contains(e.From, "PayService") {
			to = append(to, e.To)
		}
	}
	if len(to) == 0 || to[0] != "ext:cfg:pay:baseurl" {
		t.Errorf("PayService's calls should go to the Pay:BaseUrl service, got %v", to)
	}
	names := map[string]string{}
	for _, n := range g.Nodes {
		names[n.ID] = n.Name
	}
	if n := names["ext:cfg:pay:baseurl"]; n != "Pay (Pay:BaseUrl)" {
		t.Errorf("node name %q", n)
	}
	if e := findEdge(g, "CheckoutController.Pay", "ext:cloudinary"); e == nil {
		t.Errorf("_cloudinary.UploadAsync should link to Cloudinary")
	}
	// Through the interface: both implementations, as alternatives; the one
	// registered outside the IsDevelopment() branch runs by default.
	real, fake := findEdge(g, "RefundController.Refund", "PayService.Charge"), findEdge(g, "RefundController.Refund", "FakePayService.Charge")
	if real == nil || fake == nil {
		t.Fatalf("a call through IPayments should link to both implementations")
	}
	if real.Alt == "" || real.Alt != fake.Alt {
		t.Errorf("the two implementations should be alternatives of one call: %q %q", real.Alt, fake.Alt)
	}
	if fake.AltWhen != "Development" || real.AltWhen != "!Development" {
		t.Errorf("environments: fake %q (want Development), real %q (want !Development)", fake.AltWhen, real.AltWhen)
	}
	if !real.AltDefault || fake.AltDefault {
		t.Errorf("PayService (registered outside the development branch) should be the default, got real=%v fake=%v", real.AltDefault, fake.AltDefault)
	}
}

func TestReceiverTypes(t *testing.T) {
	g := scan(t, "../../testdata/factory")
	for _, from := range []string{"ChargeJobs.Run", "Notifier.Notify"} {
		e := findEdge(g, from, "PayService.Charge")
		if e == nil || e.Alt == "" || !e.AltDefault {
			t.Errorf("%s: the call through IPayments should reach PayService.Charge as the default alternative, got %+v", from, e)
		}
	}
	for _, e := range g.Edges {
		if strings.HasSuffix(e.To, "RefundController.Refund") && !strings.HasPrefix(e.From, "__") {
			t.Errorf("a controller action is never called by other code: %s -> %s", e.From, e.To)
		}
	}
}

func TestEnclosingCondition(t *testing.T) {
	for _, c := range []struct {
		src            string
		test, prod, on bool
	}{
		{`void A() { s.AddScoped<I, X>(); }`, false, false, false},
		{`if (env.IsDevelopment()) { s.AddScoped<I, X>(); }`, true, false, true},
		{`if (env.IsDevelopment()) { s.AddScoped<I, Y>(); } else { s.AddScoped<I, X>(); }`, false, true, true},
		{`if (!useMocks) { s.AddScoped<I, X>(); }`, false, true, true},
		{`if (opts.Enabled) s.AddScoped<I, X>();`, false, true, true},
	} {
		at := strings.LastIndex(c.src, "s.AddScoped")
		cond, inElse, on := enclosingCondition(c.src, at)
		test := testBranch(cond, inElse)
		if on != c.on || test != c.test || (on && !test) != c.prod {
			t.Errorf("%s: conditional=%v test=%v (cond %q, else %v)", c.src, on, test, cond, inElse)
		}
	}
}

func TestEntrypointKinds(t *testing.T) {
	g := scan(t, "../../testdata/entries")
	type want struct {
		kind   string
		period float64
	}
	expect := map[string]want{
		"Billing.sendReminders (billing)":     {"schedule", 300},
		"CleanupJob.Run (worker)":             {"schedule", 3600},
		"sync_prices (tools)":                 {"schedule", 600},
		"ChatHub.Send (worker)":               {"realtime", 0},
		"Poller.ExecuteAsync (worker)":        {"background", 0},
		"Messages on payments":                {"queue", 0},
		"LoginPage.SignIn (mobile)":           {"ui", 0},
		"LoginPage.OnRefreshClicked (mobile)": {"ui", 0},
		"LoginPage.OnAppearing (mobile)":      {"ui", 0},
		"HomeScreen (web)":                    {"ui", 0},
		"main (tools)":                        {"cli", 0},
	}
	got := map[string]graph.Entrypoint{}
	for _, e := range g.Entrypoints {
		got[e.Name] = e
		if e.Reason == "" {
			t.Errorf("%s: every entrypoint says why it was picked", e.Name)
		}
	}
	for name, w := range expect {
		e, ok := got[name]
		if !ok {
			t.Errorf("missing entrypoint %s", name)
			continue
		}
		if e.Kind != w.kind {
			t.Errorf("%s: kind %q, want %q", name, e.Kind, w.kind)
		}
		if w.period > 0 && (e.Pattern != "interval" || e.PeriodSec != w.period || math.Abs(e.Rps-1/w.period) > 1e-9) {
			t.Errorf("%s: want a batch every %vs, got %s every %vs at %v rps", name, w.period, e.Pattern, e.PeriodSec, e.Rps)
		}
	}
	if _, ok := got["ChatHub.Room (worker)"]; ok {
		t.Errorf("a static hub method can't be called by clients")
	}
	for _, name := range []string{"LoginPage.OnToggleClicked (mobile)", "Badge (web)"} {
		if _, ok := got[name]; ok {
			t.Errorf("%s leads to no I/O: not traffic", name)
		}
	}
}

func TestPeriodOfCron(t *testing.T) {
	for expr, want := range map[string]float64{"*/5 * * * *": 300, "* * * * *": 60, "0 * * * *": 3600, "0 3 * * *": 86400, "*/30 * * * * *": 30} {
		if got := periodOfCron(expr); got != want {
			t.Errorf("%q: %v, want %v", expr, got, want)
		}
	}
}

func TestGoRustDart(t *testing.T) {
	g := scan(t, "../../testdata/newlangs")
	langs := map[string]string{}
	for _, n := range g.Nodes {
		if n.Kind == "service" {
			langs[n.Name] = n.Language
		}
	}
	if langs["go-api"] != "Go" || langs["rust-worker"] != "Rust" || langs["app"] != "Dart" {
		t.Fatalf("services and languages: %v", langs)
	}
	for _, w := range []struct{ from, to, what string }{
		// Flutter calls the Go API: matched to its routes across services
		{"api.orders", "Server.ListOrders", "Dio GET /orders to the Go route"},
		{"api.placeOrder", "Server.CreateOrder", "Dio POST /orders to the Go route"},
		// Go: an interface implemented implicitly, database/sql, env-based URLs
		{"Server.ListOrders", "PG.All", "a call through OrderStore, implemented by PG's method set"},
		{"Server.ListOrders", "db:postgres", "QueryRow (the driver comes from sql.Open)"},
		{"Server.CreateOrder", "ext:cfg:payments_url", "http.NewRequest with os.Getenv"},
		{"main.cleanup", "db:postgres", "db.Exec on a package variable"},
		// Rust: axum, sqlx, modules, reqwest with format! and env::var
		{"main.list_prices", "db:postgres", "sqlx::query"},
		{"main.list_prices", "pricing.refresh", "pricing::refresh through `mod pricing;`"},
		{"Feed.latest", "ext:cfg:feed_url", "format!(\"{}/latest\", self.base) set from env::var"},
		// Dart: a screen calling the API client held in a field
		{"_OrdersState._load", "api.orders", "a field typed by its constructor"},
	} {
		if findEdge(g, w.from, w.to) == nil {
			t.Errorf("%s -> %s missing (%s)", w.from, w.to, w.what)
		}
	}
	if e := findEdge(g, "Server.ListOrders", "db:postgres"); e != nil && e.CallsComplexity != "O(n)" {
		t.Errorf("QueryRow inside a range loop: want O(n) calls per request, got %q", e.CallsComplexity)
	}
	if e := findEdge(g, "Server.ListOrders", "PG.All"); e != nil && e.Confidence == "maybe" {
		t.Errorf("PG is the only implementation of OrderStore: the link should be certain")
	}
	routes := map[string]bool{}
	for _, e := range g.Entrypoints {
		routes[e.Name] = true
	}
	for _, name := range []string{"GET /health (rust-worker)", "GET /prices (rust-worker)", "cleanup (go-api)", "_OrdersState.initState (app)", "_OrdersState._order (app)"} {
		if !routes[name] {
			t.Errorf("missing entrypoint %s, have %v", name, routes)
		}
	}
	for _, name := range []string{"main (app/lib/main.dart)", "_OrdersState.build (app)"} {
		if routes[name] {
			t.Errorf("%s isn't traffic (Flutter's main only starts the app; build's only handler changes local state)", name)
		}
	}
	for suffix, want := range map[string]string{"store.Search": "O(log n)", "pricing.fib": "O(2^n)", "api.total": "O(n)", "pricing.refresh": "O(1)"} {
		if c := nodeBySuffix(t, g, suffix).Cost.Complexity; c != want {
			t.Errorf("%s: complexity %s, want %s", suffix, c, want)
		}
	}
}

// Retry-until-unique loops and self-calls run about once, and an EF Core query
// (its chain and its lambdas) is one database call, not loops.
func TestRetriesAndQueries(t *testing.T) {
	g := scan(t, "../../testdata/retries")
	cost := map[string]string{
		"CouponService.NewCode":       "O(1)", // if (exists) return NewCode(prefix)
		"CouponService.UniqueInBatch": "O(1)", // do { } while (!taken.Add(code))
		"CouponService.SaveWithRetry": "O(1)", // while (attempts < MaxRetries)
		"CouponService.Batch":         "O(n)", // the for loop is real
		"CouponService.Totals":        "O(1)", // one GROUP BY query
		"CouponService.Sold":          "O(1)", // a query finished later
		"CouponService.OneByOne":      "O(n)", // real N+1
		"CouponService.Sum":           "O(n)", // in-memory LINQ
	}
	for id, want := range cost {
		if got := nodeBySuffix(t, g, id).Cost.Complexity; got != want {
			t.Errorf("%s: complexity %s, want %s", id, got, want)
		}
	}
	db := map[string]int{}
	loops := map[string]string{}
	for _, e := range g.Edges {
		if n := nodeByID(g, e.To); n != nil && n.Kind == "datastore" {
			from := e.From[strings.LastIndex(e.From, ".")+1:]
			db[from] += max(1, e.CallsPerRequest)
			loops[from] = e.CallsComplexity
		}
	}
	for fn, want := range map[string]int{"Totals": 1, "Sold": 1, "CodeExists": 1, "OneByOne": 1} {
		if db[fn] != want {
			t.Errorf("%s: %d database calls, want %d", fn, db[fn], want)
		}
	}
	if loops["OneByOne"] != "O(n)" || loops["Totals"] != "" {
		t.Errorf("loops around queries: OneByOne %q (want O(n)), Totals %q (want none)", loops["OneByOne"], loops["Totals"])
	}
	if e := findEdge(g, "CouponService.Batch", "CouponService.UniqueInBatch"); e == nil || e.CallsComplexity != "O(n)" {
		t.Errorf("Batch -> UniqueInBatch should be called O(n) times: %+v", e)
	}
}

func nodeByID(g *graph.Graph, id string) *graph.Node {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	return nil
}

// Controllers and services hold injected dependencies and have methods named
// Get...: they are code, not data models. Entities, DTOs and Java beans stay models.
func TestModelsVsCode(t *testing.T) {
	g := scan(t, "../../testdata/models-vs-code")
	// A file and its class can share a name: any node of that name being a model counts.
	kindOf := func(name string) string {
		kind := ""
		for _, n := range g.Nodes {
			if n.Name == name && n.Kind != "function" && kind != "model" {
				kind = n.Kind
			}
		}
		return kind
	}
	for name, model := range map[string]bool{
		"AccountsController": false,
		"DashboardService":   false,
		"Account":            true,
		"AccountDto":         true,
		"Customer":           true,
		"PagedResult":        true,
	} {
		if got := kindOf(name) == "model"; got != model {
			t.Errorf("%s: model = %v (kind %q), want %v", name, got, kindOf(name), model)
		}
	}
}
