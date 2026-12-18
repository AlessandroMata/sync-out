package model

// Tipos de saída (egress) aceitos pelo contrato Sync.
const (
	TipoVPN         = "vpn"
	TipoDatacenter  = "datacenter"
	TipoResidencial = "residencial"
	TipoISP         = "isp"
)

// TipoValido reports whether t is one of the known egress types.
func TipoValido(t string) bool {
	switch t {
	case TipoVPN, TipoDatacenter, TipoResidencial, TipoISP:
		return true
	}
	return false
}

// TipoPadrao is the subscription-level type: explicit value, else vpn for
// nordvpn sources, else datacenter.
func TipoPadrao(tipo, sourceType string) string {
	switch {
	case tipo != "":
		return tipo
	case sourceType == "nordvpn":
		return TipoVPN
	}
	return TipoDatacenter
}
