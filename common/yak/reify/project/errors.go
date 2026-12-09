package project

import (
	"errors"
	"fmt"
)

var (
	// ErrProjectNotFound reports an unknown project id in the store directory.
	ErrProjectNotFound = errors.New("reify project: project not found")
	// ErrSourceUnavailable reports that the binary file is needed for lazy
	// analysis but the stored source path no longer holds that file.
	ErrSourceUnavailable = errors.New("reify project: binary source unavailable")
	// ErrInputChanged reports a source binary that no longer matches the
	// imported identity. Callers should Reimport instead of decoding new bytes
	// against old symbol offsets.
	ErrInputChanged = errors.New("reify project: input changed")
	// ErrNoFunction reports an unknown function reference.
	ErrNoFunction = errors.New("reify project: function not found")
	// ErrUnsupportedSchema reports a database written by a newer schema.
	ErrUnsupportedSchema = errors.New("reify project: unsupported schema version")
	// ErrInvalidProjectID reports an id that is not a sha256 hex digest.
	ErrInvalidProjectID = errors.New("reify project: invalid project id")
	// ErrReadOnly reports a write request on a read-only project handle.
	ErrReadOnly = errors.New("reify project: project is read-only")
	// ErrJobNotFound reports an unknown background parse handle.
	ErrJobNotFound = errors.New("reify project: parse job not found")
	// ErrJobConflict reports an active parse claim for the same function.
	ErrJobConflict = errors.New("reify project: parse job already active")
)

// QueryError reports a rejected query argument. It is separate from a missing
// row so an API caller can tell a bad request from a cache miss.
type QueryError struct {
	Field  string
	Reason string
}

func (e *QueryError) Error() string {
	return fmt.Sprintf("reify project: invalid %s: %s", e.Field, e.Reason)
}

func queryError(field, format string, args ...any) error {
	return &QueryError{Field: field, Reason: fmt.Sprintf(format, args...)}
}
