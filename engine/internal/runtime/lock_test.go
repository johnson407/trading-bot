package runtime

import (
	"context"
	"testing"
)

func TestBotLocksAreRuntimeScopedAndForgettable(t *testing.T) {
	runtime := &Runtime{}
	if err := runtime.withBotLock(context.Background(), 42, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if count := botLockCount(runtime); count != 1 {
		t.Fatalf("lock count = %d, want 1", count)
	}
	runtime.forgetBotLock(42)
	if count := botLockCount(runtime); count != 0 {
		t.Fatalf("lock count after forget = %d, want 0", count)
	}
	runtime.withBotLock(context.Background(), 43, func(context.Context) error { return nil })
	runtime.Close()
	if count := botLockCount(runtime); count != 0 {
		t.Fatalf("lock count after close = %d, want 0", count)
	}
}

func botLockCount(runtime *Runtime) int {
	count := 0
	runtime.botLocks.Range(func(_, _ any) bool { count++; return true })
	return count
}
