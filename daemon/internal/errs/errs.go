// Package errs holds the error kinds the API maps to HTTP statuses.
// Wrap them with fmt.Errorf("%w: ...", errs.X) to add detail.
package errs

import "errors"

var (
	NotFound   = errors.New("not found")   // 404
	BadRequest = errors.New("bad request") // 400
	Conflict   = errors.New("conflict")    // 409
	Forbidden  = errors.New("forbidden")   // 403
)
