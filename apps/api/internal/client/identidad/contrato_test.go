package identidad_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/client/identidad"
)

// validarRespuestaJWKS verifica que el cuerpo HTTP de GET /.well-known/jwks.json
// cumple estrictamente el schema JWKS de contracts/externos/identidad.yaml
// (additionalProperties: false, kty=RSA, alg=RS256, use=sig, kid/n/e no vacíos).
func validarRespuestaJWKS(cuerpo []byte) (*identidad.JWKS, error) {
	dec := json.NewDecoder(bytes.NewReader(cuerpo))
	dec.DisallowUnknownFields()

	var jwks identidad.JWKS
	if err := dec.Decode(&jwks); err != nil {
		return nil, fmt.Errorf("JWKS fuera de contrato: %w", err)
	}
	if jwks.Keys == nil || len(*jwks.Keys) == 0 {
		return nil, errors.New("JWKS fuera de contrato: keys debe ser una lista no vacía")
	}
	for i, k := range *jwks.Keys {
		if !k.Kty.Valid() {
			return nil, fmt.Errorf("keys[%d].kty inválido: %q", i, k.Kty)
		}
		if !k.Alg.Valid() {
			return nil, fmt.Errorf("keys[%d].alg inválido: %q", i, k.Alg)
		}
		if !k.Use.Valid() {
			return nil, fmt.Errorf("keys[%d].use inválido: %q", i, k.Use)
		}
		if strings.TrimSpace(k.Kid) == "" || strings.TrimSpace(k.N) == "" || strings.TrimSpace(k.E) == "" {
			return nil, fmt.Errorf("keys[%d] tiene campos obligatorios vacíos (kid, n o e)", i)
		}
	}
	return &jwks, nil
}

func generarJWKPrueba(t *testing.T) identidad.JWKS {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generando llave RSA de prueba: %v", err)
	}
	keys := []identidad.JWK{
		{
			Alg: identidad.RS256,
			E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.PublicKey.E)).Bytes()),
			Kid: "k-prueba-hito3",
			Kty: identidad.RSA,
			N:   base64.RawURLEncoding.EncodeToString(priv.PublicKey.N.Bytes()),
			Use: identidad.Sig,
		},
	}
	return identidad.JWKS{Keys: &keys}
}

func TestContratoIdentidadArchivoDeclarado(t *testing.T) {
	ruta := filepath.Join("..", "..", "..", "..", "..", "contracts", "externos", "identidad.yaml")
	contenido, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", ruta, err)
	}
	texto := string(contenido)
	for _, esperado := range []string{
		"/.well-known/jwks.json:",
		"operationId: obtenerJWKS",
		"additionalProperties: false",
		"RS256",
		"RSA",
		"sig",
	} {
		if !strings.Contains(texto, esperado) {
			t.Errorf("contracts/externos/identidad.yaml no contiene %q", esperado)
		}
	}
}

func TestContratoConsumidorObtenerJWKS(t *testing.T) {
	// Si TEST_IDENTIDAD_URL está definida (entorno integrado), valida el proveedor real;
	// en pruebas aisladas levanta un servidor HTTP compatible con el contrato.
	baseURL := strings.TrimSpace(os.Getenv("TEST_IDENTIDAD_URL"))
	if baseURL == "" {
		jwks := generarJWKPrueba(t)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/.well-known/jwks.json" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(jwks)
		}))
		t.Cleanup(srv.Close)
		baseURL = srv.URL
	}

	cliente, err := identidad.NewClientWithResponses(
		baseURL,
		identidad.WithHTTPClient(&http.Client{Timeout: 5 * time.Second}),
	)
	if err != nil {
		t.Fatalf("creando cliente de identidad: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	resp, err := cliente.ObtenerJWKSWithResponse(ctx)
	if err != nil {
		t.Fatalf("consultando GET /.well-known/jwks.json en %s: %v", baseURL, err)
	}
	if resp.StatusCode() != http.StatusOK {
		t.Fatalf("estado HTTP inesperado %d (esperado 200)", resp.StatusCode())
	}
	contentType := resp.HTTPResponse.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("Content-Type inesperado %q (esperado application/json)", contentType)
	}
	if resp.JSON200 == nil {
		t.Fatalf("el cliente generado no decodificó JSON200 (Content-Type=%q)", contentType)
	}
	if _, err := validarRespuestaJWKS(resp.Body); err != nil {
		t.Fatalf("la respuesta de %s no cumple contracts/externos/identidad.yaml: %v", baseURL, err)
	}
}

func TestContratoConsumidorRechazaJWKSInvalido(t *testing.T) {
	casos := []struct {
		nombre string
		body   string
	}{
		{
			nombre: "campo extra prohibido por additionalProperties false",
			body:   `{"keys":[{"alg":"RS256","e":"AQAB","kid":"k1","kty":"RSA","n":"abc","use":"sig","extra":true}]}`,
		},
		{
			nombre: "algoritmo no permitido por el contrato",
			body:   `{"keys":[{"alg":"HS256","e":"AQAB","kid":"k1","kty":"RSA","n":"abc","use":"sig"}]}`,
		},
		{
			nombre: "tipo de llave kty inválido",
			body:   `{"keys":[{"alg":"RS256","e":"AQAB","kid":"k1","kty":"EC","n":"abc","use":"sig"}]}`,
		},
		{
			nombre: "campo obligatorio kid vacío",
			body:   `{"keys":[{"alg":"RS256","e":"AQAB","kid":"","kty":"RSA","n":"abc","use":"sig"}]}`,
		},
		{
			nombre: "lista de llaves vacía",
			body:   `{"keys":[]}`,
		},
	}

	for _, tc := range casos {
		t.Run(tc.nombre, func(t *testing.T) {
			if _, err := validarRespuestaJWKS([]byte(tc.body)); err == nil {
				t.Fatalf("se esperaba error de contrato para %s, pero fue aceptado", tc.nombre)
			}
		})
	}
}
