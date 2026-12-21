package service

import "errors"

type IGErrorKind string

const (
	IGBadRequest IGErrorKind = "bad_request"
	IGNotFound   IGErrorKind = "not_found"
	IGConflict   IGErrorKind = "conflict"
	IGTooMany    IGErrorKind = "too_many"
	IGInternal   IGErrorKind = "internal"
)

type IGError struct {
	Kind    IGErrorKind
	Message string
	cause   error
}

func (e *IGError) Error() string { return e.Message }

func (e *IGError) Unwrap() error { return e.cause }

func newIGError(kind IGErrorKind, message string, cause error) *IGError {
	return &IGError{Kind: kind, Message: message, cause: cause}
}

func igInternal(message string, cause error) *IGError {
	return newIGError(IGInternal, message, cause)
}

func IGErrorKindOf(err error) IGErrorKind {
	var e *IGError
	if errors.As(err, &e) {
		return e.Kind
	}
	return IGInternal
}
