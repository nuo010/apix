package singleinstance

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestSingleInstanceBlocksSecondAndActivatesFirst(t *testing.T) {
	dir := t.TempDir()

	first, err := Acquire(dir, false)
	if err != nil {
		t.Fatalf("first Acquire failed: %v", err)
	}
	if first == nil {
		t.Fatal("first Acquire returned nil lock")
	}
	defer func() { _ = first.Close() }()

	activated := make(chan struct{}, 1)
	first.OnActivate(func() {
		select {
		case activated <- struct{}{}:
		default:
		}
	})

	second, err := Acquire(dir, false)
	if !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second Acquire err = %v, want ErrAlreadyRunning", err)
	}
	if second != nil {
		_ = second.Close()
		t.Fatal("second Acquire returned non-nil lock")
	}

	select {
	case <-activated:
	case <-time.After(2 * time.Second):
		t.Fatal("first instance was not activated by blocked second launch")
	}

	if err := first.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}

	third, err := Acquire(dir, false)
	if err != nil {
		t.Fatalf("Acquire after Close failed: %v", err)
	}
	if third == nil {
		t.Fatal("Acquire after Close returned nil lock")
	}
	_ = third.Close()
}

func TestSingleInstancePendingActivateDeliveredOnRegister(t *testing.T) {
	dir := t.TempDir()

	first, err := Acquire(dir, false)
	if err != nil {
		t.Fatalf("first Acquire failed: %v", err)
	}
	defer func() { _ = first.Close() }()

	// Second instance connects before first registers OnActivate.
	if _, err := Acquire(dir, false); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second Acquire err = %v, want ErrAlreadyRunning", err)
	}

	var called atomic.Bool
	first.OnActivate(func() { called.Store(true) })
	if !called.Load() {
		t.Fatal("pending activation was not delivered when OnActivate was registered")
	}
}

func TestAllowMultipleInstancesSkipsBlockingAndActivation(t *testing.T) {
	dir := t.TempDir()

	first, err := Acquire(dir, false)
	if err != nil {
		t.Fatalf("first Acquire failed: %v", err)
	}
	defer func() { _ = first.Close() }()

	var activated atomic.Bool
	first.OnActivate(func() { activated.Store(true) })

	second, err := Acquire(dir, true)
	if err != nil {
		t.Fatalf("second Acquire with allowMultiple=true failed: %v", err)
	}
	if second != nil {
		_ = second.Close()
		t.Fatal("expected nil lock for secondary instance when allowMultiple=true")
	}
	if activated.Load() {
		t.Fatal("allowMultiple=true unexpectedly activated the first instance")
	}
}

func TestPrimaryAcquiredUnderAllowMultipleStillEnforcesWhenDisabledLater(t *testing.T) {
	dir := t.TempDir()

	first, err := Acquire(dir, true)
	if err != nil {
		t.Fatalf("first Acquire with allowMultiple=true failed: %v", err)
	}
	if first == nil {
		t.Fatal("first Acquire should still hold the primary lock when no other instance is running")
	}
	defer func() { _ = first.Close() }()

	activated := make(chan struct{}, 1)
	first.OnActivate(func() {
		select {
		case activated <- struct{}{}:
		default:
		}
	})

	// User disables multi-instance and launches again.
	if _, err := Acquire(dir, false); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second Acquire with allowMultiple=false err = %v, want ErrAlreadyRunning", err)
	}
	select {
	case <-activated:
	case <-time.After(2 * time.Second):
		t.Fatal("first instance was not activated after allowMultiple was turned off")
	}
}

func TestDifferentDataDirsAreIndependent(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()

	lock1, err := Acquire(dir1, false)
	if err != nil {
		t.Fatalf("Acquire dir1 failed: %v", err)
	}
	defer func() { _ = lock1.Close() }()

	lock2, err := Acquire(dir2, false)
	if err != nil {
		t.Fatalf("Acquire dir2 failed: %v", err)
	}
	defer func() { _ = lock2.Close() }()
}

func TestInvalidTokenDoesNotActivate(t *testing.T) {
	dir := t.TempDir()

	lock, err := Acquire(dir, false)
	if err != nil {
		t.Fatalf("Acquire failed: %v", err)
	}
	defer func() { _ = lock.Close() }()

	var activated atomic.Bool
	lock.OnActivate(func() { activated.Store(true) })

	port, _, err := readEndpoint(lock.endpointPath)
	if err != nil {
		t.Fatalf("readEndpoint failed: %v", err)
	}
	if err := sendActivate(port, "wrong-token"); err == nil {
		t.Fatal("sendActivate succeeded with wrong token")
	}
	if activated.Load() {
		t.Fatal("wrong token triggered OnActivate")
	}
}

func TestNilLockSafe(t *testing.T) {
	var lock *Lock
	lock.OnActivate(func() {})
	if err := lock.Close(); err != nil {
		t.Fatalf("nil Close err = %v", err)
	}
}
