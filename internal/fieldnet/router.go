package fieldnet

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
)

type routerSession struct {
	config   RouterConfig
	token    string
	sequence int
}

func (session *routerSession) call(ctx context.Context, object, method string, args any, output any) error {
	session.sequence++
	request := map[string]any{
		"jsonrpc": "2.0",
		"id":      session.sequence,
		"method":  "call",
		"params": []any{
			session.token,
			object,
			method,
			args,
		},
	}
	var reply struct {
		Result []json.RawMessage `json:"result"`
		Error  *struct {
			Code    int
			Message string
		} `json:"error"`
	}
	if err := requestJSON(ctx, session.config.Address, "/ubus", "POST", "", request, &reply); err != nil {
		return messages.WrapCause(nil, err, "network.router_call_failed", "call", object+"."+method)
	}
	if reply.Error != nil {
		// uhttpd answers a call to an object that does not exist yet, such as an
		// interface netifd is still creating, with this JSON-RPC error rather than
		// ubus status 4. Treat both the same way.
		if reply.Error.Code == jsonRPCObjectNotFound {
			return &ubusError{object: object, method: method, status: ubusStatusNotFound}
		}
		return messages.Wrap(nil, "network.router_rpc", "call", object+"."+method, "code", reply.Error.Code)
	}
	var status int
	if len(reply.Result) == 0 {
		return messages.Wrap(nil, "network.router_bad_reply", "call", object+"."+method)
	}
	if err := json.Unmarshal(reply.Result[0], &status); err != nil {
		return err
	}
	if status != 0 {
		return &ubusError{
			object: object,
			method: method,
			status: status,
		}
	}
	if output != nil {
		if len(reply.Result) < 2 {
			return messages.Wrap(nil, "network.router_no_data", "call", object+"."+method)
		}
		return json.Unmarshal(reply.Result[1], output)
	}
	return nil
}

const (
	// ubusStatusNotFound is ubus UBUS_STATUS_NOT_FOUND.
	ubusStatusNotFound = 4
	// ubusStatusNoData is ubus UBUS_STATUS_NO_DATA, which uci delete returns for a
	// section that is already gone.
	ubusStatusNoData = 5
	// jsonRPCObjectNotFound is what uhttpd returns for a call to a missing object.
	jsonRPCObjectNotFound = -32000
)

type ubusError struct {
	object, method string
	status         int
}

// Error returns the router failure description.
func (err *ubusError) Error() string {
	return messages.New("network.router_status", "call", err.object+"."+err.method, "status", err.status).String()
}
func loginRouter(ctx context.Context, config RouterConfig) (*routerSession, error) {
	session := &routerSession{
		config: config,
		token:  "00000000000000000000000000000000",
	}
	var data struct {
		Token string `json:"ubus_rpc_session"`
	}
	err := session.call(ctx, "session", "login", map[string]any{
		"username": config.Username,
		"password": config.Password,
	}, &data)
	if err != nil {
		return nil, err
	}
	if data.Token == "" {
		return nil, messages.Wrap(nil, "network.router_login")
	}
	session.token = data.Token
	return session, nil
}
func (m *Manager) configureRouter(
	ctx context.Context,
	config RouterConfig,
	teams [field.NumStations]int,
) (result error) {
	session, err := loginRouter(ctx, config)
	if err != nil {
		return err
	}
	applied := false
	defer func() {
		if result != nil && applied {
			rollbackCtx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := session.call(rollbackCtx, "uci", "rollback", map[string]any{}, nil); err != nil {
				m.log.Warn("Router uci.rollback failed", "error", err)
			}
		}
	}()
	for index, team := range teams {
		section := fmt.Sprintf("vlan%d", (index+1)*10)
		for _, configuration := range []string{
			"network",
			"dhcp",
		} {
			err = session.call(ctx, "uci", "delete", map[string]any{
				"config":  configuration,
				"section": section,
			}, nil)
			if failure, ok := err.(*ubusError); ok && (failure.status == ubusStatusNotFound || failure.status == ubusStatusNoData) {
				err = nil
			}
			if err != nil {
				return messages.WrapCause(nil, err, "network.router_station", "station", field.Station(index))
			}
		}
		if team == 0 {
			continue
		}
		address := fmt.Sprintf("10.%d.%d.%d", team/100, team%100, config.GatewayHost)
		for _, entry := range []struct {
			config, kind string
			values       map[string]string
		}{

			{
				"network",
				"interface",
				map[string]string{
					"device":  fmt.Sprintf(config.DeviceTemplate, (index+1)*10),
					"proto":   "static",
					"ipaddr":  address,
					"netmask": "255.255.255.0",
				},
			},

			{
				"dhcp",
				"dhcp",
				map[string]string{
					"interface": section,
					"start":     "20",
					"limit":     "180",
					"leasetime": "1h",
				},
			},
		} {
			if err = session.call(ctx, "uci", "add", map[string]any{
				"config": entry.config,
				"type":   entry.kind,
				"name":   section,
				"values": entry.values,
			}, nil); err != nil {
				return messages.WrapCause(nil, err, "network.router_station", "station", field.Station(index))
			}
		}
	}
	seconds := 30
	if deadline, ok := ctx.Deadline(); ok {
		seconds = int(time.Until(deadline).Seconds())
	}
	if seconds < 10 {
		seconds = 10
	}
	applied = true
	if err = session.call(ctx, "uci", "apply", map[string]any{
		"rollback": true,
		"timeout":  seconds,
	}, nil); err != nil {
		return err
	}
	for index, team := range teams {
		if team == 0 {
			continue
		}
		expected := fmt.Sprintf("10.%d.%d.%d", team/100, team%100, config.GatewayHost)
		for {
			var status struct {
				Up        bool `json:"up"`
				Addresses []struct {
					Address string `json:"address"`
				} `json:"ipv4-address"`
			}
			err = session.call(ctx, fmt.Sprintf("network.interface.vlan%d", (index+1)*10), "status", map[string]any{}, &status)
			// netifd may not have created the interface after uci apply yet.
			if failure, ok := err.(*ubusError); ok && failure.status == ubusStatusNotFound {
				err = nil
			}
			if err != nil {
				return messages.WrapCause(nil, err, "network.router_vlan_down", "station", field.Station(index), "team", team)
			}
			found := false
			for _, address := range status.Addresses {
				if address.Address == expected {
					found = true
				}
			}
			if status.Up && found {
				break
			}
			if pause(ctx, 250*time.Millisecond) != nil {
				return messages.WrapCause(nil, ctx.Err(), "network.router_vlan_down", "station", field.Station(index), "team", team)
			}
		}
	}
	return session.call(ctx, "uci", "confirm", map[string]any{}, nil)
}
