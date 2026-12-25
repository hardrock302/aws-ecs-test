package main

import (
	"context"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func TestHandlerReturnsHelloResponse(t *testing.T) {
	response, err := handler(context.Background(), events.APIGatewayProxyRequest{
		HTTPMethod: "GET",
		Path:       "/",
	})
	if err != nil {
		t.Fatalf("handler() error = %v, want nil", err)
	}
	if response.StatusCode != 200 {
		t.Errorf("handler() status code = %d, want 200", response.StatusCode)
	}
	if response.Body != "Hello from Lambda!" {
		t.Errorf("handler() body = %q, want %q", response.Body, "Hello from Lambda!")
	}
}