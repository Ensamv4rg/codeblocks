package analyze

import (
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
	g, _ := Build(svcs, cfg, Options{Name: "test", EntryRps: 10, Concurrency: 32, N: 20})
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
			return ""
		}},
		{"LedgerRecorder.Record", "db:postgres", "db", nil},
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
