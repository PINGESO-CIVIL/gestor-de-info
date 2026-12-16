package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEstadosHTTPDelServidorWeb(t *testing.T) {
	directorio := t.TempDir()
	if err := os.WriteFile(filepath.Join(directorio, "index.html"), []byte("<html>Aplicación</html>"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(directorio, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directorio, "assets", "app.js"), []byte("console.log('ok')"), 0600); err != nil {
		t.Fatal(err)
	}
	proxy := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":503,"code":"service_unavailable"}`))
	})
	servidor := httptest.NewServer(newSPAHandler(directorio, proxy))
	defer servidor.Close()
	for _, caso := range []struct {
		metodo, ruta string
		estado       int
	}{
		{"GET", "/", 200}, {"GET", "/lotes/123", 200},
		{"GET", "/assets/app.js", 200}, {"GET", "/assets/falta.js", 404},
		{"GET", "/assets/sin-extension", 404}, {"GET", "/robots.txt", 404},
		{"POST", "/lotes", 405}, {"POST", "/healthz", 405},
		{"GET", "/api/v1/lotes", 503}, {"GET", "/readyz", 503},
	} {
		t.Run(caso.metodo+" "+caso.ruta, func(t *testing.T) {
			req, _ := http.NewRequest(caso.metodo, servidor.URL+caso.ruta, nil)
			respuesta, err := servidor.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer respuesta.Body.Close()
			if respuesta.StatusCode != caso.estado {
				t.Fatalf("HTTP %d, esperado %d", respuesta.StatusCode, caso.estado)
			}
			if caso.estado == 404 && strings.Contains(respuesta.Header.Get("Cache-Control"), "immutable") {
				t.Fatal("un archivo inexistente no debe cachearse como inmutable")
			}
			if caso.estado == 405 && respuesta.Header.Get("Allow") != "GET, HEAD" {
				t.Fatal("el servidor debe informar los métodos admitidos")
			}
			if caso.estado == 503 && respuesta.Header.Get("Content-Type") != "application/problem+json" {
				t.Fatal("el proxy debe conservar el error del backend")
			}
		})
	}
}
