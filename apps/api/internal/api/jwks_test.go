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
	req.Header.Set("Authorization", "Bearer eyJhbGciOiJFZERTQSIsImtpZCI6Im90cmEifQ.e30.firma")
	inicio = time.Now()
	if _, err := auth.Authenticate(req); err == nil {
		t.Fatal("un token sin llaves disponibles debe rechazarse")
	}
	if transcurrido := time.Since(inicio); transcurrido > TiempoMaximoJWKS+2*time.Second {
		t.Fatalf("la autenticación tardó %s, el máximo es %s", transcurrido, TiempoMaximoJWKS)
	}
}
