package extract

import (
	"regexp"
	"strings"

	ts "github.com/tree-sitter/go-tree-sitter"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/lang"
)

// visitLoop works out how many times a loop runs relative to the input size
// and walks its body with that multiplier.
func (w *walker) visitLoop(n *ts.Node, c ctx) {
	factor, unknown := w.loopFactor(n)
	if strings.HasPrefix(unknown, "background loop") {
		// A job loop runs once per tick, not n times per request: model one iteration.
		factor = ir.O1
	}
	inner := c
	inner.mult = c.mult.Mul(factor)
	if c.fn != nil {
		c.fn.Loops = append(c.fn.Loops, inner.mult)
		if unknown != "" {
			c.fn.Unknown = append(c.fn.Unknown, unknown)
		}
	}
	// The collection being iterated is evaluated once, outside the loop.
	var iterable *ts.Node
	if w.sp.forEach[n.Kind()] {
		if iterable = n.ChildByFieldName("right"); iterable == nil {
			iterable = n.ChildByFieldName("value")
		}
	}
	for _, ch := range named(n) {
		switch {
		case iterable != nil && ch.Id() == iterable.Id():
			w.visit(ch, c)
		case ch.Kind() == "for_in_clause":
			w.visit(ch.ChildByFieldName("right"), c)
		case ch.Kind() == "range_clause": // Go: the collection is evaluated once
			w.visit(ch, c)
		default:
			w.visit(ch, inner)
		}
	}
}

var (
	rustRangeRe  = regexp.MustCompile(`^\(?-?\d+\s*\.\.=?\s*-?\d+\)?$`) // 0..10
	constRangeRe = regexp.MustCompile(`^range\(\s*-?\d+\s*(,\s*-?\d+\s*){0,2}\)$`)
	literalSeqRe = regexp.MustCompile(`^[\[\({]\s*([-\d.'"\w]+\s*,\s*)*[-\d.'"\w]*\s*[\]\)}]$`)
	halvingRe    = regexp.MustCompile(`(/|//)\s*2\b|>>\s*1\b|\*=\s*2\b|/=\s*2\b|>>=\s*1\b|<<=\s*1\b|\bmid\b|\bhalf\b`)
	constBoundRe = regexp.MustCompile(`^[^;]*[<>]=?\s*\(?-?\d+\)?\s*$`)
	infiniteRe   = regexp.MustCompile(`^\(?\s*(True|true|1)\s*\)?$`)
	iteratorRe   = regexp.MustCompile(`(?i)queue|stack|heap|frontier|worklist|pending|todo|deque|isEmpty|empty\(\)|Count\s*>\s*0|\.length|\blen\(|hasNext|\.next\(|\bRead\w*\(|readLine|MoveNext|!=\s*(null|None|nullptr|NULL)|is not None|\bnode\b|\bcur(rent)?\b|\bit\b|\biter\b|\bline\b`)
	backgroundRe = regexp.MustCompile(`(?i)WaitForNextTick|IsCancellationRequested|SafeWait|isInterrupted|stopping|running|alive|\bstop\w*|cancel`)
	counterRe    = regexp.MustCompile(`\+\+|--|\+=\s*1\b|-=\s*1\b`)
	compareRe    = regexp.MustCompile(`[<>]=?`)

	// Retry until unique: the set rejected a duplicate (!seen.Add(code)), or an
	// existence check found a clash. A fresh value almost never clashes, so the
	// loop runs about once.
	setRejectRe = regexp.MustCompile(`(?i)^!\s*\(?\s*(await\s+)?[\w.\[\]()]*\b(Add|TryAdd|insert)\s*\(`)
	clashRe     = regexp.MustCompile(`(?i)(exists?|istaken|taken|duplicate|collision|collides|clash|inuse|notunique)\w*\s*\(|\bin\s+(self\.)?\w*(seen|used|existing|taken|codes|ids)\b`)
	freshRe     = regexp.MustCompile(`(?i)random|rand\w*\(|generate|uuid|guid|nanoid|token|code|slug|\bid\b`)
	// Retries: capped by a small fixed limit, not by the size of the data.
	retryRe = regexp.MustCompile(`(?i)\b\w*(retr(y|ies)|attempts?|tries)\w*\b`)
)

// loopFactor returns the loop's iteration count as a cost, plus a reason when it can't be bounded.
func (w *walker) loopFactor(n *ts.Node) (ir.Cost, string) {
	k := n.Kind()
	sp := w.sp
	switch {
	case w.f.Lang == lang.Go && k == "for_statement":
		return w.goLoopFactor(n)
	case w.f.Lang == lang.Dart && k == "for_statement":
		return w.dartLoopFactor(n)
	case k == "loop_expression": // Rust: loop { }
		if backgroundRe.MatchString(w.text(n)) {
			return ir.ON, "background loop: runs until cancelled (periodic job or listener)"
		}
		return ir.ON, "infinite loop: runs until something inside breaks out (event loop or polling?)"
	case sp.compr[k]:
		f := ir.O1
		for _, ch := range named(n) {
			if ch.Kind() == "for_in_clause" {
				f = f.Mul(w.iterableFactor(ch.ChildByFieldName("right")))
			}
		}
		return f, ""
	case sp.forEach[k]:
		it := n.ChildByFieldName("right")
		if it == nil {
			it = n.ChildByFieldName("value")
		}
		return w.iterableFactor(it), ""
	case sp.forC[k]:
		body := n.ChildByFieldName("body")
		header := w.text(n)
		if body != nil {
			header = string(w.src[n.StartByte():body.StartByte()])
		}
		cond := strings.TrimSpace(w.text(n.ChildByFieldName("condition")))
		switch {
		case cond == "" && strings.Contains(strings.ReplaceAll(header, " ", ""), ";;"):
			return ir.ON, "for(;;) loop runs until something inside breaks out of it"
		case halvingRe.MatchString(header):
			return ir.OLogN, ""
		case constantConjunct(cond):
			return ir.O1, ""
		}
		return ir.ON, ""
	default: // while / do-while
		return w.whileFactor(strings.TrimSpace(w.text(n.ChildByFieldName("condition"))), w.text(n.ChildByFieldName("body")))
	}
}

// whileFactor: a loop that runs while cond holds.
func (w *walker) whileFactor(cond, body string) (ir.Cost, string) {
	switch {
	case setRejectRe.MatchString(cond),
		clashRe.MatchString(cond) && freshRe.MatchString(cond+" "+body):
		return ir.O1, "" // retry until unique: runs about once
	case retryRe.MatchString(cond) && compareRe.MatchString(cond):
		return ir.O1, "" // retry loop: capped by the retry limit
	case infiniteRe.MatchString(cond):
		return ir.ON, "infinite loop: runs until something inside breaks out (event loop or polling?)"
	case halvingRe.MatchString(body) || halvingRe.MatchString(cond):
		return ir.OLogN, ""
	case iteratorRe.MatchString(cond):
		return ir.ON, ""
	case compareRe.MatchString(cond) && counterRe.MatchString(body):
		return ir.ON, ""
	}
	if backgroundRe.MatchString(cond) {
		return ir.ON, "background loop: runs until cancelled (periodic job or listener)"
	}
	return ir.ON, "loop bound depends on runtime data: while " + clip(cond, 60)
}

// constantConjunct: i < 10, or i < 50 && more() (the constant part caps the loop).
func constantConjunct(cond string) bool {
	for _, part := range regexp.MustCompile(`&&|\band\b`).Split(cond, -1) {
		part = strings.TrimSpace(strings.Trim(strings.TrimSpace(part), "()"))
		if constBoundRe.MatchString(part) && !strings.Contains(part, ".") {
			return true
		}
	}
	return false
}

// iterableFactor: iterating a literal or a constant range is O(1); anything else is O(n).
func (w *walker) iterableFactor(it *ts.Node) ir.Cost {
	t := strings.TrimSpace(w.text(it))
	if constRangeRe.MatchString(t) || literalSeqRe.MatchString(t) || rustRangeRe.MatchString(t) {
		return ir.O1
	}
	return ir.ON
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
