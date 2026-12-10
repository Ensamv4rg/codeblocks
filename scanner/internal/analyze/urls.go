package analyze

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/discover"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
)

// urlTarget is where an HTTP call goes, as far as the code and config say.
type urlTarget struct {
	host     string // api.stripe.com
	key      string // the env/config key it came from, e.g. PAYMENTS_URL
	relative bool   // a path with no host: the client's base address decides
	// The named source the URL comes from (Settings.payments_url, PaymentsClient._http,
	// config.BASE_URL), even when its value can't be known. Calls sharing it reach the
	// same service.
	symbol string
	base   bool // the symbol is where the client's base address comes from
}

func (t urlTarget) found() bool { return t.host != "" || t.key != "" }

// named returns r if it found a value or a deeper source, else the source sym.
func named(sym string, r urlTarget) urlTarget {
	if r.found() || r.symbol != "" {
		return r
	}
	return urlTarget{symbol: sym, relative: r.relative} // Paths.login = '/Auth/Login' is still a path
}

var (
	absURLRe     = regexp.MustCompile(`(?i)\b(?:https?|wss?)://(?:[^/\s"'@{}]+@)?([a-z0-9][a-z0-9.-]*[a-z0-9])(?::\d+)?`)
	leadAbsRe    = regexp.MustCompile(`^(?i)(?:https?|wss?)://`)
	quoteRe      = regexp.MustCompile("^(?:[rRbBfFuU]{1,2}|\\$@?|@\\$?)?(\"\"\"|'''|\"|'|`)")
	chainRe      = regexp.MustCompile(`^[A-Za-z_$][\w$]*(?:(?:\?\.|!\.|\.|->|::)[A-Za-z_$][\w$]*|\((?:[^()]|\([^()]*\))*\)|\[[^\]]*\])*`)
	strOpRe      = regexp.MustCompile(`(?:\?\.|\.)(?:rstrip|lstrip|strip|TrimEnd|TrimStart|Trim|trim|trimEnd|trimStart|ToString|toString|lower|upper|ToLower|ToLowerInvariant|replace|Replace|removesuffix|AbsoluteUri|OriginalString)(?:\((?:[^()]|\([^()]*\))*\))?$`)
	formatCallRe = regexp.MustCompile(`(?s)^(?:fmt\.Sprintf|format!?|String\.format|string\.Format)\s*\((.*)\)$`)
	formatLeadRe = regexp.MustCompile(`^(?:%[sv]|\{(\w*)\})`)
	uriFuncRe    = regexp.MustCompile(`(?s)^(?:Uri\.|url\.|Url::)(parse|tryParse|Parse|ParseRequestURI|https|http)\s*\((.*)\)$`)
	dartInterpRe = regexp.MustCompile(`^\$([A-Za-z_]\w*(?:\.[A-Za-z_]\w*)*)`)
	urlCtorRe    = regexp.MustCompile(`^new\s+(?:System\.)?(Uri|URI|URL|HttpRequestMessage|Request|HttpGet|HttpPost|HttpPut|HttpDelete)\s*\((.*)\)\s*(?:\{[\s\S]*\})?$`)
	baseKwRe     = regexp.MustCompile(`(?i)\b(?:base_url|baseURL|baseUrl|BaseAddress)\s*[:=]\s*(?:new\s+Uri\(\s*)?([^,}\n]+?)\s*\)?\s*(?:[,}\n]|$)`)
	httpModule   = map[string]bool{"requests": true, "httpx": true, "axios": true, "fetch": true, "http": true, "https": true, "urllib": true, "got": true, "aiohttp": true, "ky": true, "superagent": true, "cpr": true}
	urlNameRe    = regexp.MustCompile(`(?i)url|uri|endpoint|address|target`)
	// Environment and configuration lookups; group 1 is the key.
	configKeyRes = []*regexp.Regexp{
		regexp.MustCompile(`os\.environ(?:\.get)?\s*[\[(]\s*["']([\w.:-]+)`),
		regexp.MustCompile(`os\.getenv\(\s*["']([\w.:-]+)`),
		regexp.MustCompile(`process\.env\.([A-Za-z_]\w*)`),
		regexp.MustCompile(`process\.env\[\s*["']([\w.:-]+)`),
		regexp.MustCompile(`import\.meta\.env\.([A-Za-z_]\w*)`),
		regexp.MustCompile(`Environment\.GetEnvironmentVariable\(\s*"([\w.:-]+)`),
		regexp.MustCompile(`System\.getenv\(\s*"([\w.:-]+)`),
		regexp.MustCompile(`\bgetenv\(\s*"([\w.:-]+)`),
		regexp.MustCompile(`\bos\.(?:Getenv|LookupEnv)\(\s*"([\w.:-]+)`),              // Go
		regexp.MustCompile(`\benv::var(?:_os)?\(\s*"([\w.:-]+)`),                      // Rust
		regexp.MustCompile(`\benv!\(\s*"([\w.:-]+)`),                                  // Rust, at build time
		regexp.MustCompile(`(?:String|bool|int)\.fromEnvironment\(\s*['"]([\w.:-]+)`), // Dart --dart-define
		regexp.MustCompile(`dotenv\.(?:env\[|get\()\s*['"]([\w.:-]+)`),                // Dart flutter_dotenv
		regexp.MustCompile(`viper\.GetString\(\s*"([\w.:-]+)`),                        // Go viper
		regexp.MustCompile(`GetValue<[^>]*>\(\s*"([\w.:-]+)`),
		regexp.MustCompile(`@Value\(\s*"\$\{([\w.:-]+)`),
		regexp.MustCompile(`(?i)\b(?:_?config(?:uration)?|settings|cfg|conf|env|c)\s*\[\s*["']([\w.:-]+)["']\s*\]`),
		regexp.MustCompile(`(?i)\b(?:_?config(?:uration)?|cfg|conf|env)\.get(?:String|Property)?\(\s*["']([\w.:-]+)`),
	}
)

// urlTarget resolves an HTTP call's destination deterministically: the URL
// argument is followed from its leading term (the base of "{base}/path" or
// base + "/x") through locals, parameters (bound at each call site), fields
// and the methods that assigned them, typed members (including dataclass
// defaults and construction arguments), method returns, constants and
// imports, and env/config keys. A relative URL takes the client's base
// address. Nothing is guessed from names elsewhere in the code.
func (p *project) urlTarget(fn *ir.Func, l *link, c *ir.Call) urlTarget {
	expr := l.expr
	if strings.TrimSpace(expr) == "" {
		expr = l.url
	}
	t := p.resolveExpr(fn, expr, 0)
	if t.found() {
		return t
	}
	best := t.symbol // the first named source seen, used if no value turns up
	if t.relative {
		// A path (Paths.login) names an endpoint, not a service: the wrapper's or
		// client's base address does. Keep the path's symbol only as a last resort.
		best = ""
	}
	keep := func(r urlTarget) {
		if best == "" && r.symbol != "" {
			best = r.symbol
		}
	}
	// Through a wrapper: its own URL expression may carry the base (f"{self.settings.api_base}{path}"),
	// unless it is just the path parameter.
	if l.clientFn != nil && l.wrapperURL != "" {
		lead := chainRe.FindString(cleanExpr(l.wrapperURL))
		if lead == "" || indexOf(l.clientFn.Params, lead) < 0 {
			if v, ok := l.clientFn.Consts[lead]; ok && indexOf(l.clientFn.Params, chainRe.FindString(leadOfString(v))) >= 0 {
				// url = path: the caller's argument decides
			} else if r := p.resolveExpr(l.clientFn, l.wrapperURL, 1); r.found() {
				return r
			} else {
				keep(r)
			}
		}
	}
	recvFn, recv := fn, ""
	if c != nil {
		recv = c.Recv
	}
	if l.clientFn != nil {
		recvFn, recv = l.clientFn, l.clientRecv // through a wrapper: its client's base address
	}
	if recv != "" {
		b := p.clientBase(recvFn, recv, 0)
		if b.found() {
			return b
		}
		// The client's base address names the service better than the variable holding the path.
		if b.base && b.symbol != "" {
			return b
		}
		if t.relative || best == "" {
			keep(b) // a relative path: the client is what identifies the service
		}
	}
	// The URL is often built in a local first: var url = $"{_o.SiteUrl}/x"; Http.SendAsync(req)
	if !t.relative {
		names := make([]string, 0, len(fn.Consts))
		for name := range fn.Consts {
			if urlNameRe.MatchString(name) {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		for _, name := range names {
			if r := p.resolveExpr(fn, fn.Consts[name], 1); r.found() {
				return r
			} else {
				keep(r)
			}
		}
	}
	if best == "" {
		best = t.symbol
	}
	return urlTarget{symbol: best, relative: t.relative}
}

func cleanExpr(e string) string {
	e = strings.TrimSpace(e)
	e = strings.TrimSuffix(e, ";")
	for _, p := range []string{"await ", "yield ", "return "} {
		e = strings.TrimPrefix(e, p)
	}
	for strings.HasPrefix(e, "(") && strings.HasSuffix(e, ")") && balanced(e[1:len(e)-1]) {
		e = strings.TrimSpace(e[1 : len(e)-1])
	}
	return e
}

func balanced(s string) bool {
	d := 0
	for _, r := range s {
		switch r {
		case '(':
			d++
		case ')':
			d--
			if d < 0 {
				return false
			}
		}
	}
	return d == 0
}

func (p *project) resolveExpr(fn *ir.Func, e string, depth int) urlTarget {
	e = cleanExpr(e)
	if os.Getenv("CODEBLOCKS_TRACE_URLS") != "" {
		fmt.Fprintf(os.Stderr, "%sexpr[%s.%s] %q\n", strings.Repeat("  ", depth), fn.Class, fn.Name, e)
	}
	if depth > 16 || e == "" || len(e) > 800 {
		return urlTarget{}
	}
	// An env/config lookup decides the value (a literal next to it is its default).
	for _, re := range configKeyRes {
		if m := re.FindStringSubmatch(e); m != nil {
			key := m[1]
			if v := p.configValue(fn, key); v != "" {
				if h := absURLRe.FindStringSubmatch(v); h != nil {
					return urlTarget{host: strings.ToLower(h[1]), key: key}
				}
			}
			if h := absURLRe.FindStringSubmatch(e); h != nil {
				return urlTarget{host: strings.ToLower(h[1]), key: key}
			}
			return urlTarget{key: key}
		}
	}
	// fmt.Sprintf("%s/items", base), format!("{}/items", self.base): the first
	// placeholder is the first argument after the format string.
	if m := formatCallRe.FindStringSubmatch(e); m != nil {
		args := splitArgs(m[1])
		if len(args) > 0 {
			f := strings.Trim(strings.TrimSpace(args[0]), "\"`")
			switch {
			case leadAbsRe.MatchString(f):
				if h := absURLRe.FindStringSubmatch(f); h != nil {
					return urlTarget{host: strings.ToLower(h[1])}
				}
			case formatLeadRe.MatchString(f):
				if named := formatLeadRe.FindStringSubmatch(f)[1]; named != "" {
					return p.resolveExpr(fn, named, depth+1) // format!("{base}/x")
				}
				if len(args) > 1 {
					return p.resolveExpr(fn, args[1], depth+1)
				}
			case strings.HasPrefix(f, "/"):
				return urlTarget{relative: true}
			}
		}
		return urlTarget{}
	}
	// Uri.parse(x) / Uri.https("host", "/path") / url.Parse(x) / Url::parse(x), maybe
	// followed by more calls: Uri.parse('$base/x').replace(queryParameters: q)
	if m := uriFuncRe.FindStringSubmatch(e); m != nil {
		open := strings.Index(e, "(")
		if end := matchParen(e, open); end > open {
			m[2] = e[open+1 : end]
		}
		args := splitArgs(m[2])
		if len(args) == 0 {
			return urlTarget{}
		}
		if m[1] == "https" || m[1] == "http" { // Dart Uri.https(authority, path)
			if host := strings.Trim(strings.TrimSpace(args[0]), "'\""); host != "" && !strings.ContainsAny(host, "$({") {
				return urlTarget{host: strings.ToLower(host)}
			}
		}
		return p.resolveExpr(fn, args[0], depth+1)
	}
	// new Uri(x) / new HttpRequestMessage(method, url): the URL argument.
	if m := urlCtorRe.FindStringSubmatch(e); m != nil {
		for _, a := range splitArgs(m[2]) {
			if strings.Contains(a, "HttpMethod.") || strings.Contains(a, "UriKind") {
				continue
			}
			if r := p.resolveExpr(fn, a, depth+1); r.found() || r.relative {
				return r
			}
		}
		return urlTarget{}
	}
	if q := quoteRe.FindStringSubmatch(e); q != nil {
		body := e[len(q[0]):]
		switch {
		case leadAbsRe.MatchString(body):
			if h := absURLRe.FindStringSubmatch(body); h != nil {
				return urlTarget{host: strings.ToLower(h[1])}
			}
		case dartInterpRe.MatchString(body): // Dart '$base/items'
			return p.resolveExpr(fn, dartInterpRe.FindStringSubmatch(body)[1], depth+1)
		case strings.HasPrefix(body, "${"), strings.HasPrefix(body, "{") && !strings.HasPrefix(body, "{{"):
			open := 1
			if strings.HasPrefix(body, "${") {
				open = 2
			}
			if end := matchBrace(body, open-1); end > 0 {
				inner := body[open:end]
				if i := strings.IndexAny(inner, ":!"); i > 0 && !strings.Contains(inner[:i], "(") && !strings.Contains(inner, "?.") && !strings.Contains(inner, "!.") {
					inner = inner[:i] // f"{x:>10}" format spec
				}
				return p.resolveExpr(fn, inner, depth+1)
			}
		default:
			return urlTarget{relative: true} // "/api/v1/x": the client's base address decides
		}
		return urlTarget{}
	}
	lead := chainRe.FindString(e)
	if lead == "" {
		return urlTarget{}
	}
	for strOpRe.MatchString(lead) {
		lead = strOpRe.ReplaceAllString(lead, "")
	}
	t := p.resolvePath(fn, lead, depth+1)
	if t.found() {
		return t
	}
	// x ?? "https://default", x or "https://..."
	if strings.ContainsAny(e, "?|") || strings.Contains(e, " or ") {
		if h := absURLRe.FindStringSubmatch(e); h != nil {
			return urlTarget{host: strings.ToLower(h[1]), symbol: t.symbol}
		}
	}
	return t
}

// matchParen returns the index of the parenthesis closing the one at i.
func matchParen(s string, i int) int {
	depth := 0
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

// matchBrace returns the index of the brace closing the one at i.
func matchBrace(s string, i int) int {
	d := 0
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '{':
			d++
		case '}':
			d--
			if d == 0 {
				return j
			}
		}
	}
	return -1
}

// splitArgs splits an argument list at top-level commas.
func splitArgs(s string) []string {
	var out []string
	d, start := 0, 0
	inStr := byte(0)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inStr != 0 {
			if ch == inStr && (i == 0 || s[i-1] != '\\') {
				inStr = 0
			}
			continue
		}
		switch ch {
		case '"', '\'', '`':
			inStr = ch
		case '(', '[', '{':
			d++
		case ')', ']', '}':
			d--
		case ',':
			if d == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if rest := strings.TrimSpace(s[start:]); rest != "" {
		out = append(out, rest)
	}
	return out
}

var callTailRe = regexp.MustCompile(`^(.*?)(?:\.|::|->)?([A-Za-z_$][\w$]*)\((.*)\)$`)

// resolvePath follows a name or member chain to the value it holds.
func (p *project) resolvePath(fn *ir.Func, term string, depth int) urlTarget {
	if os.Getenv("CODEBLOCKS_TRACE_URLS") != "" {
		fmt.Fprintf(os.Stderr, "%spath[%s.%s] %q\n", strings.Repeat("  ", depth), fn.Class, fn.Name, term)
	}
	if depth > 16 {
		return urlTarget{}
	}
	svc := p.svcOf[fn.File]
	owner := func(class string) string { // Class, or the module for top-level code
		if class != "" {
			return class
		}
		return strings.TrimSuffix(path.Base(fn.File.Rel), path.Ext(fn.File.Rel))
	}
	// A method call: follow what it returns. self._url("x"), BuildUrl(), settings.api_url()
	if strings.HasSuffix(term, ")") {
		if m := callTailRe.FindStringSubmatch(term); m != nil {
			recv := strings.TrimRight(strings.TrimSpace(m[1]), ".:->")
			methods := p.methodsFor(fn, recv, m[2])
			var best urlTarget
			for _, method := range methods {
				for _, ret := range method.Returns {
					r := p.resolveExpr(method, ret, depth+1)
					if r.found() {
						return r
					}
					if best.symbol == "" {
						best = r
					}
				}
			}
			if len(methods) > 0 {
				return named(owner(methods[0].Class)+"."+m[2]+"()", best)
			}
		}
		return urlTarget{}
	}
	segs := strings.Split(normRecvPath(term), ".")
	if len(segs) == 1 {
		name := segs[0]
		if v, ok := fn.Consts[name]; ok {
			return p.resolveExpr(fn, v, depth+1) // a local: its value is the source
		}
		if i := indexOf(fn.Params, name); i >= 0 {
			return p.bindParam(fn, i, depth+1)
		}
		if fn.Class != "" {
			if r := p.classMember(fn, fn.Class, name, depth+1); r.found() || r.symbol != "" {
				return r
			}
		}
		if v, ok := fn.File.Consts[name]; ok {
			return named(owner("")+"."+name, p.resolveExpr(fn, v, depth+1))
		}
		for _, im := range fn.File.Imports {
			if orig, ok := im.Names[name]; ok {
				sym := strings.TrimLeft(im.Source, "./") + "." + orig
				for _, f := range p.filesFor(fn.File, im.Source) {
					if v, ok := f.Consts[orig]; ok && len(f.Funcs) > 0 {
						return named(sym, p.resolveExpr(f.Funcs[0], v, depth+1))
					} else if ok {
						return named(sym, p.resolveExpr(fn, v, depth+1))
					}
				}
				return urlTarget{symbol: sym}
			}
		}
		return urlTarget{}
	}
	member := segs[len(segs)-1]
	prefix := segs[:len(segs)-1]
	if (prefix[0] == "self" || prefix[0] == "this") && len(prefix) == 1 && fn.Class != "" {
		r := p.classMember(fn, fn.Class, member, depth+1)
		if !r.found() {
			// Set where the object is built: Feed { base: env::var("FEED_URL") }, &Server{base: b}
			if c := p.constructedMember(svc, fn.Class, member, depth+1); c.found() {
				return c
			}
		}
		return r
	}
	// module.CONSTANT via an import alias
	if len(prefix) == 1 {
		for _, im := range fn.File.Imports {
			if im.Alias == prefix[0] {
				sym := strings.TrimLeft(im.Source, "./") + "." + member
				for _, f := range p.filesFor(fn.File, im.Source) {
					if v, ok := f.Consts[member]; ok {
						return named(sym, p.resolveExpr(fn, v, depth+1))
					}
				}
				return urlTarget{symbol: sym}
			}
		}
	}
	if typ := p.typeOfChain(fn, prefix); typ != "" {
		r := p.classMember(fn, typ, member, depth+1)
		if r.found() {
			return r
		}
		if c := p.constructedMember(svc, typ, member, depth+1); c.found() {
			return c
		} else if r.symbol == "" || r.symbol == typ+"."+member {
			return named(typ+"."+member, c)
		}
		return r
	}
	// Unknown type: the expression itself still names the source (cfg.payments_url).
	if root := prefix[0]; root != "self" && root != "this" && indexOf(fn.Params, root) < 0 {
		return urlTarget{symbol: strings.Join(segs, ".")}
	}
	return urlTarget{}
}

func normRecvPath(s string) string {
	return strings.NewReplacer("?.", ".", "!.", ".", "->", ".", "::", ".").Replace(s)
}

// typeOfChain gives the declared type of a.b.c (self.settings -> Settings).
func (p *project) typeOfChain(fn *ir.Func, segs []string) string {
	svc := p.svcOf[fn.File]
	var typ string
	switch first := segs[0]; {
	case first == "self" || first == "this":
		typ = fn.Class
	case fn.Vars[first] != "":
		typ = fn.Vars[first]
	case p.classOf[fn] != nil && p.classOf[fn].Fields[first] != "":
		typ = p.classOf[fn].Fields[first]
	case fn.File.Vars[first] != "":
		typ = fn.File.Vars[first]
	case len(p.classes[svc][first]) > 0:
		typ = first // static: Settings.BaseUrl
	case fn.Consts[first] != "":
		typ = p.typeOfValue(fn, fn.Consts[first]) // settings = Settings.from_env()
	case fn.File.Consts[first] != "":
		typ = p.typeOfValue(fn, fn.File.Consts[first]) // module-level settings = Settings()
	default:
		typ = p.importedType(fn, first) // from config import settings
	}
	if typ == "" {
		return ""
	}
	for _, seg := range segs[1:] {
		next := ""
		for _, c := range p.classes[svc][typ] {
			if t := c.Fields[seg]; t != "" {
				next = t
			}
		}
		if next == "" {
			return ""
		}
		typ = next
	}
	return typ
}

// importedType is the type of a module-level object imported by name.
func (p *project) importedType(fn *ir.Func, name string) string {
	for _, im := range fn.File.Imports {
		orig, ok := im.Names[name]
		if !ok {
			continue
		}
		for _, f := range p.filesFor(fn.File, im.Source) {
			if t := f.Vars[orig]; t != "" {
				return t
			}
			if v, ok := f.Consts[orig]; ok {
				ctx := fn
				if len(f.Funcs) > 0 {
					ctx = f.Funcs[0]
				}
				if t := p.typeOfValue(ctx, v); t != "" {
					return t
				}
			}
		}
	}
	return ""
}

var ctorCallRe = regexp.MustCompile(`^(?:new\s+)?([A-Z][\w]*)(?:\s*<[^>]*>)?\s*(?:\.\s*([A-Za-z_]\w*)\s*)?\(`)

// typeOfValue infers the type an expression produces: T(...), new T(...), or a
// factory on the class (T.from_env(), T.Create()).
func (p *project) typeOfValue(fn *ir.Func, v string) string {
	m := ctorCallRe.FindStringSubmatch(cleanExpr(v))
	if m == nil {
		return ""
	}
	if len(p.classes[p.svcOf[fn.File]][m[1]]) > 0 {
		return m[1]
	}
	return ""
}

// leadOfString: for a string literal with an interpolation first, that interpolation.
func leadOfString(v string) string {
	v = cleanExpr(v)
	if q := quoteRe.FindStringSubmatch(v); q != nil {
		body := v[len(q[0]):]
		open := 1
		if strings.HasPrefix(body, "${") {
			open = 2
		}
		if strings.HasPrefix(body, "{") || open == 2 {
			if end := matchBrace(body, open-1); end > 0 {
				return body[open:end]
			}
		}
	}
	return v
}

// classMember: a field or property of class typ, as initialised or assigned
// (in the method that assigned it, so its parameters can be followed).
func (p *project) classMember(fn *ir.Func, typ, member string, depth int) urlTarget {
	svc := p.svcOf[fn.File]
	sym := typ + "." + member
	known := false
	var deeper urlTarget
	for _, c := range p.classes[svc][typ] {
		if _, isField := c.Fields[member]; isField {
			known = true
		}
		if v, ok := c.Consts[member]; ok {
			known = true
			if emptyValueRe.MatchString(strings.TrimSpace(v)) {
				continue // string BaseUrl { get; set; } = string.Empty: no value yet
			}
			ctx := c.ConstFn[member]
			if ctx == nil {
				ctx = p.anyMethod(svc, typ, fn)
			}
			r := p.resolveExpr(ctx, v, depth)
			if r.found() {
				return r
			}
			if deeper.symbol == "" {
				deeper = r
			}
		}
	}
	// A property or method with that name (Python @property, C# get => ...)
	for _, m := range p.methods[svc][typ][member] {
		known = true
		for _, ret := range m.Returns {
			r := p.resolveExpr(m, ret, depth)
			if r.found() {
				return r
			}
			if deeper.symbol == "" {
				deeper = r
			}
		}
	}
	if !known {
		return urlTarget{}
	}
	if !deeper.found() && deeper.symbol == "" {
		// An options class bound to a config section: Configure<PaymentSettings>(GetSection("Payments"))
		if section := p.sectionOf(svc, typ); section != "" {
			key := section + ":" + member
			if v := p.sectionValue(svc, section, member); v != "" {
				if h := absURLRe.FindStringSubmatch(v); h != nil {
					return urlTarget{host: strings.ToLower(h[1]), symbol: sym}
				}
			}
			return urlTarget{key: key, symbol: sym}
		}
	}
	return named(sym, deeper)
}

var emptyValueRe = regexp.MustCompile(`^(?:string\.Empty|String\.Empty|""|''|null|nil|None|undefined|default(?:!|\(\w*\))?|null!|new\(\)|str\(\))$`)

var (
	sectionBindRe = regexp.MustCompile(`(?:Configure|AddOptions|Bind)<\s*(\w+)\s*>\s*\(?[^;]{0,200}?(?:GetSection|BindConfiguration)\(\s*(?:"([^"]+)"|nameof\(\s*(\w+)\s*\))`)
	springPropsRe = regexp.MustCompile(`@ConfigurationProperties\(\s*(?:prefix\s*=\s*)?"([^"]+)"\s*\)[\s\S]{0,300}?class\s+(\w+)`)
)

// sectionOf is the config section an options class is bound to, if any.
func (p *project) sectionOf(svc *discover.Service, typ string) string {
	if p.sections == nil {
		p.sections = map[*discover.Service]map[string]string{}
	}
	m, ok := p.sections[svc]
	if !ok {
		m = map[string]string{}
		for _, f := range svc.Files {
			if !strings.Contains(f.Text, "GetSection") && !strings.Contains(f.Text, "BindConfiguration") && !strings.Contains(f.Text, "@ConfigurationProperties") {
				continue
			}
			for _, b := range sectionBindRe.FindAllStringSubmatch(f.Text, -1) {
				if b[2] != "" {
					m[b[1]] = b[2]
				} else {
					m[b[1]] = b[3]
				}
			}
			for _, b := range springPropsRe.FindAllStringSubmatch(f.Text, -1) {
				m[b[2]] = b[1]
			}
		}
		p.sections[svc] = m
	}
	return m[typ]
}

// sectionValue reads Section:Member from JSON ("Section": { "Member": "x" }),
// .env style (Section__Member=x) or properties (section.member=x) config.
func (p *project) sectionValue(svc *discover.Service, section, member string) string {
	qs, qm := regexp.QuoteMeta(section), regexp.QuoteMeta(member)
	res := []*regexp.Regexp{
		regexp.MustCompile(`"` + qs + `"\s*:\s*\{[^{}]*?"` + qm + `"\s*:\s*"([^"]*)"`),
		regexp.MustCompile(`(?mi)^\s*` + qs + `__` + qm + `\s*=\s*["']?([^"'\s]+)`),
		regexp.MustCompile(`(?mi)^\s*` + qs + `\.` + qm + `\s*[=:]\s*["']?([^"'\s]+)`),
	}
	for _, t := range []string{svc.ConfigText, p.rootCfg} {
		for _, re := range res {
			if m := re.FindStringSubmatch(t); m != nil && strings.TrimSpace(m[1]) != "" {
				return m[1]
			}
		}
	}
	return ""
}

func (p *project) anyMethod(svc *discover.Service, typ string, fallback *ir.Func) *ir.Func {
	for _, fns := range p.methods[svc][typ] {
		if len(fns) > 0 {
			return fns[0]
		}
	}
	return fallback
}

// constructedMember: the value a member gets where the object is built:
// Settings(api_base=...), cls(api_base=...), new Options { SiteUrl = ... }, or positionally.
func (p *project) constructedMember(svc *discover.Service, typ, member string, depth int) urlTarget {
	var order []string
	for _, c := range p.classes[svc][typ] {
		order = append(order, c.FieldOrder...)
	}
	pos := indexOf(order, member)
	for _, site := range p.constructs[svc][typ] {
		if v, ok := site.init[member]; ok {
			if r := p.resolveExpr(site.fn, v, depth); r.found() {
				return r
			}
			continue
		}
		if arg := argFor(site.args, member, pos); arg != "" {
			if r := p.resolveExpr(site.fn, arg, depth); r.found() {
				return r
			}
		}
	}
	return urlTarget{}
}

var kwArgSplitRe = regexp.MustCompile(`^\s*([A-Za-z_]\w*)\s*[=:]\s*([\s\S]+)$`)

// argFor picks the argument for a parameter: by keyword, else by position among positional arguments.
func argFor(args []string, name string, pos int) string {
	var positional []string
	for _, a := range args {
		if m := kwArgSplitRe.FindStringSubmatch(a); m != nil && !strings.Contains(m[1], "(") {
			if m[1] == name {
				return m[2]
			}
			continue
		}
		positional = append(positional, a)
	}
	if pos >= 0 && pos < len(positional) {
		return positional[pos]
	}
	return ""
}

// bindParam follows a parameter to the arguments passed at its call sites.
func (p *project) bindParam(fn *ir.Func, i int, depth int) urlTarget {
	name := fn.Params[i]
	var best urlTarget
	for n, site := range p.callers[fn] {
		if n >= 6 {
			break
		}
		if arg := argFor(site.args, name, i); arg != "" {
			r := p.resolveExpr(site.fn, arg, depth)
			if r.found() {
				return r
			}
			if best.symbol == "" {
				best = r
			}
		}
	}
	return best
}

// methodsFor finds the methods a call like recv.name(...) can reach.
func (p *project) methodsFor(fn *ir.Func, recv, name string) []*ir.Func {
	svc := p.svcOf[fn.File]
	if recv == "" || recv == "self" || recv == "this" {
		if fn.Class != "" {
			if fns := p.methods[svc][fn.Class][name]; len(fns) > 0 {
				return fns
			}
		}
		if fns := p.topFns[fn.File][name]; len(fns) > 0 {
			return fns
		}
		return p.imported(fn.File, name)
	}
	if typ := p.typeOfChain(fn, strings.Split(normRecvPath(recv), ".")); typ != "" {
		return p.methods[svc][typ][name]
	}
	return nil
}

// clientBase: the base address of the HTTP client a call is made on.
func (p *project) clientBase(fn *ir.Func, recv string, depth int) urlTarget {
	segs := strings.Split(normRecvPath(recv), ".")
	obj := segs[0]
	if (obj == "self" || obj == "this") && len(segs) > 1 {
		obj = segs[1]
	}
	if httpModule[strings.ToLower(obj)] {
		return urlTarget{}
	}
	svc := p.svcOf[fn.File]
	cls := p.classOf[fn]
	var best urlTarget
	keep := func(r urlTarget) {
		if best.symbol == "" && r.symbol != "" {
			best = r
			best.base = true
		}
	}
	// _http.BaseAddress = new Uri(x) / client.defaults.baseURL = x
	if cls != nil {
		for _, c := range p.classes[svc][cls.Name] {
			if v, ok := c.ClientBase[obj]; ok {
				r := p.resolveExpr(p.anyMethod(svc, cls.Name, fn), v, depth+1)
				if r.found() {
					return r
				}
				keep(r)
			}
		}
	}
	if v, ok := fn.File.ClientBase[obj]; ok {
		if r := p.resolveExpr(fn, v, depth+1); r.found() {
			return r
		}
	}
	// How the client was made: httpx.Client(base_url=x), axios.create({ baseURL: x }), new HttpClient { BaseAddress = ... }
	var inits []string
	if v, ok := fn.Consts[obj]; ok {
		inits = append(inits, v)
	}
	if cls != nil {
		for _, c := range p.classes[svc][cls.Name] {
			if v, ok := c.Consts[obj]; ok {
				inits = append(inits, v)
			}
		}
	}
	if v, ok := fn.File.Consts[obj]; ok {
		inits = append(inits, v)
	}
	for _, init := range inits {
		if m := baseKwRe.FindStringSubmatch(init); m != nil {
			r := p.resolveExpr(fn, m[1], depth+1)
			if r.found() {
				return r
			}
			keep(r)
		}
		// IHttpClientFactory: _factory.CreateClient("payments") is the "payments" client.
		if m := namedClientRe.FindStringSubmatch(init); m != nil {
			keep(urlTarget{symbol: "HttpClient(" + m[1] + ")"})
		}
	}
	// ASP.NET typed client: services.AddHttpClient<ThisClass>(c => c.BaseAddress = new Uri(x))
	if cls != nil {
		re := regexp.MustCompile(`AddHttpClient<\s*(?:\w+\s*,\s*)?` + regexp.QuoteMeta(cls.Name) + `\s*>\s*\(([\s\S]{0,600}?)\)\s*;`)
		for _, f := range svc.Files {
			if m := re.FindStringSubmatch(f.Text); m != nil {
				if b := baseKwRe.FindStringSubmatch(m[1]); b != nil {
					ctx := fn
					if len(f.Funcs) > 0 {
						ctx = f.Funcs[0]
					}
					r := p.resolveExpr(ctx, b[1], depth+1)
					if r.found() {
						return r
					}
					keep(r)
				}
				keep(urlTarget{symbol: cls.Name}) // a typed client is its own identity
			}
		}
	}
	// Otherwise the client field itself identifies the service: PaymentsApi._http
	if best.symbol == "" && cls != nil && len(segs) <= 2 {
		for _, c := range p.classes[svc][cls.Name] {
			if _, ok := c.Fields[obj]; ok {
				return urlTarget{symbol: cls.Name + "." + obj}
			}
			if _, ok := c.Consts[obj]; ok {
				return urlTarget{symbol: cls.Name + "." + obj}
			}
		}
	}
	return best
}

var namedClientRe = regexp.MustCompile(`CreateClient\(\s*"([^"]+)"`)

// configValue looks a key up in the service's and the repository's config
// files (.env examples, docker-compose, appsettings.json, application.properties/yml).
func (p *project) configValue(fn *ir.Func, key string) string {
	svc := p.svcOf[fn.File]
	texts := []string{svc.ConfigText, p.rootCfg}
	candidates := []string{key}
	if i := strings.LastIndexAny(key, ":."); i >= 0 {
		candidates = append(candidates, key[i+1:])
	}
	for _, k := range candidates {
		q := regexp.QuoteMeta(k)
		res := []*regexp.Regexp{
			regexp.MustCompile(`(?m)^\s*(?:export\s+)?-?\s*["']?` + q + `["']?\s*[:=]\s*["']?([^"'\s,#}]+)`),
			regexp.MustCompile(`"` + q + `"\s*:\s*"([^"]*)"`),
		}
		for _, t := range texts {
			for _, re := range res {
				if m := re.FindStringSubmatch(t); m != nil && strings.TrimSpace(m[1]) != "" {
					return m[1]
				}
			}
		}
	}
	return ""
}

// externalNode names the node for an external HTTP destination.
func (p *project) externalNode(fn *ir.Func, t urlTarget) (id, name string) {
	switch {
	case t.host != "":
		for k, v := range knownHosts {
			if t.host == k || strings.HasSuffix(t.host, "."+k) {
				return "ext:" + strings.TrimSuffix(k, path.Ext(k)), v
			}
		}
		return "ext:" + t.host, hostName(t.host)
	case t.key != "":
		return "ext:cfg:" + strings.ToLower(t.key), humanizeKey(t.key) + " (" + t.key + ")"
	case t.symbol != "":
		svc := p.svcOf[fn.File]
		// A URL built from an SDK object (_cloudinary.Api.UrlImgUp) belongs to that SDK.
		if root := strings.Split(t.symbol, ".")[0]; root != "" {
			typ := ""
			if cls := p.classOf[fn]; cls != nil {
				typ = cls.Fields[root]
			}
			for _, s := range sdks {
				if sdkMatch(s.key, strings.Trim(root, "_"), "", typ) {
					return s.id, s.name
				}
			}
		}
		member := t.symbol
		if i := strings.LastIndex(member, "."); i >= 0 && i < len(member)-1 {
			member = member[i+1:]
		}
		member = strings.Trim(strings.TrimSuffix(member, "()"), "_")
		label := humanizeKey(member)
		owner := strings.Trim(strings.Split(t.symbol, ".")[0], "_")
		switch {
		case strings.HasPrefix(t.symbol, "HttpClient("):
			label = humanizeKey(strings.TrimSuffix(strings.TrimPrefix(t.symbol, "HttpClient("), ")"))
		case !strings.Contains(t.symbol, "."), genericMemberRe.MatchString(member):
			// PaymentService._httpClient, PaymentSettings.BaseUrl, PaymentRequest.url: the owner names it
			if o := ownerSuffixRe.ReplaceAllString(owner, ""); o != "" {
				label = humanizeKey(o)
			} else {
				label = humanizeKey(owner)
			}
		}
		return "ext:sym:" + svc.Name + "/" + strings.ToLower(t.symbol), label + " (" + t.symbol + ")"
	}
	owner := fn.Class
	if owner == "" {
		owner = strings.TrimSuffix(path.Base(fn.File.Rel), path.Ext(fn.File.Rel))
	}
	svc := p.svcOf[fn.File]
	return "ext:http:" + svc.Name + "/" + owner, "External HTTP · " + owner
}

var (
	genericMemberRe = regexp.MustCompile(`(?i)^(?:base)?(?:url|uri|address|endpoint|host|api|apiurl|apibase|apiuri|baseaddress|httpclient|http|client|session|server|domain)$`)
	ownerSuffixRe   = regexp.MustCompile(`(?:Settings|Options|Config|Configuration|Service|Client|Api|Request|Gateway|Provider|Http)+$`)
)

// hostName: app.infisical.com -> "Infisical (app.infisical.com)"; localhost stays as is.
func hostName(host string) string {
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return host
	}
	main := labels[len(labels)-2]
	if len(labels) >= 3 && len(main) <= 3 && (main == "co" || main == "com" || main == "org" || main == "net") {
		main = labels[len(labels)-3] // example.co.uk
	}
	if main == "" {
		return host
	}
	return strings.ToUpper(main[:1]) + main[1:] + " (" + host + ")"
}

var keySuffixRe = regexp.MustCompile(`(?i)(_?(base_?)?(url|uri|endpoint|host|address|addr|api_?url)|(Base)?(Url|Uri|Endpoint|Address))$`)

// humanizeKey: PAYMENT_GATEWAY_URL -> "Payment Gateway"; Payments:BaseUrl -> "Payments".
func humanizeKey(key string) string {
	k := key
	if i := strings.LastIndexAny(k, ":."); i >= 0 && keySuffixRe.MatchString(k[i+1:]) && keySuffixRe.ReplaceAllString(k[i+1:], "") == "" {
		k = k[:i]
	}
	k = keySuffixRe.ReplaceAllString(k, "")
	if k == "" {
		k = key
	}
	var words []string
	cur := []rune{}
	flush := func() {
		if len(cur) > 0 {
			w := string(cur)
			if len(cur) < 2 || len(cur) > 5 || strings.ToUpper(w) != w { // keep acronyms: MTN, AWS
				w = strings.ToLower(w)
				w = strings.ToUpper(w[:1]) + w[1:]
			}
			words = append(words, w)
			cur = cur[:0]
		}
	}
	prev := rune(0)
	for _, r := range k {
		switch {
		case r == '_' || r == '-' || r == ':' || r == '.' || r == ' ':
			flush()
		case unicode.IsUpper(r) && prev != 0 && unicode.IsLower(prev):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
		prev = r
	}
	flush()
	if len(words) == 0 {
		return key
	}
	return strings.Join(words, " ")
}
