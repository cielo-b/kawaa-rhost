//go:build !unix

package server

import "errors"

// diskSpace is not read on this system; the health page says it is unknown.
func diskSpace(string) (total, free int64, err error) { return 0, 0, errors.ErrUnsupported }
