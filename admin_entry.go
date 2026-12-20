package main

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

const defaultEntry = "/admin/login"

var entryName = regexp.MustCompile(`^[a-zA-Z0-9_-]{6,64}$`)

func adminEntry(t *bolt.Tx) string {
	if v := read[string](t, "admin-entry"); v != "" {
		return v
	}
	return defaultEntry
}
func saveAdminEntry(t *bolt.Tx, u User, r *http.Request) error {
	if !u.Admin || !passwordOKReq(u, r, r.PostFormValue("pass")) {
		return fmt.Errorf("请核对管理员权限及当前密码")
	}
	raw := strings.TrimSpace(r.PostFormValue("entry"))
	name := strings.TrimPrefix(raw, "/admin/")
	if name == "login" || raw == "" {
		return put(t, "admin-entry", "")
	}
	if !entryName.MatchString(name) || strings.EqualFold(name, "metrics") {
		return fmt.Errorf("入口后缀限 6 至 64 位字母、数字、下划线和短横线，请避开系统路径")
	}
	for _, item := range adminMenu {
		if strings.EqualFold(name, item.ID) {
			return fmt.Errorf("入口与现有后台页面冲突")
		}
	}
	return put(t, "admin-entry", "/admin/"+name)
}
func entryMatches(t *bolt.Tx, r *http.Request) bool {
	return read[string](t, "admin-entry") == r.PostFormValue("entryPath")
}
func showAdminEntry() error {
	if _, err := os.Stat("stream.db"); err != nil {
		return fmt.Errorf("请在数据库工作目录运行")
	}
	target, err := bolt.Open("stream.db", 0600, &bolt.Options{ReadOnly: true, Timeout: 2 * time.Second})
	if err != nil {
		return fmt.Errorf("请先停服再读取入口：%w", err)
	}
	defer target.Close()
	return target.View(func(t *bolt.Tx) error {
		if t.Bucket([]byte("site")) == nil {
			return fmt.Errorf("数据库缺少站点信息")
		}
		fmt.Println(adminEntry(t))
		return nil
	})
}
