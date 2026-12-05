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
	trivialRe   = regexp.MustCompile(`^(__init__|__repr__|__str__|__eq__|__hash__|constructor|toString|equals|hashCode|ToString|Equals|GetHashCode|get\w*|set\w*|is\w*|Get\w*|Set\w*)$`)
)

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
	methods := 0
	for _, fn := range f.Funcs {
		if fn.Class == c.Name && !trivialRe.MatchString(fn.Name) && fn.Name != c.Name {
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
	add := func(from, to, kind, field string) {
		if from == "" || to == "" || from == to {
			return
		}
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
		var nameRe *regexp.Regexp
		if len(modelNames) > 0 {
			quoted := make([]string, len(modelNames))
			for i, n := range modelNames {
				quoted[i] = regexp.QuoteMeta(n)
			}
			nameRe = regexp.MustCompile(`\b(` + strings.Join(quoted, "|") + `)(?:e?s)?\b`)
		}

		for _, f := range s.Files {
			// Models that contain other models.
			for _, c := range f.Classes {
				from := model(c.Name)
				if from == "" || nameRe == nil {
					continue
				}
				for field, raw := range c.FieldRaw {
					for _, m := range nameRe.FindAllStringSubmatch(raw, -1) {
						add(from, model(m[1]), "has", field)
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
				used := map[string]bool{}
				for k := range refs {
					if strings.HasPrefix(k, from+"|") {
						used[strings.Split(k, "|")[1]] = true
					}
				}
				if nameRe != nil {
					for _, c := range fn.Calls {
						for _, m := range nameRe.FindAllStringSubmatch(c.Recv+" "+c.AllText, -1) {
							add(from, model(m[1]), "uses", "")
							used[model(m[1])] = true
						}
					}
				}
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
