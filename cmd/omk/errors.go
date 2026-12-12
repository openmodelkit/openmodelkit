package main

import (
	"errors"
	"fmt"
)

// codedError carries a stable code for apps reading --json (docs/cli-json.md). The message is for
// people and may change; the code does not.
type codedError struct {
	code string
	err  error
}

func (e codedError) Error() string { return e.err.Error() }
func (e codedError) Unwrap() error { return e.err }

// failf returns an error with a code.
func failf(code, format string, args ...any) error {
	return codedError{code: code, err: fmt.Errorf(format, args...)}
}

// errorCode returns the code of an error, or "error" when it has none.
func errorCode(err error) string {
	var c codedError
	if errors.As(err, &c) {
		return c.code
	}
	return "error"
}
