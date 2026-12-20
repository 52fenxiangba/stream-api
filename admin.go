package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"html/template"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type menuItem struct{ ID, Name, Group, Icon string }

var adminMenu = []menuItem{
	{"overview", "运营概览", "工作台", "M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z"},
	{"live", "实时大屏", "", "M3 3h18v14H3z M7 21h10 M7 11l3-3 3 4 4-5"},
	{"apis", "接口管理", "接口服务", "M8 6l-6 6 6 6M16 6l6 6-6 6M14 3l-4 18"},
	{"groups", "分类管理", "", "M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z"},
	{"sources", "数据源管理", "", "M3 4h18v6H3z M3 14h18v6H3z M6 7h2 M6 17h2"},
	{"bulk", "批量操作", "", "M3 6h18M3 12h18M3 18h18"},
	{"new", "新增接口", "", "M12 4v16M4 12h16"},
	{"pipelines", "接口编排", "", "M4 5h6v5H4z M14 14h6v5h-6z M10 7.5h4v9h0"},
	{"verification", "开发者实名", "", "M3 4h18v16H3z M7 12l3 3 7-7"},
	{"submissions", "投稿审核", "", "M4 3h16v18H4z M8 12l3 3 5-6"},
	{"feedback", "评价与反馈", "", "M3 4h18v13H9l-6 4z M7 9h10M7 13h6"},
	{"health", "服务监控", "", "M2 12h6l3-8 4 16 3-8h4"},
	{"transfer", "批量导入导出", "", "M3 7h18l-5-5M21 17H3l5 5"},
	{"menu", "菜单样式", "", "M3 6h18M3 12h18M3 18h18"},
	{"appearance", "首页模板", "", "M3 3h18v18H3z M3 10h18M10 10v11"},
	{"delivery", "验证码渠道", "", "M3 5h18v14H3z M3 5l9 8 9-8"},
	{"auth", "验证码设置", "身份验证", "M12 3l9 4v5q0 6-9 10-9-4-9-10V7z M8 12l3 3 5-6"},
	{"staff", "管理员权限", "人员权限", "M3 4h18v16H3z M8 12l3 3 5-6"},
	{"users", "会员管理", "会员与财务", "M15 21v-2a6 6 0 0 0-12 0v2M13 7a4 4 0 1 1-8 0 4 4 0 1 1 8 0M17 4a4 4 0 0 1 0 7M21 21v-2a6 6 0 0 0-4-6"},
	{"plans", "会员套餐", "", "M3 6l5 5 4-7 4 7 5-5-2 12H5z M6 21h12"},
	{"loyalty", "会员运营", "", "M3 6l5 5 4-7 4 7 5-5-2 12H5z M6 21h12"},
	{"campaigns", "充值与折扣", "", "M3 6h18v12H3z M12 6v12 M3 10h18"},
	{"promos", "促销与优惠码", "", "M3 4h18v16H3z M8 16l8-8"},
	{"payouts", "提现审核", "", "M3 5h18v14H3z M7 12h10"},
	{"support", "工单与消息", "", "M3 4h18v13H8l-5 4z"},
	{"cards", "卡密生成", "", "M2 5h20v14H2z M2 10h20M6 15h4"},
	{"channels", "支付渠道", "", "M3 5h18v14H3z M3 10h18"},
	{"orders", "订单管理", "", "M5 3h14v18l-4-2-3 2-3-2-4 2z M9 8h6M9 13h6"},
	{"exceptions", "支付异常", "", "M12 3L2 21h20z M12 9v5 M12 16v2"},
	{"reports", "账单对账", "", "M3 5h18v14H3z M3 10h18M9 10v9"},
	{"revenue", "消费与利润", "", "M3 20h18M5 16v-4M12 16V4M19 16V8"},
	{"finance", "财务流水", "", "M3 20h18M5 16v-4M12 16V4M19 16V8"},
	{"links", "友情链接", "站点与系统", "M9 15l6-6M11 6l2-2a5 5 0 0 1 7 7l-3 3M13 18l-2 2a5 5 0 0 1-7-7l3-3"},
	{"settings", "站点与公告", "", "M3 6h4m4 0h10M3 18h10m4 0h4M11 6a2 2 0 1 1-4 0 2 2 0 1 1 4 0M17 18a2 2 0 1 1-4 0 2 2 0 1 1 4 0"},
	{"config", "系统配置", "", "M4 6h16M4 12h16M4 18h16 M8 4v4M16 10v4M10 16v4"},
	{"audit", "操作日志", "", "M3 11a9 9 0 1 1 2 7M3 5v6h6M12 7v5l3 2"},
	{"ai", "AI 内容中心", "", "M4 4h16v16H4z M8 9h8M8 14h5"},
	{"posts", "资讯与教程", "", "M4 3h16v18H4z M8 8h8M8 13h6"},
	{"baidu", "搜索推送", "", "M4 12h16M14 6l6 6-6 6"},
	{"seo", "SEO 管理", "", "M10 3a7 7 0 1 0 0 14 7 7 0 0 0 0-14M15 15l6 6"},
	{"adverts", "广告排期", "", "M3 8h6l10-4v16L9 16H3z M9 8v8"},
	{"spiders", "SEO 数据中心", "", "M3 20h18 M5 17v-5 M12 17V4 M19 17V8"},
	{"performance", "性能监控", "", "M3 20h18 M5 17v-5 M12 17V4 M19 17V8"},
	{"environment", "运行环境", "", "M3 4h18v13H3z M12 17v4 M7 21h10"},
	{"backup", "备份与升级", "", "M4 16v4h16v-4M12 3v12m-5-5 5 5 5-5"},
}

type Dashboard struct {
	CommunityAdmin
	Tab                                                string
	Menu                                               []menuItem
	Pending, Online, Offline, MemberCount              int
	APIsQuery, APIsState                               string
	APIsPage, APIsPages, APIsTotal, APIsPrev, APIsNext int
	Today                                              Metrics
}

func adminPage(w http.ResponseWriter, r *http.Request) {
	p := Page{Path: "/admin", Dashboard: Dashboard{Tab: r.PathValue("section"), Menu: adminMenu}}
	if p.Tab == "" {
		p.Tab = "overview"
	}
	for _, item := range adminMenu {
		if p.Tab == item.ID {
			p.Title = item.Name
		}
	}
	if p.Title == "" {
		page(w, r)
		return
	}
	err := db.View(func(t *bolt.Tx) error {
		p.Me = current(t, r)
		p.AdminEntry = adminEntry(t)
		if !p.Me.canSee(p.Tab) {
			return nil
		}
		if !p.Me.Admin {
			p.Menu = nil
			for _, it := range adminMenu {
				if it.ID == p.Tab {
					p.Menu = append(p.Menu, it)
				}
			}
		}
		p.Site = settings(t)
		adminCommunity(t, &p)
		opsPage(t, &p, r.URL.Query())
		commercePage(t, &p)
		platformPage(t, &p)
		growthPage(t, r, &p)
		verificationPage(t, r, &p)
		portalPage(t, r, &p)
		upstreamPage(t, &p)
		deliveryPage(t, &p)
		configPage(t, &p)
		businessPage(t, r, &p)
		loyaltyPage(t, &p)
		if r.URL.Query().Get("saved") == "entry" {
			p.SavedNotice = "后台登录地址已保存，请立即收藏新地址。"
		} else if r.URL.Query().Get("saved") == "pass" {
			p.SavedNotice = "密码已更新，其他设备已下线。"
		} else if r.URL.Query().Get("saved") == "config" {
			p.SavedNotice = "配置已保存并立即生效。"
		}
		switch p.Tab {
		case "performance":
			performancePage(&p)
		case "pipelines":
			p.Pipelines = pipelinesSorted(t)
			p.PipeAPIs = usablePipeAPIs(t)
		case "overview", "apis":
			p.Items = list(t)
			for _, a := range p.Items {
				p.Total += a.Calls
				if a.closed() {
					p.Offline++
				} else if a.Missing {
					p.Pending++
				} else {
					p.Online++
				}
			}
			if p.Tab == "apis" {
				q := r.URL.Query()
				p.APIsQuery = strings.TrimSpace(q.Get("q"))
				p.APIsState = q.Get("state")
				term := strings.ToLower(p.APIsQuery)
				var filtered []API
				for _, a := range p.Items {
					if p.APIsState != "" && a.State() != p.APIsState {
						continue
					}
					if term != "" && !strings.Contains(strings.ToLower(a.ID+" "+a.Name+" "+a.Group+" "+a.Desc), term) {
						continue
					}
					filtered = append(filtered, a)
				}
				const adminPageSize = 50
				p.APIsTotal = len(filtered)
				p.APIsPages = max(1, (p.APIsTotal+adminPageSize-1)/adminPageSize)
				pageNum, _ := strconv.Atoi(q.Get("page"))
				p.APIsPage = min(max(1, pageNum), p.APIsPages)
				if p.APIsPage > 1 {
					p.APIsPrev = p.APIsPage - 1
				}
				if p.APIsPage < p.APIsPages {
					p.APIsNext = p.APIsPage + 1
				}
				start := (p.APIsPage - 1) * adminPageSize
				p.Items = filtered[start:min(start+adminPageSize, len(filtered))]
				break
			}
			overviewTasks(t, &p)
			p.Income = read[int](t, "income:"+today())
			p.Joins = read[int](t, "joins:"+today())
			p.Support = read[int](t, "support")
			c := t.Bucket([]byte("site")).Cursor()
			for k, _ := c.Seek([]byte("user:")); len(k) >= 5 && string(k[:5]) == "user:"; k, _ = c.Next() {
				p.MemberCount++
			}
			for i := 6; i >= 0; i-- {
				d := dateAgo(i)
				m := read[Metrics](t, "daily:"+d)
				p.Trend = append(p.Trend, Day{d[5:], m})
				p.Peak = max(p.Peak, m.Calls)
				p.Today = m
			}
			for _, a := range p.Items {
				if !a.closed() && !a.Missing && a.Calls > 0 {
					p.Hot = append(p.Hot, a)
				}
			}
			sort.SliceStable(p.Hot, func(i, j int) bool { return p.Hot[i].Calls > p.Hot[j].Calls })
			p.Hot = p.Hot[:min(len(p.Hot), 6)]
		case "staff", "users":
			p.Users = scan[User](t, "user:")
			for i := range p.Users {
				p.Users[i].Calls += read[int](t, "calls:"+p.Users[i].Name)
			}
		case "plans":
			p.Plans = plans(t)
		case "links":
			p.Links = scan[Link](t, "link:")
		case "orders", "exceptions":
			orderPage(t, r, &p)
		case "ai":
			aiPanel(t, &p, r)
		case "revenue":
			revenuePage(t, &p, r.URL.Query().Get("id"))
		case "finance":
			p.Finance = read[[]string](t, "finance")
		case "audit":
			p.Audit = read[[]string](t, "audit")
		}
		if p.Tab != "overview" && p.Tab != "audit" && p.Tab != "finance" {
			challenge(&p)
		}
		return nil
	})
	if err != nil {
		http.Error(w, "后台暂不可用", 500)
		return
	}
	if !p.Me.canSee(p.Tab) {
		if p.Me.Staff() {
			http.Error(w, "无此管理权限", 403)
			return
		}
		if p.AdminEntry != defaultEntry {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, defaultEntry, 303)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	if err = tpl.ExecuteTemplate(w, "admin.html", p); err != nil {
		log.Print(err)
	}
}
func barHeight(calls, peak int) template.CSS {
	return template.CSS(fmt.Sprintf("%.2f%%", float64(calls)*100/float64(max(1, peak))))
}
func adminReturn(op string) string {
	switch op {
	case "group", "dropgroup":
		return "/admin/groups"
	case "certify":
		return "/admin/verification"
	case "role":
		return "/admin/staff"
	case "review":
		return "/admin/submissions"
	case "secrets", "delivery":
		return "/admin/delivery"
	case "benefit-config", "add-gift", "drop-gift":
		return "/admin/loyalty"
	case "deny-refund":
		return "/admin/exceptions"
	case "campaigns", "adverts":
		return "/admin/" + op
	case "revoke-device":
		return "/member"
	case "sources":
		return "/admin/sources"
	case "compare":
		return "/admin/reports"
	case "menu-style":
		return "/admin/menu"
	case "authsettings":
		return "/admin/auth"
	case "channel":
		return "/admin/channels"
	case "bulk":
		return "/admin/bulk"
	case "auto-tutorial", "generate", "discard-ai", "approve-ai", "restore-copy":
		return "/admin/ai"
	case "post", "drafts":
		return "/admin/posts"
	case "seotask", "seo-batch", "seo-daily", "position":
		return "/admin/spiders"
	case "indexed", "pushconfig", "indexnow":
		return "/admin/baidu"
	case "moderate":
		return "/admin/feedback"
	case "seo", "seo-fill", "seo-enrich":
		return "/admin/seo"
	case "probes":
		return "/admin/health"
	case "promo", "stop":
		return "/admin/promos"
	case "resolve", "message":
		return "/admin/support"
	case "theme", "modules":
		return "/admin/appearance"
	case "import":
		return "/admin/apis"
	case "api", "new":
		return "/admin/apis"
	case "save-pipeline", "del-pipeline":
		return "/admin/pipelines"
	case "adjust", "toggle":
		return "/admin/users"
	case "plan":
		return "/admin/plans"
	case "settings":
		return "/admin/settings"
	case "runtime-config", "upstream-token":
		return "/admin/config"
	case "link", "unlink":
		return "/admin/links"
	case "check", "refund":
		return "/admin/orders"
	}
	return "/member"
}

func dateAgo(n int) string { return time.Now().In(zone).AddDate(0, 0, -n).Format(time.DateOnly) }
