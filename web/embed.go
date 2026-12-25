package web

import (
	"embed"
	"io/fs"
)

//go:embed index.html style.css app.js vnc.html favicon.png
var assets embed.FS

func FS() fs.FS {
	return assets
}
