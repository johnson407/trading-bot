package execution

import "errors"

// ErrInvalidSide is returned when a fill carries an unrecognized side.
var ErrInvalidSide = errors.New("execution: invalid side")
