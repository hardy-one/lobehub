package executor_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/executor"
)

func TestOperationLeasePGRedisContentionExpiryAndFencing(t *testing.T) {
	h := newHarness(t)
	if _, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_lease", UserID: "user_1",
	}); err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	_, _ = h.takeStepJob()

	leaseA, err := h.exec.Store().AcquireLease(h.ctx, runtime.LeaseRequest{
		OperationID: "op_lease", OwnerID: "worker-a", TTL: 100 * time.Millisecond, Now: h.env.Clock.Now(),
	})
	if err != nil {
		t.Fatalf("AcquireLease a: %v", err)
	}
	if leaseA.FencingToken != 1 || leaseA.OwnerID != "worker-a" {
		t.Fatalf("leaseA = %+v", leaseA)
	}
	if _, err := h.exec.Store().AcquireLease(h.ctx, runtime.LeaseRequest{
		OperationID: "op_lease", OwnerID: "worker-b", TTL: 100 * time.Millisecond, Now: h.env.Clock.Now(),
	}); !errors.Is(err, executor.ErrLeaseHeld) {
		t.Fatalf("contended AcquireLease err = %v, want ErrLeaseHeld", err)
	}
	h.env.Clock.Advance(10 * time.Millisecond)
	renewed, err := h.exec.Store().Leases().RenewLease(h.ctx, leaseA, 100*time.Millisecond)
	if err != nil || !renewed.ExpiresAt.After(leaseA.ExpiresAt) {
		t.Fatalf("RenewLease = %+v err=%v", renewed, err)
	}

	// Let both the PG and Redis leases expire, then let worker-b take over with
	// a higher fencing token.
	time.Sleep(150 * time.Millisecond)
	h.env.Clock.Advance(3 * time.Minute)
	leaseB, err := h.exec.Store().AcquireLease(h.ctx, runtime.LeaseRequest{
		OperationID: "op_lease", OwnerID: "worker-b", TTL: 100 * time.Millisecond, Now: h.env.Clock.Now(),
	})
	if err != nil {
		t.Fatalf("AcquireLease b after expiry: %v", err)
	}
	if leaseB.FencingToken <= leaseA.FencingToken {
		t.Fatalf("fencing token did not increase: a=%d b=%d", leaseA.FencingToken, leaseB.FencingToken)
	}
	if _, err := h.exec.Store().Leases().RenewLease(h.ctx, leaseA, time.Minute); !errors.Is(err, executor.ErrLeaseLost) {
		t.Fatalf("stale RenewLease err = %v, want ErrLeaseLost", err)
	}
	if err := h.exec.Store().ReleaseLease(h.ctx, leaseA); !errors.Is(err, executor.ErrLeaseLost) {
		t.Fatalf("stale ReleaseLease err = %v, want ErrLeaseLost", err)
	}

	// Stale fencing token cannot commit state.
	state, err := h.exec.Store().LoadState(h.ctx, "op_lease")
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	next := state.Clone()
	next.Status = runtime.StatusRunning
	next.StepCount++
	if err := h.exec.Store().CommitStep(h.ctx, executor.CommitStepInput{
		OperationID: "op_lease", Lease: leaseA, PreviousStepCount: state.StepCount, State: next,
	}); !errors.Is(err, executor.ErrLeaseLost) {
		t.Fatalf("stale CommitStep err = %v, want ErrLeaseLost", err)
	}
	afterStale, err := h.exec.Store().LoadState(h.ctx, "op_lease")
	if err != nil || afterStale.Status != state.Status || afterStale.StepCount != state.StepCount {
		t.Fatalf("state changed by stale commit: after=%+v err=%v", afterStale, err)
	}
	if err := h.exec.Store().CommitStep(h.ctx, executor.CommitStepInput{
		OperationID: "op_lease", Lease: leaseB, PreviousStepCount: state.StepCount, State: next,
	}); err != nil {
		t.Fatalf("current owner CommitStep: %v", err)
	}
	if err := h.exec.Store().ReleaseLease(h.ctx, leaseB); err != nil {
		t.Fatalf("ReleaseLease b: %v", err)
	}

	// Expired lease rows are reaped.
	leaseC, err := h.exec.Store().AcquireLease(h.ctx, runtime.LeaseRequest{
		OperationID: "op_lease", OwnerID: "worker-c", TTL: time.Second, Now: h.env.Clock.Now(),
	})
	if err != nil {
		t.Fatalf("AcquireLease c: %v", err)
	}
	_ = leaseC
	h.env.Clock.Advance(2 * time.Second)
	reaped, err := h.exec.ReapExpiredLeases(h.ctx, h.env.Clock.Now())
	if err != nil || reaped != 1 {
		t.Fatalf("ReapExpiredLeases reaped=%d err=%v, want 1", reaped, err)
	}
}
