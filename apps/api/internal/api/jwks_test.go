package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestJWKSRespetaElTiempoMaximo(t *testing.T) {
	liberar := make(chan struct{})
	identidad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-liberar:
		case <-r.Context().Done():
		}
	}))
	defer identidad.Close()
	defer close(liberar)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	inicio := time.Now()
	auth, _ := NewJWKSAuthenticator(ctx, identidad.URL)
	if transcurrido := time.Since(inicio); transcurrido > TiempoMaximoJWKS+2*time.Second {
		t.Fatalf("la consulta al JWKS tardó %s, el máximo es %s", transcurrido, TiempoMaximoJWKS)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/lotes", nil)
	_, firmar := llavesPrueba(t)
	req.Header.Set("Authorization", firmar("otra", "pingeso-identidad", "pingeso"))
	inicio = time.Now()
	if _, err := auth.Authenticate(req); err != ErrIdentidad {
		t.Fatalf("se esperaba indisponibilidad del emisor, se obtuvo %v", err)
	}
	if transcurrido := time.Since(inicio); transcurrido > TiempoMaximoJWKS+2*time.Second {
		t.Fatalf("la autenticación tardó %s, el máximo es %s", transcurrido, TiempoMaximoJWKS)
	}
}
