package api

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"
)

var esquemasEntrada = huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
var esquemaSolicitudLote = esquemasEntrada.Schema(reflect.TypeFor[SolicitudLote](), true, "SolicitudLote")

// Valida con los mismos structs y tags que generan el contrato publicado.
func leerSolicitudJSON(r *http.Request) (SolicitudLote, error) {
	var solicitud SolicitudLote
	cuerpo, err := io.ReadAll(r.Body)
	if err != nil {
		return solicitud, bodyError(err, "no se pudo leer el cuerpo de la solicitud")
	}
	var datos any
	if err := json.Unmarshal(cuerpo, &datos); err != nil {
		return solicitud, bodyError(err, "el cuerpo no es un JSON válido para crear un lote")
	}
	resultado := &huma.ValidateResult{}
	huma.Validate(esquemasEntrada, esquemaSolicitudLote, huma.NewPathBuffer(nil, 0), huma.ModeWriteToServer, datos, resultado)
	if len(resultado.Errors) > 0 {
		return solicitud, ErrInvalidData.WithDetails(resultado.Errors)
	}
	if err := json.Unmarshal(cuerpo, &solicitud); err != nil {
		return solicitud, bodyError(err, "el cuerpo no es un JSON válido para crear un lote")
	}
	return solicitud, nil
}
