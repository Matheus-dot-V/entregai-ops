// Package web embute o painel estático usado quando WEB_EMBED=true. Em
// desenvolvimento, os mesmos arquivos podem ser servidos de ./web.
package web

import (
	"embed"
	"io/fs"
)

//go:embed *.html assets
var content embed.FS

// FS devolve os arquivos embutidos.
func FS() fs.FS { return content }
