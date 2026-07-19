package lifecycle

import "errors"

// ErrInvalidTransition is returned when a state machine refuses a move.
// HTTP layers translate this to a 409 conflict.
var ErrInvalidTransition = errors.New("invalid transition")
