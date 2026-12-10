package analyze

import (
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/discover"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/graph"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/lang"
)

// Entrypoints: where traffic comes from. "Nothing calls this function" alone
// would also catch dead code and reflection, so entrypoints are found by the
// markers frameworks require: a route attribute, a schedule, a hosted-service
// base class, an event-handler signature, a UI lifecycle method. Each one gets
// a kind, the reason it was picked, and a traffic pattern to start from.

// Kinds, in the order they win when one function matches several.
const (
	kindHTTP       = "http"
	kindRPC        = "rpc"
	kindRealtime   = "realtime"
	kindSchedule   = "schedule"
	kindQueue      = "queue"
	kindBackground = "background"
	kindUI         = "ui"
	kindCLI        = "cli"
)

var kindRank = map[string]int{kindHTTP: 0, kindRPC: 1, kindRealtime: 2, kindSchedule: 3, kindQueue: 4, kindBackground: 5, kindUI: 6, kindCLI: 7}

type entryCand struct {
	fn     *ir.Func
	id     string // when the target isn't a function (or is known by id)
	name   string
	kind   string
	reason string
	period float64 // seconds between runs, for schedules
}

var (
	// ---- schedules ----
	springScheduledRe = regexp.MustCompile(`@Scheduled\s*\(([^)]*)\)`)
	msArgRe           = regexp.MustCompile(`fixed(?:Rate|Delay)\s*=\s*(\d+)`)
	cronArgRe         = regexp.MustCompile(`cron\s*=\s*"([^"]+)"`)
	hangfireRe        = regexp.MustCompile(`RecurringJob\.AddOrUpdate(?:<\s*(\w+)\s*>)?\s*\(([^;]*?)\)\s*;`)
	lambdaMethodRe    = regexp.MustCompile(`=>\s*\w+\.(\w+)\s*\(`)
	hangfireCronRe    = regexp.MustCompile(`Cron\.(Minutely|Hourly|Daily|Weekly|Monthly|Yearly)\b|"([^"]*[*/\d][^"]*)"`)
	nodeCronRe        = regexp.MustCompile(`(?:\bcron|\bschedule|\bnodeCron)\.schedule\(\s*['"]([^'"]+)['"]\s*,\s*(\w+)\s*[,)]|new\s+CronJob\(\s*['"]([^'"]+)['"]\s*,\s*(\w+)\s*[,)]`)
	setIntervalRe     = regexp.MustCompile(`\bsetInterval\(\s*(\w+)\s*,\s*(\d+)\s*\)`)
	pySchedRe         = regexp.MustCompile(`schedule\.every\((\d*)\)\.(seconds?|minutes?|hours?|days?)\b[^\n]*?\.do\(\s*(\w+)`)
	apschedDecRe      = regexp.MustCompile(`scheduled_job\(\s*['"](interval|cron)['"]([^)]*)\)`)
	apschedAddRe      = regexp.MustCompile(`add_job\(\s*(\w+)\s*,\s*['"](interval|cron)['"]([^)]*)\)`)
	pyUnitRe          = regexp.MustCompile(`(seconds|minutes|hours|days)\s*=\s*(\d+)`)

	// ---- other kinds ----
	graphqlDecRe = regexp.MustCompile(`@(Query|Mutation|Subscription|ResolveField|FieldResolver|QueryMapping|MutationMapping|SubscriptionMapping|SchemaMapping)\b`)
	socketOnRe   = regexp.MustCompile(`\b(?:socket|io|client|ws)\.on\(\s*['"]([\w:-]+)['"]\s*,\s*(\w+)\s*\)`)
	pyMainRe     = regexp.MustCompile(`if\s+__name__\s*==\s*['"]__main__['"]\s*:\s*\n\s+(?:\w+\.)?(\w+)\(`)
	cliDecRe     = regexp.MustCompile(`@(?:click\.(?:command|group)|\w+\.command)\b`)
	commanderRe  = regexp.MustCompile(`\.action\(\s*(\w+)\s*\)`)

	// ---- UI: mobile, desktop and web clients ----
	uiDecRe       = regexp.MustCompile(`^\[?\s*(RelayCommand|ICommand|AsyncRelayCommand)\b|^@(HostListener|OnClick|OnLongClick)\b`)
	uiLifecycleRe = regexp.MustCompile(`^(initState|didChangeDependencies|OnAppearing|OnNavigatedTo|OnInitialized|OnInitializedAsync|OnParametersSet|OnParametersSetAsync|OnAfterRenderAsync|OnLoad|OnLoaded|ViewDidLoad|ngOnInit|componentDidMount|onCreate|onStart|onResume|onClick|onLongClick|onViewCreated|onCreateView)$`)
	uiBaseRe      = regexp.MustCompile(`(Page|Window|View|Control|ComponentBase|Activity|Fragment|Component|Form|Screen|State|Widget)$`)
	// Flutter: onPressed: submit, onTap: _openDetails (a named handler, not an inline closure)
	dartHandlerRe = regexp.MustCompile(`\bon[A-Z]\w*\s*:\s*(?:this\.)?([A-Za-z_]\w*)\s*[,)\n]`)
	// Go: c.AddFunc("@every 5m", job) (robfig/cron), s.Every(5).Minutes().Do(job) (gocron)
	goCronRe     = regexp.MustCompile(`\.AddFunc\(\s*"([^"]+)"\s*,\s*([\w.]+)`)
	goCronEvRe   = regexp.MustCompile(`\.Every\((\d+)\)\.(Seconds?|Minutes?|Hours?|Days?)\(\)\.Do\(\s*([\w.]+)`)
	goEveryRe    = regexp.MustCompile(`^@every\s+(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s)?$`)
	jsxHandlerRe = regexp.MustCompile(`\bon[A-Z]\w*\s*=\s*\{`)
	effectHookRe = regexp.MustCompile(`^(useEffect|useLayoutEffect|useFocusEffect|useQuery|useInfiniteQuery|useSWR|useMutation|onMounted)$`)
)

// periodOfCron estimates how often a cron expression fires, in seconds. It reads
// the first fields: "*/5 * * * *" is 5 minutes; with six fields the first is seconds.
func periodOfCron(expr string) float64 {
	f := strings.Fields(expr)
	if len(f) < 5 {
		return 0
	}
	units := []float64{60, 3600, 86400}
	if len(f) >= 6 {
		units = []float64{1, 60, 3600, 86400}
	}
	for i, u := range units {
		if i >= len(f) {
			break
		}
		field := f[i]
		if strings.HasPrefix(field, "*/") {
			if n, err := strconv.Atoi(field[2:]); err == nil && n > 0 {
				return float64(n) * u
			}
		}
		if field == "*" {
			return u
		}
		if strings.Contains(field, ",") {
			return u * 60 / float64(strings.Count(field, ",")+1) // several times per larger unit
		}
	}
	return 86400 // a fixed time: once a day
}

var hangfirePeriods = map[string]float64{"Minutely": 60, "Hourly": 3600, "Daily": 86400, "Weekly": 7 * 86400, "Monthly": 30 * 86400, "Yearly": 365 * 86400}

func pyPeriod(unit string, n float64) float64 {
	if n == 0 {
		n = 1
	}
	switch strings.TrimSuffix(unit, "s") {
	case "second":
		return n
	case "minute":
		return n * 60
	case "hour":
		return n * 3600
	case "day":
		return n * 86400
	}
	return 0
}

func pyArgsPeriod(args string) float64 {
	total := 0.0
	for _, m := range pyUnitRe.FindAllStringSubmatch(args, -1) {
		n, _ := strconv.ParseFloat(m[2], 64)
		total += pyPeriod(m[1], n)
	}
	return total
}

// goCronPeriod: "@every 1h30m", "@hourly", or a cron expression.
func goCronPeriod(spec string) float64 {
	switch spec {
	case "@hourly":
		return 3600
	case "@daily", "@midnight":
		return 86400
	case "@weekly":
		return 7 * 86400
	}
	if m := goEveryRe.FindStringSubmatch(spec); m != nil {
		h, _ := strconv.ParseFloat("0"+m[1], 64)
		mi, _ := strconv.ParseFloat("0"+m[2], 64)
		s, _ := strconv.ParseFloat("0"+m[3], 64)
		return h*3600 + mi*60 + s
	}
	return periodOfCron(spec)
}

// every names a period: "every 5 min".
func every(sec float64) string {
	switch {
	case sec <= 0:
		return "on a schedule"
	case sec < 60:
		return "every " + strconv.FormatFloat(sec, 'f', -1, 64) + " s"
	case sec < 3600:
		return "every " + strconv.FormatFloat(sec/60, 'f', -1, 64) + " min"
	case sec < 86400:
		return "every " + strconv.FormatFloat(sec/3600, 'f', -1, 64) + " h"
	}
	return "every " + strconv.FormatFloat(sec/86400, 'f', -1, 64) + " d"
}

func (b *builder) entrypoints(routes []*route) {
	cands := map[string]*entryCand{}
	add := func(c *entryCand) {
		id := c.id
		if id == "" {
			id = b.fnID[c.fn]
		}
		if id == "" || b.nodes[id] == nil {
			return
		}
		c.id = id
		if old, ok := cands[id]; ok && kindRank[old.kind] <= kindRank[c.kind] {
			return
		}
		cands[id] = c
	}
	label := func(fn *ir.Func) string {
		if fn.Class != "" {
			return fn.Class + "." + fn.Name
		}
		return fn.Name
	}

	// HTTP routes. Request handlers also get a concurrency.
	called := map[string]bool{}
	for _, e := range b.g.Edges {
		called[e.To] = true
	}
	for _, r := range routes {
		id := b.fnID[r.fn]
		if n := b.nodes[id]; n != nil {
			n.Concurrency = b.opt.Concurrency
			n.Description = strings.TrimSpace("Handles " + r.method + " " + r.path + ". " + n.Description)
		}
		if called[id] {
			continue // another service in the repository calls it: the traffic comes from there
		}
		add(&entryCand{fn: r.fn, name: r.method + " " + r.path + " (" + r.svc.Name + ")", kind: kindHTTP, reason: r.method + " " + r.path + " route"})
	}

	// Queue consumers get a worker pool; a queue nothing in the repository publishes to is fed from outside.
	published := map[string]bool{}
	for _, e := range b.g.Edges {
		if strings.HasPrefix(e.To, "queue:") {
			published[e.To] = true
		}
	}
	for _, e := range b.g.Edges {
		if strings.HasPrefix(e.From, "queue:") && e.Sync != nil && !*e.Sync {
			if n := b.nodes[e.To]; n != nil && n.Concurrency == 0 {
				n.Concurrency = 8
			}
			if !published[e.From] {
				topic := e.From[strings.LastIndex(e.From, ":")+1:]
				add(&entryCand{id: e.To, name: "Messages on " + topic, kind: kindQueue, reason: "consumes " + topic + ", which nothing in this repository publishes"})
			}
		}
	}

	for _, s := range b.p.services {
		for _, f := range s.Files {
			b.fileEntries(s, f, add, label)
		}
	}

	// Client apps that call another service's API in this repository: the functions
	// nothing calls that lead to it (button handlers, page loads) - the original rule,
	// for frameworks without a marker.
	svcOfID := map[string]*discover.Service{}
	for fn, id := range b.fnID {
		svcOfID[id] = b.p.svcOf[fn.File]
	}
	adj := map[string][]string{}
	crossAPI := map[string]bool{}
	for _, e := range b.g.Edges {
		adj[e.From] = append(adj[e.From], e.To)
		if e.Kind == "http" && svcOfID[e.To] != nil && svcOfID[e.From] != nil && svcOfID[e.To] != svcOfID[e.From] {
			crossAPI[e.From] = true
		}
	}
	reachAPI := b.reachability(adj, func(id string) bool { return crossAPI[id] })
	for fn, id := range b.fnID {
		if called[id] || !reachAPI(id) {
			continue
		}
		reason := "nothing calls it, and it leads to another service's API"
		if fn.Class != "" && fn.Name == fn.Class {
			// A constructor runs when something creates the object (DI, navigation):
			// only a screen's counts as a user action, "the screen opens".
			if !uiBaseRe.MatchString(fn.Class) && !strings.HasSuffix(fn.Class, "ViewModel") {
				continue
			}
			reason = "the screen opens (its constructor leads to another service's API)"
		}
		add(&entryCand{fn: fn, name: label(fn) + " (" + svcOfID[id].Name + ")", kind: kindUI, reason: reason})
	}

	// UI handlers only count when they lead to I/O: a button that only changes local state isn't traffic.
	io := map[string]bool{}
	for _, e := range b.g.Edges {
		if e.Kind != "call" {
			io[e.From] = true
		}
	}
	reachIO := b.reachability(adj, func(id string) bool { return io[id] })

	// main() for programs that are neither servers nor anything else: in a server,
	// main only starts it up.
	hasEntry := map[*discover.Service]bool{}
	for id := range cands {
		if s := svcOfID[id]; s != nil {
			hasEntry[s] = true
		}
	}
	for _, r := range routes {
		hasEntry[r.svc] = true
	}
	for fn := range b.fnID {
		s := b.p.svcOf[fn.File]
		if (fn.Name == "main" || fn.Name == "Main") && !hasEntry[s] && !strings.Contains(fn.File.Text, "runApp(") { // Flutter's main only starts the app
			add(&entryCand{fn: fn, name: "main (" + fn.File.Rel + ")", kind: kindCLI, reason: "the program's main function"})
		}
	}

	// A widget's build() counts only for I/O it reaches without going through
	// another entrypoint (onPressed: _submit is already one): no double counting.
	reachOwnIO := b.reachability(adj, func(id string) bool { return io[id] })
	viaOthers := func(id string) bool {
		if io[id] {
			return false
		}
		for _, to := range adj[id] {
			if _, isEntry := cands[to]; !isEntry && reachOwnIO(to) {
				return false
			}
		}
		return true
	}
	ids := make([]string, 0, len(cands))
	for id, c := range cands {
		if c.kind == kindUI && !reachIO(id) {
			continue
		}
		if strings.HasPrefix(c.reason, "widget handlers") && viaOthers(id) {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		c := cands[id]
		ep := graph.Entrypoint{Name: c.name, Target: id, Kind: c.kind, Reason: c.reason}
		switch c.kind {
		case kindHTTP, kindRPC:
			ep.Rps = b.opt.EntryRps
		case kindRealtime:
			ep.Rps = b.opt.ClientRps * 2
		case kindUI:
			ep.Rps = b.opt.ClientRps
		case kindSchedule:
			period := c.period
			if period <= 0 {
				period = 60
			}
			ep.Pattern, ep.PeriodSec, ep.Rps = "interval", period, 1/period
		case kindQueue, kindBackground:
			ep.Rps = 1
		case kindCLI:
			ep.Rps = b.opt.ClientRps / 10
		}
		if ep.Name == "" {
			ep.Name = c.name
		}
		b.g.Entrypoints = append(b.g.Entrypoints, ep)
	}
	sort.SliceStable(b.g.Entrypoints, func(i, j int) bool { return b.g.Entrypoints[i].Name < b.g.Entrypoints[j].Name })
	b.stats.Entrypoints = len(b.g.Entrypoints)
}

// reachability answers "does id lead to a node with property want?" along the edges.
func (b *builder) reachability(adj map[string][]string, want func(string) bool) func(string) bool {
	state := map[string]int{} // 1 visiting, 2 yes, 3 no
	var reach func(string) bool
	reach = func(id string) bool {
		switch state[id] {
		case 1, 3:
			return false
		case 2:
			return true
		}
		state[id] = 1
		ok := want(id)
		for _, to := range adj[id] {
			if reach(to) {
				ok = true
			}
		}
		state[id] = 3
		if ok {
			state[id] = 2
		}
		return ok
	}
	return reach
}

// fileEntries finds the entrypoints one file declares.
func (b *builder) fileEntries(s *discover.Service, f *ir.File, add func(*entryCand), label func(*ir.Func) string) {
	byName := map[string][]*ir.Func{}
	for _, fn := range f.Funcs {
		byName[fn.Name] = append(byName[fn.Name], fn)
	}
	named := func(name, kind, reason string, period float64) {
		for _, fn := range byName[name] {
			add(&entryCand{fn: fn, name: label(fn) + " (" + s.Name + ")", kind: kind, reason: reason, period: period})
		}
	}
	ext := strings.ToLower(path.Ext(f.Rel))
	jsx := ext == ".tsx" || ext == ".jsx" || (ext == ".js" && strings.Contains(f.Text, "</"))
	hasJSXHandlers := jsx && jsxHandlerRe.MatchString(f.Text)

	for _, fn := range f.Funcs {
		cls := b.p.classOf[fn]
		var bases []string
		if cls != nil {
			bases = cls.Bases
		}
		hasBase := func(pred func(string) bool) bool {
			for _, base := range bases {
				if pred(base) {
					return true
				}
			}
			return false
		}
		who := label(fn) + " (" + s.Name + ")"

		for _, d := range fn.Decorators {
			d = strings.TrimSpace(d)
			if m := springScheduledRe.FindStringSubmatch(d); m != nil {
				period := 0.0
				if ms := msArgRe.FindStringSubmatch(m[1]); ms != nil {
					v, _ := strconv.ParseFloat(ms[1], 64)
					period = v / 1000
				} else if c := cronArgRe.FindStringSubmatch(m[1]); c != nil {
					period = periodOfCron(c[1])
				}
				add(&entryCand{fn: fn, name: who, kind: kindSchedule, reason: d + ": " + every(period), period: period})
			}
			if m := apschedDecRe.FindStringSubmatch(d); m != nil {
				period := pyArgsPeriod(m[2])
				add(&entryCand{fn: fn, name: who, kind: kindSchedule, reason: "APScheduler job: " + every(period), period: period})
			}
			if graphqlDecRe.MatchString(d) {
				add(&entryCand{fn: fn, name: who, kind: kindRPC, reason: "GraphQL resolver (" + d + ")"})
			}
			if cliDecRe.MatchString(d) {
				add(&entryCand{fn: fn, name: who, kind: kindCLI, reason: "command-line command (" + d + ")"})
			}
			if uiDecRe.MatchString(d) {
				add(&entryCand{fn: fn, name: who, kind: kindUI, reason: "UI command (" + d + ")"})
			}
		}

		// Event handlers: void OnSubmitClicked(object sender, EventArgs e), onClick(View v)
		for _, pn := range fn.Params {
			if t := fn.Vars[pn]; strings.HasSuffix(t, "EventArgs") || (t == "View" && strings.HasPrefix(fn.Name, "on")) {
				add(&entryCand{fn: fn, name: who, kind: kindUI, reason: "event handler (" + t + ")"})
			}
			if t := fn.Vars[pn]; t == "TimerInfo" {
				add(&entryCand{fn: fn, name: who, kind: kindSchedule, reason: "timer-triggered function", period: 300})
			}
		}
		// Page and screen lifecycle: OnAppearing, ngOnInit, onCreate...
		if uiLifecycleRe.MatchString(fn.Name) && (cls == nil || hasBase(func(b string) bool { return uiBaseRe.MatchString(b) }) || uiBaseRe.MatchString(fn.Class) || strings.HasSuffix(fn.Class, "ViewModel")) {
			add(&entryCand{fn: fn, name: who, kind: kindUI, reason: "screen lifecycle (" + fn.Name + ")"})
		}
		// Flutter: a widget's build() holds its handlers (onPressed: () { ... }).
		if f.Lang == lang.Dart && fn.Name == "build" && hasBase(func(b string) bool { return uiBaseRe.MatchString(b) }) {
			add(&entryCand{fn: fn, name: who, kind: kindUI, reason: "widget handlers (inside build)"})
		}
		// React / React Native components: a screen with handlers or data hooks.
		if jsx && fn.Class == "" && startsUpper(fn.Name) {
			for _, c := range fn.Calls {
				if effectHookRe.MatchString(c.Name) || hasJSXHandlers {
					add(&entryCand{fn: fn, name: who, kind: kindUI, reason: "screen component (handlers and data hooks)"})
					break
				}
			}
		}
		// Hosted services and jobs.
		if fn.Name == "ExecuteAsync" && hasBase(func(b string) bool { return b == "BackgroundService" }) {
			add(&entryCand{fn: fn, name: who, kind: kindBackground, reason: "background service (BackgroundService.ExecuteAsync)"})
		}
		if fn.Name == "StartAsync" && hasBase(func(b string) bool { return b == "IHostedService" }) {
			add(&entryCand{fn: fn, name: who, kind: kindBackground, reason: "hosted service (IHostedService.StartAsync)"})
		}
		if fn.Name == "Execute" && hasBase(func(b string) bool { return b == "IJob" }) {
			add(&entryCand{fn: fn, name: who, kind: kindSchedule, reason: "Quartz job", period: 60})
		}
		// Real-time hubs and RPC services: clients call their public instance methods.
		if cls != nil && fn.Name != cls.Name && !strings.HasPrefix(fn.Name, "_") && clientCallable(f, fn) {
			switch {
			case hasBase(func(b string) bool { return b == "Hub" }):
				add(&entryCand{fn: fn, name: who, kind: kindRealtime, reason: "SignalR hub method"})
			case hasBase(func(b string) bool {
				return strings.HasSuffix(b, "ImplBase") || strings.HasSuffix(b, "Servicer") ||
					(strings.HasSuffix(b, "Base") && strings.Contains(f.Text, "Grpc"))
			}):
				add(&entryCand{fn: fn, name: who, kind: kindRPC, reason: "gRPC service method"})
			}
		}
	}

	// Registrations elsewhere in the file.
	t := f.Text
	for _, m := range hangfireRe.FindAllStringSubmatch(t, -1) {
		method := ""
		if mm := lambdaMethodRe.FindStringSubmatch(m[2]); mm != nil {
			method = mm[1]
		}
		period := 0.0
		for _, c := range hangfireCronRe.FindAllStringSubmatch(m[2], -1) {
			if c[1] != "" {
				period = hangfirePeriods[c[1]]
			} else if p := periodOfCron(c[2]); p > 0 {
				period = p
			}
		}
		if method == "" {
			continue
		}
		reason := "Hangfire recurring job: " + every(period)
		found := false
		if m[1] != "" { // RecurringJob.AddOrUpdate<CleanupJob>(...): the method is on that class
			for _, fn := range b.p.methods[s][m[1]][method] {
				add(&entryCand{fn: fn, name: m[1] + "." + method + " (" + s.Name + ")", kind: kindSchedule, reason: reason, period: period})
				found = true
			}
		}
		if !found {
			for _, fns := range b.p.methods[s] {
				for _, fn := range fns[method] {
					add(&entryCand{fn: fn, name: label(fn) + " (" + s.Name + ")", kind: kindSchedule, reason: reason, period: period})
				}
			}
		}
	}
	for _, m := range nodeCronRe.FindAllStringSubmatch(t, -1) {
		expr, fn := m[1], m[2]
		if expr == "" {
			expr, fn = m[3], m[4]
		}
		p := periodOfCron(expr)
		named(fn, kindSchedule, "cron job '"+expr+"': "+every(p), p)
	}
	for _, m := range setIntervalRe.FindAllStringSubmatch(t, -1) {
		ms, _ := strconv.ParseFloat(m[2], 64)
		named(m[1], kindSchedule, "setInterval: "+every(ms/1000), ms/1000)
	}
	for _, m := range pySchedRe.FindAllStringSubmatch(t, -1) {
		n, _ := strconv.ParseFloat(m[1], 64)
		p := pyPeriod(m[2], n)
		named(m[3], kindSchedule, "schedule.every: "+every(p), p)
	}
	for _, m := range apschedAddRe.FindAllStringSubmatch(t, -1) {
		p := pyArgsPeriod(m[3])
		named(m[1], kindSchedule, "APScheduler job: "+every(p), p)
	}
	if f.Lang == lang.Dart {
		for _, m := range dartHandlerRe.FindAllStringSubmatch(t, -1) {
			named(m[1], kindUI, "UI handler ("+strings.SplitN(strings.TrimSpace(m[0]), ":", 2)[0]+")", 0)
		}
	}
	for _, m := range goCronRe.FindAllStringSubmatch(t, -1) {
		p := goCronPeriod(m[1])
		named(m[2][strings.LastIndex(m[2], ".")+1:], kindSchedule, "cron job '"+m[1]+"': "+every(p), p)
	}
	for _, m := range goCronEvRe.FindAllStringSubmatch(t, -1) {
		n, _ := strconv.ParseFloat(m[1], 64)
		p := pyPeriod(strings.ToLower(m[2]), n)
		named(m[3][strings.LastIndex(m[3], ".")+1:], kindSchedule, "gocron job: "+every(p), p)
	}
	for _, m := range socketOnRe.FindAllStringSubmatch(t, -1) {
		named(m[2], kindRealtime, "socket event '"+m[1]+"'", 0)
	}
	for _, m := range pyMainRe.FindAllStringSubmatch(t, -1) {
		named(m[1], kindCLI, "run as a script (__main__)", 0)
	}
	for _, m := range commanderRe.FindAllStringSubmatch(t, -1) {
		if strings.Contains(t, "commander") || strings.Contains(t, ".command(") {
			named(m[1], kindCLI, "command-line action", 0)
		}
	}
}

var hiddenModRe = regexp.MustCompile(`\b(static|private|protected|internal)\b`)

// clientCallable: a method remote clients can invoke - not static, not private
// or protected. Read from the declaration, which the IR doesn't keep.
func clientCallable(f *ir.File, fn *ir.Func) bool {
	lines := strings.Split(f.Text, "\n")
	for i := fn.Line - 1; i >= 0 && i < len(lines) && i < fn.Line+4; i++ {
		l := lines[i]
		if j := strings.Index(l, fn.Name+"("); j >= 0 || strings.Contains(l, fn.Name+" (") {
			if j < 0 {
				j = strings.Index(l, fn.Name+" (")
			}
			return !hiddenModRe.MatchString(l[:j])
		}
	}
	return true
}
