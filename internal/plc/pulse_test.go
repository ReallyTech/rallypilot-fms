package plc

import (
	"github.com/penguin04172/rallypilot-fms/internal/field"

	"net"
	"testing"
	"time"

	"github.com/penguin04172/rallypilot-fms/internal/plc/plcsim"
)

// Drive cycles directly so scheduling cannot hide a pulse that is too long.
func TestResetExactlyFiveWrites(t *testing.T) {
	server, err := plcsim.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	connection, err := net.Dial("tcp", server.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(connection, 1, time.Second)
	defer client.Close()
	config, _ := normalize(Config{})
	driver := New(config, nil)
	for attempt := 0; attempt < 2; attempt++ {
		driver.SetOutputs(field.PLCOutputs{})
		driver.SetOutputs(field.PLCOutputs{MatchReset: true})
		for index := 0; index < 7; index++ {
			if _, err := driver.cycle(client, config, index%2 == 0); err != nil {
				t.Fatal(err)
			}
			if server.Coils()[1] != (index < 5) {
				t.Fatalf("cycle %d reset %v", index, server.Coils()[1])
			}
			// Repeated true levels must not retrigger the pulse.
			driver.SetOutputs(field.PLCOutputs{MatchReset: true})
		}
	}
}
