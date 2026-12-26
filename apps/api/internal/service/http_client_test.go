package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestReintentosDeLectura(t *testing.T) {
	for _, caso := range []struct {
		nombre, metodo  string
		fallo, intentos int
	}{
		{"disponible", "GET", 200, 1}, {"intermitente", "GET", 503, 3},
		{"lento", "GET", 504, 3}, {"bad gateway", "HEAD", 502, 3},
		{"rechazado", "GET", 403, 1}, {"sin permiso", "GET", 401, 1},
		{"escritura sin reintento", "POST", 503, 1},
		{"sin seguir redirecciones", "GET", 302, 1},
	} {
		t.Run(caso.nombre, func(t *testing.T) {
			var veces atomic.Int32
			proveedor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := veces.Add(1)
				if r.Header.Get("Authorization") != "Bearer ejemplo" || r.Header.Get("X-Request-Id") != "traza" {
					t.Error("faltan el JWT o la traza")
				}
				if caso.fallo == 302 {
					w.Header().Set("Location", "/otra")
				}
				if n == 3 && caso.fallo == 503 {
					w.WriteHeader(200)
					return
				}
				w.WriteHeader(caso.fallo)
			}))
			defer proveedor.Close()
			ctx := WithAuthToken(WithRequestID(t.Context(), "traza"), "Bearer ejemplo")
			req, _ := http.NewRequestWithContext(ctx, caso.metodo, proveedor.URL, nil)
			inicio := time.Now()
			resp, err := NewHTTPClient().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if int(veces.Load()) != caso.intentos || (caso.intentos == 3 && time.Since(inicio) < 290*time.Millisecond) {
				t.Fatalf("intentos o espera incorrectos: %d", veces.Load())
			}
			if caso.fallo == 503 && caso.metodo == "GET" && resp.StatusCode != 200 {
				t.Fatal("no se recuperó")
			}
		})
	}
}

func TestCancelarDuranteEspera(t *testing.T) {
	var veces atomic.Int32
	proveedor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		veces.Add(1)
		w.WriteHeader(503)
	}))
	defer proveedor.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", proveedor.URL, nil)
	if resp, err := NewHTTPClient().Do(req); err == nil {
		resp.Body.Close()
		t.Fatal("no canceló la petición")
	}
	if veces.Load() > 1 {
		t.Fatal("reintentó después de cancelar")
	}
}
