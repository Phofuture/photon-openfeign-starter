package restTemplate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const testTraceID = "4bf92f3577b34da6a3ce929d0e0e4736"

func setupPropagator(t *testing.T) {
	t.Helper()
	prev := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(prev) })
}

func spanCtx(t *testing.T) context.Context {
	t.Helper()
	tid, _ := trace.TraceIDFromHex(testTraceID)
	sid, _ := trace.SpanIDFromHex("00f067aa0ba902b7")
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: tid, SpanID: sid, TraceFlags: trace.FlagsSampled, Remote: true,
	})
	return trace.ContextWithSpanContext(context.Background(), sc)
}

func capture(t *testing.T) (*httptest.Server, *http.Header) {
	t.Helper()
	got := &http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = r.Header.Clone()
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func TestExecute_NilHeaders_NoPanic(t *testing.T) {
	setupPropagator(t)
	srv, _ := capture(t)

	_, err := NewExecutor().SetContext(spanCtx(t)).SetMethod("GET").SetUrl(srv.URL).Execute()
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
}

func TestExecute_InjectsTraceparent(t *testing.T) {
	setupPropagator(t)
	srv, got := capture(t)

	_, err := NewExecutor().SetContext(spanCtx(t)).SetMethod("GET").SetUrl(srv.URL).Execute()
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	tp := got.Get("traceparent")
	if tp == "" {
		t.Fatal("traceparent header missing")
	}
	if want := "00-" + testTraceID + "-00f067aa0ba902b7-01"; tp != want {
		t.Fatalf("traceparent = %q, want %q", tp, want)
	}
}

func TestExecute_NoSpan_NoTraceparent(t *testing.T) {
	setupPropagator(t)
	srv, got := capture(t)

	if _, err := NewExecutor().SetMethod("GET").SetUrl(srv.URL).Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if v := got.Get("traceparent"); v != "" {
		t.Fatalf("unexpected traceparent %q", v)
	}
}

func TestExecute_DoesNotMutateCallerHeaders(t *testing.T) {
	setupPropagator(t)
	srv, got := capture(t)

	headers := map[string][]string{"X-Custom": {"a"}}
	_, err := NewExecutor().SetContext(spanCtx(t)).SetMethod("POST").SetUrl(srv.URL).SetHeaders(headers).Execute()
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(headers) != 1 || len(headers["X-Custom"]) != 1 || headers["X-Custom"][0] != "a" {
		t.Fatalf("caller headers mutated: %v", headers)
	}
	if _, ok := headers["Traceparent"]; ok {
		t.Fatal("traceparent leaked into caller map")
	}
	if got.Get("X-Custom") != "a" || got.Get("traceparent") == "" {
		t.Fatalf("request headers wrong: %v", *got)
	}
}
