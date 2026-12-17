package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/service"
	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/store"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

const maxBodyBytes = 5 << 20

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func isUUID(s string) bool {
	return uuidPattern.MatchString(s)
}

type HealthChecker interface {
	Check(ctx context.Context) service.HealthResponse
}

type BatchService interface {
	Receive(ctx context.Context, in service.BatchInput) (service.BatchResult, error)
	Get(ctx context.Context, id string) (store.LoteDetalle, error)
	List(ctx context.Context, p store.Paginacion) (store.ListaLotes, error)
	ListRejections(ctx context.Context, batchID string) ([]store.Rechazo, error)
	ListRecords(ctx context.Context, f store.FiltroRegistros) (store.ListaRegistros, error)
	GetRecord(ctx context.Context, id string) (store.Registro, error)
}

type HealthHandler struct {
	service HealthChecker
}

func NewHealthHandler(s HealthChecker) *HealthHandler {
	return &HealthHandler{service: s}
}

type BatchHandler struct {
	service BatchService
}

func NewBatchHandler(s BatchService) *BatchHandler {
	return &BatchHandler{service: s}
}

type Dependencies struct {
	Health  *HealthHandler
	Batches *BatchHandler
}

type Options struct {
	AllowedOrigins []string
	Logger         *slog.Logger
	PublishDocs    bool
	Authenticator  *Authenticator
	RequireAuth    bool
}

// NewHumaAPI registra las operaciones tipadas en Huma v2 para generar el contrato OpenAPI 3.1 y servir /api/docs en API_ENV=dev
func NewHumaAPI(mux *http.ServeMux, opts Options, deps Dependencies) huma.API {
	cfg := huma.DefaultConfig("MS Gestor de Información API", "1.0.0")
	cfg.Info.Description = "Recibe lotes de registros desde el extractor OCR, los limpia y valida, y guarda los registros aceptados en PostgreSQL para que otros servicios, como el motor de reportes, los consulten."
	cfg.CreateHooks = nil
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"cookieSesion": {
			Type: "apiKey", In: "cookie", Name: "sesion",
			Description: "JWT emitido por Usuarios y Roles en la cookie sesion",
		},
		"cookieAuth": {
			Type:        "apiKey",
			In:          "cookie",
			Name:        "session",
			Description: "JWT firmado (EdDSA o RS256) emitido por el servicio de identidad en cookie HttpOnly",
		},
		"bearerAuth": {
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT",
			Description:  "JWT firmado (EdDSA o RS256) reenviado entre microservicios",
		},
	}
	protectedSecurity := []map[string][]string{
		{"cookieSesion": {}},
		{"cookieAuth": {}},
		{"bearerAuth": {}},
	}
	if opts.PublishDocs {
		cfg.DocsPath = "/api/docs"
		cfg.OpenAPIPath = "/api/openapi"
	} else {
		cfg.DocsPath = ""
		cfg.OpenAPIPath = ""
	}

	api := humago.New(mux, cfg)

	huma.Register(api, huma.Operation{
		OperationID: "get-healthz",
		Method:      http.MethodGet,
		Path:        "/healthz",
		Summary:     "Liveness probe del contenedor API (vivo)",
		Tags:        []string{"Diagnóstico"},
	}, func(_ context.Context, _ *struct{}) (*LivenessOutput, error) {
		return &LivenessOutput{
			Status: http.StatusOK,
			Body:   LivenessStatus{Status: "ok"},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-readyz",
		Method:      http.MethodGet,
		Path:        "/readyz",
		Summary:     "Readiness probe del contenedor API con verificación de PostgreSQL",
		Tags:        []string{"Diagnóstico"},
	}, func(ctx context.Context, _ *struct{}) (*HealthOutput, error) {
		if deps.Health == nil {
			return nil, ErrInternal
		}
		res := deps.Health.service.Check(ctx)
		status := http.StatusOK
		if res.Status != service.HealthStatusHealthy {
			status = http.StatusServiceUnavailable
		}
		return &HealthOutput{Status: status, Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-health",
		Method:      http.MethodGet,
		Path:        "/api/health",
		Summary:     "Diagnóstico de salud del servicio y PostgreSQL",
		Tags:        []string{"Diagnóstico"},
	}, func(ctx context.Context, _ *struct{}) (*HealthOutput, error) {
		if deps.Health == nil {
			return nil, ErrInternal
		}
		res := deps.Health.service.Check(ctx)
		status := http.StatusOK
		if res.Status != service.HealthStatusHealthy {
			status = http.StatusServiceUnavailable
		}
		return &HealthOutput{Status: status, Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-lote",
		Method:        http.MethodPost,
		Path:          "/api/v1/lotes",
		Summary:       "Recibir, limpiar y validar un lote de registros (JSON o CSV)",
		Description:   "Crea un lote solo si queda al menos un registro válido. Los resultados mixtos responden 201 e incluyen los rechazos. Si todos los registros son rechazados, incluso por folios ya registrados, responde 422 con code no_valid_records y los motivos en details.rechazos, sin crear lote ni auditoría. Los reintentos de un lote válido responden 200; la clave de una solicitud rechazada sin persistencia puede reutilizarse tras corregirla.",
		Tags:          []string{"Lotes"},
		DefaultStatus: http.StatusCreated,
		Security:      protectedSecurity,
		Extensions:    map[string]any{"x-required-permission": PermLotesOperar},
	}, func(ctx context.Context, in *CreateBatchInput) (*CreateBatchOutput, error) {
		if deps.Batches == nil {
			return nil, ErrInternal
		}
		res, err := deps.Batches.service.Receive(ctx, service.BatchInput{
			Origen:            in.Body.Origen,
			ReferenciaExterna: in.Body.ReferenciaExterna,
			ClaveIdempotencia: in.IdempotencyKey,
			Registros:         ConvertirRegistrosEntrada(in.Body.Registros),
		})
		if err != nil {
			return nil, mapearErrorServicio(err)
		}
		status := http.StatusCreated
		if res.Repetido {
			status = http.StatusOK
		}
		return &CreateBatchOutput{
			Status:   status,
			Location: "/api/v1/lotes/" + res.Detalle.ID,
			Body:     res.Detalle,
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-lotes",
		Method:      http.MethodGet,
		Path:        "/api/v1/lotes",
		Summary:     "Listar lotes procesados del más reciente al más antiguo",
		Tags:        []string{"Lotes"},
		Security:    protectedSecurity,
		Extensions:  map[string]any{"x-required-permission": PermLotesLeer},
	}, func(ctx context.Context, in *ListBatchesInput) (*ListBatchesOutput, error) {
		if deps.Batches == nil {
			return nil, ErrInternal
		}
		list, err := deps.Batches.service.List(ctx, store.Paginacion{Numero: in.Pagina, Tamano: in.TamanoPagina})
		if err != nil {
			return nil, mapearErrorServicio(err)
		}
		return &ListBatchesOutput{Body: list}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-lote",
		Method:      http.MethodGet,
		Path:        "/api/v1/lotes/{id}",
		Summary:     "Obtener el detalle de un lote y sus rechazos",
		Tags:        []string{"Lotes"},
		Security:    protectedSecurity,
		Extensions:  map[string]any{"x-required-permission": PermLotesLeer},
	}, func(ctx context.Context, in *GetByIDInput) (*GetBatchOutput, error) {
		if deps.Batches == nil {
			return nil, ErrInternal
		}
		detail, err := deps.Batches.service.Get(ctx, in.ID)
		if err != nil {
			return nil, mapearErrorServicio(err)
		}
		return &GetBatchOutput{Body: detail}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-lote-rechazos",
		Method:      http.MethodGet,
		Path:        "/api/v1/lotes/{id}/rechazos",
		Summary:     "Listar los registros rechazados de un lote",
		Tags:        []string{"Lotes"},
		Security:    protectedSecurity,
		Extensions:  map[string]any{"x-required-permission": PermLotesLeer},
	}, func(ctx context.Context, in *GetByIDInput) (*ListRejectionsOutput, error) {
		if deps.Batches == nil {
			return nil, ErrInternal
		}
		rej, err := deps.Batches.service.ListRejections(ctx, in.ID)
		if err != nil {
			return nil, mapearErrorServicio(err)
		}
		return &ListRejectionsOutput{Body: store.ListaRechazos{Elementos: rej}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-registros",
		Method:      http.MethodGet,
		Path:        "/api/v1/registros",
		Summary:     "Listar registros limpios y validados",
		Tags:        []string{"Registros"},
		Security:    protectedSecurity,
		Extensions:  map[string]any{"x-required-permission": PermRegistrosLeer},
	}, func(ctx context.Context, in *ListRecordsInput) (*ListRecordsOutput, error) {
		if deps.Batches == nil {
			return nil, ErrInternal
		}
		list, err := deps.Batches.service.ListRecords(ctx, store.FiltroRegistros{
			Folio:      in.Folio,
			LoteID:     in.LoteID,
			Paginacion: store.Paginacion{Numero: in.Pagina, Tamano: in.TamanoPagina},
		})
		if err != nil {
			return nil, mapearErrorServicio(err)
		}
		return &ListRecordsOutput{Body: list}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-registro",
		Method:      http.MethodGet,
		Path:        "/api/v1/registros/{id}",
		Summary:     "Obtener un registro validado por su UUID",
		Tags:        []string{"Registros"},
		Security:    protectedSecurity,
		Extensions:  map[string]any{"x-required-permission": PermRegistrosLeer},
	}, func(ctx context.Context, in *GetByIDInput) (*GetRecordOutput, error) {
		if deps.Batches == nil {
			return nil, ErrInternal
		}
		rec, err := deps.Batches.service.GetRecord(ctx, in.ID)
		if err != nil {
			return nil, mapearErrorServicio(err)
		}
		return &GetRecordOutput{Body: rec}, nil
	})

	if opts.PublishDocs {
		huma.Register(api, huma.Operation{
			OperationID: "get-mocks-datos-sucios",
			Method:      http.MethodGet,
			Path:        "/api/v1/mocks/datos-sucios",
			Summary:     "Generar lote simulado de datos sucios de OCR (solo entornos de desarrollo/prueba)",
			Tags:        []string{"Mocks"},
		}, func(_ context.Context, in *DirtyMocksInput) (*DirtyMocksOutput, error) {
			seed := uint64(0)
			if in.Semilla > 0 {
				seed = uint64(in.Semilla)
			}
			if seed == 0 {
				seed = uint64(time.Now().UnixNano())
			}
			records := GenerateDirty(in.Cantidad, seed)
			return &DirtyMocksOutput{
				Body: SolicitudLote{
					Origen:            "Extractor OCR",
					ReferenciaExterna: "mock-" + strconv.FormatUint(seed, 10),
					Registros:         fromStoreEntries(records),
				},
			}, nil
		})
	}

	normalizeOpenAPISpec(api.OpenAPI())

	return api
}

func normalizeOpenAPISpec(oapi *huma.OpenAPI) {
	if oapi == nil {
		return
	}
	if oapi.Paths != nil {
		erroresDocumentados := map[int]*AppError{
			400: ErrInvalidData, 401: ErrUnauthorized, 403: ErrForbidden,
			404: ErrNotFound, 405: ErrMethodNotAllowed, 409: ErrConflict,
			413: ErrPayloadTooLarge, 415: ErrUnsupportedMediaType,
			422: ErrLoteRechazado, 500: ErrInternal, 503: ErrUnavailable,
		}
		esquemaError := oapi.Components.Schemas.Schema(reflect.TypeFor[ProblemDetails](), true, "ProblemDetails")
		if lotesPath := oapi.Paths["/api/v1/lotes"]; lotesPath != nil && lotesPath.Post != nil {
			op := lotesPath.Post
			if op.RequestBody != nil && op.RequestBody.Content != nil {
				op.RequestBody.Content["text/csv"] = &huma.MediaType{
					Schema: &huma.Schema{Type: "string"},
				}
			}
			if op.Responses != nil {
				if r201, ok := op.Responses["201"]; ok && r201 != nil {
					op.Responses["200"] = &huma.Response{
						Description: "Reintento idempotente exitoso del lote",
						Content:     r201.Content,
						Headers:     r201.Headers,
					}
				}
			}
		}
		for _, item := range oapi.Paths {
			if item == nil {
				continue
			}
			for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Delete, item.Patch} {
				if op == nil {
					continue
				}
				op.Responses["default"] = &huma.Response{
					Description: "Error de la API según RFC 9457",
					Content:     map[string]*huma.MediaType{"application/problem+json": {Schema: esquemaError}},
				}
				estados := []int{http.StatusMethodNotAllowed, http.StatusInternalServerError}
				if len(op.Parameters) > 0 || op.RequestBody != nil {
					estados = append(estados, http.StatusBadRequest)
				}
				if len(op.Security) > 0 {
					estados = append(estados, http.StatusUnauthorized, http.StatusForbidden, http.StatusServiceUnavailable)
				}
				if strings.Contains(op.Path, "{id}") {
					estados = append(estados, http.StatusNotFound)
				}
				if op.OperationID == "create-lote" {
					estados = append(estados, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity)
				}
				for _, estado := range estados {
					errorPublicado := erroresDocumentados[estado]
					ejemplo := ProblemDetails{
						Type:  problemTypeBaseURI + errorPublicado.Code,
						Title: http.StatusText(estado), Status: estado,
						Detail: errorPublicado.Message, Code: errorPublicado.Code, Instance: op.Path,
					}
					if estado == http.StatusUnprocessableEntity {
						ejemplo.Details = map[string]any{
							"recibidos": 1, "aceptados": 0, "rechazados": 1,
							"rechazos": []store.Rechazo{{Posicion: 1, Folio: "", Motivos: []string{service.ReasonMissingFolio}}},
						}
					}
					op.Responses[strconv.Itoa(estado)] = &huma.Response{
						Description: http.StatusText(estado),
						Content:     map[string]*huma.MediaType{"application/problem+json": {Schema: esquemaError, Example: ejemplo}},
					}
				}
				if len(op.Security) > 0 {
					op.Security = append(op.Security, map[string][]string{})
				}
				for _, p := range op.Parameters {
					if p != nil && p.Schema != nil && p.Schema.Format == "int64" {
						p.Schema.Format = ""
					}
				}
			}
		}
		for _, ruta := range []string{"/api/health", "/readyz"} {
			op := oapi.Paths[ruta].Get
			op.Responses["503"] = &huma.Response{Description: "PostgreSQL no disponible", Content: op.Responses["200"].Content}
		}
		opMocks := oapi.Paths["/api/v1/mocks/datos-sucios"]
		if opMocks != nil {
			opMocks.Get.Responses["200"].Content["text/csv"] = &huma.MediaType{Schema: &huma.Schema{Type: "string"}}
		}
	}
}

// NewRouter construye el handler HTTP completo con Huma para OpenAPI/docs y soporte nativo de JSON + CSV y formato de errores
func NewRouter(opts Options, deps Dependencies) http.Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	humaMux := http.NewServeMux()
	_ = NewHumaAPI(humaMux, opts, deps)

	enforceAuth := opts.RequireAuth || opts.Authenticator != nil
	authorize := func(w http.ResponseWriter, r *http.Request, requiredPerm string) (*http.Request, bool) {
		if !enforceAuth {
			return r, true
		}
		principal, err := opts.Authenticator.Authenticate(r)
		if err != nil {
			RespondError(w, r, ErrUnauthorized)
			return r, false
		}
		if !principal.HasPermission(requiredPerm) {
			RespondError(w, r, ErrForbidden)
			return r, false
		}
		ctx := WithPrincipal(r.Context(), principal)
		ctx = service.WithActor(ctx, principal.Subject)
		return r.WithContext(ctx), true
	}

	mainHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// Documentación interactiva Huma (/api/docs y /api/openapi.json | /api/openapi.yaml)
		if opts.PublishDocs && (path == "/api/docs" || strings.HasPrefix(path, "/api/openapi")) {
			humaMux.ServeHTTP(w, r)
			return
		}

		// Endpoint de prueba para panic en tests
		if path == "/panic" {
			if r.Method != http.MethodGet {
				responderMetodoNoPermitido(w, r, http.MethodGet)
				return
			}
			panic("falla inesperada")
		}

		// Liveness check (vivo, sin PostgreSQL)
		if path == "/healthz" {
			if r.Method != http.MethodGet {
				responderMetodoNoPermitido(w, r, http.MethodGet)
				return
			}
			writeJSON(w, r, http.StatusOK, LivenessStatus{Status: "ok"})
			return
		}

		// Readiness & Health checks (con PostgreSQL)
		if path == "/readyz" || path == "/health" || path == "/api/health" {
			if r.Method != http.MethodGet {
				responderMetodoNoPermitido(w, r, http.MethodGet)
				return
			}
			deps.Health.handleHealth(w, r)
			return
		}

		// Lotes: /api/v1/lotes
		if path == "/api/v1/lotes" {
			switch r.Method {
			case http.MethodPost:
				if r, ok := authorize(w, r, PermLotesOperar); ok {
					deps.Batches.handleCreateBatch(w, r)
				}
			case http.MethodGet:
				if r, ok := authorize(w, r, PermLotesLeer); ok {
					deps.Batches.handleListBatches(w, r)
				}
			default:
				responderMetodoNoPermitido(w, r, http.MethodGet, http.MethodPost)
			}
			return
		}

		// Lotes por ID y rechazos: /api/v1/lotes/{id} y /api/v1/lotes/{id}/rechazos
		if strings.HasPrefix(path, "/api/v1/lotes/") {
			rest := strings.TrimPrefix(path, "/api/v1/lotes/")
			parts := strings.Split(rest, "/")
			if len(parts) == 1 && parts[0] != "" {
				if r.Method != http.MethodGet {
					responderMetodoNoPermitido(w, r, http.MethodGet)
					return
				}
				if r, ok := authorize(w, r, PermLotesLeer); ok {
					deps.Batches.handleGetBatch(w, r, parts[0])
				}
				return
			}
			if len(parts) == 2 && parts[0] != "" && parts[1] == "rechazos" {
				if r.Method != http.MethodGet {
					responderMetodoNoPermitido(w, r, http.MethodGet)
					return
				}
				if r, ok := authorize(w, r, PermLotesLeer); ok {
					deps.Batches.handleListRejections(w, r, parts[0])
				}
				return
			}
			RespondError(w, r, ErrNotFound)
			return
		}

		// Registros: /api/v1/registros
		if path == "/api/v1/registros" {
			if r.Method != http.MethodGet {
				responderMetodoNoPermitido(w, r, http.MethodGet)
				return
			}
			if r, ok := authorize(w, r, PermRegistrosLeer); ok {
				deps.Batches.handleListRecords(w, r)
			}
			return
		}

		// Registro por ID: /api/v1/registros/{id}
		if strings.HasPrefix(path, "/api/v1/registros/") {
			id := strings.TrimPrefix(path, "/api/v1/registros/")
			if id == "" || strings.Contains(id, "/") {
				RespondError(w, r, ErrNotFound)
				return
			}
			if r.Method != http.MethodGet {
				responderMetodoNoPermitido(w, r, http.MethodGet)
				return
			}
			if r, ok := authorize(w, r, PermRegistrosLeer); ok {
				deps.Batches.handleGetRecord(w, r, id)
			}
			return
		}

		// Mocks: /api/v1/mocks/datos-sucios (solo cuando PublishDocs == true)
		if opts.PublishDocs && path == "/api/v1/mocks/datos-sucios" {
			if r.Method != http.MethodGet {
				responderMetodoNoPermitido(w, r, http.MethodGet)
				return
			}
			handleDirtyData(w, r)
			return
		}

		RespondError(w, r, ErrNotFound)
	})

	var handler http.Handler = mainHandler
	handler = CORSMiddleware(opts.AllowedOrigins)(handler)
	handler = RecoveryMiddleware(logger)(handler)
	handler = LoggerMiddleware(logger, "/health", "/api/health", "/healthz", "/readyz")(handler)
	handler = RequestIDMiddleware(handler)
	return handler
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, payload any) {
	cuerpo, err := json.Marshal(payload)
	if err != nil {
		w.Header().Del("Location")
		RespondError(w, r, ErrInternal)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(cuerpo, '\n'))
}

func (h *HealthHandler) handleHealth(w http.ResponseWriter, r *http.Request) {
	result := h.service.Check(r.Context())
	status := http.StatusOK
	if result.Status != service.HealthStatusHealthy {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, r, status, result)
}

func (h *BatchHandler) handleCreateBatch(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)

	in, err := readBatch(r)
	if err != nil {
		RespondError(w, r, err)
		return
	}
	if fieldErrs := validateBatch(in); len(fieldErrs) > 0 {
		RespondError(w, r, ErrInvalidData.WithDetails(fieldErrs))
		return
	}

	res, err := h.service.Receive(r.Context(), in)
	if err != nil {
		respondServiceError(w, r, err)
		return
	}
	status := http.StatusCreated
	if res.Repetido {
		status = http.StatusOK
	}
	w.Header().Set("Location", "/api/v1/lotes/"+res.Detalle.ID)
	writeJSON(w, r, status, res.Detalle)
}

func (h *BatchHandler) handleListBatches(w http.ResponseWriter, r *http.Request) {
	p, err := bindPagination(r)
	if err != nil {
		RespondError(w, r, err)
		return
	}
	list, err := h.service.List(r.Context(), p)
	if err != nil {
		respondServiceError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, list)
}

func (h *BatchHandler) handleGetBatch(w http.ResponseWriter, r *http.Request, id string) {
	if !isUUID(id) {
		RespondError(w, r, ErrInvalidData.WithDetails(map[string]string{"id": "debe ser un UUID"}))
		return
	}
	detail, err := h.service.Get(r.Context(), id)
	if err != nil {
		respondServiceError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, detail)
}

func (h *BatchHandler) handleListRejections(w http.ResponseWriter, r *http.Request, id string) {
	if !isUUID(id) {
		RespondError(w, r, ErrInvalidData.WithDetails(map[string]string{"id": "debe ser un UUID"}))
		return
	}
	rejections, err := h.service.ListRejections(r.Context(), id)
	if err != nil {
		respondServiceError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, store.ListaRechazos{Elementos: rejections})
}

func (h *BatchHandler) handleListRecords(w http.ResponseWriter, r *http.Request) {
	p, err := bindPagination(r)
	if err != nil {
		RespondError(w, r, err)
		return
	}
	q := r.URL.Query()
	batchID := q.Get("lote_id")
	if batchID != "" && !isUUID(batchID) {
		RespondError(w, r, ErrInvalidData.WithDetails(map[string]string{"lote_id": "debe ser un UUID"}))
		return
	}
	folio := q.Get("folio")
	if utf8.RuneCountInString(folio) > store.MaxLargoCampo || !patronSinControl.MatchString(folio) {
		RespondError(w, r, ErrInvalidData.WithDetails(map[string]string{"folio": fmt.Sprintf("admite como máximo %d caracteres y ningún carácter de control", store.MaxLargoCampo)}))
		return
	}
	list, err := h.service.ListRecords(r.Context(), store.FiltroRegistros{
		Folio:      folio,
		LoteID:     batchID,
		Paginacion: p,
	})
	if err != nil {
		respondServiceError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, list)
}

func (h *BatchHandler) handleGetRecord(w http.ResponseWriter, r *http.Request, id string) {
	if !isUUID(id) {
		RespondError(w, r, ErrInvalidData.WithDetails(map[string]string{"id": "debe ser un UUID"}))
		return
	}
	record, err := h.service.GetRecord(r.Context(), id)
	if err != nil {
		respondServiceError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, record)
}

func handleDirtyData(w http.ResponseWriter, r *http.Request) {
	errs := map[string]string{}
	count, ok := intQuery(r, "cantidad", 20, 1, store.MaxRegistrosPorLote)
	if !ok {
		errs["cantidad"] = "debe ser un entero entre 1 y 5000"
	}
	q := r.URL.Query()
	format := q.Get("formato")
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "csv" {
		errs["formato"] = "debe ser json o csv"
	}
	seed := uint64(time.Now().UnixNano())
	if q.Has("semilla") {
		n, err := strconv.ParseUint(q.Get("semilla"), 10, 64)
		if err != nil {
			errs["semilla"] = "debe ser un entero mayor o igual a 0"
		}
		seed = n
	}
	if len(errs) > 0 {
		RespondError(w, r, ErrInvalidData.WithDetails(errs))
		return
	}

	records := GenerateDirty(count, seed)
	if format == "csv" {
		data, err := ToCSV(records)
		if err != nil {
			RespondError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	writeJSON(w, r, http.StatusOK, store.SolicitudLote{
		Origen:            "Extractor OCR",
		ReferenciaExterna: "mock-" + strconv.FormatUint(seed, 10),
		Registros:         records,
	})
}

func readBatch(r *http.Request) (service.BatchInput, error) {
	in := service.BatchInput{ClaveIdempotencia: r.Header.Get("Idempotency-Key")}

	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch mediaType {
	case "application/json":
		req, err := leerSolicitudJSON(r)
		if err != nil {
			return in, err
		}
		in.Origen, in.ReferenciaExterna, in.Registros = req.Origen, req.ReferenciaExterna, ConvertirRegistrosEntrada(req.Registros)
	case "text/csv":
		records, err := parseCSV(r.Body)
		if err != nil {
			return in, bodyError(err, err.Error())
		}
		q := r.URL.Query()
		in.Origen, in.ReferenciaExterna, in.Registros = q.Get("origen"), q.Get("referencia_externa"), records
	default:
		return in, ErrUnsupportedMediaType
	}
	return in, nil
}

func bodyError(err error, message string) error {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return ErrPayloadTooLarge
	}
	return ErrInvalidData.WithDetails(map[string]string{"body": message})
}

func parseCSV(body io.Reader) ([]store.RegistroEntrada, error) {
	reader := csv.NewReader(body)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = false

	header, err := reader.Read()
	if err != nil {
		return nil, bodyError(err, "el CSV debe tener un encabezado con folio, nombre y correo")
	}
	column := map[string]int{"folio": -1, "nombre": -1, "correo": -1}
	for i, name := range header {
		name = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(name, "\uFEFF")))
		if _, ok := column[name]; ok {
			column[name] = i
		}
	}
	for name, i := range column {
		if i < 0 {
			return nil, fmt.Errorf("al CSV le falta la columna %q", name)
		}
	}

	var records []store.RegistroEntrada
	for {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return nil, err
			}
			return nil, fmt.Errorf("CSV inválido: %v", err)
		}
		cell := func(name string) string {
			if i := column[name]; i < len(row) {
				return row[i]
			}
			return ""
		}
		records = append(records, store.RegistroEntrada{Folio: cell("folio"), Nombre: cell("nombre"), Correo: cell("correo")})
	}
	return records, nil
}

var (
	patronClaveIdempotencia = regexp.MustCompile(`^[!-~]+$`)
	patronSinControl        = regexp.MustCompile(`^[^\x00-\x1f\x7f]*$`)
)

func validateBatch(in service.BatchInput) map[string]string {
	errs := map[string]string{}
	switch n := len(in.Registros); {
	case n == 0:
		errs["registros"] = "debe tener al menos un registro"
	case n > store.MaxRegistrosPorLote:
		errs["registros"] = fmt.Sprintf("admite como máximo %d registros", store.MaxRegistrosPorLote)
	}
	if utf8.RuneCountInString(in.ClaveIdempotencia) > 128 {
		errs["Idempotency-Key"] = "admite como máximo 128 caracteres"
	} else if in.ClaveIdempotencia != "" && !patronClaveIdempotencia.MatchString(in.ClaveIdempotencia) {
		errs["Idempotency-Key"] = "solo admite caracteres ASCII visibles, sin espacios"
	}
	if utf8.RuneCountInString(in.Origen) > store.MaxLargoCampo {
		errs["origen"] = fmt.Sprintf("admite como máximo %d caracteres", store.MaxLargoCampo)
	} else if !patronSinControl.MatchString(in.Origen) {
		errs["origen"] = "no admite caracteres de control"
	}
	if utf8.RuneCountInString(in.ReferenciaExterna) > store.MaxLargoCampo {
		errs["referencia_externa"] = fmt.Sprintf("admite como máximo %d caracteres", store.MaxLargoCampo)
	} else if !patronSinControl.MatchString(in.ReferenciaExterna) {
		errs["referencia_externa"] = "no admite caracteres de control"
	}
	for i, r := range in.Registros {
		if utf8.RuneCountInString(r.Folio) > store.MaxLargoCampo || utf8.RuneCountInString(r.Nombre) > store.MaxLargoCampo || utf8.RuneCountInString(r.Correo) > store.MaxLargoCampo {
			errs[fmt.Sprintf("registros[%d]", i)] = fmt.Sprintf("cada campo admite como máximo %d caracteres", store.MaxLargoCampo)
		}
	}
	return errs
}

func bindPagination(r *http.Request) (store.Paginacion, error) {
	errs := map[string]string{}
	number, ok := intQuery(r, "pagina", 1, 1, 1<<20)
	if !ok {
		errs["pagina"] = "debe ser un entero mayor o igual a 1"
	}
	size, ok := intQuery(r, "tamano_pagina", store.TamanoPaginaPorDefecto, 1, store.TamanoPaginaMaximo)
	if !ok {
		errs["tamano_pagina"] = fmt.Sprintf("debe ser un entero entre 1 y %d", store.TamanoPaginaMaximo)
	}
	if len(errs) > 0 {
		return store.Paginacion{}, ErrInvalidData.WithDetails(errs)
	}
	return store.Paginacion{Numero: number, Tamano: size}, nil
}

func intQuery(r *http.Request, name string, def, lo, hi int) (int, bool) {
	q := r.URL.Query()
	if !q.Has(name) {
		return def, true
	}
	n, err := strconv.Atoi(q.Get(name))
	if err != nil || n < lo || n > hi {
		return 0, false
	}
	return n, true
}

func respondServiceError(w http.ResponseWriter, r *http.Request, err error) {
	RespondError(w, r, mapearErrorServicio(err))
}

func mapearErrorServicio(err error) *AppError {
	var rechazado *service.ErrLoteSinRegistrosValidos
	switch {
	case errors.As(err, &rechazado):
		return ErrLoteRechazado.WithDetails(map[string]any{
			"recibidos": rechazado.Recibidos, "aceptados": 0,
			"rechazados": len(rechazado.Rechazos), "rechazos": rechazado.Rechazos,
		})
	case errors.Is(err, store.ErrNoEncontrado):
		return ErrNotFound
	case errors.Is(err, store.ErrClaveIdempotenciaConflicto):
		return ErrConflict.WithDetails(map[string]string{
			"Idempotency-Key": "ya se usó con un contenido distinto",
		})
	case errors.Is(err, store.ErrClaveIdempotenciaEnUso):
		return ErrConflict.WithDetails(map[string]string{"Idempotency-Key": "no se pudo recuperar el resultado de la operación anterior; reintenta la solicitud"})
	case errors.Is(err, store.ErrDemasiadosConflictos):
		return ErrConflict.WithDetails(map[string]string{"registros": "demasiados conflictos concurrentes; reintenta el lote"})
	default:
		return normalizarError(err)
	}
}
