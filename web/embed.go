package web

import (
	"embed"
	"io/fs"
)

//go:embed dist/*
var distFS embed.FS

// StaticFS 返回剥离 dist 前缀后的只读前端文件系统。
func StaticFS() (fs.FS, error) {
	return fs.Sub(distFS, "dist")
}
