// Package ir is the language-neutral model the extractor produces from a
// syntax tree and the analyzer turns into graph.json.
package ir

import "github.com/Ensamv4rg/codeblocks/scanner/internal/lang"

type File struct {
	// Facts about the whole file worked out during analysis (a timeout or breaker
	// configured anywhere in it), so they're computed once, not per call.
	Memo map[string]int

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
	// Module-level HTTP clients and their base URL expression.
	ClientBase map[string]string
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
	// The method that assigned each Consts entry (nil for initialisers), so its
	// parameters can be followed back to the callers.
	ConstFn map[string]*Func
	// HTTP clients held in fields and their base URL expression (_http.BaseAddress = ...).
	ClientBase map[string]string
	// Go interfaces: the methods a type must have to implement it (Go never says so).
	Methods []string
}

// Flow: Targets = an expression using Uses, after the first At calls.
type Flow struct {
	At      int
	Targets []string
	Uses    []string
}

// New is an object construction: new T(args) { Member = value }.
type New struct {
	Type string
	Args []string
	Init map[string]string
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
	Returns    []string          // expressions returned
	RetType    string            // declared return type, if any (Task<T> unwrapped)
	Self       string            // Go: the receiver variable (s in func (s *Server) ...)
	News       []New             // objects constructed
	Flows      []Flow            // assignments, in order, for dataflow between calls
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
	// Dataflow, for step dependencies between calls:
	Uses     []string // variables read by the receiver and arguments
	CondUses []string // variables in the conditions of the branches around the call
	Assigns  []string // variables the result is assigned to
	Parent   *Call    // the call this one is an argument of (its result feeds the parent)
	Group    string   // calls started together (Promise.all, gather, WhenAll)
	// Part of a database query built by an outer call (EF Core: .Where(...) in
	// _db.Orders.Where(...).ToListAsync()): translated to SQL, not run on its own.
	InQuery bool
}
