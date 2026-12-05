// Package ir is the language-neutral model the extractor produces from a
// syntax tree and the analyzer turns into graph.json.
package ir

import "github.com/Ensamv4rg/codeblocks/scanner/internal/lang"

type File struct {
	Path    string // absolute
	Rel     string // relative to the repo root, forward slashes
	Lang    lang.ID
	Text    string
	Imports []*Import
	Classes []*Class
	Funcs   []*Func
	// Module-level variables with a known type, e.g. `const redis = new Redis()`.
	Vars map[string]string
	// Route registrations whose handler is a named function, e.g. app.post('/x', handler).
	RouteRefs []RouteRef
	// Module-level values: name -> expression text (BASE_URL = os.environ["X"]).
	Consts map[string]string
	// Assignments to members anywhere in the file, e.g. object initialisers
	// (new Options { SiteUrl = "..." }): member name -> expressions.
	MemberAssigns map[string][]string
}

type Import struct {
	Source string
	// Local name -> name exported by Source (`from a import b as c` gives c -> b).
	Names map[string]string
	// Local alias for the whole module (`import a as m`, `import * as m`, `const m = require('a')`).
	Alias string
}

type Class struct {
	Name       string
	Line       int
	Bases      []string
	Fields     map[string]string // field name -> type
	Decorators []string
	Interface  bool
	// Field/property initialisers and assignments: name -> expression text.
	Consts map[string]string
	// Declared fields in source order, with the type as written (List<OrderLine>).
	FieldOrder []string
	FieldRaw   map[string]string
}

// Access is obj.field inside a function (order.total, self.repo).
type Access struct {
	Obj, Field string
	Write      bool
}

type RouteRef struct {
	Method, Path, Handler string
}

type Func struct {
	Name       string
	Class      string // "" for top-level functions
	Line       int
	Decorators []string
	Vars       map[string]string // params and locals -> type
	Params     []string          // parameter names in order (without self/this)
	Consts     map[string]string // local variables -> the expression assigned
	Accesses   []Access          // member reads/writes on variables and fields
	Creates    []string          // types constructed (new Order(...), Order(...))
	Calls      []*Call
	Loops      []Cost // cost multiplier inside each loop body
	Unknown    []string
	// Set for handlers created from an inline route registration, e.g. app.get('/x', (req, res) => ...).
	RouteMethod, RoutePath string
	Consumes               []string // queue topics subscribed to inside this function
	File                   *File
}

type Call struct {
	Name     string
	Recv     string // receiver expression, "" for a plain call
	Args     []string
	Strings  []string   // string literals in the first argument
	ArgStrs  [][]string // string literals in each argument
	AllText  string     // full argument list text
	Mult     Cost       // product of the loops around the call
	Fallback bool       // inside a try whose handler swallows the error
	Line     int
	Callback bool // has an inline function argument (map/forEach/filter...)
	// Inside an if/else, switch case, ternary or catch: it may not run on every request.
	Conditional bool
	// Id of the return statement the call is part of (0 if none). Recursive calls
	// returned from different statements are alternatives: only one runs.
	ReturnID uintptr
}
