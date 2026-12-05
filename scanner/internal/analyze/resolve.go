// Package analyze turns extracted files into graph.json: it resolves calls,
// finds routes and links to databases, caches, queues and external APIs, and
// works out each function's complexity.
package analyze

import (
	"path"
	"strconv"
	"strings"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/discover"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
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
	}
	return p
}

type target struct {
	fn    *ir.Func
	maybe bool
	note  string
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
			return maybe(fns, "several functions with this name"), ""
		}
		return nil, ""
	}

	parts := strings.Split(c.Recv, ".")
	root := parts[0]
	typeOf := func(name string) string {
		if t := f.Vars[name]; t != "" {
			return t
		}
		if cls != nil {
			if t := cls.Fields[name]; t != "" {
				return t
			}
		}
		return file.Vars[name]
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
	if root == "self" || root == "this" || genericNames[c.Name] || len(c.Name) < 4 || startsUpper(root) || root == "super()" || len(parts) > 2 {
		return nil, ""
	}
	if fns := p.byName[svc][c.Name]; len(fns) >= 1 && len(fns) <= 3 {
		return maybe(fns, "receiver type unknown; matched by method name"), ""
	}
	return nil, ""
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
		return maybe(fns, "dynamic dispatch on "+typ+": one of "+itoa(len(fns))+" implementations")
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
