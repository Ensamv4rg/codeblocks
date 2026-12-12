// Package extract walks a tree-sitter syntax tree and produces the
// language-neutral ir.File: classes, functions, calls, loops, imports and
// variable types. One generic walker serves every language; spec.go says
// which node kinds play which role.
package extract

import (
	"fmt"
	"regexp"
	"strings"

	ts "github.com/tree-sitter/go-tree-sitter"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/lang"
)

// File parses one source file into IR. The parser must already have the file's grammar set.
func File(p *ts.Parser, f *ir.File, src []byte) error {
	tree := p.Parse(src, nil)
	if tree == nil {
		return fmt.Errorf("parse failed")
	}
	defer tree.Close()
	w := &walker{f: f, src: src, sp: specs[f.Lang]}
	if f.Vars == nil {
		f.Vars = map[string]string{}
	}
	f.Consts = map[string]string{}
	f.MemberAssigns = map[string][]string{}
	f.ClientBase = map[string]string{}
	w.children(tree.RootNode(), ctx{mult: ir.O1})
	return nil
}

type walker struct {
	f       *ir.File
	src     []byte
	sp      *spec
	pending []string // decorators seen before the next definition
}

type ctx struct {
	class    *ir.Class
	fn       *ir.Func
	mult     ir.Cost
	fallback bool
	ret      uintptr // enclosing return statement
	cond     bool    // inside a branch that may not run
	// dataflow
	assignTo []string // the result of calls here is assigned to these variables
	condUses []string // variables in the enclosing branch conditions
	outer    *ir.Call // the call whose arguments we're in
	group    string   // inside Promise.all / gather / WhenAll
	sql      bool     // inside a query the database runs (EF Core LINQ): not loops, not calls
}

func (w *walker) text(n *ts.Node) string {
	if n == nil {
		return ""
	}
	return n.Utf8Text(w.src)
}

func line(n *ts.Node) int { return int(n.StartPosition().Row) + 1 }

func named(n *ts.Node) []*ts.Node {
	if n == nil {
		return nil
	}
	out := make([]*ts.Node, 0, n.NamedChildCount())
	for i := uint(0); i < n.NamedChildCount(); i++ {
		if c := n.NamedChild(i); c != nil {
			out = append(out, c)
		}
	}
	return out
}

func (w *walker) children(n *ts.Node, c ctx) {
	if w.f.Lang == lang.Dart && n != nil {
		switch n.Kind() {
		case "program", "class_body", "extension_body", "enum_body", "mixin_body":
			w.dartMembers(n, c)
			return
		}
		if w.dartChain(n, c) {
			return
		}
	}
	for _, ch := range named(n) {
		if w.sp.decorator[ch.Kind()] && (w.f.Lang == lang.TypeScript || w.f.Lang == lang.JavaScript) {
			w.pending = append(w.pending, w.text(ch))
			continue
		}
		w.visit(ch, c)
	}
}

func (w *walker) visit(n *ts.Node, c ctx) {
	k := n.Kind()
	sp := w.sp
	// x = <value>: calls in the value assign their result to x (dataflow between calls).
	if c.fn != nil {
		if targets, value := w.assignTargets(n); len(targets) > 0 {
			c.assignTo = targets
			fn := c.fn
			uses := identsOf(w.text(value))
			defer func() { fn.Flows = append(fn.Flows, ir.Flow{At: len(fn.Calls), Targets: targets, Uses: uses}) }()
		}
	}
	if w.langHook(n, c) {
		return
	}
	switch {
	case sp.skip[k]:
		return
	case k == "decorated_definition": // Python
		for _, ch := range named(n) {
			if ch.Kind() == "decorator" {
				w.pending = append(w.pending, w.text(ch))
			}
		}
		if def := n.ChildByFieldName("definition"); def != nil {
			w.visit(def, c)
		}
		return
	case sp.class[k] || sp.iface[k]:
		w.visitClass(n, c, sp.iface[k])
		return
	case sp.fn[k]:
		w.visitFunc(n, c)
		return
	case sp.lambda[k]:
		// Anonymous functions run as part of their enclosing function.
		w.takeDecorators()
		w.children(n, c)
		return
	case sp.imports[k]:
		w.visitImport(n)
		return
	case sp.call[k]:
		w.visitCall(n, c)
		return
	case sp.newExpr[k]:
		if c.fn != nil {
			t := n.ChildByFieldName("type")
			if t == nil {
				t = n.ChildByFieldName("constructor")
			}
			if typ := normType(w.text(t)); typ != "" {
				c.fn.Creates = append(c.fn.Creates, typ)
				nw := ir.New{Type: typ, Init: map[string]string{}}
				for _, a := range w.argNodes(n.ChildByFieldName("arguments")) {
					nw.Args = append(nw.Args, w.text(a))
				}
				for _, ch := range named(n) {
					if ch.Kind() == "initializer_expression" || ch.Kind() == "object" {
						for _, as := range named(ch) {
							if l, r := as.ChildByFieldName("left"), as.ChildByFieldName("right"); l != nil && r != nil {
								nw.Init[w.text(l)] = w.text(r)
							}
						}
					}
				}
				if len(c.fn.News) < 50 {
					c.fn.News = append(c.fn.News, nw)
				}
			}
		}
		w.children(n, c)
		return
	case sp.forEach[k] || sp.forC[k] || sp.while[k] || sp.compr[k]:
		w.visitLoop(n, c)
		return
	case sp.try[k]:
		w.visitTry(n, c)
		return
	case branchKinds[k] && c.fn != nil:
		// The condition always runs; the branches may not, and depend on what it reads.
		condNode := n.ChildByFieldName("condition")
		var condUses []string
		if condNode != nil {
			condUses = identsOf(w.text(condNode))
		}
		for _, ch := range named(n) {
			inner := c
			if condNode == nil || ch.Id() != condNode.Id() {
				inner.cond = true
				inner.condUses = append(append([]string{}, c.condUses...), condUses...)
			}
			w.visit(ch, inner)
		}
		return
	case sp.decorator[k], k == "modifiers":
		return // collected by the definition they belong to
	case k == "return_statement" && c.fn != nil:
		if len(c.fn.Returns) < 4 {
			if r := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(w.text(n)), "return"), ";")); r != "" {
				c.fn.Returns = append(c.fn.Returns, r)
			}
		}
		inner := c
		inner.ret = n.Id()
		w.children(n, inner)
		return
	case sp.fieldDecl[k] && c.class != nil && c.fn == nil:
		w.recordField(n, c)
		w.visitField(n, c)
		w.recordFieldOrder(n, c)
	case memberKinds[k] && c.fn != nil:
		w.recordAccess(n, c)
	case k == "assignment" && w.f.Lang == lang.Python && c.class != nil && c.fn == nil && n.ChildByFieldName("type") != nil:
		// Python class-level annotated field: total: float = 0
		name := w.text(n.ChildByFieldName("left"))
		typ := w.text(n.ChildByFieldName("type"))
		c.class.Fields[name] = normType(typ)
		w.addField(c.class, name, typ)
		if r := n.ChildByFieldName("right"); r != nil {
			setOnce(c.class.Consts, name, w.text(r)) // api_base: str = "https://..."
		}
	case sp.localDecl[k]:
		w.recordLocal(n, c)
		if w.visitLocal(n, c) {
			return
		}
	case sp.assign[k]:
		w.recordAssign(n, c)
		if w.visitAssign(n, c) {
			return
		}
	case k == "assignment_expression" || k == "assignment":
		w.recordAssign(n, c)
	}
	w.children(n, c)
}

func (w *walker) takeDecorators() []string {
	d := w.pending
	w.pending = nil
	return d
}

// ownDecorators collects annotations (Java) and attributes (C#) attached to a definition.
func (w *walker) ownDecorators(n *ts.Node) []string {
	var out []string
	for _, ch := range named(n) {
		switch {
		case ch.Kind() == "modifiers":
			for _, m := range named(ch) {
				if w.sp.decorator[m.Kind()] {
					out = append(out, w.text(m))
				}
			}
		case w.sp.decorator[ch.Kind()]:
			out = append(out, w.text(ch))
		}
	}
	return out
}

func (w *walker) visitClass(n *ts.Node, c ctx, iface bool) {
	name := w.text(n.ChildByFieldName("name"))
	body := n.ChildByFieldName("body")
	if name == "" || body == nil {
		// Anonymous class or a forward declaration: just walk it.
		w.takeDecorators()
		w.children(n, c)
		return
	}
	cl := &ir.Class{Name: lastSegment(name), Line: line(n), Fields: map[string]string{}, Interface: iface, Consts: map[string]string{}, FieldRaw: map[string]string{}, ConstFn: map[string]*ir.Func{}, ClientBase: map[string]string{}}
	cl.Decorators = append(w.takeDecorators(), w.ownDecorators(n)...)
	for _, ch := range named(n) {
		if w.sp.heritage[ch.Kind()] {
			cl.Bases = append(cl.Bases, w.typeNames(ch)...)
		}
		// C# primary constructor: class Jobs(IOrderService orders) - its parameters are fields.
		if ch.Kind() == "parameter_list" && w.f.Lang == lang.CSharp {
			for _, p := range named(ch) {
				if name, typ := w.declName(p), normType(w.text(p.ChildByFieldName("type"))); name != "" && typ != "" {
					cl.Fields[name] = typ
				}
			}
		}
	}
	w.f.Classes = append(w.f.Classes, cl)
	w.children(body, ctx{class: cl, mult: ir.O1})
}

// typeNames lists the type identifiers in a base-class clause, skipping generic arguments.
func (w *walker) typeNames(n *ts.Node) []string {
	var out []string
	var rec func(*ts.Node)
	rec = func(x *ts.Node) {
		switch x.Kind() {
		case "type_arguments", "type_argument_list", "template_argument_list", "keyword_argument":
			return
		case "identifier", "type_identifier", "scoped_type_identifier", "qualified_name", "scoped_identifier", "attribute", "member_expression", "qualified_identifier", "generic_type", "generic_name", "template_type":
			t := normType(w.text(x))
			if t != "" {
				out = append(out, t)
			}
			return
		}
		for _, ch := range named(x) {
			rec(ch)
		}
	}
	for _, ch := range named(n) {
		rec(ch)
	}
	return out
}

// retType is a function's declared return type (C#/Java "returns"/"type",
// TypeScript/Python "return_type"), without void.
func (w *walker) retType(n *ts.Node) string {
	for _, field := range []string{"returns", "return_type", "result", "type"} {
		if t := n.ChildByFieldName(field); t != nil {
			typ := normType(w.text(t))
			if typ == "" || typ == "void" || typ == "None" || typ == "Task" || typ == "Promise" {
				return ""
			}
			return typ
		}
	}
	return ""
}

func (w *walker) funcBody(n *ts.Node) *ts.Node {
	if b := n.ChildByFieldName("body"); b != nil {
		return b
	}
	for _, ch := range named(n) {
		if ch.Kind() == "arrow_expression_clause" {
			return ch
		}
	}
	return nil
}

func (w *walker) visitFunc(n *ts.Node, c ctx) {
	body := w.funcBody(n)
	decorators := append(w.takeDecorators(), w.ownDecorators(n)...)
	if body == nil {
		return // a declaration without a body (interface method, C++ prototype)
	}
	name, owner := w.funcName(n)
	if name == "" {
		w.children(body, c)
		return
	}
	className := ""
	if c.class != nil {
		className = c.class.Name
	}
	if owner != "" { // C++ out-of-line definition: void Foo::bar() {}
		className = owner
		if !w.hasClass(owner) {
			w.f.Classes = append(w.f.Classes, &ir.Class{Name: owner, Line: line(n), Fields: map[string]string{}, Consts: map[string]string{}, FieldRaw: map[string]string{}, ConstFn: map[string]*ir.Func{}, ClientBase: map[string]string{}})
		}
	}
	if c.fn != nil && c.class == nil && owner == "" {
		// A nested named function: treat it as part of its parent.
		w.children(body, c)
		return
	}
	fn := &ir.Func{Name: name, Class: className, Line: line(n), Decorators: decorators, Vars: map[string]string{}, Consts: map[string]string{}, File: w.f}
	w.params(n, fn, c.class)
	fn.RetType = w.retType(n)
	if w.f.Lang == lang.Go {
		if typ, self := w.goReceiver(n); self != "" && self != "_" {
			fn.Self, fn.Vars[self] = self, typ
		}
	}
	if body.Kind() == "arrow_expression_clause" || (body.Kind() != "statement_block" && body.Kind() != "block" && n.Kind() == "arrow_function") {
		// int Total() => a + b; / const f = () => expr: the expression is what it returns
		fn.Returns = append(fn.Returns, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(w.text(body)), "=>")))
	}
	w.f.Funcs = append(w.f.Funcs, fn)
	w.visit(body, ctx{class: c.class, fn: fn, mult: ir.O1})
}

func (w *walker) hasClass(name string) bool {
	for _, cl := range w.f.Classes {
		if cl.Name == name {
			return true
		}
	}
	return false
}

func (w *walker) funcName(n *ts.Node) (name, owner string) {
	if w.f.Lang == lang.Go && n.Kind() == "method_declaration" {
		owner, _ = w.goReceiver(n) // func (s *Server) GetOrder(...)
		return w.text(n.ChildByFieldName("name")), owner
	}
	if w.f.Lang != lang.Cpp {
		return w.text(n.ChildByFieldName("name")), ""
	}
	d := n.ChildByFieldName("declarator")
	for d != nil {
		switch d.Kind() {
		case "identifier", "field_identifier", "destructor_name", "operator_name":
			return w.text(d), ""
		case "qualified_identifier":
			full := w.text(d)
			i := strings.LastIndex(full, "::")
			if i < 0 {
				return full, ""
			}
			return full[i+2:], lastSegment(full[:i])
		}
		d = d.ChildByFieldName("declarator")
	}
	return "", ""
}

// params records the declared types of parameters.
func (w *walker) params(n *ts.Node, fn *ir.Func, cl *ir.Class) {
	ps := n.ChildByFieldName("parameters")
	if ps == nil && w.f.Lang == lang.Cpp {
		d := n.ChildByFieldName("declarator")
		for d != nil && ps == nil {
			ps = d.ChildByFieldName("parameters")
			d = d.ChildByFieldName("declarator")
		}
	}
	if ps == nil && w.sp.lambda[n.Kind()] { // x => ... (single bare parameter)
		if p := n.ChildByFieldName("parameter"); p != nil {
			fn.Params = append(fn.Params, w.text(p))
		}
	}
	for _, p := range named(ps) {
		if w.sp.skip[p.Kind()] {
			continue
		}
		if pn := w.declName(p); pn != "" && !(len(fn.Params) == 0 && (pn == "self" || pn == "cls")) {
			fn.Params = append(fn.Params, pn)
		}
		if !w.sp.paramDecl[p.Kind()] {
			continue
		}
		name := w.declName(p)
		typ := normType(w.text(p.ChildByFieldName("type")))
		if name == "" || typ == "" {
			continue
		}
		fn.Vars[name] = typ
		// TypeScript parameter properties: constructor(private repo: Repo)
		if cl != nil && strings.Contains(w.text(p), "private ") || cl != nil && strings.Contains(w.text(p), "readonly ") || cl != nil && strings.Contains(w.text(p), "public ") {
			cl.Fields[name] = typ
		}
	}
}

// declName finds the identifier a declaration introduces.
func (w *walker) declName(n *ts.Node) string {
	if n == nil {
		return ""
	}
	switch n.Kind() {
	case "identifier", "field_identifier", "property_identifier", "shorthand_property_identifier_pattern", "private_property_identifier":
		return w.text(n)
	}
	for _, f := range []string{"name", "pattern", "declarator"} {
		if ch := n.ChildByFieldName(f); ch != nil {
			if s := w.declName(ch); s != "" {
				return s
			}
		}
	}
	for _, ch := range named(n) {
		if ch.Kind() == "identifier" {
			return w.text(ch)
		}
	}
	return ""
}

func (w *walker) visitField(n *ts.Node, c ctx) {
	switch w.f.Lang {
	case lang.Java:
		typ := normType(w.text(n.ChildByFieldName("type")))
		for _, d := range named(n) {
			if d.Kind() == "variable_declarator" {
				c.class.Fields[w.declName(d)] = w.valueType(d.ChildByFieldName("value"), typ)
			}
		}
	case lang.CSharp:
		if n.Kind() == "property_declaration" {
			c.class.Fields[w.text(n.ChildByFieldName("name"))] = normType(w.text(n.ChildByFieldName("type")))
			return
		}
		for _, vd := range named(n) {
			if vd.Kind() != "variable_declaration" {
				continue
			}
			typ := normType(w.text(vd.ChildByFieldName("type")))
			for _, d := range named(vd) {
				if d.Kind() == "variable_declarator" {
					c.class.Fields[w.declName(d)] = w.valueType(d, typ)
				}
			}
		}
	case lang.Cpp:
		d := n.ChildByFieldName("declarator")
		if d == nil || strings.Contains(d.Kind(), "function") {
			return
		}
		c.class.Fields[w.declName(d)] = normType(w.text(n.ChildByFieldName("type")))
	default: // TypeScript / JavaScript class fields
		name := w.declName(n)
		typ := normType(strings.TrimPrefix(w.text(n.ChildByFieldName("type")), ":"))
		c.class.Fields[name] = w.valueType(n.ChildByFieldName("value"), typ)
	}
}

// valueType returns the type created by `new T(...)` inside v, or fallback.
func (w *walker) valueType(v *ts.Node, fallback string) string {
	if fallback != "" && fallback != "var" && fallback != "auto" {
		return fallback
	}
	var found string
	var rec func(*ts.Node)
	rec = func(x *ts.Node) {
		if x == nil || found != "" {
			return
		}
		if w.sp.newExpr[x.Kind()] {
			t := x.ChildByFieldName("type")
			if t == nil {
				t = x.ChildByFieldName("constructor")
			}
			found = normType(w.text(t))
			return
		}
		if w.f.Lang == lang.Python && x.Kind() == "call" {
			callee := lastSegment(w.text(x.ChildByFieldName("function")))
			if callee != "" && callee[0] >= 'A' && callee[0] <= 'Z' {
				found = callee
			}
			return
		}
		for _, ch := range named(x) {
			rec(ch)
		}
	}
	rec(v)
	if found == "" && fallback != "var" && fallback != "auto" {
		return fallback
	}
	return found
}

// visitLocal records local variable types. It returns true when it walked the node itself.
func (w *walker) visitLocal(n *ts.Node, c ctx) bool {
	vars := w.f.Vars
	if c.fn != nil {
		vars = c.fn.Vars
	}
	switch w.f.Lang {
	case lang.Java:
		typ := normType(w.text(n.ChildByFieldName("type")))
		for _, d := range named(n) {
			if d.Kind() == "variable_declarator" {
				if t := w.valueType(d.ChildByFieldName("value"), typ); t != "" {
					vars[w.declName(d)] = t
				}
			}
		}
	case lang.CSharp:
		for _, vd := range named(n) {
			if vd.Kind() != "variable_declaration" {
				continue
			}
			typ := normType(w.text(vd.ChildByFieldName("type")))
			for _, d := range named(vd) {
				if d.Kind() == "variable_declarator" {
					if t := w.valueType(d, typ); t != "" {
						vars[w.declName(d)] = t
					}
				}
			}
		}
	case lang.Cpp:
		typ := normType(w.text(n.ChildByFieldName("type")))
		for _, d := range named(n) {
			if d.Kind() == "identifier" || d.Kind() == "init_declarator" {
				if name := w.declName(d); name != "" && typ != "" && typ != "auto" {
					vars[name] = typ
				}
			}
		}
	case lang.JavaScript, lang.TypeScript:
		name := w.text(n.ChildByFieldName("name"))
		value := n.ChildByFieldName("value")
		nameNode := n.ChildByFieldName("name")
		if value != nil && w.sp.lambda[value.Kind()] && c.fn == nil && nameNode != nil && nameNode.Kind() == "identifier" {
			// const handler = async (req, res) => { ... } at module level is a function.
			w.namedLambda(name, value, c)
			return true
		}
		if value != nil && value.Kind() == "call_expression" && w.text(value.ChildByFieldName("function")) == "require" {
			w.requireImport(nameNode, value)
		}
		typ := normType(strings.TrimPrefix(w.text(n.ChildByFieldName("type")), ":"))
		if t := w.valueType(value, typ); t != "" && nameNode != nil && nameNode.Kind() == "identifier" {
			vars[name] = t
		}
	}
	return false
}

func (w *walker) namedLambda(name string, fnNode *ts.Node, c ctx) {
	fn := &ir.Func{Name: name, Line: line(fnNode), Decorators: w.takeDecorators(), Vars: map[string]string{}, Consts: map[string]string{}, File: w.f}
	w.params(fnNode, fn, nil)
	w.f.Funcs = append(w.f.Funcs, fn)
	if body := fnNode.ChildByFieldName("body"); body != nil {
		w.visit(body, ctx{class: c.class, fn: fn, mult: ir.O1})
	}
}

func (w *walker) requireImport(nameNode, call *ts.Node) {
	strs := w.strings(call.ChildByFieldName("arguments"))
	if len(strs) == 0 || nameNode == nil {
		return
	}
	imp := &ir.Import{Source: strs[0], Names: map[string]string{}}
	if nameNode.Kind() == "identifier" {
		imp.Alias = w.text(nameNode)
	} else {
		for _, p := range named(nameNode) {
			switch p.Kind() {
			case "shorthand_property_identifier_pattern":
				imp.Names[w.text(p)] = w.text(p)
			case "pair_pattern":
				imp.Names[w.declName(p.ChildByFieldName("value"))] = w.text(p.ChildByFieldName("key"))
			}
		}
	}
	w.f.Imports = append(w.f.Imports, imp)
}

// visitAssign handles `self.x = Foo()` / `this.x = new Foo()` and module-level function assignments.
func (w *walker) visitAssign(n *ts.Node, c ctx) bool {
	left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
	if left == nil || right == nil {
		return false
	}
	lt := w.text(left)
	if (w.f.Lang == lang.JavaScript || w.f.Lang == lang.TypeScript) && w.sp.lambda[right.Kind()] && c.fn == nil {
		w.namedLambda(lastSegment(lt), right, c)
		return true
	}
	typ := w.valueType(right, "")
	if typ == "" && right.Kind() == "identifier" && c.fn != nil {
		typ = c.fn.Vars[w.text(right)] // self.repo = repo, where repo has a type hint
	}
	if typ == "" {
		return false
	}
	switch {
	case (strings.HasPrefix(lt, "self.") || strings.HasPrefix(lt, "this.")) && c.class != nil:
		c.class.Fields[strings.SplitN(lt, ".", 2)[1]] = typ
	case left.Kind() == "identifier":
		if c.fn != nil {
			c.fn.Vars[lt] = typ
		} else {
			w.f.Vars[lt] = typ
		}
	}
	return false
}

func (w *walker) visitImport(n *ts.Node) {
	if w.importNewLang(n) {
		return
	}
	f := w.f
	switch f.Lang {
	case lang.Python:
		if n.Kind() == "import_statement" {
			for _, ch := range named(n) {
				switch ch.Kind() {
				case "dotted_name":
					f.Imports = append(f.Imports, &ir.Import{Source: w.text(ch), Alias: strings.Split(w.text(ch), ".")[0], Names: map[string]string{}})
				case "aliased_import":
					f.Imports = append(f.Imports, &ir.Import{Source: w.text(ch.ChildByFieldName("name")), Alias: w.text(ch.ChildByFieldName("alias")), Names: map[string]string{}})
				}
			}
			return
		}
		mod := n.ChildByFieldName("module_name")
		imp := &ir.Import{Source: w.text(mod), Names: map[string]string{}}
		for _, ch := range named(n) {
			if ch.Id() == mod.Id() {
				continue
			}
			switch ch.Kind() {
			case "dotted_name":
				imp.Names[w.text(ch)] = w.text(ch)
			case "aliased_import":
				imp.Names[w.text(ch.ChildByFieldName("alias"))] = w.text(ch.ChildByFieldName("name"))
			}
		}
		f.Imports = append(f.Imports, imp)
	case lang.Java:
		src := strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(w.text(n), "import"), " static")), ";")
		src = strings.TrimSpace(src)
		f.Imports = append(f.Imports, &ir.Import{Source: src, Names: map[string]string{lastSegment(src): lastSegment(src)}})
	case lang.CSharp:
		src := strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(w.text(n), "global "), "using")), ";")
		f.Imports = append(f.Imports, &ir.Import{Source: strings.TrimSpace(src), Names: map[string]string{}})
	case lang.Cpp:
		f.Imports = append(f.Imports, &ir.Import{Source: unquote(w.text(n.ChildByFieldName("path"))), Names: map[string]string{}})
	default:
		src := unquote(w.text(n.ChildByFieldName("source")))
		imp := &ir.Import{Source: src, Names: map[string]string{}}
		var rec func(*ts.Node)
		rec = func(x *ts.Node) {
			switch x.Kind() {
			case "import_clause":
				for _, ch := range named(x) {
					if ch.Kind() == "identifier" {
						imp.Names[w.text(ch)] = "default"
					} else {
						rec(ch)
					}
				}
			case "named_imports":
				for _, s := range named(x) {
					name := w.text(s.ChildByFieldName("name"))
					alias := w.text(s.ChildByFieldName("alias"))
					if alias == "" {
						alias = name
					}
					imp.Names[alias] = name
				}
			case "namespace_import":
				for _, ch := range named(x) {
					imp.Alias = w.text(ch)
				}
			}
		}
		for _, ch := range named(n) {
			rec(ch)
		}
		f.Imports = append(f.Imports, imp)
	}
}

// Statements whose parts run only sometimes.
var branchKinds = map[string]bool{
	"if_statement": true, "conditional_expression": true, "ternary_expression": true,
	"switch_statement": true, "switch_expression": true, "match_statement": true,
	"switch_block_statement_group": true, "switch_section": true, "case_statement": true,
	"switch_case": true, "switch_default": true, "case_clause": true, "elif_clause": true,
	"else_clause": true,
}

var iterMethods = map[string]ir.Cost{
	"map": ir.ON, "forEach": ir.ON, "filter": ir.ON, "reduce": ir.ON, "some": ir.ON, "every": ir.ON,
	"find": ir.ON, "findIndex": ir.ON, "flatMap": ir.ON, "sort": ir.ONLogN, "sorted": ir.ONLogN,
	"Select": ir.ON, "Where": ir.ON, "Any": ir.ON, "All": ir.ON, "First": ir.ON, "FirstOrDefault": ir.ON,
	"Sum": ir.ON, "Count": ir.ON, "OrderBy": ir.ONLogN, "OrderByDescending": ir.ONLogN, "ForEach": ir.ON,
	"SelectMany": ir.ON, "anyMatch": ir.ON, "allMatch": ir.ON, "noneMatch": ir.ON, "removeIf": ir.ON,
	"max": ir.ON, "min": ir.ON, "for_each": ir.ON, "transform": ir.ON, "find_if": ir.ON, "count_if": ir.ON,
}

var routeVerbs = map[string]string{
	"get": "GET", "post": "POST", "put": "PUT", "delete": "DELETE", "patch": "PATCH", "all": "ANY",
	"mapget": "GET", "mappost": "POST", "mapput": "PUT", "mapdelete": "DELETE", "mappatch": "PATCH",
	"handlefunc": "ANY", "handle": "ANY", // Go net/http, gorilla/mux
}

// Go 1.22: mux.HandleFunc("GET /items/{id}", h)
var (
	goPatternRe = regexp.MustCompile(`^(GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS)\s+(/.*)$`)
	goMethodsRe = regexp.MustCompile(`\.Methods\(\s*"(\w+)"`)
)

func (w *walker) callParts(n *ts.Node) (name, recv string, args *ts.Node) {
	args = n.ChildByFieldName("arguments")
	if w.f.Lang == lang.Java {
		return w.text(n.ChildByFieldName("name")), w.text(n.ChildByFieldName("object")), args
	}
	fn := n.ChildByFieldName("function")
	if fn == nil {
		return "", "", args
	}
	obj, prop := "", ""
	switch fn.Kind() {
	case "identifier":
		return w.text(fn), "", args
	case "attribute":
		obj, prop = "object", "attribute"
	case "member_expression":
		obj, prop = "object", "property"
	case "member_access_expression":
		obj, prop = "expression", "name"
	case "field_expression":
		obj, prop = "argument", "field"
		if w.f.Lang == lang.Rust {
			obj = "value"
		}
	case "selector_expression": // Go
		obj, prop = "operand", "field"
	case "scoped_identifier": // Rust: Client::new, reqwest::get
		obj, prop = "path", "name"
	case "generic_function": // Rust: parse::<u32>
		if inner := fn.ChildByFieldName("function"); inner != nil {
			return lastSegment(strings.ReplaceAll(w.text(inner), "::", ".")), "", args
		}
		return "", "", args
	case "qualified_identifier":
		obj, prop = "scope", "name"
	case "generic_name", "template_function":
		return w.text(named(fn)[0]), "", args
	default:
		return "", "", args
	}
	name = w.text(fn.ChildByFieldName(prop))
	if i := strings.IndexAny(name, "<("); i > 0 {
		name = name[:i]
	}
	name = lastSegment(name)
	return name, w.text(fn.ChildByFieldName(obj)), args
}

// argNodes unwraps C#'s `argument` nodes.
func (w *walker) argNodes(args *ts.Node) []*ts.Node {
	var out []*ts.Node
	for _, a := range named(args) {
		if a.Kind() == "argument" || a.Kind() == "attribute_argument" {
			if inner := named(a); len(inner) > 0 {
				a = inner[len(inner)-1]
			}
		}
		if w.sp.skip[a.Kind()] {
			continue
		}
		out = append(out, a)
	}
	return out
}

func (w *walker) visitCall(n *ts.Node, c ctx) {
	name, recv, args := w.callParts(n)
	argNodes := w.argNodes(args)

	// Route registration: app.get('/path', handler), svr.Get("/x", [](...){...}), app.MapPost("/x", ...)
	if verb, ok := routeVerbs[strings.ToLower(name)]; ok && recv != "" && len(argNodes) >= 2 && w.sp.str[argNodes[0].Kind()] {
		path := unquote(w.text(argNodes[0]))
		if m := goPatternRe.FindStringSubmatch(path); m != nil {
			verb, path = m[1], m[2]
		}
		last := argNodes[len(argNodes)-1]
		if verb == "ANY" && w.f.Lang == lang.Go {
			// gorilla/mux: r.HandleFunc("/x", h).Methods("POST")
			if p := n.Parent(); p != nil {
				if m := goMethodsRe.FindStringSubmatch(w.text(p)); m != nil {
					verb = strings.ToUpper(m[1])
				}
			}
		}
		if strings.HasPrefix(path, "/") && (w.sp.lambda[last.Kind()] || last.Kind() == "identifier" || strings.HasSuffix(last.Kind(), "member_expression") || last.Kind() == "attribute" || last.Kind() == "selector_expression") {
			if w.sp.lambda[last.Kind()] {
				fn := &ir.Func{Name: verb + " " + path, Line: line(n), Vars: map[string]string{}, Consts: map[string]string{}, File: w.f, RouteMethod: verb, RoutePath: path}
				w.params(last, fn, nil)
				w.f.Funcs = append(w.f.Funcs, fn)
				body := last.ChildByFieldName("body")
				if body == nil {
					body = last
				}
				w.visit(body, ctx{fn: fn, mult: ir.O1})
			} else {
				w.f.RouteRefs = append(w.f.RouteRefs, ir.RouteRef{Method: verb, Path: path, Handler: lastSegment(w.text(last))})
			}
			// Middleware in between (app.get('/x', auth, handler)) still runs per request.
			for _, mid := range argNodes[1 : len(argNodes)-1] {
				if mid.Kind() == "identifier" {
					w.f.RouteRefs = append(w.f.RouteRefs, ir.RouteRef{Method: verb, Path: path, Handler: w.text(mid)})
				}
			}
			return
		}
	}

	inner := w.emitCall(n, name, recv, args, argNodes, c)
	// Walk the callee (for chained calls) and the arguments. The rest of a
	// query's chain belongs to the same query.
	chain := c
	chain.sql = inner.sql
	if fn := n.ChildByFieldName("function"); fn != nil {
		w.visit(fn, chain)
	}
	if obj := n.ChildByFieldName("object"); obj != nil {
		w.visit(obj, chain)
	}
	if args != nil && w.sp.compr[args.Kind()] { // Python: sum(x for x in xs)
		w.visit(args, inner)
		return
	}
	for _, a := range named(args) {
		w.visit(a, inner)
	}
}

// emitCall records a call made in the current function and returns the context
// for walking its arguments. n is the node the call's position comes from.
func (w *walker) emitCall(n *ts.Node, name, recv string, args *ts.Node, argNodes []*ts.Node, c ctx) ctx {
	if c.fn != nil && c.fn.Self != "" && (recv == c.fn.Self || strings.HasPrefix(recv, c.fn.Self+".")) {
		recv = "self" + recv[len(c.fn.Self):] // Go: the receiver variable is self
	}
	if c.fn != nil && (w.f.Lang == lang.Python || w.f.Lang == lang.Dart) && recv == "" && name != "" && name[0] >= 'A' && name[0] <= 'Z' {
		c.fn.Creates = append(c.fn.Creates, name) // Order(...) constructs an Order
	}
	if c.fn != nil && name != "" {
		call := &ir.Call{
			Name: name, Recv: normRecv(recv), Mult: c.mult, Fallback: c.fallback, Line: line(n), ReturnID: c.ret,
			Conditional: c.cond,
			AllText:     w.text(args),
			Uses:        identsOf(recv + " " + w.text(args)),
			CondUses:    c.condUses,
			Assigns:     c.assignTo,
			Parent:      c.outer,
			Group:       c.group,
			InQuery:     c.sql,
		}
		for _, a := range argNodes {
			call.Args = append(call.Args, w.text(a))
			call.ArgStrs = append(call.ArgStrs, w.strings(a))
			if w.sp.lambda[a.Kind()] {
				call.Callback = true
			}
		}
		if len(argNodes) > 0 {
			call.Strings = w.strings(argNodes[0])
		}
		if isConsumerCall(name, recv) {
			c.fn.Consumes = append(c.fn.Consumes, topics(call)...)
		}
		c.fn.Calls = append(c.fn.Calls, call)
	}

	inner := c
	if c.fn != nil && name != "" {
		inner.outer = c.fn.Calls[len(c.fn.Calls)-1]
		if gatherNames[name] {
			inner.group = fmt.Sprintf("g%d", line(n)*1000+int(n.StartPosition().Column))
		}
	}
	if !c.sql && w.startsQuery(name, recv, c) {
		inner.sql = true
	}
	if f, ok := iterMethods[name]; ok && c.fn != nil && !inner.sql {
		for _, a := range argNodes {
			if w.sp.lambda[a.Kind()] || containsKind(a, w.sp.lambda) {
				inner.mult = c.mult.Mul(f)
				c.fn.Loops = append(c.fn.Loops, inner.mult)
				break
			}
		}
	}
	return inner
}

// EF Core: these exist only on IQueryable, so the chain they end is a database query.
var efTerminals = set{}

func init() {
	for _, n := range []string{"ToListAsync", "ToArrayAsync", "ToDictionaryAsync", "ToHashSetAsync", "FirstOrDefaultAsync", "FirstAsync", "SingleOrDefaultAsync", "SingleAsync", "LastOrDefaultAsync", "LastAsync", "AnyAsync", "AllAsync", "CountAsync", "LongCountAsync", "SumAsync", "AverageAsync", "MinAsync", "MaxAsync", "ContainsAsync", "ExecuteUpdateAsync", "ExecuteDeleteAsync", "ExecuteUpdate", "ExecuteDelete", "LoadAsync", "ForEachAsync", "AsAsyncEnumerable"} {
		efTerminals[n] = true
	}
}

// A receiver that is a query: the DbContext (_db.Orders), a DbSet, or a chain that
// went through a queryable method (Set<T>(), AsNoTracking(), Include(...), ListAll()).
var efRootRe = regexp.MustCompile(`^_?(db|context|dbContext|ctx|dataContext|appDb|appDbContext)\b|\b(Set<[^>]*>\(|AsNoTracking\w*\(|AsQueryable\(|AsSplitQuery\(|AsTracking\(|Include\(|ThenInclude\(|IgnoreQueryFilters\(|FromSql\w*\(|ListAll\w*(<[^>]*>)?\(|Query<[^>]*>\()`)

// startsQuery: a C# call that builds or runs an EF Core query. Everything inside
// it (the rest of the chain and its lambdas) is translated to SQL.
func (w *walker) startsQuery(name, recv string, c ctx) bool {
	if w.f.Lang != lang.CSharp || c.fn == nil {
		return false
	}
	if efTerminals[name] || efRootRe.MatchString(recv) {
		return true
	}
	root := recv
	if i := strings.IndexAny(root, ".([<"); i >= 0 {
		root = root[:i]
	}
	t := c.fn.Vars[root]
	return strings.Contains(t, "IQueryable") || strings.Contains(t, "DbSet") || strings.Contains(t, "IOrderedQueryable")
}

// containsKind: a node of one of the kinds directly inside n (Dart wraps arguments).
func containsKind(n *ts.Node, kinds set) bool {
	for _, ch := range named(n) {
		if kinds[ch.Kind()] {
			return true
		}
	}
	return false
}

var (
	topicRe       = regexp.MustCompile(`(?i)topics?['"]?\s*[:=]\s*\[?\s*['"]([^'"]+)['"]`)
	brokerRecvRe  = regexp.MustCompile(`(?i)consumer|kafka|queue|channel|bus|broker|pubsub|nats|redis|mq|amqp|sqs|subscriber`)
	realtimeRecv  = regexp.MustCompile(`(?i)hub|connection|socket|\bio\b`)
	stringStartRe = regexp.MustCompile("^[$@fbru]*[\"'`]")
)

// isConsumerCall: consumer.subscribe('topic'), KafkaConsumer('topic'), hubConnection.On("Event", ...).
// Rx-style observable.Subscribe(x => ...) is not a queue.
func isConsumerCall(name, recv string) bool {
	switch name {
	case "subscribe", "Subscribe":
		return brokerRecvRe.MatchString(recv)
	case "KafkaConsumer":
		return true
	case "On", "on":
		return realtimeRecv.MatchString(recv)
	}
	return false
}

func topics(c *ir.Call) []string {
	if m := topicRe.FindAllStringSubmatch(c.AllText, -1); m != nil {
		var out []string
		for _, x := range m {
			out = append(out, x[1])
		}
		return out
	}
	if len(c.Args) > 0 && stringStartRe.MatchString(c.Args[0]) {
		return c.Strings[:1]
	}
	return nil
}

func (w *walker) visitTry(n *ts.Node, c ctx) {
	swallow := false
	for _, ch := range named(n) {
		if w.sp.catch[ch.Kind()] && !rethrowRe.MatchString(w.text(ch)) {
			swallow = true
		}
	}
	for _, ch := range named(n) {
		k := ch.Kind()
		if w.sp.catch[k] {
			inner := c
			inner.cond = true // error handling runs only on failure
			w.visit(ch, inner)
			continue
		}
		if strings.HasPrefix(k, "finally") || k == "else_clause" {
			w.visit(ch, c)
			continue
		}
		inner := c
		inner.fallback = c.fallback || swallow
		w.visit(ch, inner)
	}
}

var rethrowRe = regexp.MustCompile(`\b(raise|throw|rethrow)\b`)

// strings returns the string literal contents inside n, in order.
func (w *walker) strings(n *ts.Node) []string {
	var out []string
	var rec func(*ts.Node)
	rec = func(x *ts.Node) {
		if x == nil {
			return
		}
		if w.sp.str[x.Kind()] {
			out = append(out, unquote(w.text(x)))
			return
		}
		for _, ch := range named(x) {
			rec(ch)
		}
	}
	rec(n)
	return out
}

var (
	quoteRe   = regexp.MustCompile("^[a-zA-Z@$]*(\"\"\"|'''|\"|'|`)")
	prefixRe  = regexp.MustCompile(`^[a-zA-Z@$]*`)
	genericRe = regexp.MustCompile(`<.*>|\[.*\]`)
	wrapperRe = regexp.MustCompile(`^(?:std::)?(?:unique_ptr|shared_ptr|weak_ptr|Optional|Lazy|IOptions|Task|Ptr|Rc|Arc|Box|Promise|Mono)\s*<\s*([\w.:]+)`)
)

func unquote(s string) string {
	s = strings.TrimSpace(s)
	m := quoteRe.FindStringSubmatch(s)
	if m == nil {
		return s
	}
	q := m[1]
	s = prefixRe.ReplaceAllString(s, "")
	s = strings.TrimPrefix(s, q)
	return strings.TrimSuffix(s, q)
}

// normType reduces a type expression to a class name: "final List<Foo>" -> "List", "std::unique_ptr<Bar>" -> "Bar".
func normType(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), ":"))
	for _, p := range []string{"const ", "final ", "readonly ", "struct ", "class ", "typename "} {
		s = strings.ReplaceAll(s, p, "")
	}
	if m := wrapperRe.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	if i := strings.Index(s, "|"); i > 0 {
		s = s[:i]
	}
	s = genericRe.ReplaceAllString(s, "")
	s = strings.Trim(s, " &*?")
	return lastSegment(s)
}

func lastSegment(s string) string {
	s = strings.TrimSpace(s)
	for _, sep := range []string{"::", ".", "->"} {
		if i := strings.LastIndex(s, sep); i >= 0 {
			s = s[i+len(sep):]
		}
	}
	return s
}

func normRecv(r string) string {
	r = strings.TrimSpace(r)
	r = strings.TrimPrefix(r, "await ")
	r = strings.NewReplacer("->", ".", "::", ".", "?.", ".", "!.", ".").Replace(r)
	return strings.TrimRight(r, "!?") // _engine!.Start() / maybe?.Start()
}

// ---- values: what names are assigned, for resolving URLs and config keys ----

var initRe = regexp.MustCompile(`(?s)[^=!<>+\-*/%&|^]=([^=>].*?);?\s*$`)

// recordField keeps a field or property initialiser: string BaseUrl { get; } = "https://...".
func (w *walker) recordField(n *ts.Node, c ctx) {
	text := w.text(n)
	name := ""
	switch w.f.Lang {
	case lang.CSharp:
		if n.Kind() == "property_declaration" {
			name = w.text(n.ChildByFieldName("name"))
		} else {
			for _, vd := range named(n) {
				if vd.Kind() == "variable_declaration" {
					for _, d := range named(vd) {
						if d.Kind() == "variable_declarator" {
							name = w.declName(d)
							text = w.text(d)
						}
					}
				}
			}
		}
	case lang.Java:
		for _, d := range named(n) {
			if d.Kind() == "variable_declarator" {
				name = w.declName(d)
				text = w.text(d)
			}
		}
	default:
		name = w.declName(n)
	}
	if m := initRe.FindStringSubmatch(text); m != nil && name != "" {
		setOnce(c.class.Consts, name, strings.TrimSpace(m[1]))
	}
}

// recordLocal keeps local and module-level variable initialisers.
func (w *walker) recordLocal(n *ts.Node, c ctx) {
	target := w.f.Consts
	if c.fn != nil {
		target = c.fn.Consts
	}
	var decls []*ts.Node
	var walk func(*ts.Node)
	walk = func(x *ts.Node) {
		switch x.Kind() {
		case "variable_declarator", "init_declarator":
			decls = append(decls, x)
			return
		}
		for _, ch := range named(x) {
			walk(ch)
		}
	}
	if n.Kind() == "variable_declarator" {
		decls = []*ts.Node{n}
	} else {
		walk(n)
	}
	for _, d := range decls {
		name := w.declName(d)
		val := d.ChildByFieldName("value")
		text := ""
		if val != nil {
			text = w.text(val)
		} else if m := initRe.FindStringSubmatch(w.text(d)); m != nil {
			text = strings.TrimSpace(m[1])
		}
		if name != "" && text != "" {
			setOnce(target, name, text)
		}
	}
}

// recordAssign keeps x = value / self.x = value / object initialiser members.
func (w *walker) recordAssign(n *ts.Node, c ctx) {
	left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
	if left == nil || right == nil {
		return
	}
	lt := strings.TrimSpace(w.text(left))
	rt := strings.TrimSpace(w.text(right))
	if lt == "" || rt == "" || len(rt) > 400 {
		return
	}
	name := lastSegment(lt)
	// An HTTP client's base URL: _http.BaseAddress = new Uri(x), client.defaults.baseURL = x
	if baseNames[name] && strings.Contains(lt, ".") {
		parts := strings.Split(normRecv(lt), ".")
		obj := parts[0]
		if (obj == "self" || obj == "this") && len(parts) > 2 {
			obj = parts[1]
		}
		if c.class != nil {
			setOnce(c.class.ClientBase, obj, rt)
		} else {
			setOnce(w.f.ClientBase, obj, rt)
		}
	}
	switch {
	case (strings.HasPrefix(lt, "self.") || strings.HasPrefix(lt, "this.")) && c.class != nil:
		setOnce(c.class.Consts, name, rt)
		if _, ok := c.class.ConstFn[name]; !ok {
			c.class.ConstFn[name] = c.fn
		}
	case left.Kind() == "identifier" && c.fn != nil:
		setOnce(c.fn.Consts, lt, rt)
		if c.class != nil {
			// C#/Java: a bare field name assigned in a method or object initialiser.
			if _, isField := c.class.Fields[lt]; isField {
				setOnce(c.class.Consts, lt, rt)
				if _, ok := c.class.ConstFn[lt]; !ok {
					c.class.ConstFn[lt] = c.fn
				}
			}
		}
	case left.Kind() == "identifier" && c.class != nil:
		setOnce(c.class.Consts, lt, rt) // Python class attribute
	case left.Kind() == "identifier":
		setOnce(w.f.Consts, lt, rt)
	}
	if len(w.f.MemberAssigns[name]) < 5 {
		w.f.MemberAssigns[name] = append(w.f.MemberAssigns[name], rt)
	}
}

var baseNames = map[string]bool{"BaseAddress": true, "base_url": true, "baseURL": true, "baseUrl": true, "BaseUrl": true}

func setOnce(m map[string]string, k, v string) {
	if m == nil || k == "" {
		return
	}
	if _, ok := m[k]; !ok {
		m[k] = v
	}
}

// ---- models: fields and member accesses ----

var memberKinds = map[string]bool{
	"attribute": true, "member_expression": true, "member_access_expression": true,
	"field_access": true, "field_expression": true,
}

func (w *walker) addField(cl *ir.Class, name, raw string) {
	if name == "" {
		return
	}
	if _, ok := cl.FieldRaw[name]; !ok {
		cl.FieldOrder = append(cl.FieldOrder, name)
	}
	cl.FieldRaw[name] = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), ":"))
}

// recordFieldOrder keeps declared fields in order with their written types.
func (w *walker) recordFieldOrder(n *ts.Node, c ctx) {
	switch w.f.Lang {
	case lang.Java:
		typ := w.text(n.ChildByFieldName("type"))
		for _, d := range named(n) {
			if d.Kind() == "variable_declarator" {
				w.addField(c.class, w.declName(d), typ)
			}
		}
	case lang.CSharp:
		if n.Kind() == "property_declaration" {
			w.addField(c.class, w.text(n.ChildByFieldName("name")), w.text(n.ChildByFieldName("type")))
			return
		}
		for _, vd := range named(n) {
			if vd.Kind() == "variable_declaration" {
				typ := w.text(vd.ChildByFieldName("type"))
				for _, d := range named(vd) {
					if d.Kind() == "variable_declarator" {
						w.addField(c.class, w.declName(d), typ)
					}
				}
			}
		}
	case lang.Cpp:
		d := n.ChildByFieldName("declarator")
		if d != nil && !strings.Contains(d.Kind(), "function") {
			w.addField(c.class, w.declName(d), w.text(n.ChildByFieldName("type")))
		}
	default:
		w.addField(c.class, w.declName(n), w.text(n.ChildByFieldName("type")))
	}
}

// recordAccess keeps obj.field where obj is a variable or this/self.x.
func (w *walker) recordAccess(n *ts.Node, c ctx) {
	if len(c.fn.Accesses) >= 300 {
		return
	}
	var obj, field *ts.Node
	switch n.Kind() {
	case "attribute":
		obj, field = n.ChildByFieldName("object"), n.ChildByFieldName("attribute")
	case "member_expression":
		obj, field = n.ChildByFieldName("object"), n.ChildByFieldName("property")
	case "member_access_expression":
		obj, field = n.ChildByFieldName("expression"), n.ChildByFieldName("name")
	case "field_access":
		obj, field = n.ChildByFieldName("object"), n.ChildByFieldName("field")
	case "field_expression":
		obj, field = n.ChildByFieldName("argument"), n.ChildByFieldName("field")
	}
	if obj == nil || field == nil {
		return
	}
	o := normRecv(w.text(obj))
	if strings.Count(o, ".") > 1 || strings.ContainsAny(o, "()[] ") {
		return
	}
	write := false
	if p := n.Parent(); p != nil && (p.Kind() == "assignment" || p.Kind() == "assignment_expression" || p.Kind() == "augmented_assignment") {
		if l := p.ChildByFieldName("left"); l != nil && l.Id() == n.Id() {
			write = true
		}
	}
	c.fn.Accesses = append(c.fn.Accesses, ir.Access{Obj: o, Field: w.text(field), Write: write})
}

// ---- dataflow helpers ----

var gatherNames = map[string]bool{
	"all": true, "allSettled": true, "gather": true, "WhenAll": true, "WhenAny": true, "allOf": true,
	"wait": true, "zip": true, "join_all": true, "race": true,
}

var identRootRe = regexp.MustCompile(`(?:^|[^\w$.])([A-Za-z_$][\w$]*)`)

var notVars = map[string]bool{
	"await": true, "new": true, "return": true, "true": true, "false": true, "null": true, "None": true, "True": true,
	"False": true, "this": true, "self": true, "nil": true, "undefined": true, "var": true, "let": true, "const": true,
	"if": true, "else": true, "for": true, "in": true, "of": true, "and": true, "or": true, "not": true, "is": true,
	"typeof": true, "async": true, "lambda": true, "f": true,
}

// identsOf: the root variable names an expression reads (a.b.c -> a; self.x -> self.x).
func identsOf(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range identRootRe.FindAllStringSubmatchIndex(s, -1) {
		id := s[m[2]:m[3]]
		if notVars[id] {
			if (id == "self" || id == "this") && m[3] < len(s) && s[m[3]] == '.' {
				if f := regexp.MustCompile(`^\.([A-Za-z_$][\w$]*)`).FindStringSubmatch(s[m[3]:]); f != nil {
					id = id + "." + f[1]
				} else {
					continue
				}
			} else {
				continue
			}
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// assignTargets: for x = v, const x = v, var (a, b) = v, a, b = v, self.x = v: the targets and the value node.
func (w *walker) assignTargets(n *ts.Node) ([]string, *ts.Node) {
	var left, value *ts.Node
	switch n.Kind() {
	case "assignment", "assignment_expression", "augmented_assignment", "short_var_declaration", "assignment_statement":
		left, value = n.ChildByFieldName("left"), n.ChildByFieldName("right")
	case "let_declaration":
		left, value = n.ChildByFieldName("pattern"), n.ChildByFieldName("value")
	case "initialized_variable_definition":
		left, value = n.ChildByFieldName("name"), n.ChildByFieldName("value")
	case "variable_declarator", "init_declarator":
		value = n.ChildByFieldName("value")
		left = n.ChildByFieldName("name")
		if left == nil {
			left = n.ChildByFieldName("declarator")
		}
		if value == nil {
			// C#: variable_declarator has the initialiser as its last child.
			kids := named(n)
			if len(kids) >= 2 {
				left, value = kids[0], kids[len(kids)-1]
			}
		}
	default:
		return nil, nil
	}
	if left == nil || value == nil {
		return nil, nil
	}
	lt := strings.TrimSpace(w.text(left))
	if strings.HasPrefix(lt, "self.") || strings.HasPrefix(lt, "this.") {
		return []string{normRecv(lt)}, value
	}
	var targets []string
	for _, id := range identsOf(lt) {
		targets = append(targets, id)
	}
	return targets, value
}
