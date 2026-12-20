package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"github.com/dchest/captcha"
	bolt "go.etcd.io/bbolt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed ui/* sdk/*
var files embed.FS
var tpl = template.Must(template.New("").Funcs(template.FuncMap{"version": func() string { return releaseVersion }, "selected": func(list []string, id string) bool { return slices.Contains(list, id) }, "splitFields": strings.Fields, "payload": func(s string) string { b, _ := json.Marshal(map[string]string{"q": s}); return string(b) }, "category": categoryURL, "money": money, "offer": offer, "height": barHeight, "rich": richText}).ParseFS(files, "ui/*.html"))
var env = readEnv
var base = env("SITE_URL")

type Day struct {
	Date string
	Metrics
}
type Page struct {
	AdminEntry string
	Homepage
	AIPage
	Directory
	ContentStats
	SearchData
	Loyalty
	Business
	DeliveryPage
	SourcePage
	Portal
	Growth
	Platform
	Studio
	AuthOptions
	Sent bool
	Commerce
	Ops
	Community
	Dashboard
	ConfigPage
	Sponsors                      []string
	Prev, Next, Income, Joins     int
	Plans                         []Plan
	Audit, Wallet, Usage, Finance []string
	Trend                         []Day
	Peak                          int
	Groups                        []string
	Latest, Hot                   []API
	Site                          Settings
	Date                          string
	Me                            User
	Users                         []User
	Orders                        []Order
	Channels                      map[string]string
	Links                         []Link
	Support                       int
	Question, Token, NewKeyPlain  string
	AutoBill                      AutoBillConfig
	Webhook                       WebhookConfig
	WebhookLogs                   []string
	FailedHooks                   []WebhookJob
	Pipelines                     []Pipeline
	PipeAPIs                      []API
	Title, Desc, Base, Path       string
	Items                         []API
	Item                          API
	Total                         int
}

func page(w http.ResponseWriter, r *http.Request) {
	p := Page{Date: updated, Title: "接口目录", Desc: "溪流 API 提供汇率、时间、编码与开发工具接口，支持中文文档和在线调试。", Base: base, Path: r.URL.Path}
	if e := db.View(func(t *bolt.Tx) error {
		if strings.HasPrefix(p.Path, "/admin/") {
			if p.Path != adminEntry(t) {
				p.Path = ""
				return nil
			}
			p.AdminEntry = read[string](t, "admin-entry")
			p.Path = defaultEntry
		}
		c := pageCatalog(t)
		if p.Path == "/" {
			c.prepareRows()
		}
		for i, a := range c.items {
			if a.ID == "title" || a.ID == "favicon" || a.ID == "dns" || a.ID == "ssl" {
				if !trusted("SITE_DOMAINS", a.Sample) {
					a.Sample = strings.TrimSpace(strings.Split(env("SITE_DOMAINS"), ",")[0])
				}
			}
			if a.closed() || a.Missing {
				continue
			}
			p.Items = append(p.Items, a)
			if p.Path == "/" {
				p.SearchRows = append(p.SearchRows, c.rows[i])
			}
			p.Total += a.Calls
			if a.ID == r.PathValue("id") {
				p.Item = a
				p.Title = a.Name + "接口"
				p.Desc = a.Desc
				if a.SEO != "" {
					p.Title = a.SEO
				}
			}
		}
		p.Site = settings(t)
		if p.Path == "/" {
			homepage(t, &p)
			p.Popular, p.KeywordsTop = popularSearches(t, p.Items)
			p.KeywordsTop = visibleTerms(p.KeywordsTop, p.Items)
			p.Title = p.Site.Title
			p.Desc = p.Site.Desc
		}
		for _, a := range p.Items {
			if !a.NoIndex && !slices.Contains(p.Groups, a.Group) {
				p.Groups = append(p.Groups, a.Group)
			}
		}
		if p.Path == "/" {
			for _, a := range p.Items {
				if !a.NoIndex {
					p.Latest = append(p.Latest, a)
					p.Hot = append(p.Hot, a)
				}
			}
			sort.SliceStable(p.Latest, func(i, j int) bool { return p.Latest[i].Seq > p.Latest[j].Seq })
			p.Latest = p.Latest[:min(4, len(p.Latest))]

			sort.SliceStable(p.Hot, func(i, j int) bool { return p.Hot[i].Calls > p.Hot[j].Calls })
			p.Hot = p.Hot[:min(4, len(p.Hot))]
		}
		populate(t, r, &p)
		communityPage(t, r, &p)
		commercePage(t, &p)
		studio(t, &p)
		developerOps(t, &p)
		platformPage(t, &p)
		growthPage(t, r, &p)
		portalPage(t, r, &p)
		businessPage(t, r, &p)
		loyaltyPage(t, &p)
		searchDetails(t, &p)
		p.Canonical = p.Path
		if p.Path == "/" {
			p.directory(r)
		}
		return nil
	}); e != nil {
		log.Print(e)
		http.Error(w, "数据库暂不可用", 503)
		return
	}

	if p.Path == "" {
		http.NotFound(w, r)
		return
	}
	if p.Path == defaultEntry {
		p.Canonical = r.URL.Path
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	if r.PathValue("slug") != "" && p.Article.Slug == "" {
		notFound(w, r)
		return
	}
	if p.Path == "/member" && p.Me.Name != "" && memberFile(w, p, r.URL.Query().Get("export")) {
		return
	}
	if p.Path == "/member" && p.Me.Name != "" && r.URL.Query().Get("export") == "csv" {
		logCSV(w, p.Usage)
		return
	}
	if r.PathValue("lesson") != "" && p.Lesson.ID == "" {
		notFound(w, r)
		return
	}
	if p.Category != "" && len(p.Items) == 0 {
		notFound(w, r)
		return
	}
	if (p.Path == "/member" || p.Path == "/developer") && p.Me.Name == "" {
		http.Redirect(w, r, "/login", 303)
		return
	}
	if r.PathValue("id") != "" && p.Item.ID == "" {
		notFound(w, r)
		return
	}
	if p.Path == "/" || p.Path == "/posts" && len(p.Articles) > 0 || p.Item.ID != "" && !p.Item.NoIndex || p.Article.Slug != "" || p.Category != "" || p.Lesson.ID != "" || p.Path == "/ranking" || p.Path == "/guide" || p.Path == "/status" {
		trackPage(r, p)
	}
	if e := tpl.ExecuteTemplate(w, "index.html", p); e != nil {
		log.Print(e)
	}
}
func main() {
	if slices.Contains(os.Args[1:], "--show-admin-login") {
		if err := showAdminEntry(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if slices.Contains(os.Args[1:], "--reset-admin-password") {
		if err := runResetAdminPassword(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "http" && u.Scheme != "https" {
		log.Fatal("SITE_URL 请使用不带路径和末尾斜线的站点地址")
	}
	var e error
	db, e = bolt.Open("stream.db", 0600, &bolt.Options{Timeout: time.Second})
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	db.MaxBatchDelay = time.Millisecond
	if e = db.Update(func(t *bolt.Tx) error { _, e := t.CreateBucketIfNotExists([]byte("site")); return e }); e != nil {
		log.Fatal(e)
	}
	if e = db.Update(migrate); e != nil {
		log.Fatal(e)
	}
	if e = db.View(loadRuntimeConfig); e != nil {
		log.Fatal(e)
	}
	if e = db.View(loadDelivery); e != nil {
		log.Fatal(e)
	}
	if e = db.Update(versionHistory); e != nil {
		log.Fatal(e)
	}
	if e = db.Update(initAdmin); e != nil {
		log.Fatal(e)
	}
	_ = os.Unsetenv("ADMIN_PASSWORD")
	addr := env("LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var wg sync.WaitGroup
	startLoop := func(name string, fn func(context.Context)) {
		wg.Go(func() {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("后台任务 %s 异常恢复: %v", name, rec)
				}
			}()
			fn(ctx)
		})
	}
	startLoop("pollPending", pollPending)
	connectCache()
	if e = db.Update(recoverAI); e != nil {
		log.Fatal(e)
	}
	startLoop("aiLoop", aiLoop)
	startLoop("sendNotices", sendNotices)
	startLoop("maintenanceLoop", maintenanceLoop)
	startLoop("trafficLoop", trafficLoop)
	startLoop("webhookLoop", webhookLoop)
	startLoop("sendAlerts", sendAlerts)
	srv := &http.Server{
		Addr:              addr,
		Handler:           routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       12 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       time.Minute,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Print(base)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()
	select {
	case err := <-errCh:
		if err != nil {
			stop()
			wg.Wait()
			if shared != nil {
				_ = shared.Close()
			}
			log.Fatal(err)
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Print(err)
		}
		cancel()
		wg.Wait()
		if shared != nil {
			_ = shared.Close()
		}
	}
}

func siteFavicon(fallback http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var custom string
		if db != nil {
			_ = db.View(func(t *bolt.Tx) error {
				s := settings(t)
				if s.Favicon != "" && validLogoURL(s.Favicon) {
					custom = s.Favicon
				}
				return nil
			})
		}
		if custom != "" {
			w.Header().Set("Cache-Control", "no-cache")
			http.Redirect(w, r, custom, http.StatusFound)
			return
		}
		fallback(w, r)
	}
}
func routes() http.Handler {
	m := siteMux()
	return protected(m)
}
func siteMux() *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("GET /captcha/new", refreshCaptcha)
	m.Handle("GET /captcha/", http.StripPrefix("/captcha", captcha.Server(164, 54)))
	for _, path := range []string{"/recover", "/developer", "/ranking", "/guide", "/plans", "/login", "/register", "/member", "/sponsor"} {
		m.HandleFunc("GET "+path, page)
	}
	for _, path := range []string{"/apis.md", "/openapi.json", "/postman.json"} {
		m.HandleFunc("GET "+path, apiExports)
	}
	m.HandleFunc("GET /admin/find.json", adminFind)
	m.HandleFunc("GET /admin/live.json", liveJSON)
	m.HandleFunc("GET /admin/health.json", healthJSON)
	m.HandleFunc("GET /admin/metrics", metricsHandler)
	m.HandleFunc("GET /admin", adminPage)
	m.HandleFunc("GET /admin/{section}", adminPage)
	m.Handle("POST /search-hit/miss/{topic}", http.NewCrossOriginProtection().Handler(http.HandlerFunc(searchMiss)))
	m.Handle("POST /search-hit/{id}", http.NewCrossOriginProtection().Handler(http.HandlerFunc(searchHit)))
	m.Handle("POST /action", http.NewCrossOriginProtection().Handler(http.HandlerFunc(action)))
	m.HandleFunc("POST /notify/{channel}", notify)
	m.HandleFunc("GET /notify/epay", func(w http.ResponseWriter, r *http.Request) { r.SetPathValue("channel", "epay"); notify(w, r) })
	for _, file := range []string{"site.css", "site.js", "orbit.svg", "azure.svg", "river.svg", "harbor.svg", "violet.svg", "ridges.svg", "dusk.svg", "admin.css", "admin.js", "logo.svg", "favicon.ico", "apple-touch-icon.png"} {
		m.HandleFunc("GET /ui/"+file, staticAsset(file))
	}
	m.HandleFunc("GET /favicon.ico", siteFavicon(staticAsset("favicon.ico")))
	m.HandleFunc("GET /apple-touch-icon.png", staticAsset("apple-touch-icon.png"))
	m.HandleFunc("GET /knowledge.json", knowledge)
	m.HandleFunc("GET /covers/{slug}", publicCover)
	m.HandleFunc("GET /llms.txt", geoDocs)
	m.HandleFunc("GET /reference/{id}", geoDocs)
	m.HandleFunc("GET /read/{slug}", geoDocs)
	m.HandleFunc("GET /robots.txt", robots)
	m.HandleFunc("GET /sitemap.xml", sitemap)
	m.HandleFunc("GET /{part}", sitemap)
	m.HandleFunc("GET /indexnow-key.txt", indexKey)
	m.HandleFunc("GET /share/{id}", shareCard)
	m.HandleFunc("GET /{$}", page)
	m.HandleFunc("GET /directory", directoryCards)

	m.HandleFunc("GET /docs/{id}", page)
	m.HandleFunc("GET /category/{group}", page)
	m.HandleFunc("GET /status", page)
	m.HandleFunc("GET /status.json", statusFeed)
	m.HandleFunc("GET /pulse.json", homeJSON)
	m.HandleFunc("GET /sdk/{file}", downloadSDK)
	m.HandleFunc("POST /mcp", mcpHandler)
	m.HandleFunc("GET /mcp", mcpMethodHint)
	m.HandleFunc("GET /tools.json", aiToolsExport)
	m.HandleFunc("GET /posts", page)
	m.HandleFunc("GET /posts/{slug}", page)
	m.HandleFunc("GET /guide/{lesson}", page)
	m.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) { jsonReply(w, 404, "接口不存在") })
	m.HandleFunc("GET /v1/pipe", pipeCall)
	m.HandleFunc("POST /v1/pipe", pipeCall)
	m.HandleFunc("POST /v1/multi", multiCall)
	m.HandleFunc("GET /v1/{id}", call)
	m.HandleFunc("POST /v1/{id}", call)
	return m
}
func protected(m *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cw := &countedResponse{ResponseWriter: w, status: 200}
		w = cw
		defer measure(r, cw, time.Now())
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https: data:; style-src 'self' 'unsafe-inline'; script-src 'self' https://static.cloudflareinsights.com; connect-src 'self' https://cloudflareinsights.com; font-src 'self' data:; media-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self' https:; frame-src 'self'; frame-ancestors 'self'")
		if strings.HasPrefix(base, "https://") {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		limit := int64(65536)
		if r.URL.Path == "/action" {
			limit = 512 << 10
		}
		if len(r.URL.Path) >= 4 && r.URL.Path[:4] == "/v1/" {
			limit = 5 << 20
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if !allowed(r) {
			http.Error(w, "请求过于频繁，请稍后重试", 429)
			return
		}
		if r.Method == "GET" || r.Method == "HEAD" {
			if _, pattern := m.Handler(r); pattern == "" {
				gw, closeGzip := wrapGzip(w, r)
				defer closeGzip()
				notFound(gw, r)
				return
			}
		}
		gw, closeGzip := wrapGzip(w, r)
		defer closeGzip()
		m.ServeHTTP(gw, r)
	})
}
