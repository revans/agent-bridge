package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const maxAncestorHops = 32

// procStat returns the fields of /proc/<pid>/stat after the command name, so
// index 0 is the state (field 3) and index 1 the parent pid (field 4). A command
// name may hold spaces and parentheses, so the split is after the last ")".
func procStat(pid int) []string {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return nil
	}
	s := string(raw)
	end := strings.LastIndex(s, ")")
	if end < 0 {
		return nil
	}
	return strings.Fields(s[end+1:])
}

// pidStart is the process start time in clock ticks, or 0 when the process is
// gone. Paired with the pid it tells a reused pid from the original process.
func pidStart(pid int) uint64 {
	f := procStat(pid)
	if len(f) < 20 {
		return 0
	}
	n, err := strconv.ParseUint(f[19], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func parentPID(pid int) int {
	f := procStat(pid)
	if len(f) < 2 {
		return 0
	}
	n, err := strconv.Atoi(f[1])
	if err != nil {
		return 0
	}
	return n
}

// exeBase is the executable's file name for pid, or "" when it cannot be read.
func exeBase(pid int) string {
	link, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return ""
	}
	return filepath.Base(link)
}

// findAncestor walks from start up the process tree, including start, and returns
// the first pid whose executable is called name. It returns 0 when none matches.
func findAncestor(start int, name string) int {
	pid := start
	for hops := 0; hops < maxAncestorHops && pid > 1; hops++ {
		if exeBase(pid) == name {
			return pid
		}
		pid = parentPID(pid)
	}
	return 0
}

// processAlive reports whether pid exists. A permission error still means it exists.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

// nsOf is the PID namespace of pid, such as "pid:[4026531836]", or "" when it cannot
// be read. Two processes share pids only when this value is the same.
func nsOf(pid int) string {
	link, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/ns/pid")
	if err != nil {
		return ""
	}
	return link
}

func ownPIDNS() string { return nsOf(os.Getpid()) }
