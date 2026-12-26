package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/config"
	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/service"
	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/store"
	"github.com/golang-jwt/jwt/v5"
)

func llavesPrueba(t *testing.T) (string, func(string, string, string) string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw := `{"keys":[{"kty":"OKP","crv":"Ed25519","use":"sig","alg":"EdDSA","kid":"inicial","x":"` + base64.RawURLEncoding.EncodeToString(pub) + `"}]}`
	return raw, func(kid, iss, aud string) string {
		token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{
			"sub": "usuario", "iss": iss, "aud": aud, "exp": time.Now().Add(time.Minute).Unix(), "permisos": []string{PermLotesLeer},
		})
		token.Header["kid"] = kid
		firma, err := token.SignedString(priv)
		if err != nil {
			t.Fatal(err)
		}
		return "Bearer " + firma
	}
}

func TestIdentidadCacheRotacionYPermisos(t *testing.T) {
	llaves, firmar := llavesPrueba(t)
	var veces atomic.Int32
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Request-Id") != "prueba" {
			t.Error("la consulta pública solo debe propagar la traza")
		}
		w.Header().Set("Content-Type", "application/json")
		if veces.Add(1) == 1 {
			_, _ = w.Write([]byte(llaves))
			return
		}
		_, _ = w.Write([]byte(strings.ReplaceAll(llaves, "inicial", "rotada")))
	}))
	defer servidor.Close()
	auth, _ := NewJWKSAuthenticator(t.Context(), servidor.URL)
	router := NewRouter(Options{Authenticator: auth}, Dependencies{Batches: NewBatchHandler(service.NewBatchService(store.NewMemoryBatchStore()))})
	probar := func(metodo, token string, esperado int) {
		req := httptest.NewRequest(metodo, "/api/v1/lotes", nil)
		req.Header.Set("Authorization", token)
		req.Header.Set("X-Request-Id", "prueba")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != esperado {
			t.Errorf("HTTP %d, se esperaba %d", rec.Code, esperado)
		}
	}
	valido := firmar("inicial", "pingeso-identidad", "pingeso")
	var grupo sync.WaitGroup
	for range 8 {
		grupo.Go(func() { probar("GET", valido, 200) })
	}
	grupo.Wait()
	probar("POST", valido, 403)
	probar("GET", firmar("inicial", "otro", "pingeso"), 401)
	probar("GET", firmar("inicial", "pingeso-identidad", "otro"), 401)
	if veces.Load() != 1 {
		t.Fatalf("se hicieron %d descargas en paralelo", veces.Load())
	}
	probar("GET", firmar("rotada", "pingeso-identidad", "pingeso"), 200)
	probar("GET", valido, 401)
	if veces.Load() != 2 {
		t.Fatalf("se hicieron %d descargas en la rotación", veces.Load())
	}
}

func TestFalloIdentidadSinEscrituras(t *testing.T) {
	_, firmar := llavesPrueba(t)
	for _, caso := range []struct {
		nombre, cuerpo string
		estado         int
	}{
		{"fuera de contrato", `{"keys":[]}`, 200}, {"JSON inválido", "{", 200},
		{"indisponible", "", 503}, {"rechazo JWKS", "", 403},
	} {
		t.Run(caso.nombre, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(caso.estado)
				_, _ = w.Write([]byte(caso.cuerpo))
			}))
			defer srv.Close()
			auth, _ := NewJWKSAuthenticator(t.Context(), srv.URL)
			memoria := store.NewMemoryBatchStore()
			salud := service.NewHealthService(config.ServiceInfo{}, func(context.Context) error { return nil })
			router := NewRouter(Options{Authenticator: auth}, Dependencies{Batches: NewBatchHandler(service.NewBatchService(memoria)), Health: NewHealthHandler(salud)})
			req := httptest.NewRequest("POST", "/api/v1/lotes", strings.NewReader(`{"origen":"OCR","referencia_externa":"prueba","registros":[{"folio":"A","nombre":"Ana","correo":"a@b.cl"}]}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", firmar("inicial", "pingeso-identidad", "pingeso"))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			var p ProblemDetails
			if json.Unmarshal(rec.Body.Bytes(), &p) != nil || rec.Code != 503 || p.Status != rec.Code || p.Code != "identity_unavailable" {
				t.Fatalf("respuesta inesperada: %d %s", rec.Code, rec.Body)
			}
			if _, total, err := memoria.List(t.Context(), store.Paginacion{}); err != nil || total != 0 {
				t.Fatal("lotes creados sin sesión verificable")
			}
			rec = httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
			if rec.Code != 200 {
				t.Fatal("readyz debe depender solo de la base propia")
			}
		})
	}
}
