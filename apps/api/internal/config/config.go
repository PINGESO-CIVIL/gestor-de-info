package config

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config almacena toda la configuración leída desde variables de entorno (AGENTS.md sección 5).
type Config struct {
	AppName        string
	AppEnv         string
	APIEnv         string
	APIMocks       bool
	Port           string
	LogLevel       string
	AllowedOrigins []string

	DatabaseURL string
	AuthJWKSURL string
	FrontendURL string
	TZ          string

	PostgresURI      string
	PostgresDatabase string
	PostgresUser     string
	PostgresPassword string

	DigitalizacionURL string
	IdentidadURL      string

	Service ServiceInfo
}

type ServiceInfo struct {
	Name         string
	Environment  string
	Role         string
	DependsOn    []string
	Consumers    []string
	Capabilities []string
}

func Load() (*Config, error) {
	loadDotEnv(".env")
	if _, err := os.Stat("go.mod"); err == nil {
		loadDotEnv("../../.env")
	}

	apiEnv := getEnv("API_ENV", "")
	appEnv := getEnv("APP_ENV", "")
	if appEnv == "" {
		switch apiEnv {
		case "prod":
			appEnv = "production"
		case "test":
			appEnv = "test"
		default:
			appEnv = "development"
		}
	}

	port := getEnv("API_PORT", "")
	databaseURL := getEnv("DATABASE_URL", "")
	frontendURL := getEnv("FRONTEND_URL", "")
	allowedOrigins := getList("CORS_ALLOWED_ORIGINS", "")
	if frontendURL != "" && !contains(allowedOrigins, frontendURL) {
		allowedOrigins = append(allowedOrigins, frontendURL)
	}

	cfg := &Config{
		AppName:        getEnv("APP_NAME", "MS Gestor de Información"),
		AppEnv:         appEnv,
		APIEnv:         apiEnv,
		APIMocks:       getEnv("API_MOCKS", "false") == "true",
		Port:           port,
		LogLevel:       strings.ToLower(getEnv("LOG_LEVEL", "info")),
		AllowedOrigins: allowedOrigins,

		DatabaseURL: databaseURL,
		AuthJWKSURL: getEnv("AUTH_JWKS_URL", ""),
		FrontendURL: frontendURL,
		TZ:          getEnv("TZ", ""),

		PostgresURI:      databaseURL,
		PostgresDatabase: getEnv("POSTGRES_DB", "gestor_info_db"),
		PostgresUser:     os.Getenv("POSTGRES_USER"),
		PostgresPassword: os.Getenv("POSTGRES_PASSWORD"),

		DigitalizacionURL: getEnv("DIGITALIZACION_URL", "http://localhost:5151"),
		IdentidadURL:      getEnv("IDENTIDAD_URL", "http://localhost:5161"),
	}

	cfg.Service = ServiceInfo{
		Name:         cfg.AppName,
		Environment:  cfg.AppEnv,
		Role:         getEnv("SERVICE_ROLE", ""),
		DependsOn:    getList("SERVICE_DEPENDS_ON", ""),
		Consumers:    getList("SERVICE_CONSUMERS", ""),
		Capabilities: getList("SERVICE_CAPABILITIES", ""),
	}

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("configuración inválida: %w", err)
	}
	return cfg, nil
}

func (c *Config) validate() error {
	var errs []error

	// Variables obligatorias según AGENTS.md sección 5
	if p, err := strconv.Atoi(c.Port); err != nil || p < 1 || p > 65535 {
		errs = append(errs, fmt.Errorf("API_PORT es obligatoria y debe ser un puerto válido, 8080 dentro del contenedor (valor: %q)", c.Port))
	}
	if !oneOf(c.APIEnv, "dev", "test", "prod") {
		errs = append(errs, fmt.Errorf("API_ENV es obligatoria y debe ser dev, test o prod (valor: %q)", c.APIEnv))
	}
	if !oneOf(getEnv("API_MOCKS", "false"), "true", "false") {
		errs = append(errs, errors.New("API_MOCKS debe ser true o false"))
	}
	if c.APIMocks && c.APIEnv != "dev" {
		errs = append(errs, errors.New("API_MOCKS solo puede activarse con API_ENV=dev"))
	}
	if strings.TrimSpace(c.DatabaseURL) == "" {
		errs = append(errs, errors.New("DATABASE_URL es obligatoria"))
	}
	if err := validarURLHTTP("AUTH_JWKS_URL", c.AuthJWKSURL); err != nil {
		errs = append(errs, err)
	}
	if err := validarURLHTTP("FRONTEND_URL", c.FrontendURL); err != nil {
		errs = append(errs, err)
	}
	if err := validarURLHTTP("IDENTIDAD_URL", c.IdentidadURL); err != nil {
		errs = append(errs, err)
	}
	if err := validarURLHTTP("DIGITALIZACION_URL", c.DigitalizacionURL); err != nil {
		errs = append(errs, err)
	}
	if c.TZ != "America/Santiago" {
		errs = append(errs, fmt.Errorf("TZ es obligatoria y debe ser America/Santiago (valor: %q)", c.TZ))
	}

	if !oneOf(c.LogLevel, "debug", "info", "warn", "error") {
		errs = append(errs, fmt.Errorf("LOG_LEVEL debe ser debug, info, warn o error (valor: %q)", c.LogLevel))
	}
	if len(c.AllowedOrigins) == 0 {
		errs = append(errs, errors.New("AllowedOrigins no puede quedar vacío (define FRONTEND_URL o CORS_ALLOWED_ORIGINS)"))
	}
	if (c.PostgresUser == "") != (c.PostgresPassword == "") {
		errs = append(errs, errors.New("POSTGRES_USER y POSTGRES_PASSWORD deben configurarse juntos"))
	}

	return errors.Join(errs...)
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if key != "" {
			if _, exists := os.LookupEnv(key); !exists {
				_ = os.Setenv(key, val)
			}
		}
	}
}

func getEnv(key, fallback string) string {
	if val, ok := os.LookupEnv(key); ok && strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val)
	}
	return fallback
}

func getList(key, fallback string) []string {
	val := getEnv(key, fallback)
	if val == "" {
		return nil
	}
	parts := strings.Split(val, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func oneOf(value string, options ...string) bool {
	for _, o := range options {
		if value == o {
			return true
		}
	}
	return false
}

func contains(list []string, item string) bool {
	for _, s := range list {
		if s == item {
			return true
		}
	}
	return false
}

func validarURLHTTP(nombre, valor string) error {
	limpio := strings.TrimSpace(valor)
	if limpio == "" {
		return fmt.Errorf("%s es obligatoria", nombre)
	}
	u, err := url.Parse(limpio)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s debe ser una URL http o https válida (valor: %q)", nombre, valor)
	}
	return nil
}
