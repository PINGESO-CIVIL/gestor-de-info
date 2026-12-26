package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProxyDeSesion(t *testing.T) {
	for _, caso := range []struct {
		metodo              string
		proveedor, esperado int
	}{
		{"POST", 200, 200}, {"GET", 200, 200}, {"DELETE", 204, 204},
		{"POST", 401, 401}, {"POST", 403, 403}, {"POST", 429, 429},
		{"GET", 503, 503}, {"GET", 302, 502}, {"DELETE", 200, 502},
	} {
		t.Run(caso.metodo+http.StatusText(caso.proveedor), func(t *testing.T) {
			proveedor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Request-Id") != "traza" || r.Header.Get("Origin") != "http://localhost:5120" {
					t.Error("se perdió la traza o el origen")
				}
				if r.Method == "GET" && (r.Header.Get("Authorization") != "Bearer ejemplo" || r.Header.Get("Cookie") != "") {
					t.Error("debe reenviar solo el token de la sesión")
				}
				if r.Method != "GET" && r.Header.Get("Idempotency-Key") == "" {
					t.Error("falta clave")
				}
				if r.Method == "DELETE" && r.Header.Get("Cookie") != "sesion=ejemplo" {
					t.Error("falta sesión para el cierre")
				}
				w.Header().Set("Content-Type", "application/json")
				http.SetCookie(w, &http.Cookie{Name: "sesion", Value: "ejemplo", Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
				w.WriteHeader(caso.proveedor)
				if caso.proveedor == 200 {
					_, _ = w.Write([]byte(`{"correo":"ejemplo@example.com"}`))
				} else {
					_, _ = w.Write([]byte("detalle privado"))
				}
			}))
			defer proveedor.Close()
			ruta := "/api/sesiones/actual"
			if caso.metodo == "POST" {
				ruta = "/api/sesiones"
			}
			req := httptest.NewRequest(caso.metodo, ruta, strings.NewReader("{}"))
			req.Header.Set("X-Request-Id", "traza")
			req.Header.Set("Origin", "http://localhost:5120")
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Cookie", "sesion=ejemplo; otra=ignorar")
			w := httptest.NewRecorder()
			conSesiones(http.NotFoundHandler(), proveedor.URL).ServeHTTP(w, req)
			if w.Code != caso.esperado {
				t.Fatalf("esperado %d, recibido %d", caso.esperado, w.Code)
			}
			if w.Code >= 400 {
				var problema struct {
					Status int
					Detail string
				}
				if json.Unmarshal(w.Body.Bytes(), &problema) != nil || problema.Status != w.Code || problema.Detail == "" || strings.Contains(w.Body.String(), "privado") || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Content-Type") != "application/problem+json" {
					t.Fatal("el rechazo debe ser un problema RFC 9457 sin propagar detalles internos ni cookies")
				}
			}
		})
	}
}

func TestProxyNoExponeAdministracion(t *testing.T) {
	handler := conSesiones(http.NotFoundHandler(), "http://identidad:8080")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/usuarios", nil))
	if rec.Code != 404 {
		t.Fatal("el proxy de sesiones no debe exponer otras rutas")
	}
}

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
