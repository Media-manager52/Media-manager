package ops

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedactHidesSecretsButKeepsIDs(t *testing.T) {
	line := Redact(`GET /9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08/manifest.json apikey=abc123 token: "s3cr3t" Authorization=Bearer xyz https://user:pw@host/x workflow=0190a1b2-0000-7000-8000-000000000001`)
	for _, leak := range []string{"9f86d081884c", "abc123", "s3cr3t", "xyz", "pw@"} {
		if strings.Contains(line, leak) {
			t.Fatalf("leaked %q in %s", leak, line)
		}
	}
	if !strings.Contains(line, "0190a1b2-0000-7000-8000-000000000001") {
		t.Fatalf("uuid hidden: %s", line)
	}
}

func TestRingKeepsNewestLinesFiltered(t *testing.T) {
	ring := NewLogRing(3)
	w := ring.Writer()
	for _, line := range []string{"INFO one", "INFO two", "INFO three", "INFO four", "WARN careful"} {
		_, _ = w.Write([]byte("2026/12/14 15:00:00 " + line + "\n"))
	}
	recent := ring.Recent(10, slog.LevelInfo, "")
	if len(recent) != 3 || recent[0].Message != "careful" || recent[2].Message != "three" {
		t.Fatalf("recent = %+v", recent)
	}
	if warn := ring.Recent(10, slog.LevelWarn, ""); len(warn) != 1 {
		t.Fatalf("warn = %+v", warn)
	}
	if found := ring.Recent(10, slog.LevelInfo, "FOUR"); len(found) != 1 {
		t.Fatalf("search = %+v", found)
	}
}

func TestSamplerReadsProcAndDisks(t *testing.T) {
	proc := t.TempDir()
	write := func(name, body string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(proc, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(proc, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("loadavg", "1.50 0.75 0.50 1/100 123\n")
	write("uptime", "7200.0 100.0\n")
	write("meminfo", "MemTotal:       32000000 kB\nMemAvailable:   16000000 kB\n")
	write("stat", "cpu  100 0 100 700 100 0 0 0 0 0\ncpu0 1 0 0 0 0\ncpu1 1 0 0 0 0\n")
	write("net/dev", "Inter-|   Receive\n face |bytes\n    lo: 999 0 0 0 0 0 0 0 999 0 0 0 0 0 0 0\n  eth0: 1000 0 0 0 0 0 0 0 2000 0 0 0 0 0 0 0\n")
	sampler := &Sampler{Proc: proc, Disks: []Disk{{Label: "Data", Path: proc}, {Label: "Film", Path: filepath.Join(proc, "net")}}}
	host := sampler.Read()
	if host.CPUs != 2 || host.Load1 != 1.5 || host.MemTotal != 32000000*1024 || host.NetRxBytes != 1000 || host.NetTxBytes != 2000 || host.UptimeHours != 2 || host.CPUPercent != nil {
		t.Fatalf("host = %+v", host)
	}
	if len(host.Disks) != 1 || host.Disks[0].Total == 0 || host.Disks[0].Label != "Data, film" {
		t.Fatalf("disks = %+v", host.Disks)
	}
	write("stat", "cpu  300 0 100 800 100 0 0 0 0 0\n")
	if second := sampler.Read(); second.CPUPercent == nil || int(*second.CPUPercent) != 66 {
		t.Fatalf("cpu = %v", second.CPUPercent)
	}
}

func TestRingWriterParsesStandardLogLines(t *testing.T) {
	ring := NewLogRing(10)
	w := ring.Writer()
	_, _ = w.Write([]byte("2026/12/14 15:07:21 WARN slow indexer apikey=abc\n2026/12/14 15:07:22 plain log line"))
	_, _ = w.Write([]byte("\n"))
	recent := ring.Recent(10, slog.LevelDebug, "")
	if len(recent) != 2 || recent[1].Level != "WARN" || recent[1].Message != "slow indexer apikey=…" || recent[0].Level != "INFO" || recent[0].Message != "plain log line" {
		t.Fatalf("recent = %+v", recent)
	}
}
