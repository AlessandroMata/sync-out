// Package scripts embute os instaladores de node (fixos, sem segredo): vão no zip de cada node
// e também são servidos publicamente em /instalar/<nome> para o script se atualizar.
package scripts

import (
	_ "embed"
	"strings"
)

//go:embed node/linux.sh
var linuxSh string

//go:embed node/macos.sh
var macosSh string

//go:embed node/windows.ps1
var windowsPs1 string

//go:embed node/windows.bat
var windowsBat string

func crlf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}

// Publicos: nome na rota /instalar/<nome> -> conteúdo (.bat/.ps1 já em CRLF).
var Publicos = map[string]string{
	"linux.sh":    linuxSh,
	"macos.sh":    macosSh,
	"windows.ps1": crlf(windowsPs1),
	"windows.bat": crlf(windowsBat),
}
