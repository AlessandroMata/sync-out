package api

import (
	"net/http"
	"strconv"

	"github.com/Resinat/Resin/internal/service"
	"github.com/Resinat/Resin/scripts"
)

// HandleListTailscaleMachines returns GET /api/v1/tailscale/maquinas.
func HandleListTailscaleMachines(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ms, err := cp.ListTailscaleMachines(r.Context())
		if err != nil {
			writeServiceError(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"maquinas": ms})
	}
}

// HandlePutTailscaleMachine returns PUT /api/v1/tailscale/maquinas/{nome}.
func HandlePutTailscaleMachine(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			UsarComoSaida bool `json:"usar_como_saida"`
		}
		if err := DecodeBody(r, &req); err != nil {
			writeDecodeBodyError(w, err)
			return
		}
		if err := cp.SetTailscaleMachineEgress(r.Context(), r.PathValue("nome"), req.UsarComoSaida); err != nil {
			writeServiceError(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"nome": r.PathValue("nome"), "usar_como_saida": req.UsarComoSaida})
	}
}

func tsOK(w http.ResponseWriter, err error, body any) {
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, body)
}

// HandleListTailscaleChaves returns GET /api/v1/tailscale/chaves.
func HandleListTailscaleChaves(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cs, err := cp.ListarChavesTailscale(r.Context())
		tsOK(w, err, map[string]any{"chaves": cs})
	}
}

// HandleCreateTailscaleChave returns POST /api/v1/tailscale/chaves (chave inteira só aqui).
func HandleCreateTailscaleChave(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req service.CriarChaveReq
		if err := DecodeBody(r, &req); err != nil {
			writeDecodeBodyError(w, err)
			return
		}
		resp, err := cp.CriarChaveTailscale(r.Context(), req)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusCreated, resp)
	}
}

// HandleExpireTailscaleChave returns POST /api/v1/tailscale/chaves/{id}/expirar.
func HandleExpireTailscaleChave(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tsOK(w, cp.ExpirarChaveTailscale(r.Context(), r.PathValue("id")), map[string]any{"ok": true})
	}
}

// HandleAprovarTailscale returns POST /api/v1/tailscale/aprovar.
func HandleAprovarTailscale(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ChaveMaquina string `json:"chave_maquina"`
			Descricao    string `json:"descricao"`
		}
		if err := DecodeBody(r, &req); err != nil {
			writeDecodeBodyError(w, err)
			return
		}
		m, err := cp.AprovarMaquinaTailscale(r.Context(), req.ChaveMaquina, req.Descricao)
		tsOK(w, err, map[string]any{"maquina": m})
	}
}

// HandleRenomearTailscaleMaquina returns POST /api/v1/tailscale/maquinas/{id}/renomear.
func HandleRenomearTailscaleMaquina(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Nome string `json:"nome"`
		}
		if err := DecodeBody(r, &req); err != nil {
			writeDecodeBodyError(w, err)
			return
		}
		tsOK(w, cp.RenomearMaquinaTailscale(r.Context(), r.PathValue("id"), req.Nome), map[string]any{"ok": true})
	}
}

// HandleExpirarTailscaleMaquina returns POST /api/v1/tailscale/maquinas/{id}/expirar.
func HandleExpirarTailscaleMaquina(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Motivo string `json:"motivo"`
		}
		_ = DecodeBody(r, &req) // corpo opcional
		tsOK(w, cp.ExpirarMaquinaTailscale(r.Context(), r.PathValue("id"), req.Motivo), map[string]any{"ok": true})
	}
}

// HandleRemoverTailscaleMaquina returns DELETE /api/v1/tailscale/maquinas/{id}?motivo=.
func HandleRemoverTailscaleMaquina(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tsOK(w, cp.RemoverMaquinaTailscale(r.Context(), r.PathValue("id"), r.URL.Query().Get("motivo")), map[string]any{"ok": true})
	}
}

// HandleTagsTailscaleMaquina returns POST /api/v1/tailscale/maquinas/{id}/tags.
func HandleTagsTailscaleMaquina(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tags []string `json:"tags"`
		}
		if err := DecodeBody(r, &req); err != nil {
			writeDecodeBodyError(w, err)
			return
		}
		tsOK(w, cp.TagsMaquinaTailscale(r.Context(), r.PathValue("id"), req.Tags), map[string]any{"ok": true})
	}
}

// HandleHistoricoTailscale returns GET /api/v1/tailscale/historico.
func HandleHistoricoTailscale(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lim, _ := strconv.Atoi(r.URL.Query().Get("limite"))
		h, err := cp.HistoricoTailscale(lim)
		tsOK(w, err, map[string]any{"historico": h})
	}
}

// HandleCreateTailscaleInstalador returns POST /api/v1/tailscale/instaladores.
func HandleCreateTailscaleInstalador(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Nome          string `json:"nome"`
			ValidadeHoras int    `json:"validade_horas"`
		}
		if err := DecodeBody(r, &req); err != nil {
			writeDecodeBodyError(w, err)
			return
		}
		i, err := cp.CriarInstaladorTailscale(r.Context(), req.Nome, req.ValidadeHoras)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		WriteJSON(w, http.StatusCreated, i)
	}
}

// HandleListTailscaleInstaladores returns GET /api/v1/tailscale/instaladores (progresso).
func HandleListTailscaleInstaladores(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		is, err := cp.ListarInstaladoresTailscale(r.Context())
		tsOK(w, err, map[string]any{"instaladores": is})
	}
}

// HandleDownloadTailscaleInstalador returns GET /api/v1/tailscale/instaladores/{id}: o zip do node.
// O link vale só enquanto a chave não foi usada nem expirou.
func HandleDownloadTailscaleInstalador(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nome, ct, data, err := cp.BaixarInstaladorTailscale(r.Context(), r.PathValue("id"))
		if err != nil {
			writeServiceError(w, err)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", `attachment; filename="`+nome+`"`)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}
}

// HandleInstalarPublico returns GET /instalar/{arq}: scripts fixos, sem segredo, sem auth.
func HandleInstalarPublico() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		corpo, ok := scripts.Publicos[r.PathValue("arq")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(corpo))
	}
}
