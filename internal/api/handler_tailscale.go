package api

import (
	"net/http"

	"github.com/Resinat/Resin/internal/service"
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
