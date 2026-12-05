package analyze

import (
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
)

// urlTarget is where an HTTP call goes, as far as the code and config say.
type urlTarget struct {
	host string // api.stripe.com
	key  string // the env/config key it came from, e.g. PAYMENTS_URL
}

var (
	absURLRe = regexp.MustCompile(`(?i)\b(?:https?|wss?)://(?:[^/\s"'@{}]+@)?([a-z0-9][a-z0-9.-]*[a-z0-9])(?::\d+)?`)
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
		regexp.MustCompile(`GetValue<[^>]*>\(\s*"([\w.:-]+)`),
		regexp.MustCompile(`@Value\(\s*"\$\{([\w.:-]+)`),
		regexp.MustCompile(`(?i)\b(?:_?config(?:uration)?|settings|cfg|conf|env|c)\s*\[\s*["']([\w.:-]+)["']\s*\]`),
		regexp.MustCompile(`(?i)\b(?:_?config(?:uration)?|settings|cfg|conf)\.get(?:String|Property)?\(\s*["']([\w.:-]+)`),
	}
	identRe    = regexp.MustCompile(`(?:self\.|this\.)?[A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)*`)
	urlNameRe  = regexp.MustCompile(`(?i)url|uri|endpoint|address|host|base|target|server`)
	ignoreWord = map[string]bool{
		"new": true, "await": true, "string": true, "String": true, "Uri": true, "URI": true, "var": true, "const": true,
		"let": true, "return": true, "true": true, "false": true, "null": true, "None": true, "nil": true, "f": true,
		"http": true, "https": true, "api": true, "v1": true, "v2": true, "v3": true, "v4": true, "TrimEnd": true,
		"Trim": true, "EscapeDataString": true, "format": true, "join": true, "encodeURIComponent": true,
	}
)

// urlTarget resolves an HTTP call's destination: a literal URL, a constant,
// a field or property (with its initialiser), an imported setting, or an
// environment/config key (looked up in .env/compose/appsettings files).
func (p *project) urlTarget(fn *ir.Func, l *link) urlTarget {
	exprs := []string{l.expr, l.url}
	// The URL is often built in a local first: var url = $"{_o.SiteUrl}/x"; Http.SendAsync(req)
	for name, v := range fn.Consts {
		if urlNameRe.MatchString(name) || absURLRe.MatchString(v) {
			exprs = append(exprs, v)
		}
	}
	for _, e := range exprs {
		if strings.TrimSpace(e) == "" {
			continue
		}
		if t := p.resolveURL(fn, e, 0, map[string]bool{}); t.host != "" || t.key != "" {
			return t
		}
	}
	return urlTarget{}
}

func (p *project) resolveURL(fn *ir.Func, expr string, depth int, seen map[string]bool) urlTarget {
	if depth > 5 || len(expr) > 600 {
		return urlTarget{}
	}
	if m := absURLRe.FindStringSubmatch(expr); m != nil {
		return urlTarget{host: strings.ToLower(m[1])}
	}
	for _, re := range configKeyRes {
		if m := re.FindStringSubmatch(expr); m != nil {
			key := m[1]
			if v := p.configValue(fn, key); v != "" {
				if h := absURLRe.FindStringSubmatch(v); h != nil {
					return urlTarget{host: strings.ToLower(h[1]), key: key}
				}
			}
			return urlTarget{key: key}
		}
	}
	n := 0
	for _, id := range identRe.FindAllString(expr, -1) {
		if ignoreWord[id] || seen[id] || n > 12 {
			continue
		}
		seen[id] = true
		n++
		for _, v := range p.valuesOf(fn, id) {
			if t := p.resolveURL(fn, v, depth+1, seen); t.host != "" || t.key != "" {
				return t
			}
		}
	}
	return urlTarget{}
}

// valuesOf finds the expressions a name may hold.
func (p *project) valuesOf(fn *ir.Func, id string) []string {
	svc := p.svcOf[fn.File]
	parts := strings.Split(id, ".")
	var out []string
	add := func(v string, ok bool) {
		if ok && v != "" {
			out = append(out, v)
		}
	}
	classConsts := func(class, name string) {
		for _, c := range p.classes[svc][class] {
			v, ok := c.Consts[name]
			add(v, ok)
		}
	}
	moduleConsts := func(source, name string) {
		for _, f := range p.filesFor(fn.File, source) {
			v, ok := f.Consts[name]
			add(v, ok)
		}
	}
	if len(parts) == 1 {
		v, ok := fn.Consts[id]
		add(v, ok)
		if fn.Class != "" {
			classConsts(fn.Class, id)
		}
		v, ok = fn.File.Consts[id]
		add(v, ok)
		for _, im := range fn.File.Imports {
			if orig, ok := im.Names[id]; ok {
				moduleConsts(im.Source, orig)
			}
		}
		return out
	}
	obj, member := parts[len(parts)-2], parts[len(parts)-1]
	if (obj == "self" || obj == "this") && fn.Class != "" {
		classConsts(fn.Class, member)
		return out
	}
	// obj.member where obj has a known type: InfisicalOptions.SiteUrl
	typ := fn.Vars[obj]
	if typ == "" {
		if c := p.classOf[fn]; c != nil {
			typ = c.Fields[obj]
		}
	}
	if typ == "" {
		typ = fn.File.Vars[obj]
	}
	if typ == "" && len(p.classes[svc][obj]) > 0 {
		typ = obj // static: Settings.BaseUrl
	}
	if typ != "" {
		classConsts(typ, member)
	}
	for _, im := range fn.File.Imports {
		if im.Alias == obj {
			moduleConsts(im.Source, member) // settings.API_URL
		}
	}
	// Object initialisers anywhere in the service: new Options { SiteUrl = "..." }
	if len(out) == 0 {
		for _, f := range svc.Files {
			out = append(out, f.MemberAssigns[member]...)
		}
	}
	return out
}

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
	}
	owner := fn.Class
	if owner == "" {
		owner = strings.TrimSuffix(path.Base(fn.File.Rel), path.Ext(fn.File.Rel))
	}
	svc := p.svcOf[fn.File]
	return "ext:http:" + svc.Name + "/" + owner, "External HTTP · " + owner
}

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
			w := strings.ToLower(string(cur))
			words = append(words, strings.ToUpper(w[:1])+w[1:])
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
