package deploy

import (
	"os/exec"
	"runtime"
	"strings"
)

// keychain reads a password saved in the macOS Keychain under "uploy:<host>".
func keychain(host, user string) (string, bool) {
	if runtime.GOOS != "darwin" {
		return "", false
	}
	out, err := exec.Command("security", "find-generic-password", "-s", "uploy:"+host, "-a", user, "-w").Output()
	return strings.TrimRight(string(out), "\n"), err == nil
}
