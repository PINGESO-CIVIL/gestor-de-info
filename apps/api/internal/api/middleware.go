package api

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/service"
)

const (
	RequestIDHeader      = "X-Request-ID"
	maxRequestIDLength   = 64
	problemJSONMediaType = "application/problem+json; charset=utf-8"
	problemTypeBaseURI   = "https://api.pingeso.cl/problems/"
)

// ProblemDetails implementa RFC 9457 (application/problem+json) sin exponer trazas, SQL ni rutas internas.
type ProblemDetails struct {
	Type      string `json:"type" format:"uri" doc:"URI que identifica el tipo de problema" example:"https://api.pingeso.cl/problems/invalid_data"`
	Title     string `json:"title" doc:"Resumen corto del tipo de problema" example:"Bad Request"`
	Status    int    `json:"status" doc:"Código de estado HTTP" example:"400"`
	Detail    string `json:"detail" doc:"Explicación legible para el usuario" example:"La solicitud contiene datos inválidos"`
	Instance  string `json:"instance,omitempty" format:"uri" doc:"Ruta de la petición que originó el problema" example:"/api/v1/lotes"`
	Code      string `json:"code" doc:"Código identificador del error" example:"invalid_data"`
	RequestID string `json:"request_id,omitempty" doc:"Identificador de correlación de la petición" example:"550e8400-e29b-41d4-a716-446655440000"`
	Details   any    `json:"details,omitempty" doc:"Detalles adicionales por campo"`
}

type AppError struct {
	Status  int
	Code    string
	Message string
	Details any
}

func (e *AppError) Error() string {
	return e.Code + ": " + e.Message
}

func (e *AppError) GetStatus() int {
	return e.Status
}

func (e *AppError) Is(target error) bool {
	t, ok := target.(*AppError)
	return ok && t.Code == e.Code
}

func (e *AppError) WithDetails(details any) *AppError {
	clone := *e
	clone.Details = details
	return &clone
}

var (
	ErrInvalidData          = &AppError{Status: http.StatusBadRequest, Code: "invalid_data", Message: "La solicitud contiene datos inválidos"}
	ErrUnauthorized         = &AppError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: "Se requiere autenticación"}
	ErrForbidden            = &AppError{Status: http.StatusForbidden, Code: "forbidden", Message: "No tienes permisos para realizar esta acción"}
	ErrNotFound             = &AppError{Status: http.StatusNotFound, Code: "not_found", Message: "El recurso solicitado no existe"}
	ErrMethodNotAllowed     = &AppError{Status: http.StatusMethodNotAllowed, Code: "method_not_allowed", Message: "El método HTTP no está permitido en esta ruta"}
	ErrConflict             = &AppError{Status: http.StatusConflict, Code: "conflict", Message: "El recurso entra en conflicto con uno existente"}
	ErrPayloadTooLarge      = &AppError{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Message: "El cuerpo de la solicitud supera el tamaño permitido"}
	ErrUnsupportedMediaType = &AppError{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: "El Content-Type debe ser application/json o text/csv"}
	ErrLoteRechazado        = &AppError{Status: http.StatusUnprocessableEntity, Code: "no_valid_records", Message: "El lote no contiene registros válidos y no se creó un lote nuevo"}
	ErrInternal             = &AppError{Status: http.StatusInternalServerError, Code: "internal_error", Message: "Ocurrió un error interno"}
	ErrUnavailable          = &AppError{Status: http.StatusServiceUnavailable, Code: "service_unavailable", Message: "El servicio no está disponible temporalmente"}
	ErrIdentidad            = &AppError{Status: http.StatusServiceUnavailable, Code: "identity_unavailable", Message: "No se pudo verificar la sesión con Usuarios y Roles. Inténtalo de nuevo."}
)

func normalizarError(err error) *AppError {
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr == nil || appErr.Status < 400 || appErr.Status > 599 {
		return ErrInternal
	}
	return appErr
}

func RespondError(w http.ResponseWriter, r *http.Request, err error) {
	appErr := normalizarError(err)
	serializar := func(e *AppError) ([]byte, error) {
		return json.Marshal(ProblemDetails{
			Type: problemTypeBaseURI + e.Code, Title: http.StatusText(e.Status),
			Status: e.Status, Detail: e.Message, Instance: r.URL.Path,
			Code: e.Code, RequestID: service.RequestIDFromContext(r.Context()), Details: e.Details,
		})
	}
	cuerpo, fallo := serializar(appErr)
	if fallo != nil {
		appErr = ErrInternal
		cuerpo, _ = serializar(appErr)
	}
	w.Header().Set("Content-Type", problemJSONMediaType)
	if appErr.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="gestor-de-info"`)
	}
	w.WriteHeader(appErr.Status)
	_, _ = w.Write(append(cuerpo, '\n'))
}

func responderMetodoNoPermitido(w http.ResponseWriter, r *http.Request, permitidos ...string) {
	w.Header().Set("Allow", strings.Join(permitidos, ", "))
	RespondError(w, r, ErrMethodNotAllowed)
}

func RequestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(RequestIDHeader)
		if !isValidRequestID(id) {
			id = newRequestID()
		}
		w.Header().Set(RequestIDHeader, id)
		ctx := service.WithRequestID(r.Context(), id)
		if tok := extractToken(r); tok != "" {
			ctx = service.WithAuthToken(ctx, "Bearer "+tok)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status            int
	encabezadoEnviado bool
}

func (sr *statusRecorder) WriteHeader(code int) {
	if sr.encabezadoEnviado {
		return
	}
	sr.encabezadoEnviado = true
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(data []byte) (int, error) {
	if !sr.encabezadoEnviado {
		sr.WriteHeader(http.StatusOK)
	}
	return sr.ResponseWriter.Write(data)
}

func LoggerMiddleware(logger *slog.Logger, quietPaths ...string) func(http.Handler) http.Handler {
	quiet := make(map[string]struct{}, len(quietPaths))
	for _, p := range quietPaths {
		quiet[p] = struct{}{}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			path := r.URL.Path
			if _, ok := quiet[path]; ok && rec.status < http.StatusBadRequest {
				return
			}

			level := slog.LevelInfo
			switch {
			case rec.status >= http.StatusInternalServerError:
				level = slog.LevelError
			case rec.status >= http.StatusBadRequest:
				level = slog.LevelWarn
			}

			clientIP, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				clientIP = r.RemoteAddr
			}

			logger.LogAttrs(r.Context(), level, "petición HTTP",
				slog.String("request_id", service.RequestIDFromContext(r.Context())),
				slog.String("metodo", r.Method),
				slog.String("ruta", path),
				slog.Int("estado", rec.status),
				slog.Int64("duracion_ms", time.Since(start).Milliseconds()),
				slog.String("client_ip", clientIP),
			)
		})
	}
}

// Conserva la respuesta hasta completar el handler para poder reemplazarla si hay un panic.
type respuestaPendiente struct {
	encabezados http.Header
	estado      int
	cuerpo      bytes.Buffer
}

func (p *respuestaPendiente) Header() http.Header { return p.encabezados }

func (p *respuestaPendiente) WriteHeader(estado int) {
	if p.estado == 0 {
		p.estado = estado
	}
}

func (p *respuestaPendiente) Write(datos []byte) (int, error) {
	if p.estado == 0 {
		p.WriteHeader(http.StatusOK)
	}
	return p.cuerpo.Write(datos)
}

func (p *respuestaPendiente) enviar(w http.ResponseWriter) {
	for nombre, valores := range p.encabezados {
		w.Header()[nombre] = valores
	}
	if p.estado == 0 {
		p.estado = http.StatusOK
	}
	w.WriteHeader(p.estado)
	_, _ = p.cuerpo.WriteTo(w)
}

func RecoveryMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			respuesta := &respuestaPendiente{encabezados: w.Header().Clone()}
			defer func() {
				if recovered := recover(); recovered != nil {
					logger.ErrorContext(r.Context(), "panic recuperado",
						slog.String("request_id", service.RequestIDFromContext(r.Context())),
						slog.String("panic", fmt.Sprint(recovered)),
						slog.String("stack", string(debug.Stack())),
					)
					for nombre, valores := range respuesta.encabezados {
						if strings.HasPrefix(nombre, "Access-Control-") || nombre == "Vary" {
							w.Header()[nombre] = valores
						}
					}
					RespondError(w, r, ErrInternal)
					return
				}
				respuesta.enviar(w)
			}()
			next.ServeHTTP(respuesta, r)
		})
	}
}

func CORSMiddleware(allowedOrigins []string) func(http.Handler) http.Handler {
	allowAll := len(allowedOrigins) == 1 && allowedOrigins[0] == "*"
	allowedMap := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		allowedMap[o] = true
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" {
				if allowAll {
					w.Header().Set("Access-Control-Allow-Origin", "*")
				} else if allowedMap[origin] {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					w.Header().Add("Vary", "Origin")
				}
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization, X-Requested-With, Idempotency-Key, "+RequestIDHeader)
				w.Header().Set("Access-Control-Expose-Headers", RequestIDHeader)
			}
			if r.Method == http.MethodOptions && origin != "" && r.Header.Get("Access-Control-Request-Method") != "" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isValidRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLength {
		return false
	}
	for _, r := range id {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !isAlnum && r != '-' && r != '_' && r != '.' {
			return false
		}
	}
	return true
}

func newRequestID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func isAllowedMethod(method string, allowed ...string) bool {
	for _, m := range allowed {
		if strings.EqualFold(method, m) {
			return true
		}
	}
	return false
}
