//go:build linux

package state

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func collectPlatformSystemMetrics(st *metricSampleState, out *SystemMetrics, now time.Time) {
	if st.osPretty == "" {
		st.osPretty = readLinuxOSPretty()
	}
	if st.kernel == "" {
		if raw, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
			st.kernel = strings.TrimSpace(string(raw))
		}
	}
	out.OSPretty = st.osPretty
	out.Kernel = st.kernel

	// /proc/loadavg
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) >= 3 {
			out.Load1m, _ = strconv.ParseFloat(fields[0], 64)
			out.Load5m, _ = strconv.ParseFloat(fields[1], 64)
			out.Load15m, _ = strconv.ParseFloat(fields[2], 64)
		}
	}

	// /proc/uptime
	if raw, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) >= 1 {
			if sec, pErr := strconv.ParseFloat(fields[0], 64); pErr == nil && sec > 0 {
				out.HostUptimeSec = int64(sec)
			}
		}
	}

	// /proc/meminfo -> Host RAM & Swap
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		var memTot, memAvail, swapTot, swapFree int64
		for _, line := range strings.Split(string(raw), "\n") {
			f := strings.Fields(line)
			if len(f) < 2 {
				continue
			}
			v, _ := strconv.ParseInt(f[1], 10, 64)
			switch f[0] {
			case "MemTotal:":
				memTot = v / 1024
			case "MemAvailable:":
				memAvail = v / 1024
			case "SwapTotal:":
				swapTot = v / 1024
			case "SwapFree:":
				swapFree = v / 1024
			}
		}
		out.HostRAMTotMB = memTot
		if memTot >= memAvail && memTot > 0 {
			out.HostRAMUsedMB = memTot - memAvail
		}
		out.SwapTotalMB = swapTot
		if swapTot >= swapFree && swapTot > 0 {
			out.SwapUsedMB = swapTot - swapFree
		}
	}

	// /proc/stat delta -> CPU%
	if raw, err := os.ReadFile("/proc/stat"); err == nil {
		if nl := strings.IndexByte(string(raw), '\n'); nl > 0 {
			f := strings.Fields(string(raw)[:nl])
			if len(f) >= 5 && f[0] == "cpu" {
				var total, idle uint64
				for i := 1; i < len(f); i++ {
					v, _ := strconv.ParseUint(f[i], 10, 64)
					total += v
					if i == 4 || i == 5 { // idle + iowait
						idle += v
					}
				}
				if st.prevCPUTot > 0 && total > st.prevCPUTot {
					dTot := float64(total - st.prevCPUTot)
					dIdle := float64(idle - st.prevCPUIdle)
					pct := ((dTot - dIdle) / dTot) * 100.0
					if pct < 0 {
						pct = 0
					} else if pct > 100 {
						pct = 100
					}
					out.CPUPct = pct
				}
				st.prevCPUTot = total
				st.prevCPUIdle = idle
			}
		}
	}

	// /proc/net/dev delta -> aggregate non-loopback RX/TX bytes/sec
	if raw, err := os.ReadFile("/proc/net/dev"); err == nil {
		var rx, tx uint64
		for _, line := range strings.Split(string(raw), "\n") {
			colon := strings.IndexByte(line, ':')
			if colon <= 0 {
				continue
			}
			iface := strings.TrimSpace(line[:colon])
			if iface == "" || iface == "lo" {
				continue
			}
			f := strings.Fields(line[colon+1:])
			if len(f) >= 9 {
				r, _ := strconv.ParseUint(f[0], 10, 64)
				t, _ := strconv.ParseUint(f[8], 10, 64)
				rx += r
				tx += t
			}
		}
		if !st.prevAt.IsZero() {
			dt := now.Sub(st.prevAt).Seconds()
			if dt >= 0.2 {
				if rx >= st.prevNetRX {
					out.NetRXBPS = int64(float64(rx-st.prevNetRX) / dt)
				}
				if tx >= st.prevNetTX {
					out.NetTXBPS = int64(float64(tx-st.prevNetTX) / dt)
				}
			}
		}
		st.prevNetRX = rx
		st.prevNetTX = tx
		st.prevAt = now
	}

	// Open file descriptors & RLIMIT_NOFILE
	if entries, err := os.ReadDir("/proc/self/fd"); err == nil {
		out.FDOpen = len(entries)
	}
	var rl syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rl); err == nil {
		out.FDLimit = int64(rl.Cur)
	}
}

func readLinuxOSPretty() string {
	raw, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "Linux"
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			val := strings.TrimPrefix(line, "PRETTY_NAME=")
			return strings.Trim(strings.TrimSpace(val), `"`)
		}
	}
	return "Linux"
}
