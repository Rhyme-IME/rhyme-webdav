// Package web 内嵌网页界面的构建结果。
package web

import (
	"embed"
	"io/fs"
)

// dist 中始终有 .gitkeep，没有构建网页时也能编译和测试 Go 代码。
//
//go:embed all:dist
var dist embed.FS

// Files 返回网页界面的静态文件。
func Files() fs.FS {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return files
}
