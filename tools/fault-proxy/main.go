// Command fault-proxy forwards device traffic with rehearsal faults.
// TCP lossPercent has no effect; use latency to model TCP network impairment.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/simcontrol"
)

type proxy struct {
	mutex                        sync.Mutex
	mode                         string
	latency                      time.Duration
	loss                         float64
	connections                  map[net.Conn]bool
	bytesToTarget, bytesToClient uint64
	random                       *rand.Rand
}

func newProxy() *proxy {
	return &proxy{mode: "pass", connections: map[net.Conn]bool{}, random: rand.New(rand.NewSource(1))}
}
func (device *proxy) handler() http.Handler {
	state := func() any {
		device.mutex.Lock()
		defer device.mutex.Unlock()
		return map[string]any{"mode": device.mode, "latencyMs": device.latency.Milliseconds(), "lossPercent": device.loss, "openConnections": len(device.connections), "bytesToTarget": device.bytesToTarget, "bytesToClient": device.bytesToClient}
	}
	reset := func() {
		device.mutex.Lock()
		defer device.mutex.Unlock()
		device.mode = "pass"
		device.latency = 0
		device.loss = 0
	}
	return simcontrol.Handler(state, func(body json.RawMessage) error {
		var fault struct {
			Mode        *string
			LatencyMs   *int
			LossPercent *float64
		}
		if err := simcontrol.Parse(body, &fault); err != nil {
			return err
		}
		if fault.Mode != nil {
			switch *fault.Mode {
			case "pass", "refuse", "blackhole", "reset":
			default:
				return fmt.Errorf("invalid mode")
			}
		}
		if fault.LatencyMs != nil && *fault.LatencyMs < 0 {
			return fmt.Errorf("latencyMs must be nonnegative")
		}
		if fault.LossPercent != nil && (*fault.LossPercent < 0 || *fault.LossPercent > 100) {
			return fmt.Errorf("lossPercent must be between 0 and 100")
		}
		device.mutex.Lock()
		defer device.mutex.Unlock()
		if fault.Mode != nil {
			device.mode = *fault.Mode
			if device.mode == "reset" {
				for connection := range device.connections {
					connection.Close()
					delete(device.connections, connection)
				}
				device.mode = "pass"
			}
		}
		if fault.LatencyMs != nil {
			device.latency = time.Duration(*fault.LatencyMs) * time.Millisecond
		}
		if fault.LossPercent != nil {
			device.loss = *fault.LossPercent
		}
		return nil
	}, reset)
}
func (device *proxy) forward(destination, source net.Conn, toTarget bool, udp bool) {
	buffer := make([]byte, 65535)
	for {
		count, err := source.Read(buffer)
		if err != nil {
			return
		}
		device.mutex.Lock()
		mode, latency := device.mode, device.latency
		drop := udp && device.random.Float64()*100 < device.loss
		device.mutex.Unlock()
		if mode == "blackhole" || mode == "refuse" || drop {
			continue
		}
		time.Sleep(latency)
		written, err := destination.Write(buffer[:count])
		device.mutex.Lock()
		if toTarget {
			device.bytesToTarget += uint64(written)
		} else {
			device.bytesToClient += uint64(written)
		}
		device.mutex.Unlock()
		if err != nil {
			return
		}
	}
}
func (device *proxy) serveTCP(listener net.Listener, target string) {
	for {
		client, err := listener.Accept()
		if err != nil {
			return
		}
		device.mutex.Lock()
		refuse := device.mode == "refuse"
		device.connections[client] = true
		device.mutex.Unlock()
		go func() {
			defer client.Close()
			defer func() {
				device.mutex.Lock()
				delete(device.connections, client)
				device.mutex.Unlock()
			}()
			if refuse {
				return
			}
			upstream, err := net.DialTimeout("tcp", target, 5*time.Second)
			if err != nil {
				return
			}
			defer upstream.Close()
			done := make(chan struct{})
			go func() {
				device.forward(client, upstream, false, false)
				client.Close()
				close(done)
			}()
			device.forward(upstream, client, true, false)
			upstream.Close()
			<-done
		}()
	}
}

// Each UDP client owns an upstream socket so concurrent clients receive their own replies.
func (device *proxy) serveUDP(listener *net.UDPConn, target string) {
	clients := map[string]net.Conn{}
	defer func() {
		for _, connection := range clients {
			connection.Close()
		}
	}()
	buffer := make([]byte, 65535)
	for {
		count, address, err := listener.ReadFromUDP(buffer)
		if err != nil {
			return
		}
		device.mutex.Lock()
		drop := device.mode == "blackhole" || device.mode == "refuse" || device.random.Float64()*100 < device.loss
		latency := device.latency
		device.mutex.Unlock()
		if drop {
			continue
		}
		upstream := clients[address.String()]
		if upstream != nil {
			device.mutex.Lock()
			active := device.connections[upstream]
			device.mutex.Unlock()
			if !active {
				delete(clients, address.String())
				upstream = nil
			}
		}
		if upstream == nil {
			upstream, err = net.Dial("udp", target)
			if err != nil {
				continue
			}
			clients[address.String()] = upstream
			device.mutex.Lock()
			device.connections[upstream] = true
			device.mutex.Unlock()
			go func(connection net.Conn, client *net.UDPAddr) {
				defer func() {
					device.mutex.Lock()
					delete(device.connections, connection)
					device.mutex.Unlock()
				}()
				reply := make([]byte, 65535)
				for {
					count, err := connection.Read(reply)
					if err != nil {
						return
					}
					device.mutex.Lock()
					drop := device.mode != "pass" || device.random.Float64()*100 < device.loss
					latency := device.latency
					device.mutex.Unlock()
					if drop {
						continue
					}
					time.Sleep(latency)
					written, _ := listener.WriteToUDP(reply[:count], client)
					device.mutex.Lock()
					device.bytesToClient += uint64(written)
					device.mutex.Unlock()
				}
			}(upstream, address)
		}
		time.Sleep(latency)
		written, err := upstream.Write(buffer[:count])
		if err != nil {
			delete(clients, address.String())
			upstream.Close()
		}
		device.mutex.Lock()
		device.bytesToTarget += uint64(written)
		device.mutex.Unlock()
	}
}
func main() {
	listen := flag.String("listen", "127.0.0.1:15020", "Device listen address")
	target := flag.String("target", "127.0.0.1:5020", "Upstream device address")
	udp := flag.Bool("udp", false, "Forward UDP datagrams")
	control := flag.String("control", "", "Optional control address")
	controlAny := flag.Bool("control-any", false, "Allow non-loopback controls")
	flag.Parse()
	device := newProxy()
	if _, err := simcontrol.Start(*control, *controlAny, device.handler()); err != nil {
		log.Fatal(err)
	}
	if *udp {
		address, err := net.ResolveUDPAddr("udp", *listen)
		if err != nil {
			log.Fatal(err)
		}
		listener, err := net.ListenUDP("udp", address)
		if err != nil {
			log.Fatal(err)
		}
		defer listener.Close()
		device.serveUDP(listener, *target)
	} else {
		listener, err := net.Listen("tcp", *listen)
		if err != nil {
			log.Fatal(err)
		}
		defer listener.Close()
		device.serveTCP(listener, *target)
	}
}
