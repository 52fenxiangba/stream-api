package main

import (
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type CheckDay struct {
	Date               string
	OK, Total, Percent int
}
type Ops struct {
	SystemHealth
	SEOMatches, SEOPage, SEOPages   int
	SEOFilter                       string
	Probes                          []string
	Checks                          []CheckDay
	Indexed, Excluded, NoKeywords   int
	BackupAt, VersionAction         string
	Automatic, CanUpdate, CanRevert bool
}

func opsPage(t *bolt.Tx, p *Page, q url.Values) {
	switch p.Tab {
	case "health":
		if p.Me.Admin {
			p.TraceQuery = strings.TrimSpace(q.Get("trace"))
			p.FailedOnly = q.Get("failed") == "1"
			p.assess(t)
		}
		p.AutoPause = read[bool](t, "autoPause")
		p.Probes = read[[]string](t, "probes")
		for _, a := range definitions(t) {
			if canProbe(a) {
				p.Items = append(p.Items, a)
			}
		}
		for i := 6; i >= 0; i-- {
			date := dateAgo(i)
			d := read[CheckDay](t, "probe:"+date)
			d.Date = date[5:]
			if d.Total > 0 {
				d.Percent = d.OK * 100 / d.Total
			}
			p.Checks = append(p.Checks, d)
		}
	case "seo":
		p.Search = strings.TrimSpace(q.Get("q"))
		p.SEOFilter = q.Get("filter")
		needle := strings.ToLower(p.Search)
		items := list(t)
		p.KeywordRows, p.KeywordTotal, p.SharedTerms = keywordMap(items, p.Search)
		for _, a := range items {
			if a.closed() || a.Missing {
				continue
			}
			if a.NoIndex {
				p.Excluded++
			} else {
				p.Indexed++
				if a.Keywords == "" {
					p.NoKeywords++
				}
			}
			if needle != "" && !strings.Contains(strings.ToLower(strings.Join([]string{a.Name, a.ID, a.Group, a.SEO, a.Keywords, a.LongTail}, " ")), needle) {
				continue
			}
			switch p.SEOFilter {
			case "thin":
				if a.NoIndex || a.Completeness() >= 60 {
					continue
				}
			case "tail":
				if a.NoIndex || a.LongTail != "" {
					continue
				}
			case "excluded":
				if !a.NoIndex {
					continue
				}
			case "answer":
				if a.NoIndex || a.Answer != "" {
					continue
				}
			case "desc":
				if a.NoIndex || a.SEODesc != "" {
					continue
				}
			case "keywords":
				if a.NoIndex || a.Keywords != "" {
					continue
				}
			case "faq":
				if a.NoIndex || a.FAQ != "" {
					continue
				}
			case "custom":
				if a.NoIndex || a.Answer == "" {
					continue
				}
			}
			p.Items = append(p.Items, a)
		}
		const size = 25
		p.SEOMatches = len(p.Items)
		p.SEOPages = max(1, (len(p.Items)+size-1)/size)
		n, _ := strconv.Atoi(q.Get("page"))
		p.SEOPage = max(1, min(n, p.SEOPages))
		p.Prev = p.SEOPage - 1
		if p.SEOPage < p.SEOPages {
			p.Next = p.SEOPage + 1
		}
		p.Items = p.Items[p.Prev*size : min(p.SEOPage*size, len(p.Items))]
	case "backup":
		p.SystemHealth.Versions = read[[]string](t, "version-history")
		p.Automatic = env("AUTO_BACKUP") == "1"
		p.BackupAt = read[string](t, "backupAt")
		p.VersionAction = read[string](t, "versionAction")
		p.CanUpdate = runtime.GOOS == "linux" && updateReady()
		path, _ := os.Executable()
		_, err := os.Stat(path + ".previous")
		p.CanRevert = runtime.GOOS == "linux" && env("ALLOW_UPGRADE") == "1" && err == nil
	}
}
func canProbe(a API) bool { return !a.Upload && !a.closed() && !missing(a) && a.ID != "ip" }
func configOps(t *bolt.Tx, r *http.Request, op string) error {
	f := r.PostFormValue
	if op == "probes" {
		ids := r.PostForm["probe"]
		if len(ids) > 100 {
			return fmt.Errorf("最多选择一百个接口")
		}
		valid := map[string]bool{}
		for _, a := range definitions(t) {
			valid[a.ID] = canProbe(a)
		}
		for _, id := range ids {
			if !valid[id] {
				return fmt.Errorf("无法巡检 %s", id)
			}
			delete(valid, id)
		}
		if e := put(t, "autoPause", f("autoPause") == "1" && len(ids) > 0); e != nil {
			return e
		}
		if e := put(t, "probe-offset", 0); e != nil {
			return e
		}
		return put(t, "probes", ids)
	}
	items := definitions(t)
	for i, a := range items {
		if a.ID == f("id") {
			if err := applySEO(t, &items[i], r); err != nil {
				return err
			}
			return saveCatalogSEO(t, items)
		}
	}
	return fmt.Errorf("找不到接口")
}
func applySEO(t *bolt.Tx, a *API, r *http.Request) error {
	old := seoCopy(*a)
	if err := editSEO(a, r); err != nil {
		return err
	}
	return rememberContent(t, "seo", a.ID, old, seoCopy(*a))
}
func saveCatalogSEO(t *bolt.Tx, items []API) error {
	if err := put(t, "catalog-v4", true); err != nil {
		return err
	}
	return put(t, "catalog", items)
}
func editSEO(a *API, r *http.Request) error {
	f := r.PostFormValue
	if len([]rune(f("seo"))) > 60 || len([]rune(f("seodesc"))) > 200 || len([]rune(f("keywords"))) > 120 {
		return fmt.Errorf("请缩短标题、描述或关键词")
	}
	if len([]rune(f("answertext"))) > 240 || len([]rune(f("usecase"))) > 240 {
		return fmt.Errorf("简答和应用场景各限 240 字")
	}
	if r.PostForm.Has("longtail") {
		var words []string
		for _, word := range strings.Split(f("longtail"), "\n") {
			word = strings.TrimSpace(word)
			if word == "" || slices.Contains(words, word) {
				continue
			}
			if len(words) >= 12 || len([]rune(word)) < 2 || len([]rune(word)) > 48 {
				return fmt.Errorf("长尾词每行 2 至 48 字，最多 12 条")
			}
			words = append(words, word)
		}
		a.LongTail = strings.Join(words, "\n")
	}
	if r.PostForm.Has("faq") {
		if _, err := parseFAQ(f("faq")); err != nil {
			return err
		}
		if len(f("faq")) > 24000 {
			return fmt.Errorf("常见问题过长")
		}
		a.FAQ = strings.TrimSpace(f("faq"))
	}
	a.Answer = strings.TrimSpace(f("answertext"))
	a.UseCase = strings.TrimSpace(f("usecase"))
	a.SEODesc = strings.TrimSpace(f("seodesc"))
	a.SEO = strings.TrimSpace(f("seo"))
	a.Keywords = strings.TrimSpace(f("keywords"))
	a.NoIndex = f("noindex") != ""
	return nil
}
func nextBatch(targets []API, offset int) ([]API, int) {
	if offset < 0 || offset >= len(targets) {
		offset = 0
	}
	end := min(offset+10, len(targets))
	next := end
	if end == len(targets) {
		next = 0
	}
	return targets[offset:end], next
}
func probeOnce() error {
	var targets []API
	if e := db.Update(func(t *bolt.Tx) error {
		if settings(t).Maintenance {
			return nil
		}
		ids := read[[]string](t, "probes")
		if len(ids) == 0 {
			return nil
		}
		for _, a := range definitions(t) {
			if slices.Contains(ids, a.ID) && canProbe(a) {
				targets = append(targets, a)
			}
		}
		next := 0
		targets, next = nextBatch(targets, read[int](t, "probe-offset"))
		return put(t, "probe-offset", next)
	}); e != nil {
		return e
	}
	for _, a := range targets {
		start := time.Now()
		var status int
		if a.ID == "qr" {
			_, status = picture("qr", a.Sample, nil)
		} else {
			_, status = source(a, a.Sample)
		}
		elapsed := time.Since(start).Microseconds()
		if e := db.Update(func(t *bolt.Tx) error {
			key := "probe:" + today()
			d := read[CheckDay](t, key)
			d.Total++
			if status == 200 {
				d.OK++
			}
			if e := put(t, key, d); e != nil {
				return e
			}
			if status >= 400 && status < 500 {
				return event(t, "alerts", fmt.Sprintf("%s · 巡检样例 HTTP %d，请检查参数", a.ID, status))
			}
			return observe(t, a.ID, status, elapsed)
		}); e != nil {
			return e
		}
	}
	return nil
}
func maintenanceLoop(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("维护任务单轮异常: %v", rec)
				}
			}()
			if env("AUTO_BACKUP") == "1" {
				if e := snapshot("backups", true); e != nil {
					log.Print(e)
					if err := db.Update(backupFailure); err != nil {
						log.Print(err)
					}
				}
			}
			if _, _, e := mapSnapshot(); e != nil {
				log.Print(e)
			}
			if e := pushNow(); e != nil {
				log.Print(e)
			}
			if e := pushPages(); e != nil {
				log.Print(e)
			}
			if e := db.Update(func(t *bolt.Tx) error {
				if err := cleanExpired(t); err != nil {
					return err
				}
				if err := archiveReports(t, trafficDate()); err != nil {
					return err
				}
				return expiryNotices(t, time.Now())
			}); e != nil {
				log.Print(e)
			}
			scheduleSEO()
			if aiConfig().Ready() {
				if e := db.Update(queueTutorial); e != nil {
					log.Print(e)
				}
			}
			if e := probeOnce(); e != nil {
				log.Print(e)
			}
		}()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

var snapshotLock sync.Mutex

func snapshot(dir string, daily bool) error { return makeSnapshot(dir, daily, false) }
func makeSnapshot(dir string, daily, verify bool) error {
	snapshotLock.Lock()
	defer snapshotLock.Unlock()
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	name := filepath.Join(dir, "stream-"+today()+".db")
	if daily {
		if _, e := os.Stat(name); e == nil {
			return nil
		}
	} else {
		name = filepath.Join(dir, "manual-"+uuid()+".db")
	}
	f, e := os.CreateTemp(dir, ".partial-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = db.View(func(t *bolt.Tx) error { _, err := t.WriteTo(f); return err })
	if e == nil {
		e = f.Sync()
	}
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	if daily || !verify {
		if _, err := verifySnapshotFile(f.Name(), filepath.Base(name)); err != nil {
			return err
		}
	}
	if e = os.Rename(f.Name(), name); e != nil {
		return e
	}
	if verify {
		msg, err := drill(dir, filepath.Base(name))
		if err != nil {
			return fmt.Errorf("升级已中止，快照演练失败")
		}
		if err = db.Update(func(t *bolt.Tx) error { return event(t, "checks", msg) }); err != nil {
			return err
		}
	}
	if daily {
		files, _ := filepath.Glob(filepath.Join(dir, "stream-????-??-??.db"))
		for len(files) > 7 {
			if _, err := time.Parse("stream-2006-01-02.db", filepath.Base(files[0])); err == nil {
				if err = os.Remove(files[0]); err != nil {
					return err
				}
			}
			files = files[1:]
		}
	}
	return db.Update(func(t *bolt.Tx) error {
		at := stamp() + " · " + filepath.Base(name)
		if err := put(t, "verified-snapshot", at); err != nil {
			return err
		}
		if daily {
			if err := put(t, "daily-checked", at); err != nil {
				return err
			}
			if read[string](t, "daily-problem") != "" {
				if err := event(t, "mail:admin", "每日快照已恢复并验证通过"); err != nil {
					return err
				}
				if err := put(t, "daily-problem", ""); err != nil {
					return err
				}
			}
		}
		return put(t, "backupAt", at)
	})
}
func updateReady() bool {
	u, e := url.Parse(env("UPGRADE_URL"))
	b, err := hex.DecodeString(env("UPGRADE_SHA256"))
	return env("ALLOW_UPGRADE") == "1" && e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && err == nil && len(b) == 32
}

var versionLock sync.Mutex
var pendingRestart bool

func stageLinux(dir string, src io.Reader, digest string) (string, error) {
	f, e := os.CreateTemp(dir, ".stream-update-")
	if e != nil {
		return "", e
	}
	ok := false
	defer func() {
		f.Close()
		if !ok {
			os.Remove(f.Name())
		}
	}()
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, h), io.LimitReader(src, 100<<20+1))
	if e != nil || n > 100<<20 || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), digest) {
		return "", fmt.Errorf("更新包校验失败")
	}
	bin, e := elf.NewFile(f)
	if e != nil || bin.Machine != elf.EM_X86_64 || bin.Type != elf.ET_EXEC && bin.Type != elf.ET_DYN {
		return "", fmt.Errorf("需要 Linux amd64 可执行文件")
	}
	if e = f.Chmod(0700); e != nil {
		return "", e
	}
	if e = f.Sync(); e != nil {
		return "", e
	}
	ok = true
	return f.Name(), nil
}
func changeVersion(op string) error {
	versionLock.Lock()
	defer versionLock.Unlock()
	if pendingRestart {
		return fmt.Errorf("请先重启服务")
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || env("ALLOW_UPGRADE") != "1" {
		return fmt.Errorf("未启用在线升级")
	}
	path, e := os.Executable()
	if e != nil {
		return e
	}
	prior := path + ".previous"
	next := prior
	if op != "upgrade" && op != "rollback" {
		return fmt.Errorf("无效的版本操作")
	}
	if op == "rollback" {
		if err := checkRollback(prior); err != nil {
			return err
		}
	}
	msg := "已回滚程序，等待重启"
	if op == "upgrade" {
		if !updateReady() {
			return fmt.Errorf("更新源配置无效")
		}
		download := client
		download.Timeout = 16 * time.Second
		res, e := download.Get(env("UPGRADE_URL"))
		if e != nil {
			return fmt.Errorf("下载失败")
		}
		defer drainAndClose(res.Body)
		if res.StatusCode != 200 {
			return fmt.Errorf("更新源状态 %d", res.StatusCode)
		}
		next, e = stageLinux(filepath.Dir(path), res.Body, env("UPGRADE_SHA256"))
		if e != nil {
			return e
		}
		defer os.Remove(next)
		msg = "已安装校验版本，等待重启"
	}
	if e = makeSnapshot("backups", false, true); e != nil {
		return e
	}
	if e = installProgram(path, next, op == "upgrade"); e != nil {
		return e
	}
	pendingRestart = true
	return db.Update(func(t *bolt.Tx) error {
		if e := event(t, "audit", msg); e != nil {
			return e
		}
		return put(t, "versionAction", stamp()+" · "+msg)
	})
}
func installProgram(path, next string, upgrade bool) error {
	var e error
	prior := path + ".previous"
	if upgrade {
		link := path + "." + uuid()
		if e = os.Link(path, link); e != nil {
			return e
		}
		defer os.Remove(link)
		if e = os.Rename(link, prior); e != nil {
			return e
		}
	}
	return os.Rename(next, path)
}

func backupFailure(t *bolt.Tx) error {
	if read[string](t, "daily-problem") != "" {
		return nil
	}
	if err := put(t, "daily-problem", stamp()); err != nil {
		return err
	}
	return event(t, "mail:admin", "每日快照创建或校验异常，请检查存储空间和服务日志")
}

func checkRollback(path string) error {
	bad := fmt.Errorf("上一版程序缺失或不是可执行的 Linux amd64 文件")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return bad
	}
	f, err := elf.Open(path)
	if err != nil {
		return bad
	}
	defer f.Close()
	if f.Class != elf.ELFCLASS64 || f.Machine != elf.EM_X86_64 || f.Type != elf.ET_EXEC && f.Type != elf.ET_DYN || f.Entry == 0 {
		return bad
	}
	return nil
}
