// Package power keeps the FMS host awake while the FMS runs.
package power

import "context"

// KeepAwake asks the operating system not to sleep until ctx ends. The screen
// may still turn off. It reports whether the request was made; on systems
// without support it does nothing.
func KeepAwake(ctx context.Context) bool {
	return keepAwake(ctx)
}
