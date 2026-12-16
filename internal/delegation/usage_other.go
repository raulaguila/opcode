//go:build !linux

package delegation

import "os"

func peakRSS(*os.ProcessState) int64 { return 0 }
