package analyze

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/Ensamv4rg/codeblocks/scanner/internal/discover"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/ir"
	"github.com/Ensamv4rg/codeblocks/scanner/internal/lang"
)

// ---- routes ----

type route struct {
	method string
	path   string
	segs   []string
	fn     *ir.Func
	svc    *discover.Service
}

var (
	pyRouteRe     = regexp.MustCompile(`^@\s*[\w.]+\.(get|post|put|delete|patch|route|api_route)\s*\(\s*(?:path\s*=\s*)?[rbuf]*["']([^"']*)["']`)
	pyMethodsRe   = regexp.MustCompile(`methods\s*=\s*[\[(]\s*["'](\w+)`)
	springRe      = regexp.MustCompile(`^@(Get|Post|Put|Delete|Patch|Request)Mapping\b(?:\s*\((.*))?`)
	springMethod  = regexp.MustCompile(`RequestMethod\.(\w+)`)
	firstQuoted   = regexp.MustCompile(`"([^"]*)"`)
	aspVerbRe     = regexp.MustCompile(`\bHttp(Get|Post|Put|Delete|Patch)\b(?:\s*\(\s*"([^"]*)")?`)
	aspRouteRe    = regexp.MustCompile(`\bRoute\s*\(\s*"([^"]*)"`)
	nestRe        = regexp.MustCompile(`^@(Get|Post|Put|Delete|Patch|All)\s*\(\s*(?:['"` + "`" + `]([^'"` + "`" + `]*)['"` + "`" + `])?`)
	springClassRe = regexp.MustCompile(`^@RequestMapping\s*\(\s*(?:value\s*=\s*|path\s*=\s*)?\{?\s*"([^"]*)"`)
	nestClassRe   = regexp.MustCompile(`^@Controller\s*\(\s*['"]([^'"]*)`)
	pyPrefixRe    = regexp.MustCompile(`(?:APIRouter|Blueprint)\([^)]*(?:prefix|url_prefix)\s*=\s*["']([^"']+)`)
	rustRouteRe   = regexp.MustCompile(`^#\[\s*(?:\w+::)*(get|post|put|delete|patch|head)\s*\(\s*"([^"]+)"`)
	axumRouteRe   = regexp.MustCompile(`\.route\(\s*"([^"]+)"\s*,\s*((?:[\w:]+\(\s*[\w:]+\s*\)\s*\.?\s*)+)\)`)
	axumHandlerRe = regexp.MustCompile(`\b(get|post|put|delete|patch)\(\s*([\w:]+)\s*\)`)
	paramSegRe    = regexp.MustCompile(`^(\{.*\}|:.+|<.+>|\$\{.*\}|\*|\d+|\[.+\])$`)
)

func (p *project) collectRoutes() []*route {
	var out []*route
	for _, s := range p.services {
		for _, f := range s.Files {
			filePrefix := ""
			if m := pyPrefixRe.FindStringSubmatch(f.Text); m != nil {
				filePrefix = m[1]
			}
			for _, fn := range f.Funcs {
				if fn.RoutePath != "" {
					out = append(out, newRoute(fn.RouteMethod, fn.RoutePath, fn, s))
					continue
				}
				classPrefix := ""
				if c := p.classOf[fn]; c != nil {
					for _, d := range c.Decorators {
						if m := springClassRe.FindStringSubmatch(d); m != nil {
							classPrefix = m[1]
						} else if m := nestClassRe.FindStringSubmatch(d); m != nil {
							classPrefix = m[1]
						} else if m := aspRouteRe.FindStringSubmatch(d); m != nil {
							name := strings.TrimSuffix(c.Name, "Controller")
							classPrefix = strings.ReplaceAll(m[1], "[controller]", strings.ToLower(name))
						}
					}
				}
				for _, d := range fn.Decorators {
					method, rpath, ok := "", "", false
					if m := pyRouteRe.FindStringSubmatch(d); m != nil {
						method, rpath, ok = strings.ToUpper(m[1]), filePrefix+m[2], true
						if method == "ROUTE" || method == "API_ROUTE" {
							method = "GET"
							if mm := pyMethodsRe.FindStringSubmatch(d); mm != nil {
								method = strings.ToUpper(mm[1])
							}
						}
					} else if m := springRe.FindStringSubmatch(d); m != nil {
						method, ok = strings.ToUpper(m[1]), true
						if q := firstQuoted.FindStringSubmatch(m[2]); q != nil {
							rpath = q[1]
						}
						if method == "REQUEST" {
							method = "ANY"
							if mm := springMethod.FindStringSubmatch(d); mm != nil {
								method = mm[1]
							}
						}
						rpath = joinPath(classPrefix, rpath)
					} else if m := aspVerbRe.FindStringSubmatch(d); m != nil {
						method, rpath, ok = strings.ToUpper(m[1]), joinPath(classPrefix, m[2]), true
					} else if m := nestRe.FindStringSubmatch(d); m != nil {
						method, rpath, ok = strings.ToUpper(m[1]), joinPath(classPrefix, m[2]), true
					} else if m := rustRouteRe.FindStringSubmatch(d); m != nil { // actix-web, rocket
						method, rpath, ok = strings.ToUpper(m[1]), m[2], true
					}
					if ok {
						out = append(out, newRoute(method, rpath, fn, s))
					}
				}
			}
			// app.post('/checkout', handleCheckout), http.HandleFunc("/x", srv.GetOrder)
			for _, ref := range f.RouteRefs {
				if fns := p.topFns[f][ref.Handler]; len(fns) > 0 {
					out = append(out, newRoute(ref.Method, ref.Path, fns[0], s))
				} else if fns := p.imported(f, ref.Handler); len(fns) > 0 {
					out = append(out, newRoute(ref.Method, ref.Path, fns[0], s))
				} else if fns := p.svcFns[s][ref.Handler]; len(fns) == 1 {
					out = append(out, newRoute(ref.Method, ref.Path, fns[0], s)) // another file of the same package
				} else if fns := p.byName[s][ref.Handler]; len(fns) == 1 {
					out = append(out, newRoute(ref.Method, ref.Path, fns[0], s)) // a method value: srv.GetOrder
				}
			}
			// Rust axum: Router::new().route("/items", get(list).post(create))
			if f.Lang == lang.Rust {
				for _, m := range axumRouteRe.FindAllStringSubmatch(f.Text, -1) {
					for _, h := range axumHandlerRe.FindAllStringSubmatch(m[2], -1) {
						name := h[2][strings.LastIndex(h[2], ":")+1:]
						fns := p.topFns[f][name]
						if len(fns) == 0 {
							fns = p.svcFns[s][name]
						}
						if len(fns) > 0 {
							out = append(out, newRoute(strings.ToUpper(h[1]), m[1], fns[0], s))
						}
					}
				}
			}
		}
	}
	return out
}

func joinPath(a, b string) string {
	j := "/" + strings.Trim(a, "/") + "/" + strings.Trim(b, "/")
	for strings.Contains(j, "//") {
		j = strings.ReplaceAll(j, "//", "/")
	}
	if len(j) > 1 {
		j = strings.TrimSuffix(j, "/")
	}
	return j
}

func newRoute(method, rpath string, fn *ir.Func, s *discover.Service) *route {
	rpath = joinPath("", rpath)
	return &route{method: method, path: rpath, segs: segments(rpath), fn: fn, svc: s}
}

func segments(p string) []string {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	var out []string
	for _, s := range strings.Split(strings.Trim(p, "/"), "/") {
		if s == "" {
			continue
		}
		s = strings.ToLower(s)
		if paramSegRe.MatchString(s) || strings.ContainsAny(s, "{}$") {
			s = "*"
		}
		out = append(out, s)
	}
	return out
}

// ---- external links ----

type linkKind string

const (
	linkHTTP  linkKind = "http"
	linkDB    linkKind = "db"
	linkCache linkKind = "cache"
	linkQueue linkKind = "queue"
	linkSDK   linkKind = "sdk"
)

type link struct {
	flavor string // fixed broker name for real-time channels (SignalR, Socket.IO)
	kind   linkKind
	method string // HTTP method
	url    string // URL or path text
	expr   string // the argument expression the URL comes from
	// For calls through an HTTP wrapper: the wrapper and the client it uses.
	clientFn   *ir.Func
	clientRecv string
	wrapperURL string // the wrapper's own URL expression, which may hold the base
	hint       string // text that may name the target service (env var, host)
	topic      string
}

var (
	httpRecvRe = regexp.MustCompile(`(?i)axios|requests|httpx|http|client|session|api|(?:^|[^a-z])rest|got|superagent|fetch|ky\b|webclient|aiohttp|dio|reqwest|resty|chopper|ureq|surf`)
	// RestTemplate, restClient - but not "securestorage", which contains "rest"
	restRecvRe   = regexp.MustCompile(`(?i)(?:^|[^a-z])rest|resttemplate|restclient`)
	urlArgRe     = regexp.MustCompile(`(?i)url|uri|endpoint|host|base|address`)
	cacheRecvRe  = regexp.MustCompile(`(?i)redis|cache|memcache|\brdb\b|\bkv\b`)
	dbRecvRe     = regexp.MustCompile(`(?i)(^|[^a-z])(cur|cursor|conn|connection|db|database|session|engine|pool|client|knex|sql|cmd|command|jdbc|tx|txn|transaction|em|entitymanager|context|ctx|dbcontext|work|w)\b|cursor|conn|database|dbcontext|jdbctemplate|entitymanager|sqlcommand|prisma|repository|repo$`)
	queueRecvRe  = regexp.MustCompile(`(?i)kafka|producer|publisher|channel|bus|broker|queue|sqs|sns|rabbit|template|topic|pubsub|nats|mq|amqp|stream`)
	httpVerbOfRe = regexp.MustCompile(`(?i)^(get|post|put|delete|patch|head)`)
	fetchMethod  = regexp.MustCompile(`(?i)method['"]?\s*:\s*['"](\w+)`)
	exchangeVerb = regexp.MustCompile(`HttpMethod\.(\w+)`)
)

var cacheOps = set("get", "set", "setex", "setnx", "hget", "hset", "hgetall", "hmget", "hmset", "incr", "decr", "incrby",
	"expire", "del", "delete", "exists", "mget", "mset", "lpush", "rpush", "lpop", "rpop", "lrange", "sadd", "smembers",
	"zadd", "zrange", "getex", "stringget", "stringset", "stringgetasync", "stringsetasync", "keydeleteasync",
	"hashgetasync", "hashsetasync", "getstringasync", "setstringasync", "getasync", "setasync", "removeasync", "opsforvalue")

var httpFuncs = set("fetch", "axios", "got", "urlopen", "ky", "superagent", "request")

var csharpHTTP = set("GetAsync", "PostAsync", "PutAsync", "DeleteAsync", "PatchAsync", "SendAsync", "GetStringAsync",
	"GetFromJsonAsync", "PostAsJsonAsync", "PutAsJsonAsync", "PatchAsJsonAsync", "GetByteArrayAsync", "GetStreamAsync")

var restTemplate = set("getForObject", "getForEntity", "postForObject", "postForEntity", "postForLocation",
	"exchange", "patchForObject")

var dbMethods = set("execute", "executemany", "executescript", "query",
	"QueryAsync", "QueryFirstAsync", "QueryFirstOrDefaultAsync", "QuerySingleAsync", "QuerySingleOrDefaultAsync",
	"ExecuteAsync", "ExecuteScalarAsync", "ExecuteReader", "ExecuteNonQuery", "ExecuteReaderAsync",
	"ExecuteNonQueryAsync", "ExecuteScalar", "Query", "Execute", "exec", "exec_params", "exec0", "exec1",
	"queryForObject", "queryForList", "update", "batchUpdate", "persist", "merge", "createQuery", "createNativeQuery",
	"scalars", "commit", "flush", "raw", "findOne", "findMany", "findUnique", "findFirst", "createMany",
	"upsert", "aggregate", "insertOne", "insertMany", "updateOne", "updateMany", "deleteOne", "deleteMany",
	"find_one", "insert_one", "insert_many", "update_one", "delete_one", "countDocuments", "find",
	// Go database/sql, sqlx, pgx, gorm
	"Exec", "QueryRow", "QueryRowContext", "QueryContext", "ExecContext", "PrepareContext", "Prepare", "Select", "NamedExec",
	"Find", "First", "Create", "Save", "Updates", "Delete", "Raw", "Take", "Last", "Pluck",
	// Dart sqflite
	"rawQuery", "rawInsert", "rawUpdate", "rawDelete", "insert", "delete")

var dbAlways = set("executeQuery", "executeUpdate", "prepareStatement", "createStatement", "SaveChanges",
	"SaveChangesAsync", "ToListAsync", "FirstOrDefaultAsync", "SingleOrDefaultAsync", "FindAsync", "AddAsync",
	"ExecuteSqlRaw", "ExecuteSqlRawAsync", "FromSqlRaw", "FromSqlInterpolated", "AnyAsync", "CountAsync",
	"sqlite3_exec", "sqlite3_prepare_v2", "sqlite3_step", "PQexec", "PQexecParams", "mysql_query")

var springDataRe = regexp.MustCompile(`^(save|saveAll|saveAndFlush|find\w*|delete\w*|count\w*|exists\w*|getById|getReferenceById|getOne|flush)$`)

var queueMethods = set("SendMessage", "WriteMessages", "send", "produce", "ProduceAsync", "Produce", "publish", "Publish", "PublishAsync",
	"basic_publish", "BasicPublish", "sendToQueue", "send_message", "SendMessageAsync", "sendMessage",
	"send_and_wait", "convertAndSend", "add")

var sdks = []struct{ key, id, name string }{
	{"stripe", "ext:stripe", "Stripe API"}, {"sendgrid", "ext:sendgrid", "SendGrid API"},
	{"sgmail", "ext:sendgrid", "SendGrid API"}, {"twilio", "ext:twilio", "Twilio API"},
	{"openai", "ext:openai", "OpenAI API"}, {"anthropic", "ext:anthropic", "Anthropic API"},
	{"mailgun", "ext:mailgun", "Mailgun API"}, {"paypal", "ext:paypal", "PayPal API"},
	{"braintree", "ext:braintree", "Braintree API"}, {"octokit", "ext:github", "GitHub API"},
	{"slack", "ext:slack", "Slack API"}, {"firebase", "ext:firebase", "Firebase"},
	{"s3", "ext:s3", "AWS S3"}, {"boto3", "ext:aws", "AWS"}, {"algolia", "ext:algolia", "Algolia"},
	{"cloudinary", "ext:cloudinary", "Cloudinary"}, {"supabase", "ext:supabase", "Supabase"},
	{"auth0", "ext:auth0", "Auth0"}, {"mailchimp", "ext:mailchimp", "Mailchimp"}, {"mapbox", "ext:mapbox", "Mapbox"},
	{"firestore", "ext:firebase", "Firebase"}, {"onesignal", "ext:onesignal", "OneSignal"},
}

var knownHosts = map[string]string{
	"stripe.com": "Stripe API", "sendgrid.com": "SendGrid API", "twilio.com": "Twilio API",
	"openai.com": "OpenAI API", "anthropic.com": "Anthropic API", "github.com": "GitHub API",
	"googleapis.com": "Google APIs", "amazonaws.com": "AWS", "paypal.com": "PayPal API",
	"slack.com": "Slack API", "mailgun.net": "Mailgun API", "infisical.com": "Infisical",
	"openweathermap.org": "OpenWeather API", "cloudinary.com": "Cloudinary",
}

func set(xs ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
		m[strings.ToLower(x)] = true
	}
	return m
}

func urlish(c *ir.Call) bool {
	for _, s := range c.Strings {
		if strings.HasPrefix(s, "http") || strings.HasPrefix(s, "/") || strings.HasPrefix(s, "${") ||
			strings.HasPrefix(s, "{") || strings.Contains(s, "://") {
			return true
		}
	}
	return len(c.Args) > 0 && urlArgRe.MatchString(c.Args[0])
}

// classify recognises calls to the outside world. It is only used for calls
// that did not resolve to a function in the project.
func (p *project) classify(f *ir.Func, c *ir.Call, recvType string) *link {
	if c.InQuery {
		return nil // part of a query an outer call runs (EF Core LINQ)
	}
	recv := strings.ToLower(c.Recv + " " + recvType)
	name := c.Name
	lname := strings.ToLower(name)
	first := ""
	if len(c.Args) > 0 {
		first = c.Args[0]
	}
	httpLink := func(method string) *link {
		return &link{kind: linkHTTP, method: method, url: urlFromArg(first, c.Strings), expr: first, hint: first + " " + strings.Join(c.Strings, " ")}
	}

	// Flutter's BuildContext (context.select, context.read) is UI state, never a database or cache.
	if recvType == "BuildContext" || (f.File.Lang == lang.Dart && strings.Split(c.Recv, ".")[0] == "context") {
		return nil
	}
	// Cache
	if c.Recv != "" && cacheRecvRe.MatchString(recv) && cacheOps[lname] {
		return &link{kind: linkCache}
	}
	// Real-time pushes: SignalR Clients.All/Group(...).SendAsync("Event"), Socket.IO io.emit("event").
	if (lname == "sendasync" || lname == "sendcoreasync") && strings.Contains(recv, "clients") {
		return &link{kind: linkQueue, flavor: "SignalR", topic: firstLiteral(c)}
	}
	if lname == "emit" && socketRecvRe.MatchString(recv) && firstLiteral(c) != "" {
		return &link{kind: linkQueue, flavor: "Socket.IO", topic: firstLiteral(c)}
	}
	// Mail servers: SmtpClient/MailKit, smtplib, nodemailer, JavaMail.
	if mailSend[lname] && (strings.Contains(recv, "smtp") || mailImportRe.MatchString(importsText(f.File))) && mailRecvRe.MatchString(recv) {
		return &link{kind: linkSDK, url: "ext:smtp", hint: "SMTP mail server"}
	}
	// HTTP
	switch {
	case c.Recv == "" && httpFuncs[lname] && urlish(c):
		m := "GET"
		if mm := fetchMethod.FindStringSubmatch(c.AllText); mm != nil {
			m = strings.ToUpper(mm[1])
		}
		return httpLink(m)
	case c.Recv != "" && httpVerbOfRe.MatchString(lname) && len(lname) <= 6 && httpRecvRe.MatchString(recv) && urlish(c):
		return httpLink(strings.ToUpper(lname))
	case c.Recv != "" && (lname == "request" || lname == "fetch") && httpRecvRe.MatchString(recv) && urlish(c):
		return httpLink("ANY")
	case restTemplate[name] || (c.Recv != "" && (name == "put" || name == "delete") && restRecvRe.MatchString(recv)):
		m := "ANY"
		if mm := httpVerbOfRe.FindStringSubmatch(name); mm != nil {
			m = strings.ToUpper(mm[1])
		}
		if mm := exchangeVerb.FindStringSubmatch(c.AllText); mm != nil {
			m = mm[1]
		}
		return httpLink(m)
	case csharpHTTP[name] && (strings.Contains(recv, "http") || clientRecvRe.MatchString(c.Recv)):
		m := "ANY"
		if mm := httpVerbOfRe.FindStringSubmatch(name); mm != nil {
			m = strings.ToUpper(mm[1])
		}
		return httpLink(m)
	case name == "uri" && strings.Contains(recv, "webclient") || (name == "create" && c.Recv == "URI" && urlish(c)):
		return httpLink("ANY")
	case c.Recv == "cpr" && httpVerbOfRe.MatchString(lname):
		return httpLink(strings.ToUpper(lname))
	case name == "curl_easy_setopt" && strings.Contains(c.AllText, "CURLOPT_URL") && len(c.Args) >= 3:
		return &link{kind: linkHTTP, method: "ANY", url: unquoteSimple(c.Args[2]), expr: c.Args[2], hint: c.Args[2]}
	case strings.Contains(strings.ToLower(recvType), "client") && httpVerbOfRe.MatchString(lname) && len(lname) <= 6 && urlish(c):
		return httpLink(strings.ToUpper(lname))
	}
	// A request built first and sent later: Go http.NewRequest("POST", url, body) then
	// client.Do(req); Dart http.Request(method, uri) then client.send(request).
	if ((name == "NewRequest" || name == "NewRequestWithContext") && strings.Contains(recv, "http")) || (name == "Request" && c.Recv == "http") {
		args, strs := c.Args, c.ArgStrs
		if name == "NewRequestWithContext" && len(args) > 0 {
			args, strs = args[1:], strs[min(1, len(strs)):]
		}
		if len(args) >= 2 {
			m := methodFromArg(strings.TrimPrefix(strings.TrimSpace(args[0]), "http.Method"))
			if m == "" {
				if v := strings.ToUpper(strings.Trim(strings.TrimPrefix(strings.TrimSpace(args[0]), "http.Method"), "\"'`")); httpVerbOfRe.MatchString(v) && len(v) <= 6 {
					m = v
				} else {
					m = "ANY"
				}
			}
			var s []string
			if len(strs) > 1 {
				s = strs[1]
			}
			return &link{kind: linkHTTP, method: m, url: urlFromArg(args[1], s), expr: args[1], hint: args[1]}
		}
	}
	// Rust: reqwest::get(url), ureq::get(url)
	if (c.Recv == "reqwest" || c.Recv == "ureq") && httpVerbOfRe.MatchString(lname) {
		return httpLink(strings.ToUpper(lname))
	}
	// Database
	switch {
	case c.Recv == "sqlx" && strings.HasPrefix(lname, "query"): // sqlx::query("..."), sqlx::query!
		return &link{kind: linkDB}
	case (lname == "load" || lname == "get_result" || lname == "get_results" || lname == "execute") && len(c.Args) > 0 && strings.Contains(strings.ToLower(c.Args[len(c.Args)-1]), "conn"): // diesel
		return &link{kind: linkDB}
	case dbAlways[name]:
		return &link{kind: linkDB}
	case strings.Contains(recv, ".objects") || strings.HasPrefix(c.Recv, "prisma."):
		return &link{kind: linkDB}
	case c.Recv != "" && dbMethods[name] && dbRecvRe.MatchString(recv):
		return &link{kind: linkDB}
	case recvType != "" && springDataRe.MatchString(name) && p.isRepository(f, recvType):
		return &link{kind: linkDB}
	}
	// Queue producers
	if c.Recv != "" && queueMethods[name] && queueRecvRe.MatchString(recv) {
		t := ""
		if ts := topicArg(c); ts != "" {
			t = ts
		}
		return &link{kind: linkQueue, topic: t}
	}
	// SDKs (Stripe, SendGrid...)
	if c.Recv != "" {
		root := strings.ToLower(strings.Split(c.Recv, ".")[0])
		src := ""
		for _, im := range f.File.Imports {
			if strings.EqualFold(im.Alias, root) || im.Names[strings.Split(c.Recv, ".")[0]] != "" {
				src = strings.ToLower(im.Source)
			}
		}
		for _, s := range sdks {
			if sdkMatch(s.key, root, src, recvType) {
				return &link{kind: linkSDK, url: s.id, hint: s.name}
			}
		}
	}
	return nil
}

var (
	mailSend     = set("send", "sendasync", "sendmail", "send_message", "sendmessage", "sendMail")
	mailImportRe = regexp.MustCompile(`(?i)mailkit|smtplib|nodemailer|System\.Net\.Mail|javax\.mail|jakarta\.mail|smtp`)
	mailRecvRe   = regexp.MustCompile(`(?i)\bclient\b|_client\b|smtp|transport|mailer|\bserver\b|\bs\b`)
	socketRecvRe = regexp.MustCompile(`(?i)\bio\b|socket|nsp|namespace|\bto\(|room`)
	clientRecvRe = regexp.MustCompile(`(?i)(^|[._])_?(client|api|rest|httpclient)\w*$`)
	literalArgRe = regexp.MustCompile("^[$@fbru]*[\"'`]")
)

func importsText(f *ir.File) string {
	var b strings.Builder
	for _, im := range f.Imports {
		b.WriteString(im.Source + " ")
	}
	return b.String()
}

// firstLiteral returns the first argument when it is a string literal.
func firstLiteral(c *ir.Call) string {
	if len(c.Args) > 0 && literalArgRe.MatchString(c.Args[0]) && len(c.Strings) > 0 {
		return c.Strings[0]
	}
	return ""
}

var topicKwRe = regexp.MustCompile(`(?i)topic['"]?\s*[:=]\s*['"]([^'"]+)['"]`)

func topicArg(c *ir.Call) string {
	if m := topicKwRe.FindStringSubmatch(c.AllText); m != nil {
		return m[1]
	}
	if len(c.Args) > 0 && len(c.Strings) > 0 && strings.HasPrefix(strings.TrimLeft(c.Args[0], "@$fbr"), `"`) || len(c.Args) > 0 && len(c.Strings) > 0 && strings.HasPrefix(c.Args[0], "'") {
		return c.Strings[0]
	}
	return ""
}

func (p *project) isRepository(f *ir.Func, typ string) bool {
	if strings.HasSuffix(typ, "Repository") || strings.HasSuffix(typ, "Repo") || strings.HasSuffix(typ, "Dao") || strings.HasSuffix(typ, "DAO") {
		return true
	}
	for _, c := range p.classes[p.svcOf[f.File]][typ] {
		for _, b := range c.Bases {
			if strings.HasSuffix(b, "Repository") {
				return true
			}
		}
	}
	return false
}

var urlPropRe = regexp.MustCompile("(?i)\\b(?:url|uri|path|endpoint)['\"]?\\s*:\\s*[`'\"]([^`'\"]+)")

// urlFromArg: for an options object ({ url: '/x', headers: {...} }) the url
// property; otherwise the string pieces joined (BASE + "/x" + "/y").
func urlFromArg(arg string, strs []string) string {
	if strings.HasPrefix(strings.TrimSpace(arg), "{") {
		if m := urlPropRe.FindStringSubmatch(arg); m != nil {
			return m[1]
		}
	}
	return strings.Join(strs, "")
}

var sdkSepRe = regexp.MustCompile(`[/@._:-]+`)

// sdkMatch: the receiver is the SDK itself (stripe.charges, sgMail.send), its
// type starts with the name (StripeClient), or it was imported from that package.
// Substrings of unrelated identifiers don't count.
func sdkMatch(key, root, src, recvType string) bool {
	r := strings.ToLower(root)
	if r == key || strings.TrimSuffix(strings.TrimSuffix(r, "_client"), "client") == key {
		return true
	}
	if t := strings.ToLower(recvType); t != "" && strings.HasPrefix(t, key) && len(key) >= 4 {
		return true
	}
	if len(key) >= 6 && strings.HasPrefix(r, key) { // FirebaseFirestore.instance, OneSignal.shared
		return true
	}
	for _, seg := range sdkSepRe.Split(src, -1) {
		if seg == key {
			return true
		}
	}
	return false
}

func unquoteSimple(s string) string { return strings.Trim(strings.TrimSpace(s), "\"'`") }

// ---- matching HTTP calls to routes ----

var hostRe = regexp.MustCompile(`^[a-zA-Z][\w+.-]*://([^/:?#${}]+)(:\d+)?`)

// matchRoute finds the route an HTTP call reaches. It returns the matching
// routes (several = ambiguous) or, when none match, the external host.
func (p *project) matchRoute(from *discover.Service, l *link, routes []*route) (matches []*route, host string) {
	u := strings.TrimSpace(l.url)
	if m := hostRe.FindStringSubmatch(u); m != nil {
		host = strings.ToLower(m[1])
		u = u[len(m[0]):]
	}
	u = regexp.MustCompile(`^(\$\{[^}]*\}|\{[^}]*\})+`).ReplaceAllString(u, "")
	segs := segments(u)
	noPath := len(segs) == 0 && !strings.Contains(u, "/") // nothing to match a route against

	hint := strings.ToLower(l.hint + " " + host)
	var hinted []*discover.Service
	for _, s := range p.services {
		if s != from && len(s.Name) >= 3 && strings.Contains(hint, strings.ToLower(s.Name)) {
			hinted = append(hinted, s)
		}
	}
	isHinted := func(s *discover.Service) bool {
		for _, h := range hinted {
			if h == s {
				return true
			}
		}
		return false
	}

	best := 0
	for _, r := range routes {
		if noPath {
			break
		}
		if r.svc == from && !isHinted(r.svc) {
			continue
		}
		if len(hinted) > 0 && !isHinted(r.svc) {
			continue
		}
		score := pathScore(segs, r.segs)
		if score == 0 {
			continue
		}
		if l.method == r.method || r.method == "ANY" || l.method == "ANY" {
			score++
		} else {
			score -= 20
		}
		if score <= 0 {
			continue
		}
		if score > best {
			best, matches = score, []*route{r}
		} else if score == best {
			matches = append(matches, r)
		}
	}
	if len(matches) == 0 && len(hinted) == 1 {
		host = hinted[0].Name + " (no matching route found)"
	}
	return matches, host
}

// pathScore ranks how well a route matches a URL path: same length beats a
// route that only matches the end of the URL (behind a prefix), and every
// literal segment that matches exactly adds to the score. 0 = no match.
func pathScore(url, rt []string) int {
	if len(url) == 0 && len(rt) == 0 {
		return 10
	}
	if len(url) == 0 || len(rt) == 0 || len(rt) > len(url) {
		return 0
	}
	off := len(url) - len(rt)
	literal := 0
	for i, s := range rt {
		u := url[off+i]
		if s != u && s != "*" && u != "*" {
			return 0
		}
		if s == u && s != "*" {
			literal++
		}
	}
	if literal == 0 {
		return 0
	}
	if off == 0 {
		return 10 + literal
	}
	return 5 + literal
}

// ---- timeouts, retries, fallbacks ----

var (
	pyTimeoutRe   = regexp.MustCompile(`\btimeout\s*=\s*\(?\s*([\d.]+)`)
	jsTimeoutRe   = regexp.MustCompile(`\btimeout['"]?\s*:\s*([\d_]+)`)
	tsTimeoutRe   = regexp.MustCompile(`Timeout\s*=\s*TimeSpan\.From(Seconds|Milliseconds)\(\s*([\d.]+)`)
	javaTimeoutRe = regexp.MustCompile(`(?i)timeout\w*\(\s*Duration\.of(Seconds|Millis)\(\s*(\d+)`)
	readTimeoutRe = regexp.MustCompile(`set(?:Read|Connect)Timeout\(\s*(\d+)`)
	tenacityRe    = regexp.MustCompile(`stop_after_attempt\(\s*(\d+)`)
	retryableRe   = regexp.MustCompile(`@Retryable\b(?:.*maxAttempts\s*=\s*(\d+))?`)
	r4jRetryRe    = regexp.MustCompile(`@Retry\b`)
	pollyRe       = regexp.MustCompile(`(?:Wait)?(?:And)?Retry(?:Async|Forever)?\(\s*(\d+)`)
	axiosRetryRe  = regexp.MustCompile(`retries\s*:\s*(\d+)`)
	maxRetriesRe  = regexp.MustCompile(`(?i)max_?retries\s*[=:]\s*(\d+)`)
	fallbackDecRe = regexp.MustCompile(`fallbackMethod|@CircuitBreaker\([^)]*fallback`)
)

func atof(s string) float64 {
	v, _ := strconv.ParseFloat(strings.ReplaceAll(s, "_", ""), 64)
	return v
}

func timeoutMs(f *ir.Func, c *ir.Call) int {
	if m := pyTimeoutRe.FindStringSubmatch(c.AllText); m != nil && f.File.Lang == "python" {
		return int(atof(m[1]) * 1000)
	}
	if m := jsTimeoutRe.FindStringSubmatch(c.AllText); m != nil {
		return int(atof(m[1]))
	}
	return fileMemo(f.File, "timeout", func() int {
		if m := tsTimeoutRe.FindStringSubmatch(f.File.Text); m != nil {
			if m[1] == "Seconds" {
				return int(atof(m[2]) * 1000)
			}
			return int(atof(m[2]))
		}
		if m := javaTimeoutRe.FindStringSubmatch(f.File.Text); m != nil {
			if m[1] == "Seconds" {
				return int(atof(m[2]) * 1000)
			}
			return int(atof(m[2]))
		}
		if m := readTimeoutRe.FindStringSubmatch(f.File.Text); m != nil {
			return int(atof(m[1]))
		}
		return 0
	})
}

// fileMemo computes a fact about a whole file once per scan.
func fileMemo(f *ir.File, key string, compute func() int) int {
	if v, ok := f.Memo[key]; ok {
		return v
	}
	if f.Memo == nil {
		f.Memo = map[string]int{}
	}
	v := compute()
	f.Memo[key] = v
	return v
}

func retries(f *ir.Func, c *ir.Call) int {
	for _, d := range f.Decorators {
		if m := tenacityRe.FindStringSubmatch(d); m != nil {
			return int(atof(m[1])) - 1
		}
		if m := retryableRe.FindStringSubmatch(d); m != nil {
			if m[1] != "" {
				return int(atof(m[1])) - 1
			}
			return 2
		}
		if r4jRetryRe.MatchString(d) {
			return 2 // resilience4j default: 3 attempts
		}
	}
	if m := maxRetriesRe.FindStringSubmatch(c.AllText); m != nil {
		return int(atof(m[1]))
	}
	return fileMemo(f.File, "retries", func() int {
		text := f.File.Text
		if strings.Contains(text, "Polly") || strings.Contains(text, "Policy") {
			if m := pollyRe.FindStringSubmatch(text); m != nil {
				return int(atof(m[1]))
			}
		}
		if strings.Contains(text, "axios-retry") || strings.Contains(text, "axiosRetry") {
			if m := axiosRetryRe.FindStringSubmatch(text); m != nil {
				return int(atof(m[1]))
			}
		}
		return 0
	})
}

var (
	breakerDecRe  = regexp.MustCompile(`(?i)@(?:\w+\.)?\w*(?:circuit|breaker)\w*\b|@HystrixCommand`)
	breakerTextRe = regexp.MustCompile(`\b(?:Advanced)?CircuitBreaker(?:Async)?\s*[(<]|\bAddCircuitBreaker\b|\bAddStandardResilienceHandler\b|\bnew\s+CircuitBreaker\s*\(|\bpybreaker\.|\bCircuitBreaker\.of\s*\(|\bcircuitBreakerFactory\b`)
)

// breaker reports whether a circuit breaker guards the calls in f: a decorator on
// the function, or a breaker policy configured in its file.
func breaker(f *ir.Func) bool {
	for _, d := range f.Decorators {
		if breakerDecRe.MatchString(d) {
			return true
		}
	}
	return fileMemo(f.File, "breaker", func() int {
		if breakerTextRe.MatchString(f.File.Text) {
			return 1
		}
		return 0
	}) == 1
}

func fallback(f *ir.Func, c *ir.Call) bool {
	if c.Fallback {
		return true
	}
	for _, d := range f.Decorators {
		if fallbackDecRe.MatchString(d) {
			return true
		}
	}
	return false
}

// ---- infrastructure naming ----

type flavor struct {
	re       *regexp.Regexp
	id, name string
}

var dbFlavors = []flavor{
	{regexp.MustCompile(`(?i)postgres|psycopg|npgsql|asyncpg|pgx|pqxx|libpq|\bpg\b|"pg"`), "db:postgres", "PostgreSQL"},
	{regexp.MustCompile(`(?i)mysql|mariadb`), "db:mysql", "MySQL"},
	{regexp.MustCompile(`(?i)sqlserver|mssql|SqlClient`), "db:sqlserver", "SQL Server"},
	{regexp.MustCompile(`(?i)sqlite`), "db:sqlite", "SQLite"},
	{regexp.MustCompile(`(?i)mongo`), "db:mongodb", "MongoDB"},
	{regexp.MustCompile(`(?i)dynamodb`), "db:dynamodb", "DynamoDB"},
	{regexp.MustCompile(`(?i)cassandra`), "db:cassandra", "Cassandra"},
}

var queueFlavors = []flavor{
	{regexp.MustCompile(`(?i)kafka`), "kafka", "Kafka"},
	{regexp.MustCompile(`(?i)rabbit|amqp`), "rabbitmq", "RabbitMQ"},
	{regexp.MustCompile(`(?i)\bsqs\b|aws-sdk.*sqs|SQS`), "sqs", "SQS"},
	{regexp.MustCompile(`(?i)\bnats\b`), "nats", "NATS"},
	{regexp.MustCompile(`(?i)pubsub`), "pubsub", "Pub/Sub"},
	{regexp.MustCompile(`(?i)celery`), "celery", "Celery"},
	{regexp.MustCompile(`(?i)bullmq|\bbull\b`), "bull", "BullMQ"},
}

// serviceText is everything that hints at which infrastructure a service uses.
// It reads every file once per scan: callers ask for it for each database call.
func (p *project) serviceText(s *discover.Service) string {
	if t, ok := p.svcText[s]; ok {
		return t
	}
	if p.svcText == nil {
		p.svcText = map[*discover.Service]string{}
	}
	t := buildServiceText(s)
	p.svcText[s] = t
	return t
}

func buildServiceText(s *discover.Service) string {
	var b strings.Builder
	b.WriteString(s.ConfigText)
	for _, f := range s.Files {
		for _, im := range f.Imports {
			b.WriteString(" " + im.Source)
		}
		// Go: the driver is named where the database is opened, sql.Open("postgres", dsn)
		for _, m := range sqlOpenRe.FindAllStringSubmatch(f.Text, -1) {
			b.WriteString(" " + m[1])
		}
	}
	return b.String()
}

var sqlOpenRe = regexp.MustCompile(`\bsql[x]?\.(?:Open|Connect|MustConnect)\(\s*"(\w+)"`)

// flavorOf picks a service's database or broker flavour once per scan.
func (p *project) flavorOf(s *discover.Service, kind string, fl []flavor) *flavor {
	key := kind + "|" + s.Dir
	if f, ok := p.flavors[key]; ok {
		return f
	}
	if p.flavors == nil {
		p.flavors = map[string]*flavor{}
	}
	f := pickFlavor(fl, p.serviceText(s), p.rootCfg)
	p.flavors[key] = f
	return f
}

func pickFlavor(fl []flavor, texts ...string) *flavor {
	for _, t := range texts {
		var found []*flavor
		for i := range fl {
			if fl[i].re.MatchString(t) {
				found = append(found, &fl[i])
			}
		}
		if len(found) == 1 {
			return found[0]
		}
		if len(found) > 1 {
			return found[0]
		}
	}
	return nil
}
