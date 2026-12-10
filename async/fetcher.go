package async

import (
	"context"
	"fmt"
	"time"
)

// Package async provides utilities for running asynchronous computations

type Result[T any] struct {
	Value T
	Err   error
}

// Fetcher represents a one-time asynchronous computation whose result
// can be safely fetched concurrently after starting with Run.
//
// Example function signature:
//
//	func fetchUser(ctx context.Context, id int) (string, error) {
//		return fmt.Sprintf("user-%d", id), nil
//	}
//
// Example usage:
//
//	f := Async(fetchUser, 42).Run(ctx)
//	val, err := f.Await()
type Fetcher[T any, A any] struct {
	Fn             func(context.Context, A) (T, error)
	Arg            A
	result         Result[T]
	ch             *chan struct{}
	fetcherOptions fetcherOptions
}

type fetcherOptions struct {
	// WithTimeout, when > 0, bounds the computation with its own deadline.
	WithTimeout time.Duration
	// WithChildContext runs the computation on a context detached from the caller's
	// cancellation and deadline (context values such as trace IDs are kept).
	WithChildContext bool
}

// WithTimeout bounds the computation with its own deadline, derived from the context the
// computation runs on (the caller's, or the detached one when WithChildContext is set).
// Call before Run.
func WithTimeout[T any, A any](f *Fetcher[T, A], timeout time.Duration) *Fetcher[T, A] {
	if f == nil {
		return nil
	}

	f.fetcherOptions.WithTimeout = timeout

	return f
}

// WithChildContext makes the computation independent of the caller's cancellation and
// deadline, so it can finish even if the inbound request ends first. Pair it with
// WithTimeout to bound the detached work. Call before Run.
func WithChildContext[T any, A any](f *Fetcher[T, A]) *Fetcher[T, A] {
	if f == nil {
		return nil
	}

	f.fetcherOptions.WithChildContext = true

	return f
}

// Async creates a new Fetcher for the provided function and argument.
// The computation does not start until Run is called.
func Async[T any, A any](fn func(context.Context, A) (T, error), arg A) *Fetcher[T, A] {
	return &Fetcher[T, A]{
		Fn:  fn,
		Arg: arg,
	}
}

// Run starts the asynchronous computation in a new goroutine.
// If called multiple times, only the first call starts the computation.
// Returns the Fetcher itself for chaining.
func (f *Fetcher[T, A]) Run(ctx context.Context) *Fetcher[T, A] {
	if f.ch != nil {
		return f
	}

	f.ch = ToPtr(make(chan struct{}))
	go func() {
		childCtx, cancel := f.childContext(ctx)
		defer func() {
			if r := recover(); r != nil {
				f.result.Err = fmt.Errorf("[Fetcher.Async]: panic recovered: %v", r)
			}

			close(*f.ch)
			cancel()
		}()

		select {
		case <-childCtx.Done():
			var zero T
			f.result = Result[T]{Value: zero, Err: childCtx.Err()}
			return
		default:
			// Proceed with computation.
		}

		val, err := f.Fn(childCtx, f.Arg)

		// Check again in case f.Fn is context-aware and returns quickly on cancel
		if childCtx.Err() != nil && err == nil {
			err = childCtx.Err()
		}

		f.result = Result[T]{Value: val, Err: err}
	}()

	return f
}

// childContext derives the context the computation runs on from the configured options.
// The returned cancel func is always safe to call.
func (f *Fetcher[T, A]) childContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if f.fetcherOptions.WithChildContext {
		ctx = context.WithoutCancel(ctx)
	}

	if f.fetcherOptions.WithTimeout > 0 {
		return context.WithTimeout(ctx, f.fetcherOptions.WithTimeout)
	}

	return ctx, func() {}
}

// Await blocks until the computation is complete and returns the result and error.
// Panics if called before Run. Safe for concurrent use after Run.
func (f *Fetcher[T, A]) Await() (T, error) {
	if f.ch == nil {
		panic("fetcher not started, call Run() first")
	}

	<-*f.ch // wait until ready
	return f.result.Value, f.result.Err
}
