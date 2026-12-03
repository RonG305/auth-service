package errs

import "errors"

var (
	NotFound  = errors.New("not found")
	Conflict  = errors.New("already exists")
	Invalid   = errors.New("invalid value")
	Reference = errors.New("referenced record does not exist")
)