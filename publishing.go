package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"go/version"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type IndexPage struct{ Path, Hash, Sent, Indexed, BingIndexed string }
type SearchAdmin struct {
	NowOn, NowReady    bool
	NowPending         int
	NowHistory         []string
	PushOn, Configured bool
	Index              []IndexPage
	PushHistory        []string
}

func indexPages(t *bolt.Tx) []IndexPage {
	var pages []IndexPage
	add := func(path string, data any) {
		v, _ := json.Marshal(data)
		pages = append(pages, IndexPage{Path: path, Hash: fmt.Sprintf("%x", sha256.Sum256(v))})
	}
	add("/", settings(t))
	add("/guide", releaseVersion)
	add("/ranking", releaseVersion)
	add("/status", releaseVersion)
	groups := map[string][]API{}
	var groupOrder []string
	for _, a := range definitions(t) {
		if a.closed() || missing(a) || a.NoIndex {
			continue
		}
		if len(groups[a.Group]) == 0 {
			groupOrder = append(groupOrder, a.Group)
		}
		groups[a.Group] = append(groups[a.Group], a)
		if l := findTutorial(a.ID); l.ID != "" {
			add("/guide/"+a.ID, l)
		}
		add("/docs/"+a.ID, a)
	}
	posts := published(t, false)
	for _, group := range groupOrder {
		cfg := read[CategoryConfig](t, "group:"+group)
		related := topicPosts(posts, groups[group])
		if len(related) == 0 {
			add(categoryURL(group), cfg)
		} else {
			add(categoryURL(group), []any{cfg, related})
		}
	}
	if len(posts) > 0 {
		add("/posts", posts)
	}
	for _, a := range posts {
		add("/posts/"+a.Slug, a)
	}
	return pages
}
func searchAdmin(t *bolt.Tx) SearchAdmin {
	s := SearchAdmin{PushOn: base != "" && read[string](t, "push-site") == base, Configured: strings.HasPrefix(base, "https://") && env("BAIDU_TOKEN") != "", Index: indexPages(t), PushHistory: read[[]string](t, "push-history")}
	s.NowOn = base != "" && read[string](t, "indexnow-site") == base
	s.NowReady = strings.HasPrefix(base, "https://") && indexNowPattern.MatchString(env("INDEXNOW_KEY"))
	s.NowHistory = read[[]string](t, "now-history")
	for i := range s.Index {
		p := &s.Index[i]
		key := base + p.Path
		if read[string](t, "now-sent:"+key) != p.Hash {
			s.NowPending++
		}
		sent := read[IndexPage](t, "sent:"+key)
		if sent.Hash == p.Hash {
			p.Sent = sent.Sent
		}
		p.BingIndexed = read[string](t, "bing-indexed:"+key)
		p.Indexed = read[string](t, "indexed:"+key)
	}
	return s
}

var publisher = &http.Client{Timeout: 8 * time.Second, Transport: defaultTransport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func pushPages() error {
	if env("BAIDU_TOKEN") == "" || !strings.HasPrefix(base, "https://") {
		return nil
	}
	var batch []IndexPage
	var links []string
	if e := db.View(func(t *bolt.Tx) error {
		if read[string](t, "push-site") != base || read[PushRetry](t, retryKey("push-history")).Next > stamp() {
			return nil
		}
		for _, p := range searchAdmin(t).Index {
			if p.Sent == "" {
				batch = append(batch, p)
				links = append(links, base+p.Path)
				if len(batch) == 10 {
					break
				}
			}
		}
		return nil
	}); e != nil || len(batch) == 0 {
		return e
	}
	params := url.Values{"site": {base}, "token": {env("BAIDU_TOKEN")}}
	req, _ := http.NewRequest("POST", "https://data.zz.baidu.com/urls?"+params.Encode(), strings.NewReader(strings.Join(links, "\n")))
	req.Header.Set("Content-Type", "text/plain")
	res, e := publisher.Do(req)
	ok := false
	if e == nil {
		defer drainAndClose(res.Body)
		var v struct{ Success, Error int }
		ok = res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&v) == nil && v.Error == 0 && v.Success == len(batch)
	}
	return db.Update(func(t *bolt.Tx) error {
		if !ok {
			return pushFailed(t, "push-history", "未全部确认，保留待推送状态，请检查站点、令牌和配额")
		}
		for _, p := range batch {
			p.Sent = stamp()
			if e := put(t, "sent:"+base+p.Path, p); e != nil {
				return e
			}
		}
		if err := put(t, retryKey("push-history"), PushRetry{}); err != nil {
			return err
		}
		return event(t, "push-history", fmt.Sprintf("已提交 %d 条链接", len(batch)))
	})
}

type BackupFile struct {
	Name, Date string
	Size       int64
}
type BackupAdmin struct {
	Version      string
	Snapshots    []BackupFile
	BackupChecks []string
}

func safeSnapshot(name string) bool {
	return filepath.Base(name) == name && (strings.HasPrefix(name, "manual-") || strings.HasPrefix(name, "stream-")) && strings.HasSuffix(name, ".db") && !strings.ContainsAny(name, "/\\:")
}
func backupAdmin(t *bolt.Tx) BackupAdmin {
	a := BackupAdmin{Version: releaseVersion, BackupChecks: read[[]string](t, "checks")}
	files, _ := os.ReadDir("backups")
	for _, file := range files {
		info, e := file.Info()
		if e == nil && info.Mode().IsRegular() && safeSnapshot(file.Name()) {
			a.Snapshots = append(a.Snapshots, BackupFile{file.Name(), info.ModTime().In(zone).Format(time.DateTime), info.Size()})
		}
	}
	sort.Slice(a.Snapshots, func(i, j int) bool { return a.Snapshots[i].Date > a.Snapshots[j].Date })
	return a
}
func drill(dir, name string) (msg string, err error) {
	bad := fmt.Errorf("快照不可读或校验失败")
	if !safeSnapshot(name) {
		return "", bad
	}
	path := filepath.Join(dir, name)
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() {
		return "", bad
	}
	src, e := os.Open(path)
	if e != nil {
		return "", bad
	}
	defer src.Close()
	if actual, e := src.Stat(); e != nil || !os.SameFile(info, actual) {
		return "", bad
	}
	dst, e := os.CreateTemp("", "stream-drill-*.db")
	if e != nil {
		return "", bad
	}
	defer os.Remove(dst.Name())
	n, e := io.Copy(dst, src)
	if dst.Close() != nil || e != nil || n != info.Size() {
		return "", bad
	}
	return verifySnapshotFile(dst.Name(), name)
}
func verifySnapshotFile(path, name string) (msg string, err error) {
	bad := fmt.Errorf("快照不可读或校验失败")
	copyDB, e := bolt.Open(path, 0600, &bolt.Options{ReadOnly: true, Timeout: time.Second})
	if e != nil {
		return "", bad
	}
	defer copyDB.Close()
	e = copyDB.View(func(t *bolt.Tx) error {
		failed := false
		for range t.Check() {
			failed = true
		}
		b := t.Bucket([]byte("site"))
		if failed || b == nil {
			return bad
		}
		users, orders := 0, 0
		if e := b.ForEach(func(k, v []byte) error {
			if !json.Valid(v) {
				return bad
			}
			if strings.HasPrefix(string(k), "user:") {
				var u User
				if json.Unmarshal(v, &u) != nil || "user:"+u.Name != string(k) {
					return bad
				}
				users++
			}
			if strings.HasPrefix(string(k), "order:") {
				var o Order
				if json.Unmarshal(v, &o) != nil || "order:"+o.ID != string(k) {
					return bad
				}
				orders++
			}
			return nil
		}); e != nil {
			return e
		}
		var apis []API
		if raw := b.Get([]byte("catalog")); raw != nil && json.Unmarshal(raw, &apis) != nil {
			return bad
		}
		msg = fmt.Sprintf("%s 演练通过 · %d 个账户 · %d 笔订单", name, users, orders)
		return nil
	})
	return msg, e
}
func checkRelease() (string, error) {
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/52fenxiangba/stream-api/tags?per_page=100", nil)
	if token := env("STREAM_GITHUB_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	bad := fmt.Errorf("无法读取仓库标签，请检查网络和只读权限")
	res, e := publisher.Do(req)
	if e != nil {
		return "", bad
	}
	defer res.Body.Close()
	var tags []struct{ Name string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&tags) != nil {
		return "", bad
	}
	best := ""
	for _, tag := range tags {
		if !strings.HasPrefix(tag.Name, "v") {
			continue
		}
		v := "go" + tag.Name[1:]
		if version.IsValid(v) && !strings.ContainsAny(v[2:], "abcdefghijklmnopqrstuvwxyz-") && version.Compare(v, best) > 0 {
			best = v
		}
	}
	if best == "" {
		return "", bad
	}
	label := "未发现更高版本"
	if version.Compare(best, "go"+releaseVersion) > 0 {
		label = "可更新"
	}
	return label + " · 仓库 v" + best[2:], nil
}
func runCheck(op, file, actor string) error {
	var msg string
	var e error
	if op == "drill" {
		snapshotLock.Lock()
		defer snapshotLock.Unlock()
		msg, e = drill("backups", file)
	} else {
		msg, e = checkRelease()
	}
	if e != nil {
		msg = e.Error()
	}
	return db.Update(func(t *bolt.Tx) error {
		if err := event(t, "audit", actor+" · "+op); err != nil {
			return err
		}
		return event(t, "checks", msg)
	})
}
