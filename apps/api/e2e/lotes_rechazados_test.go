package e2e

import (
	"fmt"
	"sync"
	"testing"
)

func TestE2ELotesTotalmenteRechazados(t *testing.T) {
	dbURL := baseDeDatosE2E(t)
	db := migrarBase(t, dbURL)
	jwksURL, firmar := servidorJWKS(t)
	c := &clienteE2E{t: t, base: levantarBinario(t, dbURL, jwksURL)}
	token := firmar("operador", []string{"lotes:operar", "lotes:leer"})
	var reporte reporteE2E
	contar := func(tabla string) int {
		t.Helper()
		var n int
		if err := db.QueryRow("SELECT count(*) FROM " + tabla).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	reporte.titulo("Rechazos completos sin persistencia")
	for _, caso := range []struct{ nombre, tipo, cuerpo string }{
		{"Folio vacío", "application/json", `{"origen":"OCR","referencia_externa":"r","registros":[{"folio":"","nombre":"Ana","correo":"ana@example.com"}]}`},
		{"Nombre vacío", "application/json", `{"origen":"OCR","referencia_externa":"r","registros":[{"folio":"A","nombre":" ","correo":"ana@example.com"}]}`},
		{"Correo inválido", "application/json", `{"origen":"OCR","referencia_externa":"r","registros":[{"folio":"A","nombre":"Ana","correo":"incorrecto"}]}`},
		{"CSV sin folio", "text/csv", "folio,nombre,correo\n,Ana,ana@example.com\n"},
	} {
		res := c.pedirTipo("POST", "/api/v1/lotes", token, caso.cuerpo, caso.tipo, map[string]string{"Idempotency-Key": "corregible"})
		if res.estado != 422 || res.json["status"] != float64(422) || res.json["code"] != "no_valid_records" || res.tipo != "application/problem+json" {
			t.Fatalf("%s devolvió %d %v", caso.nombre, res.estado, res.json)
		}
		reporte.linea("%s → %d (%s)", caso.nombre, res.estado, res.json["code"])
	}
	reporte.linea("Lotes: %d, registros: %d, rechazos persistidos: %d, auditoría: %d", contar("lotes"), contar("registros"), contar("rechazos"), contar("auditoria"))

	reporte.titulo("Corrección y reintentos")
	valido := `{"origen":"OCR","referencia_externa":"r","registros":[{"folio":"CORREGIDO","nombre":"Ana","correo":"ana@example.com"}]}`
	clave := map[string]string{"Idempotency-Key": "corregible"}
	creado := c.pedir("POST", "/api/v1/lotes", token, valido, clave)
	reporte.linea("Misma clave con datos corregidos → %d", creado.estado)
	repetido := c.pedir("POST", "/api/v1/lotes", token, valido, clave)
	reporte.linea("Reintento del lote aceptado → %d, mismo lote: %v", repetido.estado, repetido.json["id"] == creado.json["id"])
	for range 2 {
		duplicado := c.pedir("POST", "/api/v1/lotes", token, valido, map[string]string{"Idempotency-Key": "todos-duplicados"})
		reporte.linea("Todos los folios ya registrados → %d (%s)", duplicado.estado, duplicado.json["code"])
	}

	reporte.titulo("Cinco lotes que disputan su único folio")
	var grupo sync.WaitGroup
	estados := make([]int, 5)
	for i := range estados {
		grupo.Add(1)
		go func() {
			defer grupo.Done()
			cuerpo := fmt.Sprintf(`{"origen":"OCR","referencia_externa":"concurrente-%d","registros":[{"folio":"COMPARTIDO","nombre":"Ana","correo":"ana@example.com"}]}`, i)
			estados[i] = c.pedir("POST", "/api/v1/lotes", token, cuerpo, nil).estado
		}()
	}
	grupo.Wait()
	creados, rechazados := 0, 0
	for _, estado := range estados {
		switch estado {
		case 201:
			creados++
		case 422:
			rechazados++
		default:
			t.Errorf("estado concurrente inesperado: %d", estado)
		}
	}
	reporte.linea("201: %d, 422: %d", creados, rechazados)
	reporte.linea("Lotes: %d, registros: %d, auditoría: %d", contar("lotes"), contar("registros"), contar("auditoria"))
	var vacios int
	if err := db.QueryRow("SELECT count(*) FROM lotes WHERE aceptados = 0").Scan(&vacios); err != nil {
		t.Fatal(err)
	}
	reporte.linea("Lotes guardados sin aceptados: %d", vacios)
	reporte.compararArchivo(t, "testdata/lotes_rechazados.golden.md")
}
