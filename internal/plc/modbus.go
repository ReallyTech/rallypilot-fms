package plc

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

const (
	functionReadDiscreteInputs   = 0x02
	functionReadHoldingRegisters = 0x03
	functionWriteMultipleCoils   = 0x0F
)

var exceptionNames = map[byte]string{
	1:  "illegal function",
	2:  "illegal data address",
	3:  "illegal data value",
	4:  "server device failure",
	5:  "acknowledge",
	6:  "server device busy",
	8:  "memory parity error",
	10: "gateway path unavailable",
	11: "gateway target failed to respond",
}

// Client serializes Modbus TCP requests.
type Client struct {
	mutex       sync.Mutex
	connection  net.Conn
	transaction uint16
	unit        byte
	timeout     time.Duration
}

// NewClient creates a Modbus TCP client.
func NewClient(connection net.Conn, unit byte, timeout time.Duration) *Client {
	return &Client{connection: connection, unit: unit, timeout: timeout}
}

// Close closes connections and releases resources.
func (client *Client) Close() error {
	return client.connection.Close()
}

func (client *Client) request(pdu []byte) (response []byte, err error) {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	defer func() {
		if err != nil {
			client.Close()
		}
	}()
	client.transaction++
	frame := make([]byte, 7+len(pdu))
	binary.BigEndian.PutUint16(frame, client.transaction)
	binary.BigEndian.PutUint16(frame[4:], uint16(len(pdu)+1))
	frame[6] = client.unit
	copy(frame[7:], pdu)
	if err = client.connection.SetDeadline(time.Now().Add(client.timeout)); err != nil {
		return nil, err
	}
	for len(frame) > 0 {
		var count int
		count, err = client.connection.Write(frame)
		if err != nil {
			return nil, err
		}
		if count == 0 {
			return nil, io.ErrShortWrite
		}
		frame = frame[count:]
	}
	header := make([]byte, 7)
	if _, err = io.ReadFull(client.connection, header); err != nil {
		return nil, err
	}
	length := int(binary.BigEndian.Uint16(header[4:]))
	if binary.BigEndian.Uint16(header) != client.transaction ||
		binary.BigEndian.Uint16(header[2:]) != 0 ||
		header[6] != client.unit || length < 2 || length > 254 {
		return nil, fmt.Errorf("invalid MBAP header or transaction ID")
	}
	response = make([]byte, length-1)
	if _, err = io.ReadFull(client.connection, response); err != nil {
		return nil, err
	}
	if response[0] == pdu[0]|0x80 && len(response) == 2 {
		return nil, fmt.Errorf("Modbus exception %d: %s", response[1], exceptionNames[response[1]])
	}
	if response[0] != pdu[0] {
		return nil, fmt.Errorf("unexpected function code")
	}
	return response, nil
}

func readPDU(function byte, address, count int) []byte {
	pdu := make([]byte, 5)
	pdu[0] = function
	binary.BigEndian.PutUint16(pdu[1:], uint16(address))
	binary.BigEndian.PutUint16(pdu[3:], uint16(count))
	return pdu
}

func (client *Client) read(function byte, address, count int) ([]byte, error) {
	response, err := client.request(readPDU(function, address, count))
	if err != nil {
		return nil, err
	}
	expected := (count + 7) / 8
	if function == functionReadHoldingRegisters {
		expected = count * 2
	}
	if len(response) != expected+2 || int(response[1]) != expected {
		client.Close()
		return nil, fmt.Errorf("invalid read response length")
	}
	return response[2:], nil
}

// ReadDiscreteInputs reads a contiguous block of discrete inputs.
func (client *Client) ReadDiscreteInputs(address, count int) ([]bool, error) {
	if address < 0 || address+count > 65536 || count < 1 || count > 2000 {
		return nil, fmt.Errorf("invalid discrete input range")
	}
	data, err := client.read(functionReadDiscreteInputs, address, count)
	if err != nil {
		return nil, err
	}
	values := make([]bool, count)
	for index := range values {
		values[index] = data[index/8]&(1<<uint(index%8)) != 0
	}
	return values, nil
}

// ReadHoldingRegisters reads a contiguous block of holding registers.
func (client *Client) ReadHoldingRegisters(address, count int) ([]uint16, error) {
	if address < 0 || address+count > 65536 || count < 1 || count > 125 {
		return nil, fmt.Errorf("invalid register range")
	}
	data, err := client.read(functionReadHoldingRegisters, address, count)
	if err != nil {
		return nil, err
	}
	values := make([]uint16, count)
	for index := range values {
		values[index] = binary.BigEndian.Uint16(data[index*2:])
	}
	return values, nil
}

// WriteMultipleCoils writes a contiguous block of coils.
func (client *Client) WriteMultipleCoils(address int, values []bool) error {
	if address < 0 || address+len(values) > 65536 || len(values) < 1 || len(values) > 1968 {
		return fmt.Errorf("invalid coil range")
	}
	pdu := append(readPDU(functionWriteMultipleCoils, address, len(values)), byte((len(values)+7)/8))
	pdu = append(pdu, make([]byte, (len(values)+7)/8)...)
	for index, value := range values {
		if value {
			pdu[6+index/8] |= 1 << uint(index%8)
		}
	}
	response, err := client.request(pdu)
	if err != nil {
		return err
	}
	if len(response) != 5 || string(response) != string(pdu[:5]) {
		client.Close()
		return fmt.Errorf("invalid write echo")
	}
	return nil
}
