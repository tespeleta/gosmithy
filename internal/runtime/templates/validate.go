// Package smithy contains the validation runtime used by generated gosmithy
// code. It depends only on the standard library.
package smithy

import (
	"fmt"
	"strings"
)

// Options controls how a validator reports failures.
type Options struct {
	// AbortEarly stops after the first failure.
	AbortEarly bool
	// Messages overrides the default message for an error code.
	// A {name} placeholder is replaced by the matching Params value.
	Messages map[string]string
}

// ValidationError describes one invalid value.
type ValidationError struct {
	// Path is the Smithy member path, for example "cityId" or "items[0].name".
	Path string
	// Code is a stable error code, for example "string.minLength".
	Code string
	// Params carries the values referenced by a message template.
	Params map[string]any
	// Message describes the failed constraint.
	Message string
	// wirePath is Path with @jsonName names; it is empty for manually built errors.
	wirePath string
}

// Error implements error.
func (e ValidationError) Error() string {
	if e.Path == "" {
		return e.Message
	}
	return e.Path + ": " + e.Message
}

// JSONPointer returns the error path as an RFC 6901 JSON Pointer.
// Wire names from @jsonName are used when they differ from member names.
// Map keys containing "/" or "~" are not escaped yet.
func (e ValidationError) JSONPointer() string {
	path := e.wirePath
	if path == "" {
		path = e.Path
	}
	return jsonPointer(path)
}

// jsonPointer converts the dot and bracket notation of Path to RFC 6901.
func jsonPointer(path string) string {
	if path == "" {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(path); {
		switch path[i] {
		case '.':
			i++
		case '[':
			end := strings.IndexByte(path[i:], ']')
			if end < 0 {
				b.WriteString("/")
				b.WriteString(path[i:])
				return b.String()
			}
			b.WriteString("/")
			b.WriteString(path[i+1 : i+end])
			i += end + 1
		default:
			end := strings.IndexAny(path[i:], ".[")
			if end < 0 {
				end = len(path) - i
			}
			b.WriteString("/")
			b.WriteString(path[i : i+end])
			i += end
		}
	}
	return b.String()
}

// ValidationErrors is a list of validation failures.
type ValidationErrors struct {
	// Errors holds the recorded failures.
	Errors []ValidationError
	opts   *Options
}

// NewValidationErrors returns an empty list that applies opts.
func NewValidationErrors(opts *Options) ValidationErrors {
	return ValidationErrors{opts: opts}
}

// Options returns the options applied to e.
func (e ValidationErrors) Options() *Options {
	return e.opts
}

// Add records a failure with a code and a default message.
// wirePath is the same path using @jsonName wire names for JSON pointers.
func (e *ValidationErrors) Add(path, wirePath, code, message string, params map[string]any) {
	if e.aborted() {
		return
	}
	e.Errors = append(e.Errors, ValidationError{
		Path:     path,
		Code:     code,
		Params:   params,
		Message:  e.render(code, message, params),
		wirePath: wirePath,
	})
}

// AddNested merges a nested validator result into e, prefixing each nested path
// with path. A non-validation error is recorded as a single message at path.
func (e *ValidationErrors) AddNested(path, wirePath string, err error) {
	if err == nil || e.aborted() {
		return
	}
	switch nested := err.(type) {
	case ValidationErrors:
		e.addNested(path, wirePath, nested.Errors)
	case *ValidationErrors:
		if nested != nil {
			e.addNested(path, wirePath, nested.Errors)
		}
	default:
		e.Add(path, wirePath, "", err.Error(), nil)
	}
}

func (e *ValidationErrors) addNested(prefix, wirePrefix string, nested []ValidationError) {
	for _, item := range nested {
		if e.aborted() {
			return
		}
		item.Path = joinPath(prefix, item.Path)
		item.wirePath = joinPath(wirePrefix, item.wirePath)
		e.Errors = append(e.Errors, item)
	}
}

func (e *ValidationErrors) aborted() bool {
	return e.opts != nil && e.opts.AbortEarly && len(e.Errors) > 0
}

func (e *ValidationErrors) render(code, fallback string, params map[string]any) string {
	if e.opts != nil {
		if template, ok := e.opts.Messages[code]; ok {
			return renderMessage(template, params)
		}
	}
	return fallback
}

func renderMessage(template string, params map[string]any) string {
	for name, value := range params {
		template = strings.ReplaceAll(template, "{"+name+"}", fmt.Sprint(value))
	}
	return template
}

func joinPath(prefix, child string) string {
	switch {
	case prefix == "":
		return child
	case child == "":
		return prefix
	case strings.HasPrefix(child, "["):
		return prefix + child
	default:
		return prefix + "." + child
	}
}

// Err returns e as an error, or nil when e is empty.
func (e ValidationErrors) Err() error {
	if len(e.Errors) == 0 {
		return nil
	}
	return e
}

// Error implements error.
func (e ValidationErrors) Error() string {
	switch len(e.Errors) {
	case 0:
		return "validation failed"
	case 1:
		return "validation failed: " + e.Errors[0].Error()
	default:
		return fmt.Sprintf("validation failed with %d errors: %s", len(e.Errors), e.Errors[0].Error())
	}
}
