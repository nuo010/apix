package functional

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/runner"
	"github.com/apix/apix/internal/service/request"
)

func TestFunctionalStoreCrossCollectionRunAndBail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/login":
			_, _ = w.Write([]byte(`{"token":"tok-42"}`))
		case "/profile":
			if r.Header.Get("X-Token") == "tok-42" {
				_, _ = w.Write([]byte(`{"user":"alice"}`))
			} else {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"bad token"}`))
			}
		case "/fail":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"ok":false}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()

	reqLogin := model.NewRequest("req-login")
	reqLogin.Name = "Login"
	reqLogin.URL = "{{baseUrl}}/login"
	reqLogin.TestScript = `
		pm.test("status 200", function() { pm.response.to.have.status(200); });
		pm.response.captureJSON("/token", "authToken");
	`

	reqProfile := model.NewRequest("req-profile")
	reqProfile.Name = "Profile"
	reqProfile.URL = "{{baseUrl}}/profile"
	reqProfile.Headers = []model.KV{{Key: "X-Token", Value: "{{authToken}}"}}
	reqProfile.TestScript = `
		pm.test("profile 200", function() { pm.response.to.have.status(200); });
	`

	reqFail := model.NewRequest("req-fail")
	reqFail.Name = "Failing Step"
	reqFail.URL = "{{baseUrl}}/fail"
	reqFail.TestScript = `
		pm.test("expect 200", function() { pm.response.to.have.status(200); });
	`

	cols := []model.Collection{
		{
			ID:    "col-auth",
			Name:  "Auth",
			Items: []model.Item{{ID: reqLogin.ID, Name: reqLogin.Name, Type: model.ItemRequest, Request: &reqLogin}},
		},
		{
			ID:   "col-user",
			Name: "User",
			Items: []model.Item{
				{ID: reqProfile.ID, Name: reqProfile.Name, Type: model.ItemRequest, Request: &reqProfile},
				{ID: reqFail.ID, Name: reqFail.Name, Type: model.ItemRequest, Request: &reqFail},
			},
		},
	}
	envs := []model.Environment{{
		ID:        "env-local",
		Name:      "Local",
		Variables: []model.KV{{Key: "baseUrl", Value: srv.URL}},
	}}

	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	suite, err := st.Save(Suite{
		Name:          "Smoke E2E",
		EnvironmentID: "env-local",
		Steps: []Step{
			{CollectionID: "col-auth", RequestID: "req-login"},
			{CollectionID: "col-user", RequestID: "req-profile"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	report := Run(context.Background(), request.New(), cols, envs, model.DefaultSettings(), suite, RunOptions{})
	if report.Outcome != runner.Passed || report.PassedSteps != 2 || report.PassedAssertions != 2 {
		t.Fatalf("unexpected passing report: %+v", report)
	}

	// Test --bail stops after failure and skips remaining steps.
	bailSuite := Suite{
		ID:            "bail-suite",
		Name:          "Bail Suite",
		EnvironmentID: "env-local",
		Bail:          true,
		Steps: []Step{
			{CollectionID: "col-user", RequestID: "req-fail"},
			{CollectionID: "col-auth", RequestID: "req-login"},
		},
	}
	bailReport := Run(context.Background(), request.New(), cols, envs, model.DefaultSettings(), bailSuite, RunOptions{})
	if bailReport.Outcome != runner.Failed || bailReport.FailedSteps != 1 || bailReport.SkippedSteps != 1 {
		t.Fatalf("unexpected bail report: %+v", bailReport)
	}

	var xmlBuf bytes.Buffer
	if err := WriteJUnit(&xmlBuf, bailReport); err != nil {
		t.Fatal(err)
	}
	xmlStr := xmlBuf.String()
	if !strings.Contains(xmlStr, "<testsuite") || !strings.Contains(xmlStr, "<failure") || !strings.Contains(xmlStr, "<skipped") {
		t.Fatalf("unexpected junit xml: %s", xmlStr)
	}
}
