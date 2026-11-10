//go:build !windows

package power

import "context"

// Field laptops run Windows; servers elsewhere do not sleep.
func keepAwake(context.Context) bool { return false }
