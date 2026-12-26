package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-healthcheck" {
		client := &http.Client{Timeout: 2 * time.Second}
		resp, err := client.Get("http://127.0.0.1:8080/healthz")
		if err != nil || resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		_ = resp.Body.Close()
		os.Exit(0)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = os.Getenv("WEB_PORT")
	}
	if port == "" {
		port = "8080"
	}

	backendURL := os.Getenv("BACKEND_URL")
	if backendURL == "" {
		backendURL = os.Getenv("API_INTERNAL_URL")
	}
	if backendURL == "" {
		backendURL = "http://backend:8080"
	}

	target, err := url.Parse(backendURL)
	if err != nil {
		panic(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	var rutas http.Handler = proxy
	if identidad := os.Getenv("IDENTIDAD_URL"); identidad != "" {
		u, err := url.Parse(identidad)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			panic("IDENTIDAD_URL inválida")
		}
		rutas = conSesiones(proxy, strings.TrimSuffix(identidad, "/"))
	}

	staticDir := os.Getenv("STATIC_DIR")
	if staticDir == "" {
		staticDir = "/srv"
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           newSPAHandler(staticDir, rutas),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	_ = srv.ListenAndServe()
}

// Expone únicamente las operaciones de sesión del proveedor en el origen de la web.
func conSesiones(gestor http.Handler, identidad string) http.Handler {
	cliente := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		login := r.URL.Path == "/api/sesiones" && r.Method == http.MethodPost
		actual := r.URL.Path == "/api/sesiones/actual" && (r.Method == http.MethodGet || r.Method == http.MethodDelete)
		if !login && !actual {
			gestor.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		id := r.Header.Get("X-Request-Id")
		if id == "" || len(id) > 64 {
			id = identificador()
		}
		w.Header().Set("X-Request-Id", id)
		var cuerpo io.Reader
		if login {
			tipo, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if tipo != "application/json" {
				problemaSesion(w, 415)
				return
			}
			cuerpo = http.MaxBytesReader(w, r.Body, 8192)
		}
		req, err := http.NewRequestWithContext(r.Context(), r.Method, identidad+r.URL.Path, cuerpo)
		if err != nil {
			problemaSesion(w, 503)
			return
		}
		req.Header.Set("X-Request-Id", id)
		req.Header.Set("Origin", r.Header.Get("Origin"))
		if r.Method != http.MethodGet {
			clave := r.Header.Get("Idempotency-Key")
			if clave == "" {
				clave = identificador()
			}
			req.Header.Set("Idempotency-Key", clave)
		}
		if login {
			req.Header.Set("Content-Type", "application/json")
		} else if cookie, err := r.Cookie("sesion"); err == nil {
			// En logout se conserva la cookie para que Identidad compruebe el origen.
			if r.Method == http.MethodDelete {
				req.AddCookie(cookie)
			} else {
				req.Header.Set("Authorization", "Bearer "+cookie.Value)
			}
		} else {
			req.Header.Set("Authorization", r.Header.Get("Authorization"))
		}
		resp, err := cliente.Do(req)
		if err != nil {
			problemaSesion(w, 503)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			problemaSesion(w, resp.StatusCode)
			return
		}
		if resp.StatusCode >= 500 {
			problemaSesion(w, 503)
			return
		}
		responderSesion(w, resp, r.Method)
	})
}

func identificador() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func responderSesion(w http.ResponseWriter, resp *http.Response, metodo string) {
	var datos []byte
	if metodo == http.MethodDelete {
		if resp.StatusCode != http.StatusNoContent {
			problemaSesion(w, 502)
			return
		}
	} else {
		tipo, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		var err error
		datos, err = io.ReadAll(io.LimitReader(resp.Body, 65537))
		if err != nil || len(datos) > 65536 || resp.StatusCode != http.StatusOK || tipo != "application/json" || !json.Valid(datos) {
			problemaSesion(w, 502)
			return
		}
	}
	for _, c := range resp.Cookies() {
		if c.Name == "sesion" && c.HttpOnly && c.Secure && c.SameSite == http.SameSiteLaxMode {
			c.Domain = ""
			http.SetCookie(w, c)
		}
	}
	if metodo == http.MethodPost && w.Header().Get("Set-Cookie") == "" {
		problemaSesion(w, 502)
		return
	}
	if len(datos) > 0 {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(resp.StatusCode)
	if len(datos) > 0 {
		_, _ = w.Write(datos)
	}
}

func problemaSesion(w http.ResponseWriter, estado int) {
	detalle := map[int]string{
		401: "Credenciales incorrectas o sesión vencida.",
		403: "Usuarios y Roles rechazó la operación. Revisa el estado de la cuenta y sus permisos.",
		429: "Demasiados intentos de acceso. Inténtalo más tarde.",
		502: "Usuarios y Roles entregó una respuesta de sesión inválida.",
		503: "Usuarios y Roles no está disponible. Inténtalo de nuevo.",
	}[estado]
	if detalle == "" {
		detalle = "Usuarios y Roles rechazó la solicitud de sesión."
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(estado)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": http.StatusText(estado), "detail": detalle, "status": estado, "request_id": w.Header().Get("X-Request-Id")})
}

func newSPAHandler(staticDir string, proxy http.Handler) http.Handler {
	fs := http.FileServer(http.Dir(staticDir))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")

		if r.URL.Path == "/healthz" {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok","version":"` + version + `"}`))
			return
		}

		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/health" || r.URL.Path == "/readyz" {
			proxy.ServeHTTP(w, r)
			return
		}

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		cleanPath := filepath.Clean(r.URL.Path)
		fullPath := filepath.Join(staticDir, cleanPath)
		if info, err := os.Stat(fullPath); err == nil && !info.IsDir() {
			if strings.HasPrefix(r.URL.Path, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fs.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") || filepath.Ext(cleanPath) != "" {
			http.NotFound(w, r)
			return
		}

		http.ServeFile(w, r, filepath.Join(staticDir, "index.html"))
	})
}
