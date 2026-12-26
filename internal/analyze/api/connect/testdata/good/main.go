package main

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
)

type server struct{}

func (server) Greet(ctx context.Context, req *connect.Request[GreetRequest]) (*connect.Response[GreetResponse], error) {
	if req.Msg == nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("empty request"))
	}
	go func(ctx context.Context) {
		_ = ctx.Err()
	}(context.WithoutCancel(ctx))
	return &connect.Response[GreetResponse]{}, nil
}

func main() {
	mux := http.NewServeMux()
	mux.Handle(NewGreetServiceHandler(server{}, connect.WithInterceptors()))
	_ = http.ListenAndServe(":8080", mux)
}
