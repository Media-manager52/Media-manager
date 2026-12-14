package ops

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Host is a snapshot of the server's resource use.
type Host struct {
	At          time.Time `json:"at"`
	CPUs        int       `json:"cpus"`
	CPUPercent  *float64  `json:"cpu_percent,omitempty"`
	Load1       float64   `json:"load1"`
	Load5       float64   `json:"load5"`
	MemTotal    uint64    `json:"mem_total_bytes"`
	MemAvail    uint64    `json:"mem_available_bytes"`
	Disks       []Disk    `json:"disks"`
	NetRxBytes  uint64    `json:"net_rx_bytes"`
	NetTxBytes  uint64    `json:"net_tx_bytes"`
	UptimeHours float64   `json:"uptime_hours"`
}

// Disk is free space on one folder Media Manager uses.
type Disk struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	Total uint64 `json:"total_bytes"`
	Free  uint64 `json:"free_bytes"`
}

// Sampler reads /proc; it remembers the last CPU sample so each reading can
// say how busy the CPUs were since the one before.
type Sampler struct {
	Proc  string // "/proc"
	Disks []Disk // Label and Path filled in
	mu    sync.Mutex
	last  [2]uint64 // busy, total jiffies
}

// Read takes a snapshot. Missing files leave their fields at zero.
func (s *Sampler) Read() Host {
	host := Host{At: time.Now().UTC(), Disks: []Disk{}}
	proc := s.Proc
	if proc == "" {
		proc = "/proc"
	}
	if fields := strings.Fields(readFile(proc + "/loadavg")); len(fields) >= 2 {
		host.Load1, _ = strconv.ParseFloat(fields[0], 64)
		host.Load5, _ = strconv.ParseFloat(fields[1], 64)
	}
	if fields := strings.Fields(readFile(proc + "/uptime")); len(fields) >= 1 {
		seconds, _ := strconv.ParseFloat(fields[0], 64)
		host.UptimeHours = seconds / 3600
	}
	for _, line := range lines(proc + "/meminfo") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		value, _ := strconv.ParseUint(fields[1], 10, 64)
		switch fields[0] {
		case "MemTotal:":
			host.MemTotal = value * 1024
		case "MemAvailable:":
			host.MemAvail = value * 1024
		}
	}
	for _, line := range lines(proc + "/stat") {
		if strings.HasPrefix(line, "cpu") && !strings.HasPrefix(line, "cpu ") {
			host.CPUs++
			continue
		}
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		var total, idle uint64
		for i, field := range strings.Fields(line)[1:] {
			value, _ := strconv.ParseUint(field, 10, 64)
			total += value
			if i == 3 || i == 4 { // idle, iowait
				idle += value
			}
		}
		busy := total - idle
		s.mu.Lock()
		if s.last[1] != 0 && total > s.last[1] {
			percent := float64(busy-s.last[0]) / float64(total-s.last[1]) * 100
			host.CPUPercent = &percent
		}
		s.last = [2]uint64{busy, total}
		s.mu.Unlock()
	}
	for _, line := range lines(proc + "/net/dev") {
		name, rest, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) == "lo" {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 9 {
			continue
		}
		rx, _ := strconv.ParseUint(fields[0], 10, 64)
		tx, _ := strconv.ParseUint(fields[8], 10, 64)
		host.NetRxBytes += rx
		host.NetTxBytes += tx
	}
	// Folders on the same disk are one meter, named after all of them.
	seen := map[syscall.Fsid]int{}
	for _, disk := range s.Disks {
		var stat syscall.Statfs_t
		if syscall.Statfs(disk.Path, &stat) != nil {
			continue
		}
		if at, ok := seen[stat.Fsid]; ok {
			host.Disks[at].Label += ", " + strings.ToLower(disk.Label[:1]) + disk.Label[1:]
			continue
		}
		disk.Total = stat.Blocks * uint64(stat.Bsize)
		disk.Free = stat.Bavail * uint64(stat.Bsize)
		seen[stat.Fsid] = len(host.Disks)
		host.Disks = append(host.Disks, disk)
	}
	return host
}

func readFile(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(raw)
}

func lines(path string) []string {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	var out []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		out = append(out, scanner.Text())
	}
	return out
}
