package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLotesRechazadosResponden422(t *testing.T) {
	for _, caso := range []struct{ nombre, tipo, cuerpo, motivo string }{
		{"folio vacío", "application/json", `{"origen":"OCR","referencia_externa":"r","registros":[{"folio":"","nombre":"Ana","correo":"ana@example.com"}]}`, "falta_folio"},
		{"nombre vacío", "application/json", `{"origen":"OCR","referencia_externa":"r","registros":[{"folio":"A","nombre":" ","correo":"ana@example.com"}]}`, "falta_nombre"},
		{"correo inválido", "application/json", `{"origen":"OCR","referencia_externa":"r","registros":[{"folio":"A","nombre":"Ana","correo":"incorrecto"}]}`, "correo_invalido"},
		{"CSV rechazado", "text/csv", "folio,nombre,correo\n,Ana,ana@example.com\n", "falta_folio"},
	} {
		t.Run(caso.nombre, func(t *testing.T) {
			router := newTestRouter(nil)
			for range 2 {
				req := httptest.NewRequest("POST", "/api/v1/lotes", strings.NewReader(caso.cuerpo))
				req.Header.Set("Content-Type", caso.tipo)
				req.Header.Set("Idempotency-Key", "rechazado")
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				var problema ProblemDetails
				if err := json.Unmarshal(rec.Body.Bytes(), &problema); err != nil {
					t.Fatal(err)
				}
				if rec.Code != 422 || problema.Status != 422 || problema.Code != "no_valid_records" || !strings.Contains(rec.Body.String(), caso.motivo) {
					t.Fatalf("se esperaba 422 con el motivo, recibido %d: %s", rec.Code, rec.Body.String())
				}
				if rec.Header().Get("Location") != "" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/problem+json") {
					t.Fatal("un lote rechazado no debe anunciar un recurso creado")
				}
			}
			lotes := do(router, http.MethodGet, "/api/v1/lotes", nil)
			var listado struct {
				Total int `json:"total"`
			}
			if err := json.Unmarshal(lotes.Body.Bytes(), &listado); err != nil || listado.Total != 0 {
				t.Fatalf("se guardó un lote rechazado: %s", lotes.Body.String())
			}
		})
	}
}

func TestLoteMixtoConservaCargaParcialEIdempotencia(t *testing.T) {
	c := &cliente{t: t, router: newTestRouter(nil)}
	cuerpo := []byte(`{"origen":"OCR","referencia_externa":"mixto","registros":[{"folio":"VALIDO","nombre":"Ana","correo":"ana@example.com"},{"folio":"","nombre":"Ana","correo":"ana@example.com"}]}`)
	primero := c.pedir("POST", "/api/v1/lotes", "application/json", cuerpo, map[string]string{"Idempotency-Key": "mixto"})
	c.esperar(primero, 201, "lote mixto")
	if primero.json["aceptados"] != float64(1) || primero.json["rechazados"] != float64(1) {
		t.Fatalf("resultado mixto incorrecto: %s", primero.cuerpo)
	}
	c.esperar(c.pedir("POST", "/api/v1/lotes", "application/json", cuerpo, map[string]string{"Idempotency-Key": "mixto"}), 200, "reintento mixto")
	c.esperar(c.pedir("POST", "/api/v1/lotes", "application/json", cuerpo, nil), 422, "todos rechazados por folios existentes")
}
