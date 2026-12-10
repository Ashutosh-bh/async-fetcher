package async

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}

func fetchUser(ctx context.Context, id int) (string, error) {
	time.Sleep(100 * time.Millisecond)
	if id <= 0 {
		return "", errors.New("invalid user ID")
	}
	return fmt.Sprintf("user-%d", id), nil
}

func TestFetcher_Success(t *testing.T) {
	ctx := context.Background()
	f := Async(fetchUser, 5).Run(ctx)

	for i := 0; i < 5; i++ {
		val, err := f.Await()
		assert.NoError(t, err)
		assert.Equal(t, "user-5", val)
	}
}

func TestFetcher_Error(t *testing.T) {
	ctx := context.Background()
	f := Async(fetchUser, -1).Run(ctx)
	val, err := f.Await()
	assert.Error(t, err)
	assert.Empty(t, val)
}

func TestFetcher_Panic(t *testing.T) {
	ctx := context.Background()
	panicFn := func(ctx context.Context, a int) (string, error) {
		panic("boom")
	}
	f := Async(panicFn, 1).Run(ctx)
	val, err := f.Await()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "panic recovered")
	assert.Empty(t, val)
}

func TestFetcher_AwaitBeforeRun_Panics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic when Await called before Run")
		}
	}()
	f := Async(fetchUser, 1)
	_, _ = f.Await()
}

func TestFetcher_ConcurrentAwait(t *testing.T) {
	ctx := context.Background()
	f := Async(fetchUser, 7).Run(ctx)
	done := make(chan struct{})
	go func() {
		val, err := f.Await()
		assert.NoError(t, err)
		assert.Equal(t, "user-7", val)
		close(done)
	}()
	val, err := f.Await()
	assert.NoError(t, err)
	assert.Equal(t, "user-7", val)
	<-done
}

func TestMultipleFetchers_RunInParallel(t *testing.T) {
	ctx := context.Background()
	start := time.Now()

	f1 := Async(fetchUser, 1).Run(ctx)
	f2 := Async(fetchUser, 2).Run(ctx)
	f3 := Async(fetchUser, 3).Run(ctx)

	// Await all
	_, err1 := f1.Await()
	_, err2 := f2.Await()
	_, err3 := f3.Await()

	assert.NoError(t, err1)
	assert.NoError(t, err2)
	assert.NoError(t, err3)

	elapsed := time.Since(start)
	assert.Less(t, elapsed.Milliseconds(), int64(102), "fetchers should run in parallel")
}

// waitOrCancel returns "done" after d, or ctx's error if ctx ends first.
func waitOrCancel(ctx context.Context, d time.Duration) (string, error) {
	select {
	case <-time.After(d):
		return "done", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestFetcher_Run_ContextHandling(t *testing.T) {
	const budget = 200 * time.Millisecond

	tests := []struct {
		name            string
		childContext    bool          // WithChildContext
		timeout         time.Duration // WithTimeout
		cancelBeforeRun bool          // parent cancelled before Run is called
		cancelAfterRun  bool          // parent cancelled while the work is in flight
		work            time.Duration // how long the work takes
		fn              func(context.Context, time.Duration) (string, error)
		wantVal         string
		wantErr         error  // matched with ErrorIs
		wantErrContains string // matched as substring
	}{
		// No options: behaviour must be unchanged for the existing Run(ctx) callers.
		{
			name:           "default: parent cancelled mid-flight cancels the work",
			cancelAfterRun: true,
			work:           time.Second,
			wantErr:        context.Canceled,
		},
		{
			name:            "default: parent already cancelled, work does not start",
			cancelBeforeRun: true,
			work:            time.Millisecond,
			wantErr:         context.Canceled,
		},
		// WithTimeout alone: own deadline, but the parent still cancels.
		{
			name:    "timeout only: work longer than timeout stops at the deadline",
			timeout: budget,
			work:    time.Second,
			wantErr: context.DeadlineExceeded,
		},
		{
			name:           "timeout only: parent cancel still cancels the work",
			timeout:        budget,
			cancelAfterRun: true,
			work:           time.Second,
			wantErr:        context.Canceled,
		},
		{
			name:    "timeout only: work within timeout succeeds",
			timeout: budget,
			work:    10 * time.Millisecond,
			wantVal: "done",
		},
		// WithChildContext alone: survives the parent, no deadline of its own.
		{
			name:           "child context only: parent cancelled mid-flight, work completes",
			childContext:   true,
			cancelAfterRun: true,
			work:           50 * time.Millisecond,
			wantVal:        "done",
		},
		// Both: the autosuggest configuration.
		{
			name:           "child context + timeout: parent cancelled mid-flight, work completes",
			childContext:   true,
			timeout:        budget,
			cancelAfterRun: true,
			work:           50 * time.Millisecond,
			wantVal:        "done",
		},
		{
			name:            "child context + timeout: parent already cancelled, work still runs",
			childContext:    true,
			timeout:         budget,
			cancelBeforeRun: true,
			work:            10 * time.Millisecond,
			wantVal:         "done",
		},
		{
			name:         "child context + timeout: work longer than timeout stops at the deadline",
			childContext: true,
			timeout:      budget,
			work:         time.Second,
			wantErr:      context.DeadlineExceeded,
		},
		{
			name:           "child context + timeout: timeout applies even after parent cancel",
			childContext:   true,
			timeout:        budget,
			cancelAfterRun: true,
			work:           time.Second,
			wantErr:        context.DeadlineExceeded,
		},
		{
			name:         "child context + timeout: panic is recovered and reported",
			childContext: true,
			timeout:      budget,
			fn: func(context.Context, time.Duration) (string, error) {
				panic("boom")
			},
			wantErrContains: "panic recovered: boom",
		},
		{
			name:         "child context + timeout: returned error is passed through",
			childContext: true,
			timeout:      budget,
			fn: func(context.Context, time.Duration) (string, error) {
				return "", errors.New("downstream failed")
			},
			wantErrContains: "downstream failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.cancelBeforeRun {
				cancel()
			}

			fn := tt.fn
			if fn == nil {
				fn = waitOrCancel
			}

			f := Async(fn, tt.work)
			if tt.timeout > 0 {
				f = WithTimeout(f, tt.timeout)
			}
			if tt.childContext {
				f = WithChildContext(f)
			}

			f = f.Run(parent)
			if tt.cancelAfterRun {
				cancel()
			}

			val, err := f.Await()
			assert.Equal(t, tt.wantVal, val)
			switch {
			case tt.wantErr != nil:
				assert.ErrorIs(t, err, tt.wantErr)
			case tt.wantErrContains != "":
				assert.ErrorContains(t, err, tt.wantErrContains)
			default:
				assert.NoError(t, err)
			}
		})
	}
}

func TestFetcher_NilReceiverOptions(t *testing.T) {
	assert.Nil(t, WithTimeout[string, int](nil, time.Second))
	assert.Nil(t, WithChildContext[string, int](nil))
}

type ctxKey struct{}

func TestFetcher_Detached_KeepsContextValues(t *testing.T) {
	parent, cancel := context.WithCancel(
		context.WithValue(context.Background(), ctxKey{}, "trace-123"),
	)
	cancel()

	got := func(ctx context.Context, _ int) (any, error) { return ctx.Value(ctxKey{}), nil }
	val, err := WithChildContext(WithTimeout(Async(got, 0), time.Second)).Run(parent).Await()

	assert.NoError(t, err)
	assert.Equal(t, "trace-123", val, "trace/request values must survive detaching")
}

func TestFetcher_Detached_OwnDeadlineNotParents(t *testing.T) {
	// Parent deadline is already nearly expired; the detached work must use its own budget.
	parent, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()

	deadline := func(ctx context.Context, _ int) (time.Duration, error) {
		d, ok := ctx.Deadline()
		if !ok {
			return 0, errors.New("no deadline")
		}
		return time.Until(d), nil
	}
	remaining, err := WithChildContext(WithTimeout(Async(deadline, 0), time.Minute)).
		Run(parent).
		Await()

	assert.NoError(t, err)
	assert.Greater(
		t,
		remaining,
		30*time.Second,
		"deadline must come from WithTimeout, not the parent",
	)
}

func TestFetcher_Detached_ReleasesContextAfterCompletion(t *testing.T) {
	var childCtx context.Context
	capture := func(ctx context.Context, _ int) (string, error) {
		childCtx = ctx
		return "ok", nil
	}

	_, err := WithChildContext(WithTimeout(Async(capture, 0), time.Minute)).
		Run(context.Background()).
		Await()
	assert.NoError(t, err)

	assert.Eventually(
		t,
		func() bool { return childCtx.Err() != nil },
		time.Second,
		5*time.Millisecond,
		"cancel must run when the goroutine finishes (no timer leak)",
	)
}
