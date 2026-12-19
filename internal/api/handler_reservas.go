package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/Resinat/Resin/internal/service"

	"github.com/Resinat/Resin/internal/reservas"
)

// ScopedTokens are the extra tokens of the sync contract. The admin token
// accesses everything; Central only reservas/bloqueios/GET tribunais; Deploy
// only GET/PUT tribunais/config. Empty tokens never match.
type ScopedTokens struct {
	Admin, Central, Deploy string
}

const (
	scopeCentral = "central"
	scopeDeploy  = "deploy"
	scopeAdmin   = "admin" // só o token admin
)

type ctxAdmin struct{}

// callerIsAdmin tells whether the request was authenticated with the admin token
// (or admin auth is disabled).
func callerIsAdmin(r *http.Request) bool { v, _ := r.Context().Value(ctxAdmin{}).(bool); return v }

func tokenEq(got, want string) bool {
	if want == "" {
		return false
	}
	a, b := sha256.Sum256([]byte(got)), sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// scoped authenticates a request for the given scope: 401 without a Bearer
// token, 403 for a wrong token or a token of another scope.
func (t ScopedTokens) scoped(scope string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if t.Admin == "" { // admin auth intentionally disabled (see AuthMiddleware)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxAdmin{}, true)))
			return
		}
		tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing or invalid Authorization header")
			return
		}
		want := t.Central
		switch scope {
		case scopeDeploy:
			want = t.Deploy
		case scopeAdmin:
			want = "" // nunca casa: só o admin passa
		}
		// Evaluate both comparisons so timing does not reveal which matched.
		isAdmin, isScope := tokenEq(tok, t.Admin), tokenEq(tok, want)
		if !isAdmin && !isScope {
			WriteError(w, http.StatusForbidden, "FORBIDDEN", "token inválido ou sem escopo para esta rota")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxAdmin{}, isAdmin)))
	})
}

// quem names the token of an already authenticated request: "admin" (or auth
// disabled) or "deploy".
func (t ScopedTokens) quem(r *http.Request) string {
	tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if t.Admin == "" || tokenEq(tok, t.Admin) {
		return "admin"
	}
	return "deploy"
}

func writeReservasErr(w http.ResponseWriter, err error) {
	var e *reservas.Erro
	if errors.As(err, &e) {
		WriteJSON(w, e.Status, e)
		return
	}
	WriteJSON(w, http.StatusInternalServerError, &reservas.Erro{Codigo: "interno", Mensagem: err.Error()})
}

type itemLote struct {
	OK bool `json:"ok"`
	*reservas.Reserva
	*reservas.Erro
}

// HandleTrocarIP serves POST /api/v1/saidas/{saida}/actions/trocar-ip (admin).
// {saida} is "<lista>/<tag>" (url-encoded slash) or the node hash.
func HandleTrocarIP(cp *service.ControlPlaneService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if cp.Reservas == nil {
			WriteError(w, http.StatusServiceUnavailable, "UNAVAILABLE", "reservas desabilitado")
			return
		}
		res, err := cp.Reservas.TrocarIP(PathParam(r, "saida"))
		if err != nil {
			writeReservasErr(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, res)
	}
}

// RegisterReservasRoutes mounts the sync-contract routes (own token scopes)
// on the top-level mux, ahead of the admin-only /api/ catch-all.
func RegisterReservasRoutes(mux *http.ServeMux, m *reservas.Manager, tok ScopedTokens, maxBody int64) {
	sub := http.NewServeMux()
	central := func(pattern string, h http.HandlerFunc) { sub.Handle(pattern, tok.scoped(scopeCentral, h)) }

	central("POST /api/v1/reservas", func(w http.ResponseWriter, r *http.Request) {
		var p reservas.Pedido
		if err := DecodeBody(r, &p); err != nil {
			WriteError(w, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
			return
		}
		res, err := m.Reservar(p)
		if err != nil {
			writeReservasErr(w, err)
			return
		}
		WriteJSON(w, http.StatusCreated, res)
	})

	central("GET /api/v1/reservas", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusOK, m.Reservas())
	})

	central("POST /api/v1/reservas/lote", func(w http.ResponseWriter, r *http.Request) {
		var ps []reservas.Pedido
		if err := DecodeBody(r, &ps); err != nil {
			WriteError(w, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
			return
		}
		for _, p := range ps {
			if e := p.Recusado(); e != nil {
				writeReservasErr(w, e)
				return
			}
		}
		out := make([]itemLote, 0, len(ps))
		for _, p := range ps {
			res, err := m.Reservar(p)
			var e *reservas.Erro
			if err != nil {
				if !errors.As(err, &e) {
					e = &reservas.Erro{Codigo: "interno", Mensagem: err.Error()}
				}
				out = append(out, itemLote{Erro: e})
				continue
			}
			out = append(out, itemLote{OK: true, Reserva: res})
		}
		WriteJSON(w, http.StatusOK, out)
	})

	central("DELETE /api/v1/reservas/{chave}/{conta}", func(w http.ResponseWriter, r *http.Request) {
		m.Liberar(PathParam(r, "chave"), PathParam(r, "conta"))
		w.WriteHeader(http.StatusNoContent)
	})

	central("POST /api/v1/bloqueios", func(w http.ResponseWriter, r *http.Request) {
		var p reservas.BloqueioPedido
		if err := DecodeBody(r, &p); err != nil {
			WriteError(w, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
			return
		}
		if p.Origem == "" && callerIsAdmin(r) {
			p.Origem = "manual"
		}
		res, err := m.Bloquear(p)
		if err != nil {
			writeReservasErr(w, err)
			return
		}
		WriteJSON(w, http.StatusCreated, res)
	})

	central("DELETE /api/v1/bloqueios/{saida}/{chave}", func(w http.ResponseWriter, r *http.Request) {
		if err := m.Desbloquear(PathParam(r, "saida"), PathParam(r, "chave")); err != nil {
			writeReservasErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	central("POST /api/v1/ip-medido", func(w http.ResponseWriter, r *http.Request) {
		var p reservas.IPMedidoPedido
		if err := DecodeBody(r, &p); err != nil {
			WriteError(w, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
			return
		}
		res, err := m.IPMedido(p)
		if err != nil {
			writeReservasErr(w, err)
			return
		}
		WriteJSON(w, http.StatusCreated, res)
	})

	central("GET /api/v1/blacklist", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		WriteJSON(w, http.StatusOK, m.Blacklist(q.Get("chave"), q.Get("motivo"), q.Get("tipo")))
	})

	sub.Handle("POST /api/v1/blacklist/{id}/liberar", tok.scoped(scopeAdmin, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(PathParam(r, "id"), 10, 64)
		var body struct {
			Motivo string `json:"motivo"`
		}
		if err != nil || DecodeBody(r, &body) != nil {
			WriteError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "id numérico e corpo JSON {motivo} são obrigatórios")
			return
		}
		if err := m.LiberarID(id, "admin", body.Motivo); err != nil {
			writeReservasErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})))

	central("GET /api/v1/tribunais", func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, m.Status())
	})

	central("GET /api/v1/saidas", func(w http.ResponseWriter, r *http.Request) {
		items := m.Saidas()
		// sort_by=falhas_24h|taxa_falha_24h ordena do pior para o melhor (order=asc inverte).
		by, asc := r.URL.Query().Get("sort_by"), r.URL.Query().Get("order") == "asc"
		if by == "falhas_24h" || by == "taxa_falha_24h" {
			key := func(s reservas.Saida) float64 {
				if by == "falhas_24h" {
					return float64(s.Falhas24h)
				}
				return s.TaxaFalha24h
			}
			sort.SliceStable(items, func(i, j int) bool {
				if asc {
					return key(items[i]) < key(items[j])
				}
				return key(items[i]) > key(items[j])
			})
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	})

	central("GET /api/v1/eventos", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		desde, _ := strconv.ParseInt(q.Get("desde"), 10, 64)
		limite, _ := strconv.Atoi(q.Get("limite"))
		items, err := m.Eventos(desde, limite, q.Get("tipo"))
		if err != nil {
			writeReservasErr(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	})

	deploy := func(pattern string, h http.HandlerFunc) { sub.Handle(pattern, tok.scoped(scopeDeploy, h)) }

	deploy("GET /api/v1/tribunais/config", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = io.WriteString(w, m.ConfigYAML())
	})

	deploy("PUT /api/v1/tribunais/config", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			WriteError(w, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
			return
		}
		dry := r.URL.Query().Get("dry_run")
		d, err := m.AplicarConfig(body, dry == "1" || dry == "true")
		if err != nil {
			writeReservasErr(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, d)
	})

	deploy("POST /api/v1/tribunais", func(w http.ResponseWriter, r *http.Request) {
		var p reservas.Patch
		if err := DecodeBody(r, &p); err != nil {
			WriteError(w, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
			return
		}
		t, err := m.Criar(p, tok.quem(r))
		if err != nil {
			writeReservasErr(w, err)
			return
		}
		WriteJSON(w, http.StatusCreated, t)
	})

	deploy("PATCH /api/v1/tribunais/{chave}", func(w http.ResponseWriter, r *http.Request) {
		var p reservas.Patch
		if err := DecodeBody(r, &p); err != nil {
			WriteError(w, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
			return
		}
		t, err := m.Atualizar(PathParam(r, "chave"), p, tok.quem(r))
		if err != nil {
			writeReservasErr(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, t)
	})

	deploy("DELETE /api/v1/tribunais/{chave}", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if err := m.Remover(PathParam(r, "chave"), q.Get("motivo"), q.Get("autor"), tok.quem(r)); err != nil {
			writeReservasErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	deploy("GET /api/v1/tribunais/{chave}/historico", func(w http.ResponseWriter, r *http.Request) {
		limite, _ := strconv.Atoi(r.URL.Query().Get("limite"))
		items, err := m.Historico(PathParam(r, "chave"), limite)
		if err != nil {
			writeReservasErr(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	})

	deploy("GET /api/v1/tribunais/{chave}/estatisticas", func(w http.ResponseWriter, r *http.Request) {
		e, err := m.Estatisticas(PathParam(r, "chave"), r.URL.Query().Get("janela"))
		if err != nil {
			writeReservasErr(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, e)
	})

	admin := func(pattern string, h http.HandlerFunc) { sub.Handle(pattern, tok.scoped(scopeAdmin, h)) }

	admin("GET /api/v1/tribunais/central", func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, m.Central())
	})

	admin("POST /api/v1/tribunais/{chave}/aplicar-central", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Motivo string `json:"motivo"`
		}
		if err := DecodeBody(r, &body); err != nil {
			WriteError(w, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
			return
		}
		t, err := m.AplicarCentral(PathParam(r, "chave"), body.Motivo, tok.quem(r))
		if err != nil {
			writeReservasErr(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, t)
	})

	h := RequestBodyLimitMiddleware(maxBody, sub)
	for _, p := range []string{
		"POST /api/v1/reservas", "GET /api/v1/reservas", "POST /api/v1/reservas/lote", "DELETE /api/v1/reservas/{chave}/{conta}",
		"POST /api/v1/bloqueios", "DELETE /api/v1/bloqueios/{saida}/{chave}",
		"POST /api/v1/ip-medido", "GET /api/v1/blacklist", "POST /api/v1/blacklist/{id}/liberar",
		"GET /api/v1/tribunais", "GET /api/v1/saidas", "GET /api/v1/eventos", "GET /api/v1/tribunais/config", "PUT /api/v1/tribunais/config",
		"POST /api/v1/tribunais", "PATCH /api/v1/tribunais/{chave}", "DELETE /api/v1/tribunais/{chave}",
		"GET /api/v1/tribunais/{chave}/historico", "GET /api/v1/tribunais/{chave}/estatisticas",
		"GET /api/v1/tribunais/central", "POST /api/v1/tribunais/{chave}/aplicar-central",
	} {
		mux.Handle(p, h)
	}
}
