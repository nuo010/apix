// Package singleinstance enforces one desktop apix instance per data directory
// unless the user enables multiple instances in settings, and wakes the running
// instance when a duplicate launch is blocked.
package singleinstance

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/apix/apix/internal/storage"
)

// ErrAlreadyRunning is returned by Acquire when another instance holds the lock
// for the same data directory and multiple instances are not allowed.
var ErrAlreadyRunning = errors.New("another apix instance is already running")

// Lock represents ownership of the single-instance lock for one data directory.
// A nil *Lock is safe to use and Close is a no-op.
type Lock struct {
	file         *os.File
	endpointPath string
	listener     net.Listener
	token        string
	done         chan struct{}

	mu              sync.Mutex
	onActivate      func()
	pendingActivate bool
	closed          bool
}

// Acquire tries to claim the single-instance lock for dir.
//
// If no other instance holds the lock, Acquire returns an active *Lock even
// when allowMultiple is true, so turning multiple instances off later takes
// effect immediately on the next launch.
//
// If another instance already holds the lock:
//   - when allowMultiple is true, Acquire returns (nil, nil) so the caller can
//     continue launching a new instance;
//   - when allowMultiple is false, Acquire notifies the running instance to
//     focus its window and returns (nil, ErrAlreadyRunning).
func Acquire(dir string, allowMultiple bool) (*Lock, error) {
	lockPath, endpointPath := lockPaths(dir)
	file, locked, err := tryLockFile(lockPath)
	if err != nil {
		return nil, err
	}
	if !locked {
		if allowMultiple {
			return nil, nil
		}
		notifyExisting(endpointPath)
		return nil, ErrAlreadyRunning
	}

	lock := &Lock{
		file:         file,
		endpointPath: endpointPath,
	}
	if err := lock.startListener(); err != nil {
		// Keep the OS lock even if loopback listening fails in a restricted sandbox.
		lock.listener = nil
	}
	return lock, nil
}

// OnActivate registers fn to run when a blocked second instance asks this
// instance to come to the front. If an activation arrived before OnActivate
// was called, fn is invoked immediately.
func (l *Lock) OnActivate(fn func()) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.onActivate = fn
	pending := l.pendingActivate && fn != nil
	if pending {
		l.pendingActivate = false
	}
	l.mu.Unlock()
	if pending {
		fn()
	}
}

// Close releases the single-instance lock and stops the activation listener.
func (l *Lock) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	listener := l.listener
	done := l.done
	endpointPath := l.endpointPath
	file := l.file
	l.mu.Unlock()

	var errs []error
	if listener != nil {
		if err := listener.Close(); err != nil {
			errs = append(errs, err)
		}
		if done != nil {
			<-done
		}
		_ = os.Remove(endpointPath)
	}
	if file != nil {
		if err := unlockFile(file); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (l *Lock) startListener() error {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return err
	}
	token := hex.EncodeToString(raw[:])

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		_ = listener.Close()
		return errors.New("unexpected listener address")
	}
	payload := fmt.Sprintf("%d\n%s\n", tcpAddr.Port, token)
	if err := storage.WriteFileAtomic(l.endpointPath, []byte(payload)); err != nil {
		_ = listener.Close()
		return err
	}

	l.listener = listener
	l.token = token
	l.done = make(chan struct{})
	go l.serve()
	return nil
}

func (l *Lock) serve() {
	defer close(l.done)
	for {
		conn, err := l.listener.Accept()
		if err != nil {
			l.mu.Lock()
			closed := l.closed
			l.mu.Unlock()
			if closed {
				return
			}
			continue
		}
		l.handleConn(conn)
	}
}

func (l *Lock) handleConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	scanner := bufio.NewScanner(io.LimitReader(conn, 128))
	if !scanner.Scan() {
		return
	}
	line := strings.TrimSpace(scanner.Text())
	if subtle.ConstantTimeCompare([]byte(line), []byte(l.token)) != 1 {
		return
	}
	_, _ = io.WriteString(conn, "ok\n")

	l.mu.Lock()
	fn := l.onActivate
	if fn == nil {
		l.pendingActivate = true
	}
	l.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func notifyExisting(endpointPath string) {
	for attempt := range 4 {
		if attempt > 0 {
			time.Sleep(50 * time.Millisecond)
		}
		port, token, err := readEndpoint(endpointPath)
		if err != nil {
			continue
		}
		if sendActivate(port, token) == nil {
			return
		}
	}
}

func readEndpoint(path string) (int, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, "", err
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) < 2 {
		return 0, "", errors.New("malformed instance endpoint")
	}
	port, err := strconv.Atoi(strings.TrimSpace(lines[0]))
	if err != nil || port <= 0 || port > 65535 {
		return 0, "", errors.New("invalid instance port")
	}
	token := strings.TrimSpace(lines[1])
	if token == "" {
		return 0, "", errors.New("empty instance token")
	}
	return port, token, nil
}

func sendActivate(port int, token string) error {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	if _, err := io.WriteString(conn, token+"\n"); err != nil {
		return err
	}
	scanner := bufio.NewScanner(io.LimitReader(conn, 32))
	if !scanner.Scan() || strings.TrimSpace(scanner.Text()) != "ok" {
		return errors.New("no activation acknowledgement")
	}
	return nil
}

func lockPaths(dir string) (lockPath, endpointPath string) {
	key := lockKey(dir)
	base := os.TempDir()
	return filepath.Join(base, "apix-"+key+".lock"), filepath.Join(base, "apix-"+key+".instance")
}

func lockKey(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = filepath.Clean(dir)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	if runtime.GOOS == "windows" {
		abs = strings.ToLower(abs)
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", os.Getuid(), abs)))
	return hex.EncodeToString(sum[:12])
}
