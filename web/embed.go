package web

import (
	"embed"
	"io/fs"
)

//go:embed all:store all:admin
var files embed.FS

func Store() fs.FS {
	sub, _ := fs.Sub(files, "store")
	return sub
}

func Admin() fs.FS {
	sub, _ := fs.Sub(files, "admin")
	return sub
}
