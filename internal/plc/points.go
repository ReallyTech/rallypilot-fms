package plc

import (
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"net"
	"strconv"
	"strings"
	"time"
)

// NamedPoint associates a name with a zero-based address.
type NamedPoint struct {
	Name    string `json:"name"`
	Address int    `json:"address"`
}

// Config defines connection, timing, and season points.
type Config struct {
	Enabled         bool
	Address         string
	UnitID          int
	SeasonCoils     []NamedPoint
	SeasonRegisters []NamedPoint
	Period          time.Duration
	Timeout         time.Duration
}

func normalize(config Config) (Config, error) {
	if config.UnitID == 0 {
		config.UnitID = 1
	}
	if config.Period == 0 {
		config.Period = 100 * time.Millisecond
	}
	if config.Timeout == 0 {
		config.Timeout = 300 * time.Millisecond
	}
	if config.UnitID < 0 || config.UnitID > 247 {
		return config, messages.Wrap(nil, "plc.unit_id")
	}
	if config.Period < 0 || config.Timeout < 0 {
		return config, messages.Wrap(nil, "plc.period")
	}
	if config.Enabled && config.Address == "" {
		return config, messages.Wrap(nil, "plc.address_required")
	}
	if config.Address != "" {
		if _, _, err := net.SplitHostPort(config.Address); err != nil {
			host := strings.Trim(config.Address, "[]")
			if strings.Contains(host, ":") && net.ParseIP(host) == nil {
				return config, messages.Wrap(nil, "plc.address_format")
			}
			config.Address = net.JoinHostPort(host, "502")
		}
	}
	if config.Address != "" {
		host, port, err := net.SplitHostPort(config.Address)
		number, parseErr := strconv.Atoi(port)
		if err != nil || host == "" || parseErr != nil || number < 1 || number > 65535 {
			return config, messages.Wrap(nil, "plc.port_or_host")
		}
	}
	names := map[string]bool{}
	for area, points := range [][]NamedPoint{config.SeasonCoils, config.SeasonRegisters} {
		addresses := map[int]bool{}
		minimumAddress, maximumAddress := 2000, 0
		for _, point := range points {
			minimum := 0
			if area == 0 {
				minimum = coreCoilCount
			}
			if strings.TrimSpace(point.Name) == "" || names[point.Name] {
				return config, messages.Wrap(nil, "plc.point_name", "point", point.Name)
			}
			if point.Address < minimum || point.Address > 1999 || addresses[point.Address] {
				return config, messages.Wrap(nil, "plc.point_address", "point", point.Name)
			}
			names[point.Name] = true
			addresses[point.Address] = true
			if point.Address < minimumAddress {
				minimumAddress = point.Address
			}
			if point.Address > maximumAddress {
				maximumAddress = point.Address
			}
		}
		if area == 0 && maximumAddress >= 1968 || area == 1 && maximumAddress-minimumAddress >= 125 {
			return config, messages.Wrap(nil, "plc.block_too_large")
		}
	}
	config.SeasonCoils = append([]NamedPoint(nil), config.SeasonCoils...)
	config.SeasonRegisters = append([]NamedPoint(nil), config.SeasonRegisters...)
	return config, nil
}
