package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/penguin04172/rallypilot-fms/internal/event"
)

type fakeDeviceService struct {
	applied []event.FieldDevices
	testErr error
	// tested holds the settings each test used, nil for the applied ones.
	tested []*event.FieldDevices
}

func (f *fakeDeviceService) Apply(_ context.Context, devices event.FieldDevices) error {
	f.applied = append(f.applied, devices)
	return nil
}

func (f *fakeDeviceService) Status() any {
	return map[string]string{"state": "ok"}
}

func (f *fakeDeviceService) Test(_ context.Context, _ string, devices *event.FieldDevices) error {
	f.tested = append(f.tested, devices)
	return f.testErr
}

func TestFieldDevicesNeverReturnPasswords(t *testing.T) {
	h := newHarness(t)
	service := &fakeDeviceService{}
	h.server.FieldDevices = service
	admin := h.login(t, "root")

	settings := `{"manageNetwork":true,"driverStationLite":false,"networkTimeoutSeconds":30,
		"accessPoint":{"enabled":true,"address":"10.0.100.2","channel":5,"password":"ap-secret"},
		"router":{"enabled":true,"address":"10.0.100.1","username":"fms","deviceTemplate":"eth1.%d","gatewayHost":4,"password":"router-secret"},
		"plc":{"enabled":false,"address":"","unitId":1},
		"buttonSources":["node","none","none","none","none","none"]}`
	saved := h.wantStatus(t, admin, http.MethodPut, "/api/v1/field/devices", settings, http.StatusOK)
	read := h.wantStatus(t, admin, http.MethodGet, "/api/v1/field/devices", "", http.StatusOK)
	for _, body := range []string{saved, read} {
		if strings.Contains(body, "secret") || !strings.Contains(body, `"passwordSet":true`) {
			t.Errorf("passwords must never be returned: %s", body)
		}
	}
	if len(service.applied) != 1 || service.applied[0].Router.Password != "router-secret" {
		t.Fatalf("drivers must get the real settings: %+v", service.applied)
	}

	// Saving the form as read back keeps both passwords.
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/field/devices", read, http.StatusOK)
	stored, err := h.server.Events.FieldDevices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stored.AccessPoint.Password != "ap-secret" || stored.Router.Password != "router-secret" {
		t.Errorf("a form without passwords must keep them: %+v", stored)
	}

	bad := strings.Replace(settings, `"node"`, `"plc"`, 1)
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/field/devices", bad, http.StatusUnprocessableEntity)

	referee := h.login(t, "referee")
	h.wantStatus(t, referee, http.MethodGet, "/api/v1/field/devices", "", http.StatusForbidden)
	h.wantStatus(t, referee, http.MethodGet, "/api/v1/teams/wpa-keys", "", http.StatusForbidden)
}

func TestDeviceTestReportsTheFailure(t *testing.T) {
	h := newHarness(t)
	h.server.FieldDevices = &fakeDeviceService{testErr: errors.New("Router: sign-in failed")}
	admin := h.login(t, "root")
	body := h.wantStatus(t, admin, http.MethodPost, "/api/v1/field/devices/test", `{"device":"router"}`, http.StatusBadGateway)
	if !strings.Contains(body, "sign-in failed") {
		t.Errorf("the device error should reach the FTA: %s", body)
	}
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/field/devices/test", `{"device":"toaster"}`, http.StatusUnprocessableEntity)
}

func TestDeviceTestUsesTheFormBeforeItIsSaved(t *testing.T) {
	h := newHarness(t)
	service := &fakeDeviceService{}
	h.server.FieldDevices = service
	admin := h.login(t, "root")
	devices := `{"manageNetwork":true,"networkTimeoutSeconds":30,
		"accessPoint":{"enabled":true,"address":%q,"channel":5%s},
		"router":{"enabled":false,"address":"","username":"","deviceTemplate":"eth1.%%d","gatewayHost":4},
		"plc":{"enabled":false,"address":"","unitId":1},
		"buttonSources":["none","none","none","none","none","none"]}`
	saved := fmt.Sprintf(devices, "http://10.0.100.2", `,"password":"ap-secret"`)
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/field/devices", saved, http.StatusOK)

	// The form now holds a new address and no password, which keeps the stored one.
	form := `{"device":"access_point","settings":` + fmt.Sprintf(devices, " http://10.0.100.9 ", "") + `}`
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/field/devices/test", form, http.StatusNoContent)
	tested := service.tested[len(service.tested)-1]
	if tested == nil || tested.AccessPoint.Address != "http://10.0.100.9" || tested.AccessPoint.Password != "ap-secret" {
		t.Errorf("tested with %+v, want the form's address and the stored password", tested)
	}
	stored, err := h.server.Events.FieldDevices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stored.AccessPoint.Address != "http://10.0.100.2" {
		t.Errorf("a test must not save: address = %q", stored.AccessPoint.Address)
	}

	h.wantStatus(t, admin, http.MethodPost, "/api/v1/field/devices/test", `{"device":"access_point"}`, http.StatusNoContent)
	if service.tested[len(service.tested)-1] != nil {
		t.Error("a test without settings should use the applied ones")
	}
}

func TestWPAKeysStayOffThePublicTeamList(t *testing.T) {
	h := newHarness(t)
	admin := h.login(t, "root")
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teams",
		`{"teams":[{"number":254,"wpaKey":"imported-key-254"},{"number":1678}]}`, http.StatusOK)

	public := h.wantStatus(t, newClient(t), http.MethodGet, "/api/v1/teams", "", http.StatusOK)
	if strings.Contains(public, "imported-key") || strings.Contains(strings.ToLower(public), "wpa") {
		t.Fatalf("public team list leaks keys: %s", public)
	}

	var listed struct {
		Keys []event.TeamWPAKey `json:"keys"`
	}
	data := h.wantStatus(t, admin, http.MethodGet, "/api/v1/teams/wpa-keys", "", http.StatusOK)
	if err := json.Unmarshal([]byte(data), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Keys) != 2 || listed.Keys[0].WPAKey != "imported-key-254" || listed.Keys[1].WPAKey == "" {
		t.Fatalf("keys: %+v", listed.Keys)
	}

	h.wantStatus(t, admin, http.MethodPut, "/api/v1/teams/254/wpa-key", `{"wpaKey":""}`, http.StatusOK)
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/teams/254/wpa-key", `{"wpaKey":"short"}`, http.StatusUnprocessableEntity)
	h.wantStatus(t, admin, http.MethodPut, "/api/v1/teams/9999/wpa-key", `{"wpaKey":""}`, http.StatusNotFound)
	h.wantStatus(t, admin, http.MethodPost, "/api/v1/teams", `{"teams":[{"number":5,"wpaKey":"bad"}]}`,
		http.StatusUnprocessableEntity)
}
