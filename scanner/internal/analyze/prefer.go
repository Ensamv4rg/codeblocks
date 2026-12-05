package analyze

import (
	"regexp"
	"strings"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/discover"
)

// Which implementation of an interface is assumed to run by default. Every
// implementation still gets a link; the others start inactive in the viewer,
// where any of them can be switched on to model another environment.

type registration struct {
	always   bool // registered outside any condition
	testOnly bool // only in a branch that looks like a test/dev setup
	prodLike bool // in a branch, but not a test-looking one
	// The environment it is registered for: "Development", "!Development" (every
	// other one), "" (always or unknown).
	when string
}

var (
	// services.AddScoped<IX, X>(), AddSingleton<IX, X>(), AddTransient(typeof(IX), typeof(X))
	diGenericRe = regexp.MustCompile(`\bAdd(?:Scoped|Transient|Singleton|Keyed\w*)\s*<\s*(\w+)\s*,\s*(\w+)\s*>`)
	diTypeofRe  = regexp.MustCompile(`\bAdd(?:Scoped|Transient|Singleton)\s*\(\s*typeof\(\s*(\w+)\s*\)\s*,\s*typeof\(\s*(\w+)\s*\)`)
	// NestJS / Angular providers: { provide: X, useClass: Y }
	provideRe = regexp.MustCompile(`provide\s*:\s*(\w+)\s*,\s*useClass\s*:\s*(\w+)`)
	// bind(IX).to(X) (Guice, InversifyJS)
	bindToRe = regexp.MustCompile(`\bbind\s*(?:<\s*\w+\s*>)?\(\s*(\w+)(?:\.class)?\s*\)\s*\.\s*to\s*\(\s*(\w+)(?:\.class)?\s*\)`)

	testyRe     = regexp.MustCompile(`(?i)test|mock|fake|stub|dummy|sandbox|isdevelopment|development|\bdev\b|local|staging|demo|inmemory`)
	testNameRe  = regexp.MustCompile(`(?i)(?:test|mock|fake|stub|dummy|inmemory|sandbox|noop|null)`)
	primaryRe   = regexp.MustCompile(`@Primary\b`)
	profileRe   = regexp.MustCompile(`@Profile\(\s*(?:value\s*=\s*)?\{?\s*"([^"]*)"`)
	ifCondEndRe = regexp.MustCompile(`\bif\s*$`)
)

// preference scores how likely class is the implementation of iface that runs.
func (p *project) preference(svc *discover.Service, iface, class string) int {
	score := 0
	if r, ok := p.registrationsOf(svc)[iface][class]; ok {
		switch {
		case r.always:
			score += 8
		case r.prodLike:
			score += 6
		case r.testOnly:
			score -= 4
		}
	}
	for _, c := range p.classes[svc][class] {
		for _, d := range c.Decorators {
			if primaryRe.MatchString(d) {
				score += 8
			}
			if m := profileRe.FindStringSubmatch(d); m != nil && testyRe.MatchString(m[1]) {
				score -= 4
			}
		}
	}
	if testNameRe.MatchString(class) {
		score -= 2
	}
	return score
}

// registrationsOf reads dependency-injection registrations: interface -> implementation.
func (p *project) registrationsOf(svc *discover.Service) map[string]map[string]registration {
	if p.regs == nil {
		p.regs = map[*discover.Service]map[string]map[string]registration{}
	}
	if m, ok := p.regs[svc]; ok {
		return m
	}
	m := map[string]map[string]registration{}
	for _, f := range svc.Files {
		t := f.Text
		if !strings.Contains(t, "Add") && !strings.Contains(t, "provide") && !strings.Contains(t, "bind") {
			continue
		}
		for _, re := range []*regexp.Regexp{diGenericRe, diTypeofRe, provideRe, bindToRe} {
			for _, loc := range re.FindAllStringSubmatchIndex(t, -1) {
				iface, impl := t[loc[2]:loc[3]], t[loc[4]:loc[5]]
				cond, inElse, conditional := enclosingCondition(t, loc[0])
				r := m[iface][impl]
				if conditional {
					r.when = whenOf(cond, inElse)
				}
				switch {
				case !conditional:
					r.always = true
				case testBranch(cond, inElse):
					r.testOnly = true
				default:
					r.prodLike = true
				}
				if m[iface] == nil {
					m[iface] = map[string]registration{}
				}
				m[iface][impl] = r
			}
		}
	}
	p.regs[svc] = m
	return m
}

// when returns the environment class is registered for as iface ("" = always/unknown).
func (p *project) when(svc *discover.Service, iface, class string) string {
	if r, ok := p.registrationsOf(svc)[iface][class]; ok && r.when != "" {
		return r.when
	}
	for _, c := range p.classes[svc][class] {
		for _, d := range c.Decorators {
			if m := profileRe.FindStringSubmatch(d); m != nil && m[1] != "" {
				return m[1] // Spring @Profile("dev") / @Profile("!dev")
			}
		}
	}
	return ""
}

var (
	envIsRe    = regexp.MustCompile(`IsEnvironment\(\s*"([^"]+)"`)
	envNamedRe = regexp.MustCompile(`\bIs(Development|Production|Staging)\s*\(`)
	envVarRe   = regexp.MustCompile(`(?:ASPNETCORE_ENVIRONMENT|DOTNET_ENVIRONMENT|NODE_ENV|APP_ENV|ENVIRONMENT|ENV|SPRING_PROFILES_ACTIVE)["'\]]*\s*(?:===?|!==?|\.equals\(|==)\s*["']([\w-]+)["']`)
)

// whenOf names the environment a branch runs in: "Development" for
// if (env.IsDevelopment()) {here}, "!Development" for its else, and the
// condition itself (useMocks / !useMocks) when it names no environment.
func whenOf(cond string, inElse bool) string {
	c := strings.TrimSpace(cond)
	if c == "" {
		return ""
	}
	neg := strings.HasPrefix(c, "!") || strings.Contains(c, "!=") || strings.Contains(c, "== false")
	name := ""
	if m := envIsRe.FindStringSubmatch(c); m != nil {
		name = m[1]
	} else if m := envNamedRe.FindStringSubmatch(c); m != nil {
		name = m[1]
	} else if m := envVarRe.FindStringSubmatch(c); m != nil {
		name = m[1]
	} else {
		name = strings.TrimSpace(strings.TrimLeft(c, "!"))
		neg = strings.HasPrefix(c, "!")
		if len(name) > 40 {
			name = name[:40] + "…"
		}
	}
	if neg != inElse {
		return "!" + name
	}
	return name
}

// testBranch: the branch only runs in a test/dev setup. if (IsDevelopment()) {here},
// if (!IsDevelopment()) {} else {here}. A condition that doesn't mention one decides nothing.
func testBranch(cond string, inElse bool) bool {
	c := strings.TrimSpace(cond)
	if c == "" || !testyRe.MatchString(c) {
		return false
	}
	neg := strings.HasPrefix(c, "!") || strings.Contains(c, "== false") || strings.Contains(c, "!= true")
	return neg == inElse
}

// enclosingCondition finds the if/else branch around text[at]: its condition,
// whether it is the else branch, and whether it is in a branch at all.
func enclosingCondition(text string, at int) (cond string, inElse, conditional bool) {
	// Braceless: if (x) services.Add...(); / else services.Add...();
	stmt := strings.LastIndexAny(text[:at], ";{}")
	head := strings.TrimSpace(text[stmt+1 : at])
	if strings.HasPrefix(head, "else") {
		return "", true, true
	}
	if c, ok := trailingIfCond(head); ok {
		return c, false, true
	}
	// The block the statement is in.
	depth := 0
	open := -1
	for i := at - 1; i >= 0 && open < 0; i-- {
		switch text[i] {
		case '}':
			depth++
		case '{':
			if depth == 0 {
				open = i
			} else {
				depth--
			}
		}
	}
	if open < 0 {
		return "", false, false
	}
	before := strings.TrimSpace(text[:open])
	if strings.HasSuffix(before, "else") {
		// The condition of the if this else belongs to.
		rest := strings.TrimSpace(strings.TrimSuffix(before, "else"))
		if strings.HasSuffix(rest, "}") {
			if o := matchOpen(rest, len(rest)-1, '{', '}'); o >= 0 {
				if c, ok := trailingIfCond(strings.TrimSpace(rest[:o])); ok {
					return c, true, true
				}
			}
		}
		return "", true, true
	}
	if c, ok := trailingIfCond(before); ok {
		return c, false, true
	}
	return "", false, false
}

// trailingIfCond: s ends with "if (cond)" (or "else if (cond)").
func trailingIfCond(s string) (string, bool) {
	if !strings.HasSuffix(s, ")") {
		return "", false
	}
	o := matchOpen(s, len(s)-1, '(', ')')
	if o < 0 || !ifCondEndRe.MatchString(s[:o]) {
		return "", false
	}
	return s[o+1 : len(s)-1], true
}

// matchOpen finds the opening bracket matching the closing one at s[close].
func matchOpen(s string, close int, open, shut byte) int {
	depth := 0
	for i := close; i >= 0; i-- {
		switch s[i] {
		case shut:
			depth++
		case open:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
