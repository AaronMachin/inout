//go:build !darwin

package holder

import (
	"os"
	"strconv"
	"strings"
)

// processName is the name of pid's command, from /proc where there is one.
func processName(pid int) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// processCwd is pid's current folder, from /proc where there is one.
func processCwd(pid int) (string, error) {
	return os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd")
}
