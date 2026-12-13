package testutil

import (
	"context"
	"sync"

	"github.com/BETAER-08/signoff/internal/runner"
)

type FakeTester struct {
	mu    sync.Mutex
	Fn    func(files map[string][]byte) runner.Result
	Calls int
}

func (f *FakeTester) Test(ctx context.Context, files map[string][]byte) (runner.Result, error) {
	if err := ctx.Err(); err != nil {
		return runner.Result{}, err
	}
	f.mu.Lock()
	f.Calls++
	f.mu.Unlock()
	return f.Fn(files), nil
}
