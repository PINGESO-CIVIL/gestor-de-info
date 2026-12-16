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
	"strings"
	"testing"
	"time"

	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/service"
	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/store"
)

type servicioFallido struct {
	err      error
	registro store.Registro
}

func (s servicioFallido) Receive(context.Context, service.BatchInput) (service.BatchResult, error) {
	return service.BatchResult{}, s.err
}
func (s servicioFallido) Get(context.Context, string) (store.LoteDetalle, error) {
	return store.LoteDetalle{}, s.err
}
func (s servicioFallido) List(context.Context, store.Paginacion) (store.ListaLotes, error) {
	return store.ListaLotes{}, s.err
}
func (s servicioFallido) ListRejections(context.Context, string) ([]store.Rechazo, error) {
	return nil, s.err
}
func (s servicioFallido) ListRecords(context.Context, store.FiltroRegistros) (store.ListaRegistros, error) {
	return store.ListaRegistros{}, s.err
}
func (s servicioFallido) GetRecord(context.Context, string) (store.Registro, error) {
	return s.registro, s.err
}

func comprobarProblemaHTTP(t *testing.T, respuesta *http.Response, estado int, codigo string) {
	t.Helper()
	defer respuesta.Body.Close()
	cuerpo, err := io.ReadAll(respuesta.Body)
	if err != nil {
		t.Fatal(err)
	}
	var problema ProblemDetails
	if err := json.Unmarshal(cuerpo, &problema); err != nil {
		t.Fatalf("respuesta no es un problema JSON: %s (%v)", cuerpo, err)
	}
	if respuesta.StatusCode != estado || problema.Status != estado || problema.Code != codigo {
		t.Fatalf("se esperaba HTTP %d %s, recibido HTTP %d: %s", estado, codigo, respuesta.StatusCode, cuerpo)
	}
	if !strings.HasPrefix(respuesta.Header.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("tipo de error incorrecto: %s", respuesta.Header.Get("Content-Type"))
	}
	if strings.Contains(string(cuerpo), "detalle-interno") {
		t.Fatal("el error expone información interna")
	}
}

func TestFalloDeOperacionDevuelveErrorHTTP(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	const cuerpo = `{"origen":"OCR","referencia_externa":"http","registros":[{"folio":"HTTP-1","nombre":"Ana","correo":"ana@example.com"}]}`
	for _, fallo := range []struct {
		nombre string
		err    error
		estado int
		codigo string
	}{
		{"fallo interno", errors.New("detalle-interno SQL"), 500, "internal_error"},
		{"indisponibilidad", ErrUnavailable, 503, "service_unavailable"},
		{"error con estado de éxito", &AppError{Status: 200, Code: "fallo", Message: "detalle-interno"}, 500, "internal_error"},
		{"detalle de error no serializable", ErrInvalidData.WithDetails(make(chan int)), 500, "internal_error"},
	} {
		t.Run(fallo.nombre, func(t *testing.T) {
			servidor := httptest.NewServer(NewRouter(Options{}, Dependencies{Batches: NewBatchHandler(servicioFallido{err: fallo.err})}))
			defer servidor.Close()
			for _, ruta := range []struct{ metodo, ruta string }{
				{"POST", "/api/v1/lotes"}, {"GET", "/api/v1/lotes"},
				{"GET", "/api/v1/lotes/" + id}, {"GET", "/api/v1/lotes/" + id + "/rechazos"},
				{"GET", "/api/v1/registros"}, {"GET", "/api/v1/registros/" + id},
			} {
				req, _ := http.NewRequest(ruta.metodo, servidor.URL+ruta.ruta, strings.NewReader(cuerpo))
				req.Header.Set("Content-Type", "application/json")
				respuesta, err := servidor.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				comprobarProblemaHTTP(t, respuesta, fallo.estado, fallo.codigo)
			}
		})
	}
}

func TestServiciosHumaNoConfiguradosNoDevuelvenExito(t *testing.T) {
	mux := http.NewServeMux()
	NewHumaAPI(mux, Options{}, Dependencies{})
	for _, ruta := range []string{
		"/readyz", "/api/health", "/api/v1/lotes", "/api/v1/registros",
		"/api/v1/lotes/11111111-1111-4111-8111-111111111111",
		"/api/v1/lotes/11111111-1111-4111-8111-111111111111/rechazos",
		"/api/v1/registros/11111111-1111-4111-8111-111111111111",
	} {
		if respuesta := do(mux, http.MethodGet, ruta, nil); respuesta.Code != http.StatusInternalServerError {
			t.Errorf("%s sin servicio: HTTP %d, esperado 500", ruta, respuesta.Code)
		}
	}
}

func TestSerializacionFallidaDevuelve500(t *testing.T) {
	registro := store.Registro{CreadoEn: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}
	servidor := httptest.NewServer(NewRouter(Options{}, Dependencies{Batches: NewBatchHandler(servicioFallido{registro: registro})}))
	defer servidor.Close()
	respuesta, err := servidor.Client().Get(servidor.URL + "/api/v1/registros/11111111-1111-4111-8111-111111111111")
	if err != nil {
		t.Fatal(err)
	}
	comprobarProblemaHTTP(t, respuesta, 500, "internal_error")
}

func TestPanicoTrasPrepararRespuestaDevuelve500(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	fallo := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "/resultado-incorrecto")
		w.Header().Set("Content-Length", "999")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"resultado":"incompleto"}`))
		panic("detalle-interno")
	})
	servidor := httptest.NewServer(LoggerMiddleware(logger)(RecoveryMiddleware(logger)(fallo)))
	defer servidor.Close()
	respuesta, err := servidor.Client().Get(servidor.URL)
	if err != nil {
		t.Fatal(err)
	}
	comprobarProblemaHTTP(t, respuesta, 500, "internal_error")
	if respuesta.Header.Get("Location") != "" || strings.Contains(logs.String(), `"estado":200`) {
		t.Fatal("se conservó una cabecera o un estado de éxito tras el panic")
	}
}

func TestMetodoNoPermitidoIncluyeAllow(t *testing.T) {
	for _, caso := range []struct{ metodo, ruta, permitidos string }{
		{"POST", "/api/health", "GET"}, {"PUT", "/api/v1/lotes", "GET, POST"},
		{"DELETE", "/api/v1/registros", "GET"}, {"OPTIONS", "/healthz", "GET"},
	} {
		respuesta := do(newTestRouter(nil), caso.metodo, caso.ruta, nil)
		if respuesta.Code != 405 || respuesta.Header().Get("Allow") != caso.permitidos {
			t.Errorf("%s %s: HTTP %d, Allow=%q", caso.metodo, caso.ruta, respuesta.Code, respuesta.Header().Get("Allow"))
		}
	}
}

func TestEncabezadoCSVExcesivoDevuelve413(t *testing.T) {
	req := httptest.NewRequest("POST", "/api/v1/lotes", strings.NewReader(strings.Repeat("x", maxBodyBytes+1)))
	req.Header.Set("Content-Type", "text/csv")
	respuesta := httptest.NewRecorder()
	newTestRouter(nil).ServeHTTP(respuesta, req)
	if respuesta.Code != 413 {
		t.Fatalf("encabezado CSV de más de 5 MB: HTTP %d, esperado 413", respuesta.Code)
	}
}

func TestConflictosAgotadosDevuelven409(t *testing.T) {
	router := NewRouter(Options{}, Dependencies{Batches: NewBatchHandler(servicioFallido{err: store.ErrDemasiadosConflictos})})
	req := httptest.NewRequest("POST", "/api/v1/lotes", strings.NewReader(`{"origen":"OCR","referencia_externa":"x","registros":[{"folio":"X","nombre":"Ana","correo":"ana@example.com"}]}`))
	req.Header.Set("Content-Type", "application/json")
	respuesta := httptest.NewRecorder()
	router.ServeHTTP(respuesta, req)
	if respuesta.Code != 409 {
		t.Fatalf("conflictos agotados: HTTP %d, esperado 409", respuesta.Code)
	}
}
