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
		return nil, errors.New("empty request")
	}
	go func() {
		_ = ctx.Err()
	}()
	return &connect.Response[GreetResponse]{}, nil
}

func main() {
	mux := http.NewServeMux()
	mux.Handle(NewGreetServiceHandler(server{}))
	_ = http.ListenAndServe(":8080", mux)
}
