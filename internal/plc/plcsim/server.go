package plcsim

import (
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/field"
)

const (
	functionReadDiscreteInputs   = 0x02
	functionReadHoldingRegisters = 0x03
	functionWriteMultipleCoils   = 0x0F
)

const inputBlockSize = 19

// Server simulates the field Modbus TCP interface.
type Server struct {
	mutex       sync.Mutex
	listener    net.Listener
	connections map[net.Conn]bool
	inputs      [inputBlockSize]bool
	coils       [2000]bool
	registers   [2000]uint16
	requests    uint64
	closed      bool
	done        chan struct{}
	latency     time.Duration
	hang        bool
	exception   byte
	workers     sync.WaitGroup
}

// Listen starts a simulator at the supplied TCP address.
func Listen(address string) (*Server, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	server := &Server{listener: listener, connections: map[net.Conn]bool{}, done: make(chan struct{})}
	for index := 13; index < inputBlockSize; index++ {
		server.inputs[index] = true
	}
	server.workers.Add(1)
	go server.accept()
	return server, nil
}

// Addr returns the listening address.
func (server *Server) Addr() net.Addr {
	return server.listener.Addr()
}

// Close closes connections and releases resources.
func (server *Server) Close() error {
	server.mutex.Lock()
	if !server.closed {
		close(server.done)
	}
	server.closed = true
	server.mutex.Unlock()
	err := server.listener.Close()
	server.CloseConnections()
	server.workers.Wait()
	return err
}

// CloseConnections disconnects all active clients.
func (server *Server) CloseConnections() {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	for connection := range server.connections {
		connection.Close()
	}
}

// SetHang controls whether responses are suppressed.
func (server *Server) SetHang(value bool) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	server.hang = value
}

// SetException sets a response exception code, or zero to disable it.
func (server *Server) SetException(value byte) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	server.exception = value
}

// SetFieldEStop sets the field emergency stop input.
func (server *Server) SetFieldEStop(value bool) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	server.inputs[0] = value
}

// SetEStop sets a station emergency stop input.
func (server *Server) SetEStop(station field.Station, value bool) {
	server.setStation(station, 1, 2, value)
}

// SetAStop sets a station autonomous stop input.
func (server *Server) SetAStop(station field.Station, value bool) {
	server.setStation(station, 2, 2, value)
}

// SetBoxHealthy sets a station control box health input.
func (server *Server) SetBoxHealthy(station field.Station, value bool) {
	server.setStation(station, 13, 1, value)
}

func (server *Server) setStation(station field.Station, offset, stride int, value bool) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	if station >= 0 && int(station) < field.NumStations {
		server.inputs[offset+stride*int(station)] = value
	}
}

// SetRegister sets a register if its address is in range.
func (server *Server) SetRegister(address int, value uint16) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	if address >= 0 && address < len(server.registers) {
		server.registers[address] = value
	}
}

// Coils returns a copy of coil values.
func (server *Server) Coils() []bool {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return append([]bool(nil), server.coils[:]...)
}

// Requests returns the number of received requests.
func (server *Server) Requests() uint64 {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return server.requests
}

func (server *Server) accept() {
	defer server.workers.Done()
	for {
		connection, err := server.listener.Accept()
		if err != nil {
			return
		}
		server.mutex.Lock()
		if server.closed {
			server.mutex.Unlock()
			connection.Close()
			return
		}
		server.connections[connection] = true
		server.mutex.Unlock()
		server.workers.Add(1)
		go server.serve(connection)
	}
}

func (server *Server) serve(connection net.Conn) {
	defer server.workers.Done()
	defer connection.Close()
	defer func() {
		server.mutex.Lock()
		delete(server.connections, connection)
		server.mutex.Unlock()
	}()
	for {
		header := make([]byte, 7)
		if _, err := io.ReadFull(connection, header); err != nil {
			return
		}
		length := int(binary.BigEndian.Uint16(header[4:]))
		if length < 2 || length > 254 || binary.BigEndian.Uint16(header[2:]) != 0 {
			return
		}
		pdu := make([]byte, length-1)
		if _, err := io.ReadFull(connection, pdu); err != nil {
			return
		}
		server.mutex.Lock()
		server.requests++
		hang := server.hang
		latency := server.latency
		response := server.response(pdu)
		server.mutex.Unlock()
		if hang {
			continue
		}
		timer := time.NewTimer(latency)
		select {
		case <-timer.C:
		case <-server.done:
			timer.Stop()
			return
		}
		binary.BigEndian.PutUint16(header[4:], uint16(len(response)+1))
		frame := append(header, response...)
		for len(frame) > 0 {
			count, err := connection.Write(frame)
			if err != nil || count == 0 {
				return
			}
			frame = frame[count:]
		}
	}
}

func (server *Server) response(pdu []byte) []byte {
	function := pdu[0]
	exception := func(code byte) []byte {
		return []byte{function | 128, code}
	}
	if server.exception != 0 {
		return exception(server.exception)
	}
	if len(pdu) < 5 {
		return exception(3)
	}
	address := int(binary.BigEndian.Uint16(pdu[1:]))
	count := int(binary.BigEndian.Uint16(pdu[3:]))
	if count == 0 {
		return exception(3)
	}
	switch function {
	case functionReadDiscreteInputs:
		if len(pdu) != 5 || count > 2000 {
			return exception(3)
		}
		if address+count > len(server.inputs) {
			return exception(2)
		}
		response := make([]byte, 2+(count+7)/8)
		response[0] = function
		response[1] = byte(len(response) - 2)
		for index := 0; index < count; index++ {
			if server.inputs[address+index] {
				response[2+index/8] |= 1 << uint(index%8)
			}
		}
		return response
	case functionReadHoldingRegisters:
		if len(pdu) != 5 || count > 125 {
			return exception(3)
		}
		if address+count > len(server.registers) {
			return exception(2)
		}
		response := make([]byte, 2+count*2)
		response[0] = function
		response[1] = byte(count * 2)
		for index := 0; index < count; index++ {
			binary.BigEndian.PutUint16(response[2+index*2:], server.registers[address+index])
		}
		return response
	case functionWriteMultipleCoils:
		if count > 1968 || len(pdu) != 6+(count+7)/8 || int(pdu[5]) != (count+7)/8 {
			return exception(3)
		}
		if address+count > len(server.coils) {
			return exception(2)
		}
		for index := 0; index < count; index++ {
			server.coils[address+index] = pdu[6+index/8]&(1<<uint(index%8)) != 0
		}
		return append([]byte(nil), pdu[:5]...)
	default:
		return exception(1)
	}
}
