# async-fetcher

`async-fetcher` is a Go package for running typed computations concurrently and awaiting their results. Each fetcher runs once and makes its result available to multiple callers.

## Features

- Type-safe functions and results using Go generics.
- Parallel execution and concurrent result retrieval.
- Context cancellation, optional timeouts, and detached contexts for work that must outlive its caller.
- Panic recovery that reports a panic as an error from `Await`.

## Installation

Requires Go 1.21 or later.

```bash
go get github.com/Ashutosh-bh/async-fetcher/async
```

## Usage

### Basic example

```go
package main

import (
    "context"
    "fmt"

    "github.com/Ashutosh-bh/async-fetcher/async"
)

func fetchUser(ctx context.Context, id int) (string, error) {
    if id <= 0 {
        return "", fmt.Errorf("invalid user ID")
    }
    return fmt.Sprintf("user-%d", id), nil
}

func main() {
    fetcher := async.Async(fetchUser, 42).Run(context.Background())
    user, err := fetcher.Await()
    if err != nil {
        fmt.Println("Error:", err)
        return
    }
    fmt.Println("Fetched:", user)
}
```

### Running fetchers in parallel

Start each fetcher before awaiting its result:

```go
ctx := context.Background()
f1 := async.Async(fetchUser, 1).Run(ctx)
f2 := async.Async(fetchUser, 2).Run(ctx)

user1, err1 := f1.Await()
user2, err2 := f2.Await()
```

### Timeouts and detached contexts

Use `WithTimeout` before `Run` to give a computation a deadline. By default, the caller's cancellation and earlier deadline still apply. A non-positive timeout adds no deadline.

```go
f := async.WithTimeout(async.Async(fetchUser, 42), 500*time.Millisecond)
user, err := f.Run(ctx).Await()
```

Use `WithChildContext` before `Run` to detach the computation from the caller's cancellation and deadline while retaining its context values. Pair it with a timeout to bound detached work:

```go
f := async.Async(fetchUser, 42)
f = async.WithChildContext(f)
f = async.WithTimeout(f, 2*time.Second)
user, err := f.Run(ctx).Await()
```

These snippets use `context` and `time` from the standard library and the `fetchUser` function from the basic example.

Cancellation is cooperative: the function must observe its context and return for `Await` to complete. If the context is already done when execution begins, the function is skipped and `Await` returns the context error. If the context becomes done during execution and the function returns no error, `Await` returns the context error along with the function's value. If the function returns an error, that error is preserved. A function that ignores cancellation can continue past the deadline and keep `Await` blocked.

### Panic handling

A panic in the computation is recovered and returned as an error by `Await`. There is no global panic-handler API.

## API reference

- `Async(fn, arg)` creates a fetcher for a function with signature `func(context.Context, A) (T, error)`. It does not start the computation.
- `WithTimeout(f, timeout)` configures a positive timeout on the context used by the computation. Call it before `Run`; it returns the fetcher for chaining.
- `WithChildContext(f)` removes the caller's cancellation and deadline from the computation's context while preserving values. Call it before `Run`; it returns the fetcher for chaining.
- `Run(ctx)` starts the computation in a goroutine and returns the fetcher. Subsequent calls do not start it again. Configure and start a fetcher before sharing it with concurrent callers; concurrent calls to `Run` are not synchronized.
- `Await()` waits for the computation and returns its value and error. It panics if called before `Run`. After `Run`, multiple goroutines may call `Await`, and repeated calls return the same result.

## Testing

```bash
go test ./async
```

## Contributing

Contributions are welcome! Please open an issue or submit a pull request for improvements or bug fixes.

## License

MIT License. See [LICENSE](LICENSE) for details.
