// Package utils are utility functions used throughout the project
package utils

import "fmt"

// ErrorFormatter formats errors with custom prefix
//
// Useful when there are a lot of errors to format or wrap in a function.
type ErrorFormatter string

// Errorf creates an error with prefix.
func (ef ErrorFormatter) Errorf(format string, a ...any) error {
	return fmt.Errorf(string(ef)+": "+format, a...)
}

// WrapErr wraps an error with prefixes the error.
func (ef ErrorFormatter) WrapErr(err error) error {
	return fmt.Errorf(string(ef)+": %w", err)
}

// WrapIfErr wraps an error only if it is not nil and prefixes the error.
func (ef ErrorFormatter) WrapIfErr(err error) error {
	if err == nil {
		return nil
	}

	return ef.WrapErr(err)
}

// PassErr is basically a no-op
//
// Used only in nested functions whose errors need not be wrapped because it
// will be wrapped outside the nested function.
func PassErr(err error) error {
	return err
}

// WrapIfErr is a generic ErrorFormatter.WrapErr().
func WrapIfErr(prefix string, err error, a ...any) error {
	if err == nil {
		return nil
	}

	return WrapErr(prefix, err, a...)
}

// WrapErr is a generic ErrorFormatter.Wrapper().
//
// For one-offs.
func WrapErr(prefix string, err error, a ...any) error {
	return fmt.Errorf(prefix+": %w", append([]any{err}, a...)...)
}
