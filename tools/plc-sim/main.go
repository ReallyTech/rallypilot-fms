package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/penguin04172/rallypilot-fms/internal/field"
	"github.com/penguin04172/rallypilot-fms/internal/plc/plcsim"
	"github.com/penguin04172/rallypilot-fms/internal/simcontrol"
)

func main() {
	address := flag.String("addr", "127.0.0.1:5020", "listen address")
	registers := flag.String("registers", "red_hub_count=0,blue_hub_count=1", "comma-separated name=address mappings")
	control := flag.String("control", "", "Optional control address")
	controlAny := flag.Bool("control-any", false, "Allow non-loopback controls")
	coils := flag.String("coils", "red_hub_motor=16,blue_hub_motor=17,red_hub_light=18,blue_hub_light=19", "Named coils")
	flag.Parse()
	mapping := map[string]int{}
	for _, entry := range strings.Split(*registers, ",") {
		parts := strings.Split(entry, "=")
		if len(parts) != 2 {
			fmt.Fprintln(os.Stderr, "register settings are not valid")
			return
		}
		number, err := strconv.Atoi(parts[1])
		if err != nil || number < 0 || number > 1999 {
			fmt.Fprintln(os.Stderr, "register address is not valid")
			return
		}
		mapping[parts[0]] = number
	}
	server, err := plcsim.Listen(*address)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	defer server.Close()
	coilNames := map[string]int{}
	for _, entry := range strings.Split(*coils, ",") {
		parts := strings.Split(entry, "=")
		if len(parts) != 2 {
			return
		}
		address, err := strconv.Atoi(parts[1])
		if err != nil || address < 0 || address >= 2000 {
			return
		}
		coilNames[parts[0]] = address
	}
	if _, err := simcontrol.Start(*control, *controlAny, server.ControlHandler(mapping, coilNames)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	fmt.Println("PLC simulator:", server.Addr())
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		words := strings.Fields(scanner.Text())
		if len(words) == 0 {
			continue
		}
		if words[0] == "quit" {
			return
		}
		if words[0] == "coils" {
			values := server.Coils()
			for index, value := range values {
				if value {
					fmt.Printf("%d ", index)
				}
			}
			fmt.Println()
			continue
		}
		if len(words) == 2 && words[0] == "hang" {
			server.SetHang(words[1] == "on")
			continue
		}
		if len(words) != 3 {
			fmt.Println("command is not valid")
			continue
		}
		value := words[2] == "on"
		if words[0] == "reg" {
			number, err := strconv.ParseUint(words[2], 10, 16)
			address, ok := mapping[words[1]]
			if err != nil || !ok {
				fmt.Println("register name or value is not valid")
				continue
			}
			server.SetRegister(address, uint16(number))
			continue
		}
		if words[0] == "estop" && words[1] == "field" {
			server.SetFieldEStop(value)
			continue
		}
		station, err := field.ParseStation(words[1])
		if err != nil {
			fmt.Println("station is not valid")
			continue
		}
		switch words[0] {
		case "estop":
			server.SetEStop(station, value)
		case "astop":
			server.SetAStop(station, value)
		case "box":
			server.SetBoxHealthy(station, value)
		default:
			fmt.Println("unknown command")
		}
	}
}
