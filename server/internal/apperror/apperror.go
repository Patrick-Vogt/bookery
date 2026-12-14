// Package apperror describes failures that the person using Bookery should read.
// It knows nothing about HTTP; the API layer decides how to answer each kind.
package apperror

// Kind says what sort of failure happened.
type Kind int

// The kinds of failure. KindUnknown is the zero value and is treated as a bug.
const (
	KindUnknown         Kind = iota
	KindInvalid              // the input is wrong
	KindUnauthorized         // not signed in
	KindForbidden            // signed in, but not allowed
	KindNotFound             // no such thing
	KindConflict             // the current state doesn't allow it
	KindTooLarge             // over a size limit
	KindUnprocessable        // understood, but impossible to do
	KindTooManyRequests      // slow down
	KindUpstream             // a mail server or AI provider failed
)

// Error carries a message written for the person using the app.
type Error struct {
	Kind    Kind
	Message string
}

func (e *Error) Error() string { return e.Message }

// New returns an Error of the given kind.
func New(kind Kind, message string) *Error {
	return &Error{Kind: kind, Message: message}
}

// Invalid reports wrong input.
func Invalid(message string) *Error { return New(KindInvalid, message) }

// NotFound reports something that doesn't exist.
func NotFound() *Error { return New(KindNotFound, "Not found.") }
