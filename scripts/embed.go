// Package scripts embute os scripts de instalação dos nodes residenciais.
package scripts

import _ "embed"

//go:embed node-residencial.sh
var NodeResidencialSh string

//go:embed node/linux.tmpl
var LinuxTmpl string

//go:embed node/windows.tmpl
var WindowsTmpl string

//go:embed node/macos.tmpl
var MacosTmpl string
