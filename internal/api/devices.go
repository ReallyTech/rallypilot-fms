package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/penguin04172/rallypilot-fms/internal/auth"
	"github.com/penguin04172/rallypilot-fms/internal/event"
	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

// FieldDeviceService applies field hardware settings to the running drivers and
// reports on them.
type FieldDeviceService interface {
	Apply(ctx context.Context, devices event.FieldDevices) error
	// Status must not block on device I/O and must hold no secrets.
	Status() any
	// Test makes one round trip to "access_point", "router" or "plc", with the
	// given settings when there are any and the applied ones otherwise.
	Test(ctx context.Context, device string, devices *event.FieldDevices) error
}

var testableDevices = map[string]bool{"access_point": true, "router": true, "plc": true}

func (s *Server) routeDevices(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/field/devices", s.requireRole(s.handleGetDevices, auth.RoleFTA))
	mux.HandleFunc("PUT /api/v1/field/devices", s.requireRole(s.handleSaveDevices, auth.RoleFTA))
	mux.HandleFunc("GET /api/v1/field/devices/status", s.requireRole(s.handleDeviceStatus,
		auth.RoleFTA, auth.RoleScorekeeper, auth.RoleHeadRef))
	// A test is one read-only round trip, so the scorekeeper may run it too.
	mux.HandleFunc("POST /api/v1/field/devices/test", s.requireRole(s.handleTestDevice, auth.RoleFTA, auth.RoleScorekeeper))
	mux.HandleFunc("GET /api/v1/teams/wpa-keys", s.requireRole(s.handleListWPAKeys, auth.RoleFTA))
	mux.HandleFunc("PUT /api/v1/teams/{number}/wpa-key", s.requireRole(s.handleSetWPAKey, auth.RoleFTA))
	mux.HandleFunc("POST /api/v1/teams/wpa-keys/regenerate", s.requireRole(s.handleRegenerateWPAKeys, auth.RoleFTA))
}

// publicAccessPoint and publicRouter replace passwords with whether one is set.
type publicAccessPoint struct {
	Enabled     bool   `json:"enabled"`
	Address     string `json:"address"`
	Channel     int    `json:"channel"`
	PasswordSet bool   `json:"passwordSet"`
}

type publicRouter struct {
	Enabled        bool   `json:"enabled"`
	Address        string `json:"address"`
	Username       string `json:"username"`
	DeviceTemplate string `json:"deviceTemplate"`
	GatewayHost    int    `json:"gatewayHost"`
	PasswordSet    bool   `json:"passwordSet"`
}

type publicDevices struct {
	ManageNetwork         bool                                  `json:"manageNetwork"`
	DriverStationLite     bool                                  `json:"driverStationLite"`
	NetworkTimeoutSeconds int                                   `json:"networkTimeoutSeconds"`
	AccessPoint           publicAccessPoint                     `json:"accessPoint"`
	Router                publicRouter                          `json:"router"`
	PLC                   event.PLCSettings                     `json:"plc"`
	ButtonSources         [field.NumStations]field.ButtonSource `json:"buttonSources"`
}

func withoutPasswords(devices event.FieldDevices) publicDevices {
	return publicDevices{
		ManageNetwork:         devices.ManageNetwork,
		DriverStationLite:     devices.DriverStationLite,
		NetworkTimeoutSeconds: devices.NetworkTimeoutSeconds,
		AccessPoint: publicAccessPoint{
			Enabled: devices.AccessPoint.Enabled, Address: devices.AccessPoint.Address,
			Channel: devices.AccessPoint.Channel, PasswordSet: devices.AccessPoint.Password != "",
		},
		Router: publicRouter{
			Enabled: devices.Router.Enabled, Address: devices.Router.Address, Username: devices.Router.Username,
			DeviceTemplate: devices.Router.DeviceTemplate, GatewayHost: devices.Router.GatewayHost,
			PasswordSet: devices.Router.Password != "",
		},
		PLC:           devices.PLC,
		ButtonSources: devices.ButtonSources,
	}
}

func (s *Server) handleGetDevices(w http.ResponseWriter, r *http.Request, _ auth.User) {
	devices, err := s.Events.FieldDevices(r.Context())
	if err != nil {
		s.writeDomainError(w, "field devices", err)
		return
	}
	writeJSON(w, http.StatusOK, withoutPasswords(devices))
}

// devicesForm is the field device settings as the form sends them. A password left
// out or null keeps the stored one, so the form never needs to read it back; a
// string replaces it, and an empty string clears it.
type devicesForm struct {
	ManageNetwork         bool `json:"manageNetwork"`
	DriverStationLite     bool `json:"driverStationLite"`
	NetworkTimeoutSeconds int  `json:"networkTimeoutSeconds"`
	AccessPoint           struct {
		Enabled  bool    `json:"enabled"`
		Address  string  `json:"address"`
		Channel  int     `json:"channel"`
		Password *string `json:"password"`
		// PasswordSet is what GET returned; it is accepted and ignored.
		PasswordSet bool `json:"passwordSet"`
	} `json:"accessPoint"`
	Router struct {
		Enabled        bool    `json:"enabled"`
		Address        string  `json:"address"`
		Username       string  `json:"username"`
		DeviceTemplate string  `json:"deviceTemplate"`
		GatewayHost    int     `json:"gatewayHost"`
		Password       *string `json:"password"`
		PasswordSet    bool    `json:"passwordSet"`
	} `json:"router"`
	PLC           event.PLCSettings                     `json:"plc"`
	ButtonSources [field.NumStations]field.ButtonSource `json:"buttonSources"`
}

// merge fills in the passwords the form left out from the stored settings.
func (body devicesForm) merge(current event.FieldDevices) event.FieldDevices {
	devices := event.FieldDevices{
		ManageNetwork:         body.ManageNetwork,
		DriverStationLite:     body.DriverStationLite,
		NetworkTimeoutSeconds: body.NetworkTimeoutSeconds,
		AccessPoint: event.AccessPointSettings{
			Enabled: body.AccessPoint.Enabled, Address: body.AccessPoint.Address,
			Channel: body.AccessPoint.Channel, Password: current.AccessPoint.Password,
		},
		Router: event.RouterSettings{
			Enabled: body.Router.Enabled, Address: body.Router.Address, Username: body.Router.Username,
			DeviceTemplate: body.Router.DeviceTemplate, GatewayHost: body.Router.GatewayHost,
			Password: current.Router.Password,
		},
		PLC:           body.PLC,
		ButtonSources: body.ButtonSources,
	}
	if body.AccessPoint.Password != nil {
		devices.AccessPoint.Password = *body.AccessPoint.Password
	}
	if body.Router.Password != nil {
		devices.Router.Password = *body.Router.Password
	}
	return devices
}

func (s *Server) handleSaveDevices(w http.ResponseWriter, r *http.Request, user auth.User) {
	var body devicesForm
	if !decodeJSON(w, r, &body) {
		return
	}
	current, err := s.Events.FieldDevices(r.Context())
	if err != nil {
		s.writeDomainError(w, "field devices", err)
		return
	}
	devices := body.merge(current)
	if err := s.Events.SaveFieldDevices(r.Context(), devices); err != nil {
		s.writeDomainError(w, "save field devices", err)
		return
	}
	if s.FieldDevices != nil {
		if err := s.FieldDevices.Apply(r.Context(), devices); err != nil {
			s.internalError(w, "apply field devices", err)
			return
		}
	}
	s.audit(r, user.Username, "field.devices_saved", "")
	writeJSON(w, http.StatusOK, withoutPasswords(devices))
}

func (s *Server) handleDeviceStatus(w http.ResponseWriter, _ *http.Request, _ auth.User) {
	if s.FieldDevices == nil {
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("devices.unavailable"))
		return
	}
	writeJSON(w, http.StatusOK, s.FieldDevices.Status())
}

func (s *Server) handleTestDevice(w http.ResponseWriter, r *http.Request, user auth.User) {
	// Settings, when sent, are the form as it stands, so a test needs no save first.
	var body struct {
		Device   string       `json:"device"`
		Settings *devicesForm `json:"settings"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if !testableDevices[body.Device] {
		writeProblem(w, http.StatusUnprocessableEntity, "invalid", messages.New("devices.unknown"))
		return
	}
	if s.FieldDevices == nil {
		writeProblem(w, http.StatusServiceUnavailable, "unavailable", messages.New("devices.unavailable"))
		return
	}
	var unsaved *event.FieldDevices
	if body.Settings != nil {
		current, err := s.Events.FieldDevices(r.Context())
		if err != nil {
			s.writeDomainError(w, "field devices", err)
			return
		}
		devices, err := event.CheckedFieldDevices(body.Settings.merge(current))
		if err != nil {
			s.writeDomainError(w, "test field devices", err)
			return
		}
		unsaved = &devices
	}
	err := s.FieldDevices.Test(r.Context(), body.Device, unsaved)
	s.audit(r, user.Username, "field.device_tested", body.Device)
	if err != nil {
		// The error names what failed on the device, which is what the FTA needs.
		writeErrorProblem(w, http.StatusBadGateway, "device-unreachable", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListWPAKeys(w http.ResponseWriter, r *http.Request, user auth.User) {
	keys, err := s.Events.WPAKeys(r.Context())
	if err != nil {
		s.writeDomainError(w, "wpa keys", err)
		return
	}
	s.audit(r, user.Username, "teams.wpa_keys_viewed", "")
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

func (s *Server) handleRegenerateWPAKeys(w http.ResponseWriter, r *http.Request, user auth.User) {
	if err := s.Events.RegenerateWPAKeys(r.Context()); err != nil {
		s.writeDomainError(w, "regenerate wpa keys", err)
		return
	}
	s.audit(r, user.Username, "teams.wpa_keys_regenerated", "")
	s.handleListWPAKeys(w, r, user)
}

func (s *Server) handleSetWPAKey(w http.ResponseWriter, r *http.Request, user auth.User) {
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid", messages.New("team.invalid_number"))
		return
	}
	var body struct {
		WPAKey string `json:"wpaKey"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	key, err := s.Events.SetWPAKey(r.Context(), number, body.WPAKey)
	if errors.Is(err, event.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "not-found", messages.New("team.not_found"))
		return
	}
	if err != nil {
		s.writeDomainError(w, "set wpa key", err)
		return
	}
	s.audit(r, user.Username, "teams.wpa_key_set", strconv.Itoa(number))
	writeJSON(w, http.StatusOK, event.TeamWPAKey{Number: number, WPAKey: key})
}
