package eventbus

import (
	"fmt"
	"runtime/debug"
)

// InvariantError reports a violated internal invariant. It means the library
// has a bug, not that the caller passed bad input. Assertions are always on:
// the cost of checking an invariant is negligible compared to silently corrupting
// state.
type InvariantError struct {
	Message string
	Stack   []byte
}

func (e *InvariantError) Error() string {
	return "eventbus invariant violated: " + e.Message
}

// assert panics when condition is false. Use it only for paths that cannot fail
// by design; user input and I/O errors still return errors.
func assert(condition bool, format string, args ...any) {
	if condition {
		return
	}
	panic(&InvariantError{
		Message: fmt.Sprintf(format, args...),
		Stack:   debug.Stack(),
	})
}
