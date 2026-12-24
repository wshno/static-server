package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

// tooLong fails a test that hangs. No passing run waits for it.
const tooLong = 30 * time.Second

type response struct {
	body string
	err  error
}

// serveSlowRequest runs serve with one request in flight and returns once the shutdown has started. The
// request finishes when release is called.
func serveSlowRequest(t *testing.T, drain time.Duration) (served <-chan error, responses <-chan response, release func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	inFlight, released, shuttingDown := make(chan struct{}), make(chan struct{}), make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(inFlight)
		<-released
		_, _ = io.WriteString(w, "complete")
	})}
	srv.RegisterOnShutdown(func() { close(shuttingDown) })
	t.Cleanup(func() { _ = srv.Close() })

	done := make(chan error, 1)
	go func() { done <- serve(ctx, srv, func() error { return srv.Serve(ln) }, drain) }()

	got := make(chan response, 1)
	go func() {
		client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
		resp, err := client.Get("http://" + ln.Addr().String())
		if err != nil {
			got <- response{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		got <- response{string(body), err}
	}()

	wait(t, inFlight, "the request to reach the handler")
	cancel() // what SIGTERM does to the context in main
	wait(t, shuttingDown, "the shutdown to start")
	return done, got, func() { close(released) }
}

func wait[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(tooLong):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

func TestServeDrainsOpenRequests(t *testing.T) {
	served, responses, release := serveSlowRequest(t, tooLong)

	select {
	case err := <-served:
		t.Fatalf("serve returned (%v) with a request still in flight", err)
	case <-time.After(100 * time.Millisecond):
	}

	release()
	if r := wait(t, responses, "the response"); r.err != nil || r.body != "complete" {
		t.Errorf("in-flight request: body %q, error %v", r.body, r.err)
	}
	if err := wait(t, served, "serve to return"); err != nil {
		t.Errorf("serve: %v", err)
	}
}

func TestServeStopsDrainingAfterTheTimeout(t *testing.T) {
	const drain = 100 * time.Millisecond
	start := time.Now()
	served, _, release := serveSlowRequest(t, drain)
	defer release()

	if err := wait(t, served, "serve to give up on the request"); err != nil {
		t.Errorf("serve: %v", err)
	}
	if d := time.Since(start); d < drain {
		t.Errorf("serve returned after %v, before the drain timeout of %v", d, drain)
	}
}

func TestServeReturnsListenError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	want := errors.New("address already in use")
	if err := serve(ctx, &http.Server{}, func() error { return want }, tooLong); !errors.Is(err, want) {
		t.Errorf("serve = %v, want %v", err, want)
	}
}
