package main

import (
	"embed"
	"io/fs"
	"lanclip/internal/win"
)

//go:embed web
var pages embed.FS

func main() {
	web, err := fs.Sub(pages, "web")
	if err != nil {
		panic(err)
	}
	win.Run(web)
}
