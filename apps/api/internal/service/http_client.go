package service

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// DefaultHTTPTimeout define el timeout por defecto (5 s) según sección 2 de AGENTS.md
const DefaultHTTPTimeout = 5 * time.Second

type ctxKey string

const (
	RequestIDContextKey ctxKey = "request_id"
	AuthTokenContextKey ctxKey = "auth_token"
)

// NewHTTPClient construye un cliente HTTP con timeout explícito de 5 s y propagación de JWT y X-Request-ID
func NewHTTPClient() *http.Client {
	return &http.Client{
		Timeout:   DefaultHTTPTimeout,
		Transport: &propagatingTransport{base: http.DefaultTransport},
		// Nunca reenviar credenciales de la petición a una redirección.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type propagatingTransport struct {
	base http.RoundTripper
}

func (t *propagatingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if reqID := RequestIDFromContext(req.Context()); reqID != "" && clone.Header.Get("X-Request-ID") == "" {
		clone.Header.Set("X-Request-ID", reqID)
	}
	if token := AuthTokenFromContext(req.Context()); token != "" && clone.Header.Get("Authorization") == "" {
		clone.Header.Set("Authorization", token)
	}
	// Solo lecturas sin cuerpo. El timeout del cliente abarca todos los intentos.
	lectura := (clone.Method == http.MethodGet || clone.Method == http.MethodHead) && clone.Body == nil
	for intento := 1; ; intento++ {
		inicio := time.Now()
		resp, err := t.base.RoundTrip(clone.Clone(req.Context()))
		estado := 0
		if resp != nil {
			estado = resp.StatusCode
		}
		slog.InfoContext(req.Context(), "llamada saliente",
			"servicio_destino", clone.URL.Hostname(), "ruta", clone.URL.Path,
			"request_id", clone.Header.Get("X-Request-Id"), "estado", estado,
			"duracion_ms", time.Since(inicio).Milliseconds(), "intento", intento)
		transitorio := err != nil || estado == 502 || estado == 503 || estado == 504
		if !lectura || !transitorio || intento == 3 {
			return resp, err
		}
		if resp != nil {
			_ = resp.Body.Close()
		}
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-time.After(time.Duration(intento) * 100 * time.Millisecond):
		}
	}
}

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, RequestIDContextKey, id)
}

func RequestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(RequestIDContextKey).(string); ok {
		return v
	}
	return ""
}

func WithAuthToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, AuthTokenContextKey, token)
}

func AuthTokenFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(AuthTokenContextKey).(string); ok {
		return v
	}
	return ""
}
