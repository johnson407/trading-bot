package runtime

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

type revocationStubRow struct {
	ready bool
	err   error
}

func (r revocationStubRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}

	*(dest[0].(*bool)) = r.ready

	return nil
}

type revocationStubQuerier struct {
	ready bool
	err   error
}

func (q revocationStubQuerier) QueryRow(context.Context, string, ...any) pgx.Row {
	return revocationStubRow{ready: q.ready, err: q.err}
}

func TestWaitForCredentialRevocationReturnsWhenColumnExists(t *testing.T) {
	if err := WaitForCredentialRevocation(context.Background(), revocationStubQuerier{ready: true}, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWaitForCredentialRevocationFailsClosed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	err := WaitForCredentialRevocation(ctx, revocationStubQuerier{ready: false}, nil)
	if err == nil {
		t.Fatal("expected a pending-migration error")
	}

	if !strings.Contains(err.Error(), "apply the pending database migration") {
		t.Fatalf("error = %q, want pending migration guidance", err)
	}
}
