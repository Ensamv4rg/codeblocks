package analyze

import (
	"regexp"
	"sort"
	"strings"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/discover"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/graph"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/lang"
)

// Data models: entities, DTOs, dataclasses, pydantic/Django/SQLAlchemy models,
// records, TypeScript interfaces. They carry no traffic, but changing one
// affects every function that reads, writes or builds it.

var (
	modelMarkRe = regexp.MustCompile(`(?i)@(entity|table|document|embeddable|data|dataclass|value|record)\b|\[\s*(table|keyless|owned)\b|` +
		`\b(basemodel|sqlmodel|declarativebase|declarative_base|typeddict|namedtuple|schema|document|entity|record)\b|models\.model\b|^model$|^base$`)
	modelNameRe = regexp.MustCompile(`(Dto|DTO|Model|Entity|Request|Response|Record|Payload|Schema|Vm|ViewModel|Options|Settings|Command|Event|Message)$`)
	trivialRe   = regexp.MustCompile(`^(__init__|__repr__|__str__|__eq__|__hash__|constructor|toString|equals|hashCode|ToString|Equals|GetHashCode)$`)
	accessorRe  = regexp.MustCompile(`^(get|set|is|Get|Set|Is)[A-Z_]?\w*$`)
	// A field holding something the class uses rather than data it carries:
	// IOrderService, ILogger<T>, OrderRepository, HttpClient, DbContext...
	depTypeRe = regexp.MustCompile(`^I[A-Z]\w*|(Service|Repository|Repo|Client|Logger|Mapper|Context|Factory|Provider|Manager|Handler|Gateway|Cache|Publisher|Sender|Bus|Hub|Store)(<.*>)?$`)
	// Interfaces that hold data, not collaborators: IEnumerable<Order>, IFormFile...
	dataInterfaceRe = regexp.MustCompile(`^I(Enumerable|AsyncEnumerable|List|Collection|ReadOnly\w*|Dictionary|Set|Queryable|Grouping|FormFile|FormFileCollection|PAddress)\b`)
)

// trivialMethod: methods that don't make a class "code": constructors, equality,
// and accessors (getName(), isEmpty()) that call nothing. A method named
// GetAccount that calls a service, or handles a route, is real behaviour.
func trivialMethod(fn *ir.Func) bool {
	if trivialRe.MatchString(fn.Name) {
		return true
	}
	if !accessorRe.MatchString(fn.Name) || fn.RoutePath != "" {
		return false
	}
	for _, d := range fn.Decorators {
		if strings.HasPrefix(strings.TrimLeft(d, "@["), "Http") || strings.Contains(d, "Mapping") {
			return false
		}
	}
	return len(fn.Calls) == 0
}

// mostlyDependencies: a class whose fields are mostly injected collaborators is
// code wired to services (a controller, a service), not data.
func mostlyDependencies(c *ir.Class) bool {
	deps, total := 0, 0
	for name, t := range c.Fields {
		if raw := c.FieldRaw[name]; raw != "" {
			t = raw
		}
		total++
		if t = strings.TrimSpace(t); depTypeRe.MatchString(t) && !dataInterfaceRe.MatchString(t) {
			deps++
		}
	}
	return total > 0 && deps*2 >= total
}

func modelKey(s *discover.Service, name string) string { return s.Name + "/" + name }

// isModel decides whether a class is mostly data.
func (b *builder) isModel(f *ir.File, c *ir.Class) bool {
	fields := len(c.FieldOrder)
	if fields == 0 {
		fields = len(c.Fields)
	}
	if fields == 0 {
		return false
	}
	marks := strings.Join(c.Decorators, " ") + " " + strings.Join(c.Bases, " ")
	for _, base := range c.Bases {
		if modelMarkRe.MatchString(strings.ToLower(base)) {
			return true
		}
	}
	if modelMarkRe.MatchString(marks) {
		return true
	}
	if c.Interface && (f.Lang == lang.TypeScript) {
		return true // interface Order { id: string; total: number }
	}
	if mostlyDependencies(c) {
		return false
	}
	methods := 0
	for _, fn := range f.Funcs {
		if fn.Class == c.Name && !trivialMethod(fn) && fn.Name != c.Name {
			methods++
		}
	}
	if methods == 0 && (fields >= 2 || modelNameRe.MatchString(c.Name)) {
		return true
	}
	return methods <= 1 && modelNameRe.MatchString(c.Name) && fields >= 2
}

func (b *builder) hasModels(f *ir.File) bool {
	for _, c := range f.Classes {
		if b.isModel(f, c) {
			return true
		}
	}
	return false
}

func fieldsOf(c *ir.Class) []graph.Field {
	var out []graph.Field
	names := c.FieldOrder
	if len(names) == 0 {
		for n := range c.Fields {
			names = append(names, n)
		}
		sort.Strings(names)
	}
	for _, n := range names {
		t := c.FieldRaw[n]
		if t == "" {
			t = c.Fields[n]
		}
		if len(t) > 60 {
			t = t[:57] + "…"
		}
		out = append(out, graph.Field{Name: n, Type: t})
	}
	return out
}

type refAgg struct {
	ref    graph.Ref
	fields map[string]bool
}

// modelRefs records which functions and models depend on each model.
func (b *builder) modelRefs() {
	refs := map[string]*refAgg{}
	usedBy := map[string]map[string]bool{} // from -> models it refers to
	add := func(from, to, kind, field string) {
		if from == "" || to == "" || from == to {
			return
		}
		if usedBy[from] == nil {
			usedBy[from] = map[string]bool{}
		}
		usedBy[from][to] = true
		k := from + "|" + to + "|" + kind
		r := refs[k]
		if r == nil {
			r = &refAgg{ref: graph.Ref{From: from, To: to, Kind: kind}, fields: map[string]bool{}}
			refs[k] = r
		}
		if field != "" {
			r.fields[field] = true
		}
	}

	for _, s := range b.p.services {
		model := func(typ string) string {
			if typ == "" {
				return ""
			}
			return b.modelID[modelKey(s, typ)]
		}
		var modelNames []string
		for k := range b.modelID {
			if strings.HasPrefix(k, s.Name+"/") {
				modelNames = append(modelNames, strings.TrimPrefix(k, s.Name+"/"))
			}
		}
		// Model names mentioned in some text: Order, Orders, Addresses. A map lookup
		// per identifier - one regex alternating over hundreds of names is far slower.
		// A word can name two models: "Orders" can be a model of its own and the plural
		// of Order (_db.Orders). Nothing in the name says which, so both count.
		names := map[string][]string{}
		for _, n := range modelNames {
			for _, w := range []string{n, n + "s", n + "es"} {
				names[w] = append(names[w], n)
			}
		}
		mentions := func(text string) []string {
			if len(names) == 0 {
				return nil
			}
			var out []string
			for _, id := range identifiers(text) {
				out = append(out, names[id]...)
			}
			return out
		}

		for _, f := range s.Files {
			// Models that contain other models.
			for _, c := range f.Classes {
				from := model(c.Name)
				if from == "" {
					continue
				}
				for field, raw := range c.FieldRaw {
					for _, n := range mentions(raw) {
						add(from, model(n), "has", field)
					}
				}
			}
			for _, fn := range f.Funcs {
				from := b.fnID[fn]
				cls := b.p.classOf[fn]
				typeOf := func(obj string) string {
					if strings.HasPrefix(obj, "self.") || strings.HasPrefix(obj, "this.") {
						if cls != nil {
							return cls.Fields[strings.SplitN(obj, ".", 2)[1]]
						}
						return ""
					}
					if t := fn.Vars[obj]; t != "" {
						return t
					}
					if cls != nil {
						if t := cls.Fields[obj]; t != "" {
							return t
						}
					}
					return f.Vars[obj]
				}
				for _, typ := range fn.Vars {
					add(from, model(typ), "uses", "")
				}
				for _, typ := range fn.Creates {
					add(from, model(typ), "creates", "")
				}
				var untyped []ir.Access
				for _, a := range fn.Accesses {
					if a.Obj == "self" || a.Obj == "this" {
						continue
					}
					to := model(typeOf(a.Obj))
					if to == "" {
						untyped = append(untyped, a)
						continue
					}
					kind := "reads"
					if a.Write {
						kind = "writes"
					}
					add(from, to, kind, a.Field)
				}
				// Queries and other mentions: session.query(Order), Order.objects, _db.Orders, Set<Order>()
				for _, c := range fn.Calls {
					for _, n := range mentions(c.Recv + " " + c.AllText) {
						add(from, model(n), "uses", "")
					}
				}
				used := usedBy[from]
				// Untyped lambda parameters (t => t.User, lambda o: o.total): if exactly one
				// model this function works with has that field, it's that model's field.
				for _, a := range untyped {
					owner := ""
					for mid := range used {
						if b.modelHasField(mid, a.Field) {
							if owner != "" {
								owner = ""
								break
							}
							owner = mid
						}
					}
					if owner != "" {
						kind := "reads"
						if a.Write {
							kind = "writes"
						}
						add(from, owner, kind, a.Field)
					}
				}
			}
		}
	}

	// Drop "uses" where a more specific relation exists.
	for k, r := range refs {
		if r.ref.Kind != "uses" {
			continue
		}
		for _, kind := range []string{"reads", "writes", "creates"} {
			if refs[r.ref.From+"|"+r.ref.To+"|"+kind] != nil {
				delete(refs, k)
				break
			}
		}
	}
	for _, r := range refs {
		for f := range r.fields {
			r.ref.Fields = append(r.ref.Fields, f)
		}
		sort.Strings(r.ref.Fields)
		b.g.Refs = append(b.g.Refs, r.ref)
	}
	sort.Slice(b.g.Refs, func(i, j int) bool {
		if b.g.Refs[i].To != b.g.Refs[j].To {
			return b.g.Refs[i].To < b.g.Refs[j].To
		}
		return b.g.Refs[i].From < b.g.Refs[j].From
	})
	b.stats.Models = len(b.modelID)
}

// identifiers splits text into the identifiers it contains.
func identifiers(s string) []string {
	var out []string
	start := -1
	for i := 0; i <= len(s); i++ {
		word := i < len(s) && (s[i] == '_' || s[i] >= '0' && s[i] <= '9' || s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z' || s[i] >= 0x80)
		switch {
		case word && start < 0:
			start = i
		case !word && start >= 0:
			if s[start] < '0' || s[start] > '9' {
				out = append(out, s[start:i])
			}
			start = -1
		}
	}
	return out
}

func (b *builder) modelHasField(id, field string) bool {
	n := b.nodes[id]
	if n == nil {
		return false
	}
	for _, f := range n.Fields {
		if f.Name == field {
			return true
		}
	}
	return false
}
