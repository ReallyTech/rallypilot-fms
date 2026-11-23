// Package messages turns operator-facing text into English from one catalog that
// the console shares. Each message has a stable code; the console shows its own
// translation for the code, or for the English sentence when only that arrives.
package messages

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/penguin04172/rallypilot-fms/web"
)

// entry is one catalog message. The back end only reads the English; the console
// reads the translations.
type entry struct {
	English string `json:"en"`
}

var catalog = loadCatalog()

func loadCatalog() map[string]entry {
	entries := map[string]entry{}
	if err := json.Unmarshal(web.Messages, &entries); err != nil {
		panic(fmt.Sprintf("messages catalog: %v", err)) // The catalog is compiled in.
	}
	return entries
}

// Text is one message: its code and the values its placeholders take.
type Text struct {
	Code   string         `json:"code"`
	Params map[string]any `json:"params,omitempty"`
}

// New makes a message from its code and name/value pairs for its placeholders,
// as in New("team.not_in_event", "team", 254).
func New(code string, pairs ...any) Text {
	text := Text{Code: code}
	for index := 0; index+1 < len(pairs); index += 2 {
		name, ok := pairs[index].(string)
		if !ok {
			continue
		}
		if text.Params == nil {
			text.Params = map[string]any{}
		}
		text.Params[name] = pairs[index+1]
	}
	return text
}

// String renders the English sentence. An unknown code renders as itself, which a
// test keeps from happening.
func (t Text) String() string {
	found, ok := catalog[t.Code]
	if !ok {
		return t.Code
	}
	rendered := found.English
	for name, value := range t.Params {
		rendered = strings.ReplaceAll(rendered, "{"+name+"}", fmt.Sprint(value))
	}
	return rendered
}

// Error is an operator-facing failure of a given kind, such as event.ErrConflict,
// so callers can still test the kind with errors.Is. Cause is the failure it
// reports, when there is one, and stays reachable through errors.Is and errors.As.
type Error struct {
	Kind  error
	Text  Text
	Cause error
}

func (e *Error) Error() string {
	if e.Kind == nil {
		return e.Text.String()
	}
	return e.Kind.Error() + ": " + e.Text.String()
}

func (e *Error) Unwrap() []error {
	var wrapped []error
	for _, err := range []error{e.Kind, e.Cause} {
		if err != nil {
			wrapped = append(wrapped, err)
		}
	}
	return wrapped
}

// Wrap makes an error of the given kind carrying a message. A nil kind is allowed
// for failures that need no kind.
func Wrap(kind error, code string, pairs ...any) error {
	return &Error{Kind: kind, Text: New(code, pairs...)}
}

// WrapCause is Wrap for a message about another failure: the message's {error}
// placeholder takes that failure's own message, and the cause stays in the chain.
func WrapCause(kind, cause error, code string, pairs ...any) error {
	text := New(code, append(pairs, "error", Describe(cause))...)
	return &Error{Kind: kind, Text: text, Cause: cause}
}

// Describe is an error's message for a person: a message's own sentence without
// its kind, or the error text when it carries no message.
func Describe(err error) string {
	var message *Error
	if errors.As(err, &message) {
		return message.Text.String()
	}
	return err.Error()
}

// Known reports whether the catalog has a code, for tests.
func Known(code string) bool {
	_, ok := catalog[code]
	return ok
}
