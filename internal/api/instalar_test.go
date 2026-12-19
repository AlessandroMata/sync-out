package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInstalarPublico_SoGetSemAuthSemSegredo(t *testing.T) {
	srv := newTestServer()
	for _, arq := range []string{"linux.sh", "macos.sh", "windows.ps1", "windows.bat"} {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/instalar/"+arq, nil))
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
			t.Errorf("%s: %d %q", arq, rec.Code, rec.Header().Get("Content-Type"))
		}
		corpo := rec.Body.String()
		if !strings.Contains(corpo, "SYNC_OUT_INSTALADOR") || strings.Contains(corpo, "hskey") || strings.Contains(corpo, "@@") {
			t.Errorf("%s: conteúdo inesperado", arq)
		}
	}
	// só esses arquivos, só GET, sem listar diretório
	for _, c := range []struct{ m, p string }{
		{http.MethodGet, "/instalar/outro.sh"}, {http.MethodGet, "/instalar/../etc/passwd"}, {http.MethodGet, "/instalar/"},
		{http.MethodPost, "/instalar/linux.sh"}, {http.MethodPut, "/instalar/linux.sh"}, {http.MethodDelete, "/instalar/linux.sh"},
	} {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest(c.m, c.p, nil))
		if rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), "SYNC_OUT_INSTALADOR") {
			t.Errorf("%s %s serviu script", c.m, c.p)
		}
	}
}
