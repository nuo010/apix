package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

const darwinFixtureCommand = "--test-start-darwin-update"
const darwinFixtureApp = "Update Fixture.app"

// LaunchServices does not reliably inherit environment variables, so fixtures use disk markers.
func TestMain(tests *testing.M) {
	executable, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	target, kind := installation(executable)
	isHelper := filepath.Base(executable) == helperName
	if !isHelper && (kind != bundle || filepath.Base(target) != darwinFixtureApp) {
		os.Exit(tests.Run())
	}

	root := filepath.Dir(target)
	if isHelper {
		root = filepath.Dir(filepath.Dir(executable))
		target = filepath.Join(root, darwinFixtureApp)
	}
	stageData, err := os.ReadFile(filepath.Join(root, "fixture-stage"))
	stage := string(stageData)
	if err != nil || !filepath.IsAbs(stage) || filepath.Dir(stage) != root || !validStage(filepath.Base(stage)) {
		fmt.Fprintln(os.Stderr, "invalid macOS update test fixture", err)
		os.Exit(1)
	}
	if isHelper && executable != filepath.Join(stage, helperName) {
		fmt.Fprintln(os.Stderr, "helper outside fixture staging directory")
		os.Exit(1)
	}

	// Bound detached fixtures too, including a helper stuck waiting for open.
	watchdog := time.AfterFunc(20*time.Second, func() {
		_ = darwinFixtureWrite(root, "fixture-error", []byte("fixture timed out"))
		os.Exit(2)
	})
	err = runDarwinUpdateFixture(root, stage, target)
	watchdog.Stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		_ = darwinFixtureWrite(root, "fixture-error", []byte(err.Error()))
		os.Exit(1)
	}
	os.Exit(0)
}

func runDarwinUpdateFixture(root, stage, target string) error {
	if len(os.Args) < 2 {
		return errors.New("fixture launched without updater arguments")
	}
	switch os.Args[1] {
	case darwinFixtureCommand:
		if err := handOff(stage, target, bundle); err != nil {
			return err
		}
		if err := darwinFixtureWrite(root, "handshake", []byte(strconv.Itoa(os.Getpid()))); err != nil {
			return err
		}
		// Keep the parent alive until the test has checked the pre-exit state.
		_, err := io.Copy(io.Discard, os.Stdin)
		return err
	case ApplyCommand:
		if err := darwinFixtureWrite(root, "helper-pid", []byte(strconv.Itoa(os.Getpid()))); err != nil {
			return err
		}
		return RunHelper(os.Args[2:])
	case RestartCommand:
		if os.Getenv("APIX_HOME") != filepath.Join(root, "data-profile") {
			return errors.New("restart lost the application data profile")
		}
		if len(os.Args) != 5 || os.Args[3] != filepath.Base(stage) || os.Args[4] != "ok" {
			return fmt.Errorf("unexpected restart arguments: %q", os.Args[1:])
		}
		helperPID, err := os.ReadFile(filepath.Join(root, "helper-pid"))
		if err != nil || string(helperPID) != os.Args[2] {
			return fmt.Errorf("unexpected restart helper PID %q: %v", os.Args[2], err)
		}
		parentData, err := os.ReadFile(filepath.Join(root, "handshake"))
		if err != nil {
			return err
		}
		parent, err := strconv.Atoi(string(parentData))
		if err != nil || parent <= 0 {
			return fmt.Errorf("invalid fixture parent PID %q", parentData)
		}
		if err := syscall.Kill(parent, 0); !errors.Is(err, syscall.ESRCH) {
			return fmt.Errorf("restart occurred before parent exit: %v", err)
		}
		payload, err := os.ReadFile(darwinFixturePayload(target))
		if err != nil {
			return err
		}
		previous, err := os.ReadFile(darwinFixturePayload(filepath.Join(stage, previousName)))
		if err != nil {
			return err
		}
		failed := FinishRestart(os.Args[2:])
		result := fmt.Sprintf("failed=%t payload=%s previous=%s", failed, payload, previous)
		return darwinFixtureWrite(root, "restarted", []byte(result))
	default:
		return fmt.Errorf("unexpected fixture command: %q", os.Args[1])
	}
}

func darwinFixturePayload(app string) string {
	return filepath.Join(app, "Contents", "Resources", "payload")
}

// Atomic markers keep the test from observing a partially written result/PID.
func darwinFixtureWrite(root, name string, data []byte) error {
	path := filepath.Join(root, name)
	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func TestDarwinBundleHelperReplacesAndRelaunches(t *testing.T) {
	// Helper validation requires canonical paths for the app and its staging directory.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("invalid fixture parent directory: %v", err)
	}
	stage, err := os.MkdirTemp(root, stagePrefix)
	if err != nil {
		t.Fatal(err)
	}
	if err := darwinFixtureWrite(root, "fixture-stage", []byte(stage)); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, darwinFixtureApp)
	payload := filepath.Join(stage, payloadName(bundle))
	// A unique, non-production bundle ID avoids involving an installed apix.
	identifier := fmt.Sprintf("org.apix.tests.helper.p%d.s%s", os.Getpid(), filepath.Base(stage)[len(stagePrefix):])
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>apix</string>
<key>CFBundleIdentifier</key><string>%s</string>
<key>CFBundleName</key><string>apix update test fixture</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleVersion</key><string>1</string>
<key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
<key>LSBackgroundOnly</key><true/>
</dict></plist>
`, identifier)
	for _, app := range []struct{ path, version string }{{target, "old"}, {payload, "new"}} {
		for _, dir := range []string{"MacOS", "Resources"} {
			if err := os.MkdirAll(filepath.Join(app.path, "Contents", dir), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		for path, data := range map[string][]byte{
			executableFor(app.path, bundle):                   binary,
			filepath.Join(app.path, "Contents", "Info.plist"): []byte(plist),
			darwinFixturePayload(app.path):                    []byte(app.version),
		} {
			if err := os.WriteFile(path, data, 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}

	t.Setenv("APIX_HOME", filepath.Join(root, "data-profile"))
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	parent := exec.CommandContext(ctx, executableFor(target, bundle), darwinFixtureCommand)
	var output bytes.Buffer
	parent.Stdout, parent.Stderr = &output, &output
	stdin, err := parent.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.Start(); err != nil {
		_ = stdin.Close()
		t.Fatal(err)
	}
	waited := false
	defer func() {
		_ = stdin.Close()
		if !waited {
			_ = parent.Process.Kill() // Only the child started by this test.
			_ = parent.Wait()
		}
		// Do not remove the temporary app while its detached helper is active.
		if data, err := os.ReadFile(filepath.Join(root, "helper-pid")); err == nil {
			if pid, err := strconv.Atoi(string(data)); err == nil {
				wait, closeProcess, err := processWaiter(pid, 25*time.Second)
				if err == nil {
					defer closeProcess()
					err = wait()
				}
				if err != nil {
					t.Errorf("fixture helper did not exit: %v", err)
				}
			}
		}
	}()

	waitMarker := func(name string) []byte {
		t.Helper()
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			if diagnostic, err := os.ReadFile(filepath.Join(root, "fixture-error")); err == nil {
				t.Fatalf("update fixture failed: %s", diagnostic)
			}
			data, err := os.ReadFile(filepath.Join(root, name))
			if err == nil {
				return data
			}
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			select {
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %s: %v", name, ctx.Err())
			case <-ticker.C:
			}
		}
	}
	if got := string(waitMarker("handshake")); got != strconv.Itoa(parent.Process.Pid) {
		t.Fatalf("handshake parent = %q, want %d", got, parent.Process.Pid)
	}
	for path, want := range map[string]string{darwinFixturePayload(target): "old", darwinFixturePayload(payload): "new"} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("helper changed bundles before parent exit: %s = %q, error %v", path, got, err)
		}
	}
	for _, path := range []string{filepath.Join(stage, previousName), filepath.Join(root, "restarted")} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected update before parent exit: %s: %v", path, err)
		}
	}
	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	err = parent.Wait()
	waited = true
	if err != nil {
		t.Fatalf("fixture parent failed: %v: %s", err, output.String())
	}
	if got := string(waitMarker("restarted")); got != "failed=false payload=new previous=old" {
		t.Fatalf("unexpected restart result: %q", got)
	}
	if got, err := os.ReadFile(darwinFixturePayload(target)); err != nil || string(got) != "new" {
		t.Fatalf("installed payload = %q, want new: %v", got, err)
	}
	if got, err := os.ReadFile(executableFor(target, bundle)); err != nil || !bytes.Equal(got, binary) {
		t.Fatalf("installed executable differs from the staged fixture: %v", err)
	}
	if _, err := os.Stat(stage); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("FinishRestart did not remove stage, helper and previous bundle: %v", err)
	}
}
