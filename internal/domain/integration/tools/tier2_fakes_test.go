package tools

import (
	"context"
	"sync"
)

type runnerCall struct {
	Scope   Scope
	Request RunnerRequest
}

type ticketCall struct {
	Scope    Scope
	TicketID string
}

type fakeRunner struct {
	mu          sync.Mutex
	calls       []runnerCall
	resumeCalls []ticketCall
	cancelCalls []ticketCall
	runFn       func(context.Context, Scope, RunnerRequest) (RunnerResult, error)
	resumeFn    func(context.Context, Scope, string) (RunnerResult, error)
	cancelFn    func(context.Context, Scope, string) (RunnerResult, error)
}

func (f *fakeRunner) Run(
	ctx context.Context,
	scope Scope,
	request RunnerRequest,
) (RunnerResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, runnerCall{Scope: scope, Request: request})
	runFn := f.runFn
	f.mu.Unlock()
	if runFn != nil {
		return runFn(ctx, scope, request)
	}
	return RunnerResult{Status: RunStatusCompleted, Content: "runner ok"}, nil
}

func (f *fakeRunner) Resume(
	ctx context.Context,
	scope Scope,
	ticketID string,
) (RunnerResult, error) {
	f.mu.Lock()
	f.resumeCalls = append(f.resumeCalls, ticketCall{Scope: scope, TicketID: ticketID})
	resumeFn := f.resumeFn
	f.mu.Unlock()
	if resumeFn != nil {
		return resumeFn(ctx, scope, ticketID)
	}
	return RunnerResult{Status: RunStatusCompleted, Content: "resumed"}, nil
}

func (f *fakeRunner) Cancel(
	ctx context.Context,
	scope Scope,
	ticketID string,
) (RunnerResult, error) {
	f.mu.Lock()
	f.cancelCalls = append(f.cancelCalls, ticketCall{Scope: scope, TicketID: ticketID})
	cancelFn := f.cancelFn
	f.mu.Unlock()
	if cancelFn != nil {
		return cancelFn(ctx, scope, ticketID)
	}
	return RunnerResult{Status: RunStatusCanceled, Content: "canceled"}, nil
}

func (f *fakeRunner) lastCall(t interface {
	Fatalf(string, ...any)
}) runnerCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		t.Fatalf("fakeRunner has no calls")
	}
	return f.calls[len(f.calls)-1]
}

func (f *fakeRunner) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type relayCall struct {
	Scope   Scope
	Request DeviceRelayRequest
}

type fakeRelay struct {
	mu          sync.Mutex
	calls       []relayCall
	resumeCalls []ticketCall
	cancelCalls []ticketCall
	callFn      func(context.Context, Scope, DeviceRelayRequest) (RunnerResult, error)
	resumeFn    func(context.Context, Scope, string) (RunnerResult, error)
	cancelFn    func(context.Context, Scope, string) (RunnerResult, error)
}

func (f *fakeRelay) Call(
	ctx context.Context,
	scope Scope,
	request DeviceRelayRequest,
) (RunnerResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, relayCall{Scope: scope, Request: request})
	callFn := f.callFn
	f.mu.Unlock()
	if callFn != nil {
		return callFn(ctx, scope, request)
	}
	return RunnerResult{Status: RunStatusCompleted, Content: "relay ok"}, nil
}

func (f *fakeRelay) Resume(
	ctx context.Context,
	scope Scope,
	ticketID string,
) (RunnerResult, error) {
	f.mu.Lock()
	f.resumeCalls = append(f.resumeCalls, ticketCall{Scope: scope, TicketID: ticketID})
	resumeFn := f.resumeFn
	f.mu.Unlock()
	if resumeFn != nil {
		return resumeFn(ctx, scope, ticketID)
	}
	return RunnerResult{Status: RunStatusCompleted, Content: "relay resumed"}, nil
}

func (f *fakeRelay) Cancel(
	ctx context.Context,
	scope Scope,
	ticketID string,
) (RunnerResult, error) {
	f.mu.Lock()
	f.cancelCalls = append(f.cancelCalls, ticketCall{Scope: scope, TicketID: ticketID})
	cancelFn := f.cancelFn
	f.mu.Unlock()
	if cancelFn != nil {
		return cancelFn(ctx, scope, ticketID)
	}
	return RunnerResult{Status: RunStatusCanceled, Content: "relay canceled"}, nil
}

func (f *fakeRelay) lastCall(t interface {
	Fatalf(string, ...any)
}) relayCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		t.Fatalf("fakeRelay has no calls")
	}
	return f.calls[len(f.calls)-1]
}

func (f *fakeRelay) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type fakeHTTPPort struct {
	mu       sync.Mutex
	requests []HTTPRequest
	scopes   []Scope
	doFn     func(context.Context, Scope, HTTPRequest) (HTTPResponse, error)
}

func (f *fakeHTTPPort) Do(
	ctx context.Context,
	scope Scope,
	request HTTPRequest,
) (HTTPResponse, error) {
	f.mu.Lock()
	f.requests = append(f.requests, request)
	f.scopes = append(f.scopes, scope)
	doFn := f.doFn
	f.mu.Unlock()
	if doFn != nil {
		return doFn(ctx, scope, request)
	}
	return HTTPResponse{StatusCode: 200, Body: []byte("fake page"), FinalURL: request.URL}, nil
}

func (f *fakeHTTPPort) requestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

type ssrfCall struct {
	Scope Scope
	URL   string
}

type fakeSSRFGuard struct {
	mu    sync.Mutex
	calls []ssrfCall
	check func(context.Context, Scope, string) error
}

func (f *fakeSSRFGuard) ValidateURL(ctx context.Context, scope Scope, rawURL string) error {
	f.mu.Lock()
	f.calls = append(f.calls, ssrfCall{Scope: scope, URL: rawURL})
	check := f.check
	f.mu.Unlock()
	if check != nil {
		return check(ctx, scope, rawURL)
	}
	return nil
}

func (f *fakeSSRFGuard) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}
