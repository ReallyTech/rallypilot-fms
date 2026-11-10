package power

import (
	"context"
	"runtime"
	"syscall"
)

// Flags for SetThreadExecutionState.
const (
	executionContinuous     = 0x80000000
	executionSystemRequired = 0x00000001
)

var setThreadExecutionState = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// keepAwake holds the request on one locked thread, since Windows ties it to
// the thread that made it, and clears it when ctx ends.
func keepAwake(ctx context.Context) bool {
	if err := setThreadExecutionState.Find(); err != nil {
		return false
	}
	started := make(chan bool)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		previous, _, _ := setThreadExecutionState.Call(executionContinuous | executionSystemRequired)
		started <- previous != 0
		<-ctx.Done()
		setThreadExecutionState.Call(executionContinuous)
	}()
	return <-started
}
