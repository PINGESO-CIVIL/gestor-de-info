package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/MicahParks/jwkset"
	"github.com/MicahParks/keyfunc/v3"
	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/client/identidad"
	"github.com/PINGESO-CIVIL/gestor-de-info/apps/api/internal/service"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/time/rate"
)

const TiempoMaximoJWKS = 5 * time.Second

// Permisos declarados por recurso (AGENTS.md sección 6: Controles de aplicación).
const (
	PermLotesOperar          = "lotes:operar"
	PermLotesLeer            = "lotes:leer"
	PermLotesAdministrar     = "lotes:administrar"
	PermRegistrosLeer        = "registros:leer"
	PermRegistrosAdministrar = "registros:administrar"
)

// Nombres de cookie HttpOnly aceptados para la sesión JWT.
var sessionCookieNames = []string{"sesion", "session", "access_token"}

type principalContextKey struct{}

// Principal representa al usuario o servicio autenticado por JWT.
type Principal struct {
	Subject  string
	Rol      string
	Permisos []string
}

// HasPermission verifica si el principal posee el permiso requerido o el permiso
// administrativo del mismo recurso (<recurso>:administrar).
func (p Principal) HasPermission(required string) bool {
	if required == "" {
		return true
	}
	adminPerm := ""
	if recurso, _, ok := strings.Cut(required, ":"); ok && recurso != "" {
		adminPerm = recurso + ":administrar"
	}
	for _, perm := range p.Permisos {
		if perm == required || (adminPerm != "" && perm == adminPerm) {
			return true
		}
	}
	return false
}

// WithPrincipal guarda el principal autenticado en el contexto.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, p)
}

// PrincipalFromContext extrae el principal autenticado del contexto.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalContextKey{}).(Principal)
	return p, ok
}

type authClaims struct {
	jwt.RegisteredClaims
	Rol         string   `json:"rol,omitempty"`
	Role        string   `json:"role,omitempty"`
	Permisos    []string `json:"permisos,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
	Scope       string   `json:"scope,omitempty"`
}

// Authenticator valida JWT firmados con EdDSA o RS256 usando JWKS o un jwt.Keyfunc.
type Authenticator struct {
	mu              sync.Mutex
	keyfunc         jwt.Keyfunc
	jwksURL         string
	vigenteHasta    time.Time
	reintentarDesde time.Time
	rotaciones      *rate.Limiter
	actualizando    chan struct{}
}

// La carga es perezosa. El arranque y /readyz no dependen de la disponibilidad del emisor.
func NewJWKSAuthenticator(_ context.Context, jwksURL string) (*Authenticator, error) {
	jwksURL = strings.TrimSpace(jwksURL)
	if jwksURL == "" {
		return nil, errors.New("AUTH_JWKS_URL es obligatoria para inicializar el validador JWT")
	}
	return &Authenticator{jwksURL: jwksURL, rotaciones: rate.NewLimiter(rate.Every(30*time.Second), 1)}, nil
}

// Solo se envía la traza. El token que originó la consulta aún no está verificado.
func descargarLlaves(ctx context.Context, url string) (jwt.Keyfunc, error) {
	req, err := http.NewRequestWithContext(service.WithAuthToken(ctx, ""), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := service.NewHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	tipo, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || err != nil || tipo != "application/json" {
		return nil, ErrIdentidad
	}
	const limite = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limite+1))
	if err != nil || len(raw) > limite || !llavesValidas(raw) {
		return nil, ErrIdentidad
	}
	kf, err := keyfunc.NewJWKSetJSON(raw)
	if err != nil {
		return nil, err
	}
	return kf.Keyfunc, nil
}

func llavesValidas(raw []byte) bool {
	// El proveedor publica RSA. También se conserva Ed25519, admitido por el DAS.
	var conjunto struct {
		Schema string `json:"$schema"`
		Keys   []struct {
			identidad.JWK
			Curva string `json:"crv"`
			X     string `json:"x"`
		} `json:"keys"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&conjunto) != nil || len(conjunto.Keys) == 0 {
		return false
	}
	ids := map[string]bool{}
	for _, k := range conjunto.Keys {
		rsa := k.Kty.Valid() && k.Alg.Valid() && k.N != "" && k.E != "" && k.X == "" && k.Curva == ""
		ed := k.Kty == "OKP" && k.Alg == "EdDSA" && k.Curva == "Ed25519" && k.X != "" && k.N == "" && k.E == ""
		if (!rsa && !ed) || !k.Use.Valid() || strings.TrimSpace(k.Kid) == "" || ids[k.Kid] {
			return false
		}
		ids[k.Kid] = true
	}
	return true
}

func (a *Authenticator) llave(ctx context.Context, token *jwt.Token) (any, error) {
	kid, ok := token.Header["kid"].(string)
	if !ok || kid == "" {
		return nil, ErrUnauthorized
	}
	ctx, cancelar := context.WithTimeout(ctx, TiempoMaximoJWKS)
	defer cancelar()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.keyfunc != nil && time.Now().Before(a.vigenteHasta) {
		k, err := a.keyfunc(token)
		if !errors.Is(err, jwkset.ErrKeyNotFound) {
			return k, err
		}
		if a.actualizando == nil && !a.rotaciones.Allow() {
			return nil, ErrUnauthorized
		}
	}
	if time.Now().Before(a.reintentarDesde) {
		return nil, ErrIdentidad
	}
	if fin := a.actualizando; fin != nil {
		a.mu.Unlock()
		select {
		case <-fin:
		case <-ctx.Done():
		}
		a.mu.Lock()
		if ctx.Err() != nil || a.keyfunc == nil || time.Now().Before(a.reintentarDesde) {
			return nil, ErrIdentidad
		}
		return a.keyfunc(token)
	}
	a.actualizando = make(chan struct{})
	a.mu.Unlock()
	kf, err := descargarLlaves(ctx, a.jwksURL)
	a.mu.Lock()
	close(a.actualizando)
	a.actualizando = nil
	if err != nil {
		a.reintentarDesde = time.Now().Add(time.Second)
		return nil, ErrIdentidad
	}
	a.keyfunc = kf
	a.vigenteHasta = time.Now().Add(time.Hour)
	return kf(token)
}

// NewKeyfuncAuthenticator construye un Authenticator con un jwt.Keyfunc explícito (útil en pruebas).
func NewKeyfuncAuthenticator(kf jwt.Keyfunc) *Authenticator {
	return &Authenticator{keyfunc: kf}
}

// Authenticate extrae y valida el JWT desde la cookie HttpOnly de sesión o desde
// el encabezado Authorization: Bearer (reenvío entre microservicios).
func (a *Authenticator) Authenticate(r *http.Request) (Principal, error) {
	if a == nil {
		return Principal{}, ErrUnauthorized
	}
	rawToken := extractToken(r)
	if rawToken == "" {
		return Principal{}, ErrUnauthorized
	}
	opciones := []jwt.ParserOption{
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg(), jwt.SigningMethodRS256.Alg()}),
		jwt.WithExpirationRequired(),
	}
	var kf jwt.Keyfunc
	if a.jwksURL != "" {
		opciones = append(opciones, jwt.WithIssuer("pingeso-identidad"), jwt.WithAudience("pingeso"))
		kf = func(token *jwt.Token) (any, error) { return a.llave(r.Context(), token) }
	} else {
		kf = a.keyfunc
	}
	if kf == nil {
		return Principal{}, ErrUnauthorized
	}
	var claims authClaims
	token, err := jwt.ParseWithClaims(rawToken, &claims, kf, opciones...)
	if errors.Is(err, ErrIdentidad) {
		return Principal{}, ErrIdentidad
	}
	if err != nil || !token.Valid || strings.TrimSpace(claims.Subject) == "" {
		return Principal{}, ErrUnauthorized
	}

	rol := claims.Rol
	if rol == "" {
		rol = claims.Role
	}

	perms := collectPermissions(claims)
	return Principal{
		Subject:  claims.Subject,
		Rol:      rol,
		Permisos: perms,
	}, nil
}

func extractToken(r *http.Request) string {
	for _, name := range sessionCookieNames {
		if c, err := r.Cookie(name); err == nil && strings.TrimSpace(c.Value) != "" {
			return strings.TrimSpace(c.Value)
		}
	}
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}
	return ""
}

func collectPermissions(c authClaims) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	for _, p := range c.Permisos {
		add(p)
	}
	for _, p := range c.Permissions {
		add(p)
	}
	for _, p := range strings.Fields(c.Scope) {
		add(p)
	}
	return out
}
