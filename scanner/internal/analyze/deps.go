package analyze

import (
	"sort"
	"strings"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/graph"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
)

// Step dependencies inside a function, from def-use dataflow:
//
//	token = auth.get_token()            step 1
//	quote = pricing.quote(order, token) step 2: after 1 (uses token)
//	if quote.total > 100:
//	    fraud.check(order)              step 3: after 2 (the branch reads quote)
//	pay.charge(token, quote.total)      step 4: after 1, 2
//
// A call depends on another when it reads (in its receiver, arguments or the
// conditions around it) a variable that holds the other's result, directly
// or through other assignments. Calls passed to Promise.all / gather /
// WhenAll, or started first and awaited together, form a parallel group.
// Exact for local variables; it does not see data passed through mutated
// object fields, globals or callbacks.
func (b *builder) functionSteps() {
	live := map[string]bool{}
	for _, e := range b.g.Edges {
		live[e.From+"|"+e.To] = true
	}
	for _, s := range b.p.services {
		for _, f := range s.Files {
			for _, fn := range f.Funcs {
				if steps := b.stepsOf(fn, live); len(steps) > 0 {
					b.nodes[b.fnID[fn]].Steps = steps
				}
			}
		}
	}
}

func (b *builder) stepsOf(fn *ir.Func, live map[string]bool) []graph.Step {
	from := b.fnID[fn]
	calls := fn.Calls
	index := map[*ir.Call]int{}
	for i, c := range calls {
		index[c] = i
	}
	// Parallel groups: Promise.all([a(), b()]) marks its arguments; tasks started
	// earlier (t1 = A(); t2 = B(); await WhenAll(t1, t2)) are matched by variable.
	group := make([]string, len(calls))
	for i, c := range calls {
		if c.Group != "" && c.Parent != nil && gatherCall(c.Parent) {
			group[i] = c.Group
		}
	}
	for _, g := range calls {
		if !gatherCall(g) {
			continue
		}
		args := map[string]bool{}
		for _, u := range g.Uses {
			args[u] = true
		}
		id := "t" + strings.ReplaceAll(g.Name+g.AllText, " ", "")
		if len(id) > 24 {
			id = id[:24]
		}
		for i, c := range calls {
			for _, a := range c.Assigns {
				if args[a] && group[i] == "" {
					group[i] = id
				}
			}
		}
	}

	origin := map[string]map[int]bool{} // variable -> calls its value came from
	union := func(dst map[int]bool, vars []string) {
		for _, v := range vars {
			for k := range origin[v] {
				dst[k] = true
			}
		}
	}
	deps := make([]map[int]bool, len(calls))
	fi := 0
	applyFlows := func(upTo int) {
		for fi < len(fn.Flows) && fn.Flows[fi].At <= upTo {
			fl := fn.Flows[fi]
			src := map[int]bool{}
			union(src, fl.Uses)
			for _, t := range fl.Targets {
				if origin[t] == nil {
					origin[t] = map[int]bool{}
				}
				for k := range src {
					origin[t][k] = true
				}
			}
			fi++
		}
	}
	for i, c := range calls {
		applyFlows(i)
		d := map[int]bool{}
		union(d, c.Uses)
		union(d, c.CondUses)
		deps[i] = d
		for _, t := range c.Assigns {
			if origin[t] == nil {
				origin[t] = map[int]bool{}
			}
			origin[t][i] = true
		}
	}
	// A call used as another's argument feeds it.
	for i, c := range calls {
		if c.Parent != nil {
			if p, ok := index[c.Parent]; ok && !gatherCall(c.Parent) {
				deps[p][i] = true
			}
		}
	}
	// Calls inside a gather run together, never after each other.
	for i := range calls {
		for j := range deps[i] {
			if group[i] != "" && group[i] == group[j] {
				delete(deps[i], j)
			}
		}
	}

	// Map calls to the links they became, keeping source order.
	var steps []graph.Step
	pos := map[string]int{}
	targetsOf := func(i int) []string {
		var out []string
		for _, to := range b.callTargets[calls[i]] {
			if live[from+"|"+to] && to != from {
				out = append(out, to)
			}
		}
		return out
	}
	closure := func(i int) map[int]bool { // transitive deps through calls that didn't become links
		seen := map[int]bool{}
		var walk func(int)
		walk = func(j int) {
			for k := range deps[j] {
				if seen[k] || k == i {
					continue
				}
				seen[k] = true
				if len(targetsOf(k)) == 0 {
					walk(k)
				}
			}
		}
		walk(i)
		return seen
	}
	for i := range calls {
		for _, to := range targetsOf(i) {
			after := map[string]bool{}
			for k := range closure(i) {
				for _, t := range targetsOf(k) {
					if t != to {
						after[t] = true
					}
				}
			}
			if p, ok := pos[to]; ok {
				for t := range after {
					if !contains(steps[p].After, t) && pos[t] < p {
						steps[p].After = append(steps[p].After, t)
					}
				}
				continue
			}
			st := graph.Step{To: to, Group: group[i], Conditional: calls[i].Conditional}
			for t := range after {
				if _, earlier := pos[t]; earlier {
					st.After = append(st.After, t)
				}
			}
			sort.Strings(st.After)
			pos[to] = len(steps)
			steps = append(steps, st)
		}
	}
	if len(steps) < 2 {
		return nil
	}
	return steps
}

func gatherCall(c *ir.Call) bool {
	switch c.Name {
	case "all", "allSettled", "race":
		return c.Recv == "Promise"
	case "gather", "wait":
		return c.Recv == "asyncio"
	case "WhenAll", "WhenAny":
		return c.Recv == "Task"
	case "allOf":
		return c.Recv == "CompletableFuture"
	}
	return false
}
