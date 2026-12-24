// Package connect is a minimal stand-in for connectrpc.com/connect, so the fixtures build offline.
package connect

import "net/http"

type Code uint32

const CodeInternal Code = 13

type Error struct {
	code Code
	err  error
}

func NewError(code Code, err error) *Error { return &Error{code: code, err: err} }

func (e *Error) Error() string { return e.err.Error() }

type Request[T any] struct{ Msg *T }

type Response[T any] struct{ Msg *T }

type Interceptor interface{ isInterceptor() }

type HandlerOption interface{ isHandlerOption() }

type option struct{}

func (option) isHandlerOption() {}

func WithInterceptors(...Interceptor) HandlerOption { return option{} }

func WithReadMaxBytes(int) HandlerOption { return option{} }

var _ = http.StatusOK
