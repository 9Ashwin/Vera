package apperror

import (
	"encoding/json"
	"errors"
	"net/http"
)

// Error is a typed domain error carrying a machine-readable code and HTTP status.
type Error struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	HTTPStatus int    `json:"-"`
	Err        error  `json:"-"`
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Message + ": " + e.Err.Error()
	}
	return e.Code + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.Err }

func BadRequest(code, msg string) *Error {
	return &Error{Code: code, Message: msg, HTTPStatus: http.StatusBadRequest}
}

func Unauthorized(code, msg string) *Error {
	return &Error{Code: code, Message: msg, HTTPStatus: http.StatusUnauthorized}
}

func Forbidden(code, msg string) *Error {
	return &Error{Code: code, Message: msg, HTTPStatus: http.StatusForbidden}
}

func NotFound(code, msg string) *Error {
	return &Error{Code: code, Message: msg, HTTPStatus: http.StatusNotFound}
}

func Conflict(code, msg string) *Error {
	return &Error{Code: code, Message: msg, HTTPStatus: http.StatusConflict}
}

func TooManyRequests(code, msg string) *Error {
	return &Error{Code: code, Message: msg, HTTPStatus: http.StatusTooManyRequests}
}

func Internal(msg string, err error) *Error {
	return &Error{Code: "internal_error", Message: msg, HTTPStatus: http.StatusInternalServerError, Err: err}
}

type errorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// WriteHTTP writes a consistent JSON error response for err.
func WriteHTTP(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "internal_error"
	msg := "internal server error"

	if appErr, ok := errors.AsType[*Error](err); ok {
		status = appErr.HTTPStatus
		code = appErr.Code
		msg = appErr.Message
	}

	var env errorEnvelope
	env.Error.Code = code
	env.Error.Message = msg

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(env)
}
