package analyze

import (
	"math"
	"regexp"
	"strings"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
)

// Costs of common library calls, by name.
var libCost = func() map[string]ir.Cost {
	m := map[string]ir.Cost{}
	for _, n := range []string{"sort", "sorted", "Sort", "OrderBy", "OrderByDescending", "sortBy", "stable_sort",
		"sort_values", "nsmallest", "nlargest", "most_common"} {
		m[n] = ir.ONLogN
	}
	for _, n := range []string{"index", "indexOf", "lastIndexOf", "includes", "contains", "Contains", "IndexOf",
		"join", "Join", "reverse", "Reverse", "reversed", "copy", "slice", "split", "Split", "replace", "Replace",
		"sum", "Sum", "min", "max", "Min", "Max", "list", "ToList", "ToArray", "toArray", "accumulate", "inplace_merge",
		"merge", "count", "Count", "Distinct", "distinct", "set", "dict", "tuple", "filter", "map", "zip",
		"enumerate", "concat", "Concat", "flat", "fill", "unique", "deepcopy", "deepClone", "structuredClone",
		"ToDictionary", "toList", "collect", "find_if", "count_if", "remove_if", "copy_if", "transform"} {
		m[n] = ir.ON
	}
	for _, n := range []string{"bisect", "bisect_left", "bisect_right", "insort", "binarySearch", "BinarySearch",
		"lower_bound", "upper_bound", "heappush", "heappop", "heapreplace", "equal_range"} {
		m[n] = ir.OLogN
	}
	return m
}()

var (
	halvingArgRe = regexp.MustCompile(`(/|//)\s*2\b|>>\s*1\b|\bmid\b|\bhalf\b|\bmiddle\b|\[:\s*\w*mid|\[\s*\w*mid\s*:`)
	structArgRe  = regexp.MustCompile(`\.(left|right|children|child|kids|nodes|subtree|lhs|rhs)\b|\b(child|kid|subtree|left|right)\b`)
	decArgRe     = regexp.MustCompile(`-\s*1\b|\+\s*1\b|\[1:\]|\.slice\(1\)|\.Skip\(1\)|\brest\b|\btail\b|\.next\b|\bn\s*-\s*\d`)
)

// Python builtins whose names are common elsewhere (zustand's set(), a method called map()).
var pyBuiltins = map[string]bool{"set": true, "dict": true, "tuple": true, "list": true, "sorted": true,
	"reversed": true, "enumerate": true, "zip": true, "sum": true, "filter": true, "map": true}

var kwArgRe = regexp.MustCompile(`^\w+\s*=[^=]`)

// scalarMinMax: max(a, b) compares values (O(1)); max(xs) scans a collection (O(n)).
func scalarMinMax(c *ir.Call) bool {
	switch strings.ToLower(c.Name) {
	case "min", "max":
	default:
		return false
	}
	positional := 0
	for _, a := range c.Args {
		if !kwArgRe.MatchString(a) {
			positional++
		}
	}
	return positional != 1
}

type costInfo struct {
	own       ir.Cost // the function's own work, recursion included
	unknown   string  // why it can't be bounded ("" if it can)
	inclusive ir.Cost // including everything it calls
	inclUnk   string
}

// ownCost: loops, library calls, and the solution of the recurrence if the function calls itself.
func ownCost(f *ir.Func, selfCalls []*ir.Call, external map[*ir.Call]bool) (ir.Cost, string) {
	local := ir.O1
	for _, l := range f.Loops {
		local = ir.Max(local, l)
	}
	for _, c := range f.Calls {
		if external[c] || c.InQuery {
			continue // a query part runs in the database, not here
		}
		if pyBuiltins[c.Name] && (f.File.Lang != "python" || c.Recv != "") {
			continue // set(), map(), list()... mean something else outside Python builtins
		}
		if lc, ok := libCost[c.Name]; ok && !c.Callback && !scalarMinMax(c) {
			local = ir.Max(local, c.Mult.Mul(lc))
		}
	}
	unknown := ""
	if len(f.Unknown) > 0 {
		unknown = f.Unknown[0]
	}
	if len(selfCalls) == 0 || retriesItself(f, selfCalls) {
		return local, unknown
	}
	return recurrence(local, selfCalls, unknown)
}

// retriesItself: every self-call is conditional and passes the function's own
// parameters unchanged (if (await Exists(code)) return await Generate(dto)).
// The input doesn't shrink, so it only runs again when an outside check fails:
// a retry, which runs about once, not recursion over the data.
func retriesItself(f *ir.Func, sites []*ir.Call) bool {
	for _, s := range sites {
		if !s.Conditional || !s.Mult.IsConst() || len(s.Args) != len(f.Params) {
			return false
		}
		for i, a := range s.Args {
			if strings.TrimSpace(a) != f.Params[i] {
				return false
			}
		}
	}
	return true
}

// recurrence solves T(n) = a·T(shrink(n)) + f(n) for a function that calls itself.
func recurrence(f ir.Cost, sites []*ir.Call, unknown string) (ir.Cost, string) {
	var halving, dec, structural, other int
	inLoop := false
	for _, s := range sites {
		args := strings.Join(s.Args, ", ")
		switch {
		case structArgRe.MatchString(args):
			structural++
		case halvingArgRe.MatchString(args):
			halving++
		case decArgRe.MatchString(args):
			dec++
		default:
			other++
		}
		if !s.Mult.IsConst() {
			inLoop = true
		}
	}

	// Recursive calls in different return statements are alternatives: one runs per call.
	a := len(sites)
	allReturned := true
	perReturn := map[uintptr]int{}
	for _, s := range sites {
		if s.ReturnID == 0 {
			allReturned = false
			break
		}
		perReturn[s.ReturnID]++
	}
	if allReturned {
		a = 0
		for _, n := range perReturn {
			a = max(a, n)
		}
	}

	switch {
	case structural == len(sites):
		// Visiting each node of a tree or list once: O(n) times the work per node.
		return ir.ON.Mul(f), unknown
	case inLoop:
		return ir.Cost{Exp: true}, "recursive call inside a loop (backtracking?): likely exponential"
	case halving == len(sites):
		// Master theorem with b = 2.
		crit := math.Log2(float64(a))
		switch {
		case f.Exp:
			return f, unknown
		case crit < f.Pow-1e-9:
			return f, unknown
		case math.Abs(crit-f.Pow) < 1e-9:
			return f.Mul(ir.OLogN), unknown
		default:
			return ir.Cost{Pow: crit}, unknown
		}
	case dec == len(sites):
		if a == 1 {
			return ir.ON.Mul(f), unknown
		}
		return ir.Cost{Exp: true}, unknown
	}
	return f, "recursive call whose argument doesn't visibly shrink"
}
