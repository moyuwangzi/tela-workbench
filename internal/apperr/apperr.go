// Package apperr carries the errors whose message is meant for the person using the workbench.
//
// The web layer turns them into {"detail": message} with the error's HTTP status; jobs show the message
// as their failure reason. Any other error is a bug or an environment problem and is logged in full.
// Messages are written in Chinese: the browser translates them with the same dictionary as the page.
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

// Error is a failure the user can act on.
type Error struct {
	Status int
	Msg    string
	Err    error // optional cause, for logs
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Err }

// User is a mistake in the request or the material (400).
func User(format string, a ...any) error {
	return &Error{Status: http.StatusBadRequest, Msg: fmt.Sprintf(format, a...)}
}

// NotFound is a missing job, project or task (404).
func NotFound(format string, a ...any) error {
	return &Error{Status: http.StatusNotFound, Msg: fmt.Sprintf(format, a...)}
}

// Conflict is a request out of order, such as an upload piece sent too early (409).
func Conflict(format string, a ...any) error {
	return &Error{Status: http.StatusConflict, Msg: fmt.Sprintf(format, a...)}
}

// Upstream is a failure of a service the workbench talks to: tela, the prompt AI (502).
func Upstream(format string, a ...any) error {
	return &Error{Status: http.StatusBadGateway, Msg: fmt.Sprintf(format, a...)}
}

// Wrap keeps a cause behind a user-facing message.
func Wrap(err error, status int, format string, a ...any) error {
	return &Error{Status: status, Msg: fmt.Sprintf(format, a...), Err: err}
}

// As returns the user-facing error inside err, if any.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// Message is the text to show for err: the user-facing message, or the raw error.
func Message(err error) string {
	if e, ok := As(err); ok {
		return e.Msg
	}
	return err.Error()
}

// Cancelled is returned when a job is cancelled while it runs.
var Cancelled = errors.New("cancelled")
