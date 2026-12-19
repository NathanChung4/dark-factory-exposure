package api

import "net/http"

// apiError is a refusal, sent in the error envelope.
type apiError struct {
	status  int
	code    string
	message string
}

func refuse(status int, code, message string) *apiError {
	return &apiError{status, code, message}
}

func invalid(message string) *apiError {
	return refuse(http.StatusUnprocessableEntity, "validation_failed", message)
}

func conflict(code, message string) *apiError {
	return refuse(http.StatusConflict, code, message)
}

var (
	errUnauthenticated = refuse(http.StatusUnauthorized, "unauthenticated", "missing or unknown token")
	errForbidden       = refuse(http.StatusForbidden, "forbidden", "this token may not make this call")
	errNotFound        = refuse(http.StatusNotFound, "not_found", "no such resource")
	errMethod          = refuse(http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed on this path")
	errKey             = invalid("Idempotency-Key header of 1 to 200 characters is required")
	errKeyReuse        = conflict("idempotency_key_reuse", "the key was used for a different request")
	errStale           = conflict("stale_time", "day is too far before the highest accepted day")
)

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (e *apiError) body() errorBody {
	var body errorBody
	body.Error.Code, body.Error.Message = e.code, e.message
	return body
}
