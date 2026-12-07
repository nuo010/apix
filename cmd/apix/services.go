package main

import (
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/fake"
	"github.com/apix/apix/internal/service/request"
	"github.com/apix/apix/internal/service/store"
	"github.com/apix/apix/internal/storage"
)

// services builds the service set the app runs on. Each service PR replaces
// its fake.New() field with the disk- or network-backed implementation,
// and touches only its own line.
func services() (service.Services, error) {
	dir, err := storage.Dir()
	if err != nil {
		return service.Services{}, err
	}
	return servicesForDir(dir)
}

func servicesForDir(dir string) (service.Services, error) {
	svc := fake.New()
	disk, err := store.Open(dir)
	if err != nil {
		return service.Services{}, err
	}
	svc.History = disk.History()
	svc.Collections = disk.Collections()
	svc.Environments = disk.Environments()
	svc.Settings = disk.Settings()
	svc.Requests = request.New()
	return svc, nil
}
