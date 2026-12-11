// Package analyze turns extracted files into graph.json: it resolves calls,
// finds routes and links to databases, caches, queues and external APIs, and
// works out each function's complexity.
package analyze

import (
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/discover"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/lang"
)

type project struct {
	services []*discover.Service
	rootCfg  string
	svcOf    map[*ir.File]*discover.Service
	classOf  map[*ir.Func]*ir.Class
	// Per service, merged across files (C# partial classes, C++ methods in several files).
	classes map[*discover.Service]map[string][]*ir.Class
	methods map[*discover.Service]map[string]map[string][]*ir.Func // class -> name -> funcs
	topFns  map[*ir.File]map[string][]*ir.Func
	svcFns  map[*discover.Service]map[string][]*ir.Func // top-level functions by name
	byName  map[*discover.Service]map[string][]*ir.Func // methods by name
	impls   map[*discover.Service]map[string][]string   // base type -> subclasses
	// Filled after call resolution: who calls each function with which arguments,
	// and where each type is constructed (for following values back).
	callers    map[*ir.Func][]callSite
	constructs map[*discover.Service]map[string][]construct
	sections   map[*discover.Service]map[string]string // options class -> config section
	regs       map[*discover.Service]map[string]map[string]registration
	typing     map[typingKey]bool // locals being typed (guards against cycles)
	svcText    map[*discover.Service]string
	flavors    map[string]*flavor // "db|<service dir>" -> flavour
}

type callSite struct {
	fn   *ir.Func
	args []string
}

type construct struct {
	fn   *ir.Func
	args []string
	init map[string]string
}

func newProject(svcs []*discover.Service, rootCfg string) *project {
	p := &project{
		services: svcs, rootCfg: rootCfg,
		svcOf: map[*ir.File]*discover.Service{}, classOf: map[*ir.Func]*ir.Class{},
		classes: map[*discover.Service]map[string][]*ir.Class{},
		methods: map[*discover.Service]map[string]map[string][]*ir.Func{},
		topFns:  map[*ir.File]map[string][]*ir.Func{},
		svcFns:  map[*discover.Service]map[string][]*ir.Func{},
		byName:  map[*discover.Service]map[string][]*ir.Func{},
		impls:   map[*discover.Service]map[string][]string{},
	}
	for _, s := range svcs {
		p.classes[s] = map[string][]*ir.Class{}
		p.methods[s] = map[string]map[string][]*ir.Func{}
		p.svcFns[s] = map[string][]*ir.Func{}
		p.byName[s] = map[string][]*ir.Func{}
		p.impls[s] = map[string][]string{}
		for _, f := range s.Files {
			p.svcOf[f] = s
			p.topFns[f] = map[string][]*ir.Func{}
			for _, c := range f.Classes {
				p.classes[s][c.Name] = append(p.classes[s][c.Name], c)
				for _, b := range c.Bases {
					p.impls[s][b] = append(p.impls[s][b], c.Name)
				}
			}
			for _, fn := range f.Funcs {
				if fn.Class == "" {
					p.topFns[f][fn.Name] = append(p.topFns[f][fn.Name], fn)
					p.svcFns[s][fn.Name] = append(p.svcFns[s][fn.Name], fn)
					continue
				}
				if p.methods[s][fn.Class] == nil {
					p.methods[s][fn.Class] = map[string][]*ir.Func{}
				}
				p.methods[s][fn.Class][fn.Name] = append(p.methods[s][fn.Class][fn.Name], fn)
				p.byName[s][fn.Name] = append(p.byName[s][fn.Name], fn)
				for _, c := range f.Classes {
					if c.Name == fn.Class {
						p.classOf[fn] = c
					}
				}
			}
		}
		// Go: a type implements an interface by having its methods; nothing says so.
		for name, parts := range p.classes[s] {
			var need []string
			for _, c := range parts {
				need = append(need, c.Methods...)
			}
			if len(need) == 0 {
				continue
			}
			for typ, methods := range p.methods[s] {
				if typ == name {
					continue
				}
				all := true
				for _, m := range need {
					if len(methods[m]) == 0 {
						all = false
						break
					}
				}
				if all && indexOf(p.impls[s][name], typ) < 0 {
					p.impls[s][name] = append(p.impls[s][name], typ)
				}
			}
		}
	}
	return p
}

type target struct {
	fn    *ir.Func
	maybe bool
	note  string
	// Alternatives: only one of the targets sharing alt runs (dispatch through an
	// interface, a guess by name). preferred marks the one assumed by default.
	alt       string
	preferred bool
	when      string // the environment this implementation is registered for
}

// Method names too common to guess a target from the name alone.
var genericNames = map[string]bool{
	"get": true, "set": true, "add": true, "run": true, "send": true, "call": true, "update": true, "create": true,
	"delete": true, "find": true, "save": true, "load": true, "init": true, "start": true, "stop": true, "close": true,
	"open": true, "read": true, "write": true, "apply": true, "execute": true, "handle": true, "process": true,
	"toString": true, "equals": true, "hashCode": true, "map": true, "filter": true, "push": true, "pop": true,
	"append": true, "remove": true, "clear": true, "size": true, "length": true, "join": true, "split": true,
	"parse": true, "json": true, "then": true, "catch": true, "log": true, "info": true, "error": true, "debug": true,
	"warn": true, "print": true, "format": true, "next": true, "emit": true, "on": true, "use": true, "listen": true,
	"query": true, "post": true, "put": true, "patch": true, "fetch": true, "begin": true, "end": true,
}

// resolve finds the project functions a call reaches. recvType is the receiver's
// declared type when known (used to recognise library clients such as HttpClient).
func (p *project) resolve(f *ir.Func, c *ir.Call) (out []target, recvType string) {
	file := f.File
	svc := p.svcOf[file]
	cls := p.classOf[f]

	if c.Recv == "" {
		if f.Class != "" {
			if t := p.method(svc, f.Class, c.Name, 0, len(c.Args)); len(t) > 0 {
				return t, ""
			}
		}
		if fns := p.topFns[file][c.Name]; len(fns) > 0 {
			return certain([]*ir.Func{pick(fns, len(c.Args))}), ""
		}
		if fns := p.imported(file, c.Name); len(fns) > 0 {
			return certain([]*ir.Func{pick(fns, len(c.Args))}), ""
		}
		if fns := p.svcFns[svc][c.Name]; len(fns) == 1 {
			return certain(fns), ""
		} else if len(fns) > 1 && len(fns) <= 3 {
			if fns = guessable(fns); len(fns) > 0 {
				return p.alternatives(svc, "", c.Name, fns, "several functions with this name"), ""
			}
			return nil, ""
		}
		return nil, ""
	}

	// A call on what another call returns: ResolveProvider(p).GetBillers(), Factory.Create(x).Run()
	if inner, ok := innerCall(c.Recv); ok && depthOK(f) {
		return p.resolveOnResult(f, inner, c)
	}

	parts := strings.Split(c.Recv, ".")
	root := parts[0]
	typeOf := func(name string) string {
		if t := f.Vars[name]; t != "" {
			return t
		}
		if cls != nil {
			// Every part of a partial class: a field may be declared in another file.
			for _, part := range p.classes[svc][cls.Name] {
				if t := part.Fields[name]; t != "" {
					return t
				}
			}
		}
		if t := file.Vars[name]; t != "" {
			return t
		}
		if v, ok := f.Consts[name]; ok {
			return p.typeOfAssigned(f, name, v) // var sms = GetSMSProvider(x) / sp.GetRequiredService<IX>()
		}
		return ""
	}

	switch {
	case (root == "base" || root == "super") && len(parts) == 1:
		// base.OnAppearing() / super.save(): only the base classes, never a guess.
		if cls != nil {
			for _, b := range cls.Bases {
				if t := p.method(svc, b, c.Name, 0, len(c.Args)); len(t) > 0 {
					return t, ""
				}
			}
		}
		return nil, ""
	case root == "super" && len(parts) == 2 && f.File.Lang == "python": // super().save()
		return nil, ""
	case (root == "self" || root == "this") && len(parts) == 1:
		if f.Class != "" {
			return p.method(svc, f.Class, c.Name, 0, len(c.Args)), ""
		}
	case (root == "self" || root == "this") && len(parts) == 2:
		recvType = typeOf(parts[1])
	case len(parts) == 1:
		recvType = typeOf(root)
		if recvType == "" && len(p.classes[svc][root]) > 0 {
			recvType = root // static call: Foo.bar()
		}
		if recvType == "" {
			// A module alias: `import utils` / `import * as utils` / `const utils = require('./utils')`.
			for _, im := range file.Imports {
				if im.Alias == root {
					for _, tf := range p.filesFor(file, im.Source) {
						if fns := p.topFns[tf][c.Name]; len(fns) > 0 {
							return certain([]*ir.Func{pick(fns, len(c.Args))}), ""
						}
					}
				}
			}
		}
	}
	if recvType != "" {
		if t := p.dispatch(svc, recvType, c.Name, len(c.Args)); len(t) > 0 {
			return t, recvType
		}
		return nil, recvType
	}
	// Unknown receiver: guess from the method name if it is distinctive. A
	// capitalised receiver we don't know is a library class (UIApplication.Main).
	// A longer chain (_hub.Clients.All) is almost always a library object.
	if root == "self" || root == "this" || genericNames[c.Name] || genericNames[lowerFirst(c.Name)] || len(c.Name) < 4 || startsUpper(root) || root == "super()" || len(parts) > 2 {
		return nil, ""
	}
	if fns := guessable(p.byName[svc][c.Name]); len(fns) >= 1 && len(fns) <= 3 {
		return p.alternatives(svc, "", c.Name, fns, "receiver type unknown; matched by method name"), ""
	}
	return nil, ""
}

// innerCall splits a receiver that is itself a call, "a.B(x, y)", into that call.
// Only a call at the end of the receiver counts: the parentheses must close it.
func innerCall(recv string) (*ir.Call, bool) {
	recv = strings.TrimSpace(recv)
	if !strings.HasSuffix(recv, ")") {
		return nil, false
	}
	depth := 0
	open := -1
	for i := len(recv) - 1; i >= 0; i-- {
		switch recv[i] {
		case ')':
			depth++
		case '(':
			depth--
			if depth == 0 {
				open = i
			}
		}
		if open >= 0 {
			break
		}
	}
	if open <= 0 {
		return nil, false
	}
	head := strings.TrimSpace(recv[:open])
	if i := strings.Index(head, "<"); i > 0 && strings.HasSuffix(head, ">") {
		head = head[:i] // GetService<T>
	}
	name, prefix := head, ""
	if i := strings.LastIndex(head, "."); i >= 0 {
		prefix, name = head[:i], head[i+1:]
	}
	if name == "" || !identRe.MatchString(name) || strings.ContainsAny(prefix, "()") {
		return nil, false
	}
	return &ir.Call{Name: name, Recv: prefix, Args: splitTopArgs(recv[open+1 : len(recv)-1])}, true
}

var identRe = regexp.MustCompile(`^[A-Za-z_]\w*$`)

func splitTopArgs(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}

// depthOK is a guard against pathological receiver chains.
func depthOK(f *ir.Func) bool { return f != nil }

// resolveOnResult resolves c on the value inner returns.
func (p *project) resolveOnResult(f *ir.Func, inner, c *ir.Call) ([]target, string) {
	svc := p.svcOf[f.File]
	producers, _ := p.resolve(f, inner)
	var out []target
	seen := map[*ir.Func]bool{}
	recvType := ""
	uncertain := false
	var alts []*ir.Func
	for _, pr := range producers {
		types := p.returnTypes(pr.fn)
		if len(types) > 1 {
			uncertain = true
		}
		for _, typ := range types {
			if recvType == "" {
				recvType = typ
			}
			for _, t := range p.dispatch(svc, typ, c.Name, len(c.Args)) {
				if seen[t.fn] {
					continue
				}
				seen[t.fn] = true
				if pr.maybe || uncertain {
					t.maybe = true
					if t.note == "" {
						t.note = "on what " + inner.Name + "() returns"
					}
				}
				out = append(out, t)
				alts = append(alts, t.fn)
			}
		}
	}
	if len(out) > 1 && out[0].alt == "" {
		// Resolve(p) returns one of several services: each is an alternative.
		grouped := p.alternatives(svc, inner.Name+"()", c.Name, alts, "")
		for i := range out {
			out[i].alt, out[i].preferred = grouped[i].alt, grouped[i].preferred
		}
	}
	return out, recvType
}

var (
	// GetRequiredService<T>(), GetService<T>(), Resolve<T>(), getBean(T.class), inject(T)
	locatorRe = regexp.MustCompile(`\b(?:GetRequiredService|GetService|Resolve|getBean|get|inject)\s*(?:<\s*([A-Z]\w*)\s*>\s*\(|\(\s*([A-Z]\w*)(?:\.class|::class)?\s*[,)])`)
	newTypeRe = regexp.MustCompile(`\bnew\s+([A-Z]\w*)`)
)

// returnTypes lists the project types a function returns: what it constructs or
// asks a service locator for (each branch of a switch counts), else its declared type.
func (p *project) returnTypes(fn *ir.Func) []string {
	svc := p.svcOf[fn.File]
	known := func(t string) bool { return len(p.classes[svc][t]) > 0 || len(p.impls[svc][t]) > 0 }
	var out []string
	add := func(t string) {
		if t != "" && known(t) && indexOf(out, t) < 0 {
			out = append(out, t)
		}
	}
	for _, r := range fn.Returns {
		for _, m := range locatorRe.FindAllStringSubmatch(r, -1) {
			add(m[1])
			add(m[2])
		}
		for _, m := range newTypeRe.FindAllStringSubmatch(r, -1) {
			add(m[1])
		}
		if len(out) == 0 {
			add(p.typeOfValue(fn, r))
		}
	}
	if len(out) == 0 {
		add(fn.RetType)
	}
	return out
}

// typeOfAssigned is the type of a local from the value assigned to it: a
// service-locator lookup, a construction, or what the called method returns.
func (p *project) typeOfAssigned(f *ir.Func, name, v string) string {
	key := typingKey{f, name}
	if p.typing[key] {
		return "" // x = x.Next(): no type from itself
	}
	if p.typing == nil {
		p.typing = map[typingKey]bool{}
	}
	p.typing[key] = true
	defer delete(p.typing, key)

	svc := p.svcOf[f.File]
	known := func(t string) bool { return t != "" && (len(p.classes[svc][t]) > 0 || len(p.impls[svc][t]) > 0) }
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "await "))
	if m := locatorRe.FindStringSubmatch(v); m != nil {
		for _, t := range m[1:] {
			if known(t) {
				return t
			}
		}
	}
	if t := p.typeOfValue(f, v); known(t) {
		return t
	}
	if inner, ok := innerCall(v); ok {
		producers, _ := p.resolve(f, inner)
		for _, pr := range producers {
			if types := p.returnTypes(pr.fn); len(types) > 0 {
				return types[0]
			}
		}
	}
	return ""
}

type typingKey struct {
	f    *ir.Func
	name string
}

var handlerDecRe = regexp.MustCompile(`(?i)^@?\[?\s*(?:Http(?:Get|Post|Put|Delete|Patch)|(?:Get|Post|Put|Delete|Patch|Request)Mapping|(?:app|router|api|bp|blueprint)\.(?:get|post|put|delete|patch|route))\b`)

// guessable drops request handlers: an HTTP route is called by clients, never by
// other code, so a call matched by name doesn't go to one.
func guessable(fns []*ir.Func) []*ir.Func {
	var out []*ir.Func
	for _, f := range fns {
		if !isHandler(f) {
			out = append(out, f)
		}
	}
	return out
}

func isHandler(f *ir.Func) bool {
	if f.RouteMethod != "" || strings.HasSuffix(f.Class, "Controller") {
		return true
	}
	for _, d := range f.Decorators {
		if handlerDecRe.MatchString(strings.TrimSpace(d)) {
			return true
		}
	}
	return false
}

// alternatives marks fns as "one of these runs": maybe targets sharing a group,
// with the most likely one preferred (see preference).
func (p *project) alternatives(svc *discover.Service, iface, name string, fns []*ir.Func, note string) []target {
	out := maybe(fns, note)
	if len(fns) < 2 {
		return out // a single candidate has no alternatives
	}
	group := iface + "." + name
	best, bestScore := 0, -1<<30
	for i, f := range fns {
		if s := p.preference(svc, iface, f.Class); s > bestScore {
			best, bestScore = i, s
		}
	}
	for i := range out {
		out[i].alt = group
		out[i].preferred = i == best
		if iface != "" {
			out[i].when = p.when(svc, iface, fns[i].Class)
		}
	}
	return out
}

// goPackageFiles: a Go package is a directory; an import path ends with it.
func goPackageFiles(svc *discover.Service, source string) []*ir.File {
	segs := strings.Split(source, "/")
	for i := range segs { // longest suffix first: shop/store, then store
		suffix := strings.Join(segs[i:], "/")
		var out []*ir.File
		for _, f := range svc.Files {
			dir := path.Dir(f.Rel)
			if dir == suffix || strings.HasSuffix(dir, "/"+suffix) {
				out = append(out, f)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// rustModuleFiles: crate::store::save -> store.rs or store/mod.rs (the last
// segment may be an item in the module rather than the module).
func rustModuleFiles(svc *discover.Service, from *ir.File, source string) []*ir.File {
	src := strings.Trim(strings.Split(source, "{")[0], ": ")
	segs := strings.Split(src, "::")
	base := ""
	switch segs[0] {
	case "crate":
		segs = segs[1:]
	case "self":
		base, segs = path.Dir(from.Rel), segs[1:]
	case "super":
		base, segs = path.Dir(path.Dir(from.Rel)), segs[1:]
	}
	for n := len(segs); n >= 1; n-- {
		want := path.Join(append([]string{base}, segs[:n]...)...)
		var out []*ir.File
		for _, f := range svc.Files {
			rel := strings.TrimSuffix(f.Rel, ".rs")
			if rel == want || strings.HasSuffix(rel, "/"+want) || strings.HasSuffix(rel, "/"+want+"/mod") || rel == want+"/mod" {
				out = append(out, f)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// pick chooses among overloads the one whose parameter count fits the call
// (optional parameters make this approximate), falling back to the first.
func pick(fns []*ir.Func, argc int) *ir.Func {
	for _, f := range fns {
		if len(f.Params) == argc {
			return f
		}
	}
	for _, f := range fns {
		if len(f.Params) > argc {
			return f
		}
	}
	return fns[0]
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func startsUpper(s string) bool { return s != "" && s[0] >= 'A' && s[0] <= 'Z' }

func certain(fns []*ir.Func) []target {
	out := make([]target, len(fns))
	for i, f := range fns {
		out[i] = target{fn: f}
	}
	return out
}

func maybe(fns []*ir.Func, note string) []target {
	out := make([]target, len(fns))
	for i, f := range fns {
		out[i] = target{fn: f, maybe: true, note: note}
	}
	return out
}

// method looks a method up on a class and its base classes.
func (p *project) method(svc *discover.Service, class, name string, depth, argc int) []target {
	if depth > 6 {
		return nil
	}
	if fns := p.methods[svc][class][name]; len(fns) > 0 {
		return certain([]*ir.Func{pick(fns, argc)})
	}
	for _, c := range p.classes[svc][class] {
		for _, b := range c.Bases {
			if t := p.method(svc, b, name, depth+1, argc); len(t) > 0 {
				return t
			}
		}
	}
	return nil
}

// dispatch resolves a call on a value of type typ. Calls through an interface
// with several implementations become "maybe" edges to each of them.
func (p *project) dispatch(svc *discover.Service, typ, name string, argc int) []target {
	if t := p.method(svc, typ, name, 0, argc); len(t) > 0 {
		return t
	}
	var fns []*ir.Func
	var walk func(string, int)
	walk = func(base string, depth int) {
		if depth > 4 {
			return
		}
		for _, sub := range p.impls[svc][base] {
			if m := p.methods[svc][sub][name]; len(m) > 0 {
				fns = append(fns, pick(m, argc))
			}
			walk(sub, depth+1)
		}
	}
	walk(typ, 0)
	switch {
	case len(fns) == 1:
		return certain(fns)
	case len(fns) > 1:
		return p.alternatives(svc, typ, name, fns, "dynamic dispatch on "+typ+": one of "+itoa(len(fns))+" implementations")
	}
	return nil
}

// imported resolves a name brought in by an import statement.
func (p *project) imported(file *ir.File, name string) []*ir.Func {
	for _, im := range file.Imports {
		orig, ok := im.Names[name]
		if !ok {
			continue
		}
		if orig == "default" {
			orig = name
		}
		for _, tf := range p.filesFor(file, im.Source) {
			if fns := p.topFns[tf][orig]; len(fns) > 0 {
				return fns
			}
		}
	}
	return nil
}

// filesFor maps an import source to files in the same service.
func (p *project) filesFor(from *ir.File, source string) []*ir.File {
	svc := p.svcOf[from]
	switch from.Lang {
	case lang.Go:
		return goPackageFiles(svc, source)
	case lang.Rust:
		return rustModuleFiles(svc, from, source)
	case lang.Dart:
		source = strings.TrimPrefix(source, "package:")
		if i := strings.Index(source, "/"); i > 0 && !strings.HasPrefix(source, ".") && !strings.HasSuffix(source[:i], ".dart") {
			source = "lib/" + source[i+1:] // package:app/x.dart is lib/x.dart in app
		} else if !strings.HasPrefix(source, ".") {
			source = "./" + source // a path relative to this file
		}
	}
	var want string
	switch {
	case strings.HasPrefix(source, "."):
		if strings.HasPrefix(source, "./") || strings.HasPrefix(source, "../") {
			want = path.Clean(path.Join(path.Dir(from.Rel), source))
		} else { // Python relative import: from .repo import x
			dots := len(source) - len(strings.TrimLeft(source, "."))
			dir := path.Dir(from.Rel)
			for i := 1; i < dots; i++ {
				dir = path.Dir(dir)
			}
			want = path.Join(dir, strings.ReplaceAll(strings.TrimLeft(source, "."), ".", "/"))
		}
	case strings.Contains(source, "/"):
		want = source
	default:
		want = strings.ReplaceAll(source, ".", "/")
	}
	want = strings.TrimSuffix(want, path.Ext(want))
	var out []*ir.File
	for _, f := range svc.Files {
		rel := strings.TrimSuffix(f.Rel, path.Ext(f.Rel))
		if rel == want || strings.HasSuffix(rel, "/"+want) || rel == want+"/index" || strings.HasSuffix(rel, "/"+want+"/__init__") {
			out = append(out, f)
		}
	}
	return out
}

func itoa(n int) string { return strconv.Itoa(n) }
