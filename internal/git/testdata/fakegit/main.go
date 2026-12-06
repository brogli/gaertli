// Command fakegit stands in for the system git in tests. Its first argument
// selects a mode; environment variables control the rest:
//
//   - "env": dumps its environment, one "KEY=VALUE" per line.
//   - "argv": echoes the remaining args, one per line.
//   - "log" with FAKEGIT_STREAM_FILE set: copies that file's
//     0x00-terminated records to stdout one at a time, sleeping
//     FAKEGIT_STREAM_DELAY_MS between each, so a test can point Runner.Git
//     at fakegit for a whole session while only the log call streams. Once
//     the last record is written it creates FAKEGIT_STREAM_DONE_FILE (if set).
//     A log call with --stdin instead prints, in stdin's order, the record
//     of each hash stdin lists, as git log --no-walk=unsorted --stdin does.
//   - FAKEGIT_STDERR_FILE set (any argv): copies that file's \r/\n-terminated
//     records to stderr one at a time, sleeping FAKEGIT_STDERR_DELAY_MS
//     between each — the stderr counterpart of FAKEGIT_STREAM_FILE, for
//     Runner.StreamErr.
//   - otherwise: while sleeping FAKEGIT_SLEEP_MS (if set), touches
//     FAKEGIT_HEARTBEAT (if set) every 50ms; then writes FAKEGIT_STDOUT to
//     stdout and FAKEGIT_STDERR to stderr, then exits FAKEGIT_EXIT.
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

func main() {
	args := os.Args[1:]
	switch {
	case len(args) > 0 && args[0] == "env":
		dumpEnv()
	case len(args) > 0 && args[0] == "argv":
		echoArgv(args[1:])
	case len(args) > 0 && args[0] == "log" && slices.Contains(args, "--stdin") && os.Getenv("FAKEGIT_STREAM_FILE") != "":
		printRecordsOf(os.Getenv("FAKEGIT_STREAM_FILE"))
	default:
		run(len(args) > 0 && args[0] == "log")
	}
}

func dumpEnv() {
	for _, kv := range os.Environ() {
		fmt.Println(kv)
	}
}

func echoArgv(args []string) {
	for _, a := range args {
		fmt.Println(a)
	}
}

func run(isLog bool) {
	if hb := os.Getenv("FAKEGIT_HEARTBEAT"); hb != "" {
		_ = os.WriteFile(hb, nil, 0o644) // the first beat lands before any output does
		go heartbeat(hb)
	}
	if ms, err := strconv.Atoi(os.Getenv("FAKEGIT_SLEEP_MS")); err == nil {
		time.Sleep(time.Duration(ms) * time.Millisecond)
	}
	if file := os.Getenv("FAKEGIT_STREAM_FILE"); isLog && file != "" {
		streamFile(file, "\x00", "FAKEGIT_STREAM_DELAY_MS", os.Stdout)
		if done := os.Getenv("FAKEGIT_STREAM_DONE_FILE"); done != "" {
			_ = os.WriteFile(done, nil, 0o644)
		}
	} else {
		fmt.Print(os.Getenv("FAKEGIT_STDOUT"))
	}
	if file := os.Getenv("FAKEGIT_STDERR_FILE"); file != "" {
		streamFile(file, "\r\n", "FAKEGIT_STDERR_DELAY_MS", os.Stderr)
	} else {
		fmt.Fprint(os.Stderr, os.Getenv("FAKEGIT_STDERR"))
	}
	code, _ := strconv.Atoi(os.Getenv("FAKEGIT_EXIT"))
	os.Exit(code)
}

// streamFile copies path's records, each ending in one of delims, to w one
// at a time, sleeping the duration named by delayEnv between each.
func streamFile(path, delims, delayEnv string, w io.Writer) {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	delayMS, _ := strconv.Atoi(os.Getenv(delayEnv))
	delay := time.Duration(delayMS) * time.Millisecond
	for len(data) > 0 {
		end := len(data) // an unterminated remainder is the last record
		if i := bytes.IndexAny(data, delims); i >= 0 {
			end = i + 1
		}
		w.Write(data[:end])
		data = data[end:]
		if delay > 0 {
			time.Sleep(delay)
		}
	}
}

// printRecordsOf prints path's 0x00-terminated record for each hash on
// stdin, a record's hash being its text up to its first 0x1f.
func printRecordsOf(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	records := map[string][]byte{}
	for record := range bytes.SplitSeq(data, []byte{0}) {
		record = bytes.TrimPrefix(record, []byte("\n"))
		hash, _, _ := bytes.Cut(record, []byte{0x1f})
		records[string(hash)] = record
	}
	hashes, _ := io.ReadAll(os.Stdin)
	for hash := range strings.FieldsSeq(string(hashes)) {
		record, ok := records[hash]
		if !ok {
			fmt.Fprintf(os.Stderr, "fatal: bad object %s\n", hash)
			os.Exit(128)
		}
		os.Stdout.Write(append(record, 0, '\n'))
	}
}

// heartbeat touches path every 50ms until the process ends.
func heartbeat(path string) {
	for {
		_ = os.WriteFile(path, nil, 0o644)
		time.Sleep(50 * time.Millisecond)
	}
}
