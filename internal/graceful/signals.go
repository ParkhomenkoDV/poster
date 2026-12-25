package graceful

import (
	"os"
	"syscall"
)

var DefaultSignals = [...]os.Signal{syscall.SIGINT, syscall.SIGTERM}
