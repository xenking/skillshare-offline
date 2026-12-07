// Package redact removes secrets from text before it is printed.
package redact

import "regexp"

// Query strings and fragments of URLs often carry signed tokens or session
// IDs (e.g. ...?token=abc). Keep the scheme, host and path, which are what
// you need to tell which request failed.
var urlQuery = regexp.MustCompile(`(https?://[^\s"'<>?#]+)[?#][^\s"'<>]*`)

// String returns s with the query string and fragment of every URL replaced
// by "?REDACTED".
func String(s string) string {
	return urlQuery.ReplaceAllString(s, "${1}?REDACTED")
}

// Error wraps err so its message is redacted with String. errors.Is and
// errors.As still see the original error.
func Error(err error) error {
	if err == nil {
		return nil
	}
	msg := String(err.Error())
	if msg == err.Error() {
		return err
	}
	return &redacted{msg: msg, err: err}
}

type redacted struct {
	msg string
	err error
}

func (r *redacted) Error() string { return r.msg }
func (r *redacted) Unwrap() error { return r.err }
