package api

import (
	"encoding/json"
	"net/http"

	"github.com/Resinat/Resin/internal/service"
)

// HandleListPools returns GET /api/v1/pools.
func HandleListPools(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := cp.ListPools()
		if err != nil {
			writeServiceError(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// HandleCreatePool returns POST /api/v1/pools.
func HandleCreatePool(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, ok := readRawBodyOrWriteInvalid(w, r)
		if !ok {
			return
		}
		p, err := cp.CreatePool(body)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		WriteJSON(w, http.StatusCreated, p)
	}
}

// HandleUpdatePool returns PATCH /api/v1/pools/{nome}.
func HandleUpdatePool(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, ok := readRawBodyOrWriteInvalid(w, r)
		if !ok {
			return
		}
		p, err := cp.UpdatePool(PathParam(r, "nome"), body)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, p)
	}
}

// HandleDeletePool returns DELETE /api/v1/pools/{nome}[?forcar=1].
func HandleDeletePool(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("forcar")
		if err := cp.DeletePool(PathParam(r, "nome"), q == "1" || q == "true"); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// HandlePoolNodes returns POST/DELETE /api/v1/pools/{nome}/nodes with {hashes:[...]}.
func HandlePoolNodes(cp *service.ControlPlaneService, remover bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, ok := readRawBodyOrWriteInvalid(w, r)
		if !ok {
			return
		}
		var req struct {
			Hashes []string `json:"hashes"`
		}
		if err := json.Unmarshal(body, &req); err != nil || len(req.Hashes) == 0 {
			WriteError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "hashes: lista não vazia obrigatória")
			return
		}
		n, err := cp.SetPoolNodes(PathParam(r, "nome"), req.Hashes, remover)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]int{"alterados": n})
	}
}
