package xlxd

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// clockTicks is the kernel's USER_HZ, used by /proc/<pid>/stat start
// times. It is 100 on every Linux architecture Debian ships.
const clockTicks = 100

// StartTime returns when the xlxd process named in pidPath started, by
// reading /proc. It returns false if xlxd isn't running.
func StartTime(pidPath string) (time.Time, bool) {
	b, err := os.ReadFile(pidPath)
	if err != nil {
		return time.Time{}, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return time.Time{}, false
	}
	t, err := procStartTime("/proc", pid)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func procStartTime(proc string, pid int) (time.Time, error) {
	stat, err := os.ReadFile(fmt.Sprintf("%s/%d/stat", proc, pid))
	if err != nil {
		return time.Time{}, err
	}
	// "pid (comm) state ppid ...": comm may contain spaces, so split
	// after its closing parenthesis.
	i := bytes.LastIndexByte(stat, ')')
	if i < 0 {
		return time.Time{}, fmt.Errorf("bad stat for %d", pid)
	}
	comm := string(stat[bytes.IndexByte(stat, '(')+1 : i])
	if comm != "xlxd" {
		return time.Time{}, fmt.Errorf("pid %d is %q, not xlxd", pid, comm)
	}
	f := strings.Fields(string(stat[i+1:]))
	// fields after comm start at "state" (field 3); starttime is field 22
	if len(f) < 20 {
		return time.Time{}, fmt.Errorf("short stat for %d", pid)
	}
	ticks, err := strconv.ParseInt(f[19], 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	boot, err := bootTime(proc)
	if err != nil {
		return time.Time{}, err
	}
	return boot.Add(time.Duration(ticks) * time.Second / clockTicks), nil
}

func bootTime(proc string) (time.Time, error) {
	b, err := os.ReadFile(proc + "/stat")
	if err != nil {
		return time.Time{}, err
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "btime "); ok {
			n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil {
				return time.Time{}, err
			}
			return time.Unix(n, 0), nil
		}
	}
	return time.Time{}, fmt.Errorf("no btime in %s/stat", proc)
}
