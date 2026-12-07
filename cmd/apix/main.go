// Command apix is a local, account-free API client.
package main

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/apix/apix/internal/gui"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/singleinstance"
	"github.com/apix/apix/internal/storage"
	"github.com/apix/apix/internal/update"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func allowMultipleInstances(dir string) bool {
	var settings model.Settings
	if err := storage.ReadJSON(filepath.Join(dir, "settings.json"), &settings); err != nil {
		return false
	}
	return settings.AllowMultipleInstances
}

func main() {
	// Pin the main goroutine to the process main thread before any scheduling:
	// Viva's macOS layer dispatches to the main queue and deadlocks when the
	// goroutine runs on another thread (migration happens during startup work).
	runtime.LockOSThread()
	var updateFailed bool
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case update.ApplyCommand:
			if err := update.RunHelper(os.Args[2:]); err != nil {
				log.Fatal(err)
			}
			return
		case update.RestartCommand:
			updateFailed = update.FinishRestart(os.Args[2:])
		}
	}
	dir, err := storage.Dir()
	if err != nil {
		log.Fatal(err)
	}
	lock, err := singleinstance.Acquire(dir, allowMultipleInstances(dir))
	if errors.Is(err, singleinstance.ErrAlreadyRunning) {
		return
	}
	if err != nil {
		log.Printf("single instance lock unavailable: %v", err)
	}
	defer func() { _ = lock.Close() }()

	svc, err := servicesForDir(dir)
	if err != nil {
		log.Fatal(err)
	}
	newApp := func() *gui.App {
		a := gui.New(svc)
		a.EnableStartupUpdateCheck()
		a.EnableSessionRestore()
		if err := a.InitializeCollectionWorkspace(); err != nil {
			a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		}
		return a
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		if err := app.RunCanvas(newApp().Config(), &gfx.Canvas{}); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := app.RunApplication(func(application *app.Application) error {
		a := newApp()
		a.ConfigureUpdates(application.Quit, updateFailed)
		win, err := application.OpenWindow(a.Config(), &gfx.Canvas{})
		if err != nil {
			return err
		}
		lock.OnActivate(func() {
			application.Post(func() {
				if !win.Closed() {
					win.Show()
				}
			})
		})
		return nil
	}); err != nil {
		log.Fatal(err)
	}
}
