package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/config"
	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/service"
	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/store"
)

func newTestRouter(pingErr error) http.Handler {
	health := service.NewHealthService(config.ServiceInfo{Name: "Pipeline", Environment: "test"},
		func(context.Context) error { return pingErr })

	return NewRouter(
		Options{AllowedOrigins: []string{"http://localhost:3000"}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), PublishDocs: true},
		Dependencies{
			Health:  NewHealthHandler(health),
			Batches: NewBatchHandler(service.NewBatchService(store.NewMemoryBatchStore())),
		},
	)
}

func do(r http.Handler, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestHealthEndpoints(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pingErr error
		code    int
		status  string
	}{
		{"PostgreSQL disponible", nil, http.StatusOK, service.HealthStatusHealthy},
		{"PostgreSQL caído", errors.New("internal PostgreSQL error"), http.StatusServiceUnavailable, service.HealthStatusDegraded},
	} {
		for _, path := range []string{"/readyz", "/health", "/api/health"} {
			t.Run(tc.name+" "+path, func(t *testing.T) {
				rec := do(newTestRouter(tc.pingErr), http.MethodGet, path, nil)

				if rec.Code != tc.code {
					t.Fatalf("código HTTP %d, se esperaba %d", rec.Code, tc.code)
				}
				var body service.HealthResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("diagnóstico inválido: %v", err)
				}
				if body.Status != tc.status || body.Database.Engine != "PostgreSQL" {
					t.Errorf("diagnóstico inesperado: %+v", body)
				}
				if strings.Contains(rec.Body.String(), "internal PostgreSQL error") {
					t.Error("el diagnóstico publicó un error interno de PostgreSQL")
				}
			})
		}

		t.Run(tc.name+" /healthz (vivo)", func(t *testing.T) {
			rec := do(newTestRouter(tc.pingErr), http.MethodGet, "/healthz", nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("/healthz debe responder 200 OK incluso si PostgreSQL falla, se obtuvo %d", rec.Code)
			}
			var body LivenessStatus
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Status != "ok" {
				t.Fatalf("respuesta inesperada en /healthz: %s (%v)", rec.Body.String(), err)
			}
		})
	}
}

func TestErrorFormat(t *testing.T) {
	for _, tc := range []struct {
		name, method, path string
		code               int
		errCode            string
	}{
		{"ruta inexistente", http.MethodGet, "/api/no-existe", http.StatusNotFound, "not_found"},
		{"método no permitido", http.MethodPost, "/api/health", http.StatusMethodNotAllowed, "method_not_allowed"},
		{"panic recuperado", http.MethodGet, "/panic", http.StatusInternalServerError, "internal_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(newTestRouter(nil), tc.method, tc.path, map[string]string{RequestIDHeader: "req-abc"})

			if rec.Code != tc.code {
				t.Fatalf("código HTTP %d, se esperaba %d", rec.Code, tc.code)
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
				t.Errorf("Content-Type esperado application/problem+json, se obtuvo %q", ct)
			}
			var body ProblemDetails
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("el error debe usar RFC 9457 (application/problem+json): %v (%s)", err, rec.Body.String())
			}
			if body.Code != tc.errCode || body.Status != tc.code || body.RequestID != "req-abc" || body.Title == "" || body.Type == "" {
				t.Errorf("cuerpo RFC 9457 inesperado: %+v", body)
			}
			if strings.Contains(rec.Body.String(), "falla inesperada") {
				t.Error("el mensaje del panic no debe llegar al cliente")
			}
		})
	}
}

func TestCORS(t *testing.T) {
	r := newTestRouter(nil)

	rec := do(r, http.MethodOptions, "/api/health", map[string]string{
		"Origin":                        "http://localhost:3000",
		"Access-Control-Request-Method": http.MethodGet,
	})
	if rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Errorf("el origen configurado debe estar permitido, encabezados: %v", rec.Header())
	}

	rec = do(r, http.MethodGet, "/api/health", map[string]string{"Origin": "http://evil.example"})
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("un origen no configurado no debe recibir permiso CORS")
	}
}

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestRequestIDMiddleware(t *testing.T) {
	for _, tc := range []struct {
		name, incoming string
		reuse          bool
	}{
		{"sin encabezado genera uno", "", false},
		{"reutiliza un ID válido", "pt5-lote.0001_A", true},
		{"descarta caracteres peligrosos", "abc\ninyectado", false},
		{"descarta IDs demasiado largos", strings.Repeat("a", 65), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seen string
			h := RequestIDMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				seen = service.RequestIDFromContext(r.Context())
			}))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.incoming != "" {
				req.Header.Set(RequestIDHeader, tc.incoming)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Header().Get(RequestIDHeader) != seen {
				t.Error("el encabezado de respuesta debe coincidir con el ID del contexto")
			}
			if tc.reuse && seen != tc.incoming {
				t.Errorf("se esperaba reutilizar %q, se obtuvo %q", tc.incoming, seen)
			}
			if !tc.reuse && !uuidV4.MatchString(seen) {
				t.Errorf("se esperaba un UUID v4 nuevo, se obtuvo %q", seen)
			}
		})
	}
}

type cliente struct {
	t      *testing.T
	router http.Handler
}

type respuesta struct {
	estado int
	cuerpo []byte
	json   map[string]any
}

func (c *cliente) pedir(metodo, ruta, contentType string, cuerpo []byte, encabezados map[string]string) respuesta {
	c.t.Helper()
	req := httptest.NewRequest(metodo, "http://localhost:8080"+ruta, bytes.NewReader(cuerpo))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range encabezados {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	c.router.ServeHTTP(rec, req)
	resp := rec.Result()
	datos, _ := io.ReadAll(resp.Body)
	r := respuesta{estado: resp.StatusCode, cuerpo: datos}
	_ = json.Unmarshal(datos, &r.json)
	return r
}

func (c *cliente) esperar(r respuesta, estado int, contexto string) {
	c.t.Helper()
	if r.estado != estado {
		c.t.Errorf("%s: código %d, se esperaba %d. Cuerpo: %s", contexto, r.estado, estado, r.cuerpo)
	}
}

func TestEndpoints(t *testing.T) {
	c := &cliente{t: t, router: newTestRouter(nil)}
	const jsonCT = "application/json"

	creado := c.pedir("POST", "/api/v1/lotes", jsonCT, DirtyBatchJSON, map[string]string{"Idempotency-Key": "lote-1"})
	c.esperar(creado, http.StatusCreated, "crear lote JSON")
	idLote, _ := creado.json["id"].(string)
	if creado.json["aceptados"].(float64)+creado.json["rechazados"].(float64) != creado.json["recibidos"].(float64) {
		t.Errorf("aceptados + rechazados debe ser igual a recibidos: %s", creado.cuerpo)
	}

	c.esperar(c.pedir("POST", "/api/v1/lotes", jsonCT, DirtyBatchJSON, map[string]string{"Idempotency-Key": "lote-1"}), http.StatusOK, "reintento idempotente")
	c.esperar(c.pedir("POST", "/api/v1/lotes", jsonCT, []byte(`{"origen":"OCR","referencia_externa":"otro","registros":[{"folio":"x","nombre":"X","correo":"x@x.cl"}]}`), map[string]string{"Idempotency-Key": "lote-1"}), http.StatusConflict, "misma clave con otro contenido")
	csv := "correo,folio,confianza,nombre\nana@example.com, csv-1 ,0.9,Ana Rojas\nmal-correo,csv-2,0.4,Luis\n"
	creadoCSV := c.pedir("POST", "/api/v1/lotes?origen=extractor-ocr", "text/csv", []byte(csv), nil)
	c.esperar(creadoCSV, http.StatusCreated, "crear lote CSV")
	if creadoCSV.json["aceptados"] != float64(1) || creadoCSV.json["origen"] != "extractor-ocr" {
		t.Errorf("lote CSV inesperado: %s", creadoCSV.cuerpo)
	}
	c.esperar(c.pedir("POST", "/api/v1/lotes", "text/csv", DirtyBatchCSV, nil), http.StatusUnprocessableEntity, "CSV con todos sus folios válidos ya registrados")
	c.esperar(c.pedir("GET", "/api/v1/lotes?pagina=1&tamano_pagina=2", "", nil, nil), http.StatusOK, "listar lotes")
	c.esperar(c.pedir("GET", "/api/v1/lotes/"+idLote, "", nil, nil), http.StatusOK, "obtener lote")
	c.esperar(c.pedir("GET", "/api/v1/lotes/"+idLote+"/rechazos", "", nil, nil), http.StatusOK, "rechazos del lote")
	registros := c.pedir("GET", "/api/v1/registros?lote_id="+idLote, "", nil, nil)
	c.esperar(registros, http.StatusOK, "listar registros")
	porFolio := c.pedir("GET", "/api/v1/registros?folio=%20csv-1%20", "", nil, nil)
	if porFolio.json["total"] != float64(1) {
		t.Errorf("el filtro por folio debe normalizarse: %s", porFolio.cuerpo)
	}
	elementos, _ := registros.json["elementos"].([]any)
	if len(elementos) == 0 {
		t.Fatalf("el lote de ejemplo debería tener registros aceptados: %s", registros.cuerpo)
	}
	idRegistro := elementos[0].(map[string]any)["id"].(string)
	c.esperar(c.pedir("GET", "/api/v1/registros/"+idRegistro, "", nil, nil), http.StatusOK, "obtener registro")

	// mocks y docs
	c.esperar(c.pedir("GET", "/api/v1/mocks/datos-sucios?cantidad=5&semilla=7", "", nil, nil), http.StatusOK, "mocks JSON")
	c.esperar(c.pedir("GET", "/api/v1/mocks/datos-sucios?formato=csv&cantidad=3", "", nil, nil), http.StatusOK, "mocks CSV")
	c.esperar(c.pedir("GET", "/api/docs", "", nil, nil), http.StatusOK, "documentación interactiva Huma en /api/docs")
	c.esperar(c.pedir("GET", "/api/openapi.yaml", "", nil, nil), http.StatusOK, "contrato OpenAPI 3.1 en /api/openapi.yaml")

	// errores documentados
	c.esperar(c.pedir("POST", "/api/v1/lotes", jsonCT, []byte(`{"registros":[]}`), nil), http.StatusBadRequest, "lote vacío")
	c.esperar(c.pedir("POST", "/api/v1/lotes", jsonCT, []byte(`{"registros":`), nil), http.StatusBadRequest, "JSON roto")
	c.esperar(c.pedir("POST", "/api/v1/lotes", "text/csv", []byte("folio,nombre\na,b\n"), nil), http.StatusBadRequest, "CSV sin columna correo")
	c.esperar(c.pedir("GET", "/api/v1/lotes/00000000-0000-4000-8000-000000000000", "", nil, nil), http.StatusNotFound, "lote inexistente")
	c.esperar(c.pedir("GET", "/api/v1/registros/00000000-0000-4000-8000-000000000000", "", nil, nil), http.StatusNotFound, "registro inexistente")
	c.esperar(c.pedir("GET", "/api/v1/lotes?tamano_pagina=500", "", nil, nil), http.StatusBadRequest, "tamaño de página fuera de rango")
	c.esperar(c.pedir("GET", "/api/v1/mocks/datos-sucios?formato=xml", "", nil, nil), http.StatusBadRequest, "formato de mock inválido")
	c.esperar(c.pedir("GET", "/api/health", "", nil, nil), http.StatusOK, "salud")
}

func TestErroresFueraDelContrato(t *testing.T) {
	r := newTestRouter(nil)
	for _, tc := range []struct {
		nombre, metodo, ruta, contentType, cuerpo string
		estado                                    int
		codigo                                    string
	}{
		{"Content-Type no soportado", "POST", "/api/v1/lotes", "text/plain", "hola", http.StatusUnsupportedMediaType, "unsupported_media_type"},
		{"id que no es UUID", "GET", "/api/v1/lotes/123", "", "", http.StatusBadRequest, "invalid_data"},
		{"campos obligatorios ausentes", "POST", "/api/v1/lotes", "application/json", `{"registros":[{"folio":"X","nombre":"X","correo":"x@x.cl"}]}`, http.StatusBadRequest, "invalid_data"},
		{"propiedad extra en lote", "POST", "/api/v1/lotes", "application/json", `{"origen":"OCR","referencia_externa":"x","extra":true,"registros":[{"folio":"X","nombre":"X","correo":"x@x.cl"}]}`, http.StatusBadRequest, "invalid_data"},
		{"propiedad extra en registro", "POST", "/api/v1/lotes", "application/json", `{"origen":"OCR","referencia_externa":"x","registros":[{"folio":"X","nombre":"X","correo":"x@x.cl","extra":true}]}`, http.StatusBadRequest, "invalid_data"},
		{"campo obligatorio nulo", "POST", "/api/v1/lotes", "application/json", `{"origen":null,"referencia_externa":"x","registros":[{"folio":"X","nombre":"X","correo":"x@x.cl"}]}`, http.StatusBadRequest, "invalid_data"},
		{"dos documentos JSON", "POST", "/api/v1/lotes", "application/json", `{} {}`, http.StatusBadRequest, "invalid_data"},
		{"origen con caracteres de control", "POST", "/api/v1/lotes", "application/json", `{"origen":"OCR\u0007","referencia_externa":"x","registros":[{"folio":"X","nombre":"X","correo":"x@x.cl"}]}`, http.StatusBadRequest, "invalid_data"},
		{"folio de consulta con caracteres de control", "GET", "/api/v1/registros?folio=DOC%0A1", "", "", http.StatusBadRequest, "invalid_data"},
		{"cuerpo de más de 5 MB", "POST", "/api/v1/lotes", "text/csv", "folio,nombre,correo\n" + strings.Repeat("x,y,z@z.cl\n", 500_000), http.StatusRequestEntityTooLarge, "payload_too_large"},
	} {
		t.Run(tc.nombre, func(t *testing.T) {
			req := httptest.NewRequest(tc.metodo, tc.ruta, strings.NewReader(tc.cuerpo))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != tc.estado || !strings.Contains(rec.Body.String(), `"`+tc.codigo+`"`) {
				t.Errorf("se esperaba %d %s, se obtuvo %d: %s", tc.estado, tc.codigo, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestClaveIdempotenciaCumpleElPatron(t *testing.T) {
	c := &cliente{t: t, router: newTestRouter(nil)}
	lote := []byte(`{"origen":"OCR","referencia_externa":"x","registros":[{"folio":"PATRON-1","nombre":"X","correo":"x@x.cl"}]}`)
	for _, clave := range []string{"con espacio", "clave-ñ"} {
		c.esperar(c.pedir("POST", "/api/v1/lotes", "application/json", lote, map[string]string{"Idempotency-Key": clave}), http.StatusBadRequest, "clave "+clave)
	}
	c.esperar(c.pedir("POST", "/api/v1/lotes", "application/json", lote, map[string]string{"Idempotency-Key": "ocr:lote_2026.001"}), http.StatusCreated, "clave válida")
}

func TestLargoUnicodeCoincideConElContrato(t *testing.T) {
	c := &cliente{t: t, router: newTestRouter(nil)}
	cuerpo, err := json.Marshal(SolicitudLote{
		Origen: "OCR", ReferenciaExterna: "unicode",
		Registros: []RegistroEntrada{{Folio: "UNICODE-1", Nombre: strings.Repeat("á", 254), Correo: "ana@example.com"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	c.esperar(c.pedir("POST", "/api/v1/lotes", "application/json", cuerpo, nil), http.StatusCreated, "254 caracteres Unicode")
}

func TestMocksYDocsSoloEnDevYTest(t *testing.T) {
	rutas := []string{"/api/docs", "/api/openapi.yaml", "/api/v1/mocks/datos-sucios"}
	casos := []struct {
		apiEnv string
		want   int
	}{
		{"dev", http.StatusOK},
		{"test", http.StatusOK},
		{"prod", http.StatusNotFound},
		{"otro", http.StatusNotFound},
	}

	for _, tc := range casos {
		t.Run("API_ENV="+tc.apiEnv, func(t *testing.T) {
			publishDocs := tc.apiEnv == "dev" || tc.apiEnv == "test"
			router := NewRouter(
				Options{
					AllowedOrigins: []string{"http://localhost:3000"},
					Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
					PublishDocs:    publishDocs,
				},
				Dependencies{},
			)
			for _, ruta := range rutas {
				rec := do(router, http.MethodGet, ruta, nil)
				if rec.Code != tc.want {
					t.Errorf("API_ENV=%s %s: código %d, se esperaba %d", tc.apiEnv, ruta, rec.Code, tc.want)
				}
			}
		})
	}
}

func TestLoggerMiddlewareJSONStructuredOutput(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil)).With(
		slog.String("servicio", "gestor-info"),
		slog.String("version", "abc1234"),
	)
	router := NewRouter(
		Options{
			AllowedOrigins: []string{"http://localhost:3000"},
			Logger:         logger,
			PublishDocs:    true,
		},
		Dependencies{
			Batches: NewBatchHandler(service.NewBatchService(store.NewMemoryBatchStore())),
		},
	)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/lotes", strings.NewReader(`{"origen":"OCR","referencia_externa":"log-1","registros":[{"folio":"F-LOG-1","nombre":"Secreto Body","correo":"ana@example.com"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(RequestIDHeader, "req-log-json-1")
	req.Header.Set("Authorization", "Bearer token-super-secreto")
	req.AddCookie(&http.Cookie{Name: "session", Value: "cookie-super-secreta"})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/lotes falló: %d", rec.Code)
	}

	rawLog := strings.TrimSpace(buf.String())
	if rawLog == "" {
		t.Fatal("se esperaba una línea de log JSON en stdout")
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(rawLog), &entry); err != nil {
		t.Fatalf("el log no es JSON válido: %v (%s)", err, rawLog)
	}

	for _, field := range []string{"servicio", "version", "request_id", "metodo", "ruta", "estado", "duracion_ms"} {
		if _, ok := entry[field]; !ok {
			t.Errorf("falta el campo obligatorio %q en el log JSON: %s", field, rawLog)
		}
	}
	if entry["servicio"] != "gestor-info" || entry["version"] != "abc1234" || entry["request_id"] != "req-log-json-1" ||
		entry["metodo"] != http.MethodPost || entry["ruta"] != "/api/v1/lotes" || entry["estado"] != float64(http.StatusCreated) {
		t.Errorf("valores inesperados en log JSON: %+v", entry)
	}
	for _, secret := range []string{"token-super-secreto", "cookie-super-secreta", "Secreto Body"} {
		if strings.Contains(rawLog, secret) {
			t.Errorf("el log filtró información sensible (%q): %s", secret, rawLog)
		}
	}
}

func TestGenerateDirtyIsDeterministic(t *testing.T) {
	a, b := GenerateDirty(50, 9), GenerateDirty(50, 9)
	if !reflect.DeepEqual(a, b) {
		t.Error("con la misma semilla se deben generar los mismos datos")
	}
	if len(a) != 50 {
		t.Errorf("se esperaban 50 registros, hay %d", len(a))
	}
}

func TestStaticMockFilesAreValid(t *testing.T) {
	var req store.SolicitudLote
	if err := json.Unmarshal(DirtyBatchJSON, &req); err != nil || len(req.Registros) == 0 {
		t.Fatalf("lote-sucio.json debe ser un lote válido: %v", err)
	}
	csvRecords, err := parseCSV(bytes.NewReader(DirtyBatchCSV))
	if err != nil {
		t.Fatalf("lote-sucio.csv debe ser un CSV válido: %v", err)
	}
	if !reflect.DeepEqual(req.Registros, csvRecords) {
		t.Error("lote-sucio.csv debe tener los mismos registros que lote-sucio.json")
	}
}

func TestContractHelpersAndMiddlewareBranches(t *testing.T) {
	in := []RegistroEntrada{{Folio: "F-1", Nombre: "Ana", Correo: "ana@example.com"}}
	storeEntries := ConvertirRegistrosEntrada(in)
	roundTrip := fromStoreEntries(storeEntries)
	if !reflect.DeepEqual(in, roundTrip) {
		t.Fatalf("conversión de entradas inconsistente: %+v != %+v", in, roundTrip)
	}

	if ErrInvalidData.Error() == "" || ErrInvalidData.GetStatus() != http.StatusBadRequest {
		t.Fatalf("AppError getters inesperados: %s / %d", ErrInvalidData.Error(), ErrInvalidData.GetStatus())
	}
	if !errors.Is(ErrInvalidData.WithDetails("x"), ErrInvalidData) {
		t.Error("errors.Is debe reconocer copias de AppError con el mismo código")
	}
	if !isAllowedMethod("post", http.MethodGet, http.MethodPost) || isAllowedMethod("DELETE", http.MethodGet) {
		t.Error("isAllowedMethod inesperado")
	}

	// CORS wildcard
	corsWildcard := CORSMiddleware([]string{"*"})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := do(corsWildcard, http.MethodGet, "/test", map[string]string{"Origin": "https://cualquier.cl"})
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("se esperaba wildcard CORS, se obtuvo %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}

	// RequestIDMiddleware propagando cookie de sesión como Bearer en contexto
	var tokenEnCtx string
	reqIDHandler := RequestIDMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		tokenEnCtx = service.AuthTokenFromContext(r.Context())
	}))
	reqCookie := httptest.NewRequest(http.MethodGet, "/", nil)
	reqCookie.AddCookie(&http.Cookie{Name: "session", Value: "jwt-123"})
	reqIDHandler.ServeHTTP(httptest.NewRecorder(), reqCookie)
	if tokenEnCtx != "Bearer jwt-123" {
		t.Errorf("se esperaba Bearer jwt-123 en contexto, se obtuvo %q", tokenEnCtx)
	}

	// HumaAPI directo para cubrir operaciones registradas en el contrato
	mux := http.NewServeMux()
	health := service.NewHealthService(config.ServiceInfo{Name: "Pipeline", Environment: "test"}, func(context.Context) error { return nil })
	batchSvc := service.NewBatchService(store.NewMemoryBatchStore())
	_ = NewHumaAPI(mux, Options{PublishDocs: true}, Dependencies{
		Health:  NewHealthHandler(health),
		Batches: NewBatchHandler(batchSvc),
	})
	for _, ep := range []struct {
		method string
		path   string
		body   string
		code   int
	}{
		{http.MethodGet, "/healthz", "", http.StatusOK},
		{http.MethodGet, "/readyz", "", http.StatusOK},
		{http.MethodGet, "/api/health", "", http.StatusOK},
		{http.MethodPost, "/api/v1/lotes", `{"origen":"OCR","referencia_externa":"r1","registros":[{"folio":"F-10","nombre":"Ana","correo":"ana@example.com"}]}`, http.StatusCreated},
		{http.MethodGet, "/api/v1/lotes?pagina=1&tamano_pagina=10", "", http.StatusOK},
		{http.MethodGet, "/api/v1/registros?pagina=1&tamano_pagina=10", "", http.StatusOK},
		{http.MethodGet, "/api/v1/mocks/datos-sucios?cantidad=2&semilla=3", "", http.StatusOK},
	} {
		req := httptest.NewRequest(ep.method, ep.path, strings.NewReader(ep.body))
		if ep.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != ep.code {
			t.Errorf("Huma %s %s: código %d, se esperaba %d (%s)", ep.method, ep.path, w.Code, ep.code, w.Body.String())
		}
	}
}
