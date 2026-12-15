package main

import (
	bolt "go.etcd.io/bbolt"
)

type Settings struct {
	Name, Title, Desc, Keywords, Logo, Notice, Popup, Contact, ICP string
	Maintenance                                                    bool
}

func settings(t *bolt.Tx) Settings {
	s := read[Settings](t, "settings")
	if s.Name == "" {
		return Settings{Name: "溪流 API", Title: "接口目录", Desc: "在线调试图片、数据、编码、日历和开发工具接口，提供中文文档、调用示例和会员服务。", Keywords: "API接口,接口大全,在线调试,开发工具"}
	}
	return s
}
