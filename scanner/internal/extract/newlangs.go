package extract

// Go, Rust and Dart. Most of their syntax maps onto the generic walker through
// their specs; this file handles what doesn't:
//   - Go: structs and interfaces are type_spec nodes, methods are declared
//     outside their type with a receiver, and one for_statement covers range
//     loops, C-style loops and `for {}`.
//   - Rust: methods live in impl blocks, attributes (#[get("/x")]) are siblings
//     of the item they belong to, and macros (format!, sqlx::query!) are calls.
//   - Dart: a method is a signature followed by a sibling body, and a call is an
//     expression followed by selector nodes (api.items() is `api`, `.items`, `()`).

import (
	"regexp"
	"strings"

	ts "github.com/tree-sitter/go-tree-sitter"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/lang"
)

func init() {
	specs[lang.Go] = &spec{
		class:     mk(), // type_spec, see goType
		iface:     mk(),
		fn:        mk("function_declaration", "method_declaration"),
		lambda:    mk("func_literal"),
		call:      mk("call_expression"),
		newExpr:   mk(), // composite_literal, see goComposite
		forEach:   mk(),
		forC:      mk("for_statement"),
		while:     mk(),
		compr:     mk(),
		try:       mk(),
		catch:     mk(),
		decorator: mk(),
		str:       mk("interpreted_string_literal", "raw_string_literal"),
		imports:   mk("import_declaration"),
		skip:      mk("comment"),
		paramDecl: mk("parameter_declaration"),
		fieldDecl: mk(),
		localDecl: mk(),
		assign:    mk(),
		heritage:  mk(),
	}
	specs[lang.Rust] = &spec{
		class:     mk("struct_item", "enum_item", "union_item"),
		iface:     mk("trait_item"),
		fn:        mk("function_item"),
		lambda:    mk("closure_expression"),
		call:      mk("call_expression"),
		newExpr:   mk(), // struct_expression, see rustStruct
		forEach:   mk("for_expression"),
		forC:      mk(),
		while:     mk("while_expression", "loop_expression"),
		compr:     mk(),
		try:       mk(),
		catch:     mk(),
		decorator: mk("attribute_item"),
		str:       mk("string_literal", "raw_string_literal"),
		imports:   mk("use_declaration"),
		skip:      mk("line_comment", "block_comment", "inner_attribute_item"),
		paramDecl: mk("parameter"),
		fieldDecl: mk("field_declaration"),
		localDecl: mk(),
		assign:    mk("assignment_expression"),
		heritage:  mk(),
	}
	specs[lang.Dart] = &spec{
		class:     mk("class_definition", "mixin_declaration", "enum_declaration", "extension_declaration"),
		iface:     mk(),
		fn:        mk(), // signature + body pairs, see dartMembers
		lambda:    mk("function_expression"),
		call:      mk(), // selector chains, see dartChain
		newExpr:   mk(),
		forEach:   mk(),
		forC:      mk("for_statement"),
		while:     mk("while_statement", "do_statement"),
		compr:     mk(),
		try:       mk("try_statement"),
		catch:     mk("catch_clause", "on_part"),
		decorator: mk("annotation"),
		str:       mk("string_literal"),
		imports:   mk("import_or_export"),
		skip:      mk("comment", "documentation_comment"),
		paramDecl: mk("formal_parameter"),
		fieldDecl: mk(),
		localDecl: mk(),
		assign:    mk(),
		heritage:  mk("superclass", "interfaces", "mixins"),
	}
}

// langHook handles the nodes of Go, Rust and Dart that the generic walker
// doesn't. It returns true when it walked the node itself.
func (w *walker) langHook(n *ts.Node, c ctx) bool {
	switch w.f.Lang {
	case lang.Go:
		switch n.Kind() {
		case "type_spec":
			w.goType(n)
			return true
		case "composite_literal":
			w.recordNew(n, normType(strings.TrimLeft(w.text(n.ChildByFieldName("type")), "&*")), w.goInit(n.ChildByFieldName("body")), nil, c)
			w.children(n, c)
			return true
		case "short_var_declaration", "assignment_statement":
			w.goLocals(n, c)
		case "var_spec", "const_spec":
			w.goVarSpec(n, c)
		}
	case lang.Rust:
		switch n.Kind() {
		case "impl_item":
			w.rustImpl(n, c)
			return true
		case "attribute_item":
			w.pending = append(w.pending, w.text(n))
			return true
		case "macro_invocation":
			w.rustMacro(n, c)
			return true
		case "struct_expression":
			init := map[string]string{}
			for _, fi := range named(n.ChildByFieldName("body")) {
				switch fi.Kind() {
				case "field_initializer":
					init[w.text(fi.ChildByFieldName("field"))] = w.text(fi.ChildByFieldName("value"))
				case "shorthand_field_initializer":
					init[w.text(fi)] = w.text(fi)
				}
			}
			w.recordNew(n, normType(w.text(n.ChildByFieldName("name"))), init, nil, c)
			w.children(n, c)
			return true
		case "let_declaration", "const_item", "static_item":
			w.rustLet(n, c)
		case "mod_item":
			if n.ChildByFieldName("body") == nil { // mod pricing; - the module lives in pricing.rs
				name := w.text(n.ChildByFieldName("name"))
				w.f.Imports = append(w.f.Imports, &ir.Import{Source: "self::" + name, Alias: name, Names: map[string]string{}})
				return true
			}
		}
	case lang.Dart:
		switch n.Kind() {
		case "local_variable_declaration", "top_level_variable_declaration", "static_final_declaration_list":
			w.dartLocals(n, c)
		}
	}
	return false
}

// recordNew notes an object being constructed: its type and the values given to its fields.
func (w *walker) recordNew(n *ts.Node, typ string, init map[string]string, args []string, c ctx) {
	if c.fn == nil || typ == "" {
		return
	}
	c.fn.Creates = append(c.fn.Creates, typ)
	if len(c.fn.News) < 50 {
		c.fn.News = append(c.fn.News, ir.New{Type: typ, Init: init, Args: args})
	}
}

// ---- Go ----

// goType records a struct (a class with fields; embedded types are its bases) or
// an interface (with the method names a type needs to implement it).
func (w *walker) goType(n *ts.Node) {
	name := w.text(n.ChildByFieldName("name"))
	t := n.ChildByFieldName("type")
	if name == "" || t == nil || (t.Kind() != "struct_type" && t.Kind() != "interface_type") {
		return
	}
	cl := w.class(name, line(n))
	cl.Interface = t.Kind() == "interface_type"
	cl.Decorators = append(cl.Decorators, w.takeDecorators()...)
	var rec func(*ts.Node)
	rec = func(x *ts.Node) {
		for _, ch := range named(x) {
			switch ch.Kind() {
			case "field_declaration":
				typ := ch.ChildByFieldName("type")
				names := 0
				for _, id := range named(ch) {
					if id.Kind() == "field_identifier" {
						cl.Fields[w.text(id)] = goTypeName(w.text(typ))
						w.addField(cl, w.text(id), w.text(typ))
						names++
					}
				}
				if names == 0 && typ != nil { // embedded struct: its methods and fields are promoted
					cl.Bases = append(cl.Bases, goTypeName(w.text(typ)))
				}
			case "method_elem", "method_spec":
				cl.Methods = append(cl.Methods, w.text(ch.ChildByFieldName("name")))
			case "type_elem", "constraint_elem": // embedded interface
				cl.Bases = append(cl.Bases, goTypeName(w.text(ch)))
			default:
				rec(ch)
			}
		}
	}
	rec(t)
}

func goTypeName(s string) string {
	s = strings.TrimLeft(strings.TrimSpace(s), "*&[]")
	if i := strings.Index(s, "["); i > 0 {
		s = s[:i] // Generic[T]
	}
	return normType(s)
}

// class returns the file's class of that name, creating it (Go methods and Rust
// impl blocks may come before, after or in another file than the type).
func (w *walker) class(name string, ln int) *ir.Class {
	for _, cl := range w.f.Classes {
		if cl.Name == name {
			return cl
		}
	}
	cl := &ir.Class{Name: name, Line: ln, Fields: map[string]string{}, Consts: map[string]string{}, FieldRaw: map[string]string{}, ConstFn: map[string]*ir.Func{}, ClientBase: map[string]string{}}
	w.f.Classes = append(w.f.Classes, cl)
	return cl
}

// goReceiver: the type and variable name of a method's receiver, (s *Server).
func (w *walker) goReceiver(n *ts.Node) (typ, name string) {
	for _, p := range named(n.ChildByFieldName("receiver")) {
		if p.Kind() == "parameter_declaration" {
			return goTypeName(w.text(p.ChildByFieldName("type"))), w.text(p.ChildByFieldName("name"))
		}
	}
	return "", ""
}

// goInit reads Server{db: d, http: c} into field -> value.
func (w *walker) goInit(body *ts.Node) map[string]string {
	init := map[string]string{}
	for _, el := range named(body) {
		if el.Kind() != "keyed_element" {
			continue
		}
		kids := named(el)
		if len(kids) == 2 {
			init[strings.TrimSpace(w.text(kids[0]))] = strings.TrimSpace(w.text(kids[1]))
		}
	}
	return init
}

var goCompositeRe = regexp.MustCompile(`^&?\s*([\w.]+)\s*\{`)

// goLocals: x := v / x, err := f() / x = v. Values are kept for URL resolution,
// and a composite literal or constructor call types the variable.
func (w *walker) goLocals(n *ts.Node, c ctx) {
	left, right := named(n.ChildByFieldName("left")), named(n.ChildByFieldName("right"))
	consts, vars := w.f.Consts, w.f.Vars
	if c.fn != nil {
		consts, vars = c.fn.Consts, c.fn.Vars
	}
	for i, l := range left {
		if l.Kind() != "identifier" || i >= len(right) {
			continue
		}
		name, val := w.text(l), strings.TrimSpace(w.text(right[i]))
		if name == "_" {
			continue
		}
		setOnce(consts, name, val)
		if m := goCompositeRe.FindStringSubmatch(val); m != nil && n.Kind() == "short_var_declaration" {
			vars[name] = goTypeName(m[1])
		}
	}
}

func (w *walker) goVarSpec(n *ts.Node, c ctx) {
	consts, vars := w.f.Consts, w.f.Vars
	if c.fn != nil {
		consts, vars = c.fn.Consts, c.fn.Vars
	}
	typ := goTypeName(w.text(n.ChildByFieldName("type")))
	values := named(n.ChildByFieldName("value"))
	i := 0
	for _, id := range named(n) {
		if id.Kind() != "identifier" {
			continue
		}
		name := w.text(id)
		if typ != "" {
			vars[name] = typ
		}
		if i < len(values) {
			setOnce(consts, name, strings.TrimSpace(w.text(values[i])))
		}
		i++
	}
}

// goLoopFactor: for _, x := range xs (O(n), or O(1) over a literal), for i := 0; i < n; i++,
// for cond {} (a while loop) and for {} (runs until something breaks out).
func (w *walker) goLoopFactor(n *ts.Node) (ir.Cost, string) {
	body := n.ChildByFieldName("body")
	for _, ch := range named(n) {
		if body != nil && ch.Id() == body.Id() {
			continue
		}
		switch ch.Kind() {
		case "range_clause":
			r := strings.TrimSpace(w.text(ch.ChildByFieldName("right")))
			if digitsRe.MatchString(r) || goLiteralRe.MatchString(r) {
				return ir.O1, ""
			}
			return ir.ON, ""
		case "for_clause":
			cond := strings.TrimSpace(w.text(ch.ChildByFieldName("condition")))
			switch {
			case halvingRe.MatchString(w.text(ch)):
				return ir.OLogN, ""
			case cond == "":
				return ir.ON, "for ;; loop runs until something inside breaks out of it"
			case constantConjunct(cond):
				return ir.O1, ""
			}
			return ir.ON, ""
		default: // for cond { }
			return w.whileFactor(strings.TrimSpace(w.text(ch)), w.text(body))
		}
	}
	b := w.text(body)
	if backgroundRe.MatchString(b) || strings.Contains(b, "select") || strings.Contains(b, "Done()") {
		return ir.ON, "background loop: runs until cancelled (periodic job or listener)"
	}
	return ir.ON, "infinite loop: runs until something inside breaks out (event loop or polling?)"
}

var (
	digitsRe    = regexp.MustCompile(`^\d+$`)
	goLiteralRe = regexp.MustCompile(`^\[\]?[\w.]*\{[^{}]*\}$`)
)

// ---- Rust ----

// rustImpl: impl Type { fn ... } / impl Trait for Type { ... }. Its functions are
// the type's methods, and the trait is one of its bases.
func (w *walker) rustImpl(n *ts.Node, c ctx) {
	typ := goTypeName(strings.TrimPrefix(w.text(n.ChildByFieldName("type")), "&"))
	if i := strings.Index(typ, "<"); i > 0 {
		typ = typ[:i]
	}
	if typ == "" {
		return
	}
	cl := w.class(typ, line(n))
	if tr := n.ChildByFieldName("trait"); tr != nil {
		cl.Bases = append(cl.Bases, goTypeName(w.text(tr)))
	}
	w.takeDecorators()
	w.children(n.ChildByFieldName("body"), ctx{class: cl, mult: ir.O1})
}

// Macros that only format or log: not calls to anything.
var rustQuietMacros = map[string]bool{
	"println": true, "print": true, "eprintln": true, "eprint": true, "debug": true, "info": true, "warn": true,
	"error": true, "trace": true, "assert": true, "assert_eq": true, "assert_ne": true, "debug_assert": true,
	"vec": true, "write": true, "writeln": true, "panic": true, "todo": true, "unimplemented": true,
	"unreachable": true, "matches": true, "dbg": true, "format": true, "format_args": true, "concat": true,
	"include_str": true, "env": true, "cfg": true, "json": true,
}

// rustMacro: sqlx::query!("SELECT ..."), redis::cmd!... become calls named after the macro.
func (w *walker) rustMacro(n *ts.Node, c ctx) {
	full := w.text(n.ChildByFieldName("macro"))
	name, recv := full, ""
	if i := strings.LastIndex(full, "::"); i >= 0 {
		name, recv = full[i+2:], full[:i]
	}
	tt := n.ChildByFieldName("token_tree")
	if tt == nil {
		for _, ch := range named(n) {
			if ch.Kind() == "token_tree" {
				tt = ch
			}
		}
	}
	if rustQuietMacros[name] && recv == "" {
		return
	}
	var args []*ts.Node
	for _, ch := range named(tt) {
		if w.sp.str[ch.Kind()] {
			args = append(args, ch)
		}
	}
	w.emitCall(n, name, recv, tt, args, c)
}

var rustTypePathRe = regexp.MustCompile(`^&?(?:mut\s+)?([A-Z]\w*)(?:::\w+)*(?:\s*\{|::\w+\s*\(|\s*\()`)

func (w *walker) rustLet(n *ts.Node, c ctx) {
	consts, vars := w.f.Consts, w.f.Vars
	if c.fn != nil {
		consts, vars = c.fn.Consts, c.fn.Vars
	}
	name := w.declName(n.ChildByFieldName("pattern"))
	if name == "" {
		name = w.text(n.ChildByFieldName("name"))
	}
	val := strings.TrimSpace(w.text(n.ChildByFieldName("value")))
	if name == "" {
		return
	}
	if val != "" {
		setOnce(consts, name, val)
	}
	if t := goTypeName(strings.TrimPrefix(w.text(n.ChildByFieldName("type")), "&")); t != "" {
		vars[name] = t
	} else if m := rustTypePathRe.FindStringSubmatch(val); m != nil && m[1] != "Some" && m[1] != "Ok" && m[1] != "Err" {
		vars[name] = m[1] // Client::new(), Config { .. }
	}
}

// ---- Dart ----

var dartSigKinds = map[string]bool{
	"method_signature": true, "function_signature": true, "getter_signature": true, "setter_signature": true,
	"constructor_signature": true, "factory_constructor_signature": true, "redirecting_factory_constructor_signature": true,
	"operator_signature": true, "declaration": true,
}

// dartMembers walks a class body or a file: signatures followed by a body are
// functions, declarations without one are fields or top-level variables.
func (w *walker) dartMembers(n *ts.Node, c ctx) {
	kids := named(n)
	for i := 0; i < len(kids); i++ {
		ch := kids[i]
		switch {
		case w.sp.skip[ch.Kind()]:
		case ch.Kind() == "annotation":
			w.pending = append(w.pending, w.text(ch))
		case dartSigKinds[ch.Kind()] && i+1 < len(kids) && kids[i+1].Kind() == "function_body":
			w.dartFunc(ch, kids[i+1], c)
			i++
		case ch.Kind() == "declaration" && c.class != nil:
			switch {
			case !w.dartHasSig(ch):
				w.dartField(ch, c)
			case w.containsKindDeep(ch, "constructor_signature"):
				w.dartFunc(ch, nil, c) // Api(this.base); - a constructor without a body
			default:
				w.takeDecorators() // an abstract method: no body
			}
		default:
			w.visit(ch, c)
		}
	}
}

// dartHasSig: a declaration that declares a method or constructor rather than fields.
func (w *walker) dartHasSig(n *ts.Node) bool {
	for _, ch := range named(n) {
		if dartSigKinds[ch.Kind()] && ch.Kind() != "declaration" {
			return true
		}
	}
	return false
}

// dartSig finds the function's name, parameters and declared return type.
func (w *walker) dartSig(sig *ts.Node, class string) (name string, params *ts.Node, ret string) {
	var rec func(*ts.Node, int)
	rec = func(x *ts.Node, depth int) {
		if depth > 4 {
			return
		}
		if name == "" {
			if nm := x.ChildByFieldName("name"); nm != nil {
				name = w.text(nm)
			}
		}
		for _, ch := range named(x) {
			switch ch.Kind() {
			case "formal_parameter_list":
				if params == nil {
					params = ch
				}
			case "type_identifier":
				if ret == "" && name == "" {
					ret = w.text(ch)
				}
			default:
				if dartSigKinds[ch.Kind()] || ch.Kind() == "function_signature" {
					rec(ch, depth+1)
				}
			}
		}
	}
	rec(sig, 0)
	if strings.Contains(sig.Kind(), "constructor") || w.containsKindDeep(sig, "constructor_signature") || w.containsKindDeep(sig, "factory_constructor_signature") {
		if name == "" || strings.Contains(name, ".") {
			name = class // Api() / Api.named()
		}
	}
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	return name, params, ret
}

func (w *walker) containsKindDeep(n *ts.Node, kind string) bool {
	for _, ch := range named(n) {
		if ch.Kind() == kind || w.containsKindDeep(ch, kind) {
			return true
		}
	}
	return false
}

func (w *walker) dartFunc(sig, body *ts.Node, c ctx) {
	className := ""
	if c.class != nil {
		className = c.class.Name
	}
	name, params, ret := w.dartSig(sig, className)
	if name == "" {
		w.takeDecorators()
		return
	}
	fn := &ir.Func{Name: name, Class: className, Line: line(sig), Decorators: w.takeDecorators(), Vars: map[string]string{}, Consts: map[string]string{}, File: w.f}
	if ret != "" && ret != "void" {
		fn.RetType = normType(ret)
	}
	var rec func(*ts.Node)
	rec = func(x *ts.Node) {
		for _, p := range named(x) {
			switch p.Kind() {
			case "formal_parameter":
				pn := w.text(p.ChildByFieldName("name"))
				typ := ""
				for _, ch := range named(p) {
					switch ch.Kind() {
					case "type_identifier":
						if typ == "" {
							typ = w.text(ch)
						}
					case "constructor_param", "super_formal_parameter": // this.base
						for _, id := range named(ch) {
							if id.Kind() == "identifier" {
								pn = w.text(id)
							}
						}
						if c.class != nil {
							typ = c.class.Fields[pn]
						}
					}
				}
				if pn == "" {
					pn = w.declName(p)
				}
				if pn != "" {
					fn.Params = append(fn.Params, pn)
					if typ != "" {
						fn.Vars[pn] = normType(typ)
					}
					if c.class != nil && strings.Contains(w.text(p), "this.") {
						c.class.ConstFn[pn] = fn // this.base: the field is this parameter
						setOnce(c.class.Consts, pn, pn)
					}
				}
			default:
				rec(p) // optional and named parameters are wrapped
			}
		}
	}
	rec(params)
	w.f.Funcs = append(w.f.Funcs, fn)
	if body == nil {
		return
	}
	// An expression body (=> expr) is what it returns.
	if b := named(body); len(b) > 0 && b[0].Kind() != "block" {
		fn.Returns = append(fn.Returns, strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(w.text(body)), "=>"), ";")))
	}
	w.visit(body, ctx{class: c.class, fn: fn, mult: ir.O1})
}

var dartCtorRe = regexp.MustCompile(`^(?:const\s+|new\s+)?([A-Z]\w*)(?:\.\w+)?\s*(?:<[^>]*>)?\s*\(`)

// dartField: final Api api = Api('...'); / late final String base;
func (w *walker) dartField(n *ts.Node, c ctx) {
	typ := ""
	for _, ch := range named(n) {
		if ch.Kind() == "type_identifier" && typ == "" {
			typ = w.text(ch)
		}
	}
	var each func(*ts.Node)
	each = func(x *ts.Node) {
		for _, ch := range named(x) {
			switch ch.Kind() {
			case "initialized_identifier", "static_final_declaration":
				kids := named(ch)
				if len(kids) == 0 {
					continue
				}
				name := w.text(kids[0])
				val := ""
				if len(kids) > 1 {
					val = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(w.src[kids[0].EndByte():ch.EndByte()])), "="))
				}
				t := typ
				if m := dartCtorRe.FindStringSubmatch(val); m != nil && (t == "" || t == "var") {
					t = m[1]
				}
				if t != "" {
					c.class.Fields[name] = normType(t)
				}
				w.addField(c.class, name, typ)
				if val != "" {
					setOnce(c.class.Consts, name, val)
				}
			case "initialized_identifier_list", "static_final_declaration_list":
				each(ch)
			case "identifier":
				c.class.Fields[w.text(ch)] = normType(typ)
				w.addField(c.class, w.text(ch), typ)
			}
		}
	}
	each(n)
}

func (w *walker) dartLocals(n *ts.Node, c ctx) {
	consts, vars := w.f.Consts, w.f.Vars
	if c.fn != nil {
		consts, vars = c.fn.Consts, c.fn.Vars
	}
	typ := ""
	var rec func(*ts.Node)
	rec = func(x *ts.Node) {
		for _, ch := range named(x) {
			switch ch.Kind() {
			case "type_identifier":
				if typ == "" {
					typ = w.text(ch)
				}
			case "initialized_variable_definition", "initialized_identifier", "static_final_declaration":
				name := w.text(ch.ChildByFieldName("name"))
				val := strings.TrimSpace(w.text(ch.ChildByFieldName("value")))
				if name == "" {
					if kids := named(ch); len(kids) > 0 {
						name = w.text(kids[0])
						val = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(w.src[kids[0].EndByte():ch.EndByte()])), "="))
					}
				}
				if name == "" {
					continue
				}
				if val != "" {
					setOnce(consts, name, val)
				}
				t := typ
				if m := dartCtorRe.FindStringSubmatch(strings.TrimPrefix(val, "await ")); m != nil && (t == "" || t == "var") {
					t = m[1]
				}
				if t != "" && t != "var" {
					vars[name] = normType(t)
				}
			default:
				rec(ch)
			}
		}
	}
	rec(n)
}

func isDartSelector(k string) bool {
	return k == "selector" || k == "unconditional_assignable_selector" || k == "conditional_assignable_selector" || k == "cascade_selector"
}

// dartChain turns `api.items()` - an expression followed by selectors - into calls.
// Returns false if n holds no selector chain.
func (w *walker) dartChain(n *ts.Node, c ctx) bool {
	kids := named(n)
	first := -1
	for i, k := range kids {
		if isDartSelector(k.Kind()) {
			first = i
			break
		}
	}
	if first <= 0 {
		return false
	}
	for _, k := range kids[:first] {
		w.visit(k, c)
	}
	start := kids[first-1].StartByte()
	prefix := w.text(kids[first-1])
	for _, k := range kids[first:] {
		if !isDartSelector(k.Kind()) {
			w.visit(k, c)
			continue
		}
		var argPart *ts.Node
		for _, ch := range named(k) {
			if ch.Kind() == "argument_part" {
				argPart = ch
			}
		}
		if argPart != nil {
			var args *ts.Node
			for _, ch := range named(argPart) {
				if ch.Kind() == "arguments" {
					args = ch
				}
			}
			name, recv := prefix, ""
			if i := strings.LastIndexAny(prefix, ".?"); i >= 0 && !strings.HasSuffix(prefix, ")") {
				name, recv = prefix[i+1:], strings.TrimRight(prefix[:i], "?.!")
			}
			name = strings.TrimLeft(name, ".?")
			if !identRe.MatchString(name) {
				name = "" // (f)() and similar: nothing to name
			}
			var argNodes []*ts.Node
			for _, a := range named(args) {
				if a.Kind() == "argument" || a.Kind() == "named_argument" {
					argNodes = append(argNodes, a)
				}
			}
			inner := w.emitCall(k, name, recv, args, argNodes, c)
			if name != "" && recv == "" && name[0] >= 'A' && name[0] <= 'Z' && c.fn != nil && len(c.fn.News) < 50 {
				nw := ir.New{Type: name, Init: map[string]string{}}
				for _, a := range argNodes {
					if a.Kind() == "named_argument" {
						if kids := named(a); len(kids) > 1 {
							nw.Init[strings.TrimSuffix(strings.TrimSpace(w.text(kids[0])), ":")] = strings.TrimSpace(string(w.src[kids[1].StartByte():a.EndByte()]))
						}
					} else {
						nw.Args = append(nw.Args, w.text(a))
					}
				}
				c.fn.News = append(c.fn.News, nw)
			}
			for _, a := range named(args) {
				w.visit(a, inner)
			}
		} else {
			for _, ch := range named(k) {
				if ch.Kind() != "identifier" && !isDartSelector(ch.Kind()) && ch.Kind() != "unconditional_assignable_selector" {
					w.visit(ch, c) // an index expression: xs[i + f()]
				}
			}
		}
		prefix = string(w.src[start:k.EndByte()])
	}
	return true
}

var identRe = regexp.MustCompile(`^[A-Za-z_$][\w$]*$`)

// dartLoopFactor: for (final x in xs) is O(n) (O(1) over a literal); for (;;) like C.
func (w *walker) dartLoopFactor(n *ts.Node) (ir.Cost, string) {
	var parts *ts.Node
	for _, ch := range named(n) {
		if ch.Kind() == "for_loop_parts" {
			parts = ch
		}
	}
	if parts == nil {
		return ir.ON, ""
	}
	if v := parts.ChildByFieldName("value"); v != nil {
		return w.iterableFactor(v), ""
	}
	cond := strings.TrimSpace(w.text(parts.ChildByFieldName("condition")))
	switch {
	case halvingRe.MatchString(w.text(parts)):
		return ir.OLogN, ""
	case cond == "":
		return ir.ON, "for(;;) loop runs until something inside breaks out of it"
	case constantConjunct(cond):
		return ir.O1, ""
	}
	return ir.ON, ""
}

// ---- imports ----

func (w *walker) importNewLang(n *ts.Node) bool {
	f := w.f
	switch f.Lang {
	case lang.Go:
		var rec func(*ts.Node)
		rec = func(x *ts.Node) {
			for _, ch := range named(x) {
				if ch.Kind() == "import_spec" {
					src := unquote(w.text(ch.ChildByFieldName("path")))
					alias := w.text(ch.ChildByFieldName("name"))
					if alias == "" {
						alias = src[strings.LastIndex(src, "/")+1:]
					}
					f.Imports = append(f.Imports, &ir.Import{Source: src, Alias: alias, Names: map[string]string{}})
				} else {
					rec(ch)
				}
			}
		}
		rec(n)
	case lang.Rust:
		src := strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(w.text(n), "pub "), "use")), ";")
		imp := &ir.Import{Source: strings.TrimSpace(src), Names: map[string]string{}}
		for _, m := range rustUseNameRe.FindAllStringSubmatch(src, -1) {
			if m[2] != "" {
				imp.Names[m[2]] = m[1]
			} else if m[1] != "self" && m[1] != "*" {
				imp.Names[m[1]] = m[1]
			}
		}
		f.Imports = append(f.Imports, imp)
	case lang.Dart:
		text := w.text(n)
		m := dartImportRe.FindStringSubmatch(text)
		if m == nil {
			return true
		}
		f.Imports = append(f.Imports, &ir.Import{Source: m[1], Alias: m[2], Names: map[string]string{}})
	default:
		return false
	}
	return true
}

var (
	rustUseNameRe = regexp.MustCompile(`(\w+)(?:\s+as\s+(\w+))?\s*(?:[,}]|$)`)
	dartImportRe  = regexp.MustCompile(`(?:import|export)\s+['"]([^'"]+)['"](?:\s+(?:deferred\s+)?as\s+(\w+))?`)
)
