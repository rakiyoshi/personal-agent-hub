package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain runs the hub itself when a test starts this binary as a child process.
func TestMain(m *testing.M) {
	if timeout := os.Getenv("HUB_TEST_SHUTDOWN_TIMEOUT"); timeout != "" {
		var err error
		if shutdownTimeout, err = time.ParseDuration(timeout); err != nil {
			panic(err)
		}
		main()
		return
	}
	os.Exit(m.Run())
}

type hub struct {
	cmd    *exec.Cmd
	exited chan struct{}
}

func start(t *testing.T, addr, timeout string) *hub {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "HUB_TEST_SHUTDOWN_TIMEOUT="+timeout, "HUB_ADDR="+addr, "HUB_AGENT_TOKENS=alice=first", "HUB_DATABASE_URL=")
	cmd.Stderr = t.Output()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	h := &hub{cmd: cmd, exited: make(chan struct{})}
	go func() { cmd.Wait(); close(h.exited) }()
	t.Cleanup(func() { cmd.Process.Kill(); <-h.exited })
	return h
}

func (h *hub) signal(t *testing.T) {
	t.Helper()
	if err := h.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
}

func (h *hub) wait(t *testing.T) *os.ProcessState {
	t.Helper()
	select {
	case <-h.exited:
		return h.cmd.ProcessState
	case <-time.After(5 * time.Second):
		t.Fatal("hub did not exit")
		return nil
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// waitListening waits until the hub accepts connections, or refuses them when want is false.
func waitListening(t *testing.T, addr string, want bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		conn, err := net.Dial("tcp", addr)
		if err == nil {
			conn.Close()
		}
		if (err == nil) == want {
			return
		}
	}
	t.Fatalf("listening on %s did not become %v", addr, want)
}

const body = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"whoami","arguments":{}}}`

// beginRequest returns once the handler is waiting for the request body.
func beginRequest(t *testing.T, addr string) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprintf(conn, "POST /mcp HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer first\r\nContent-Type: application/json\r\n"+
		"Accept: application/json, text/event-stream\r\nExpect: 100-continue\r\nContent-Length: %d\r\n\r\n", addr, len(body))
	r := bufio.NewReader(conn)
	line, err := r.ReadString('\n')
	if err != nil || !strings.Contains(line, "100 Continue") {
		t.Fatalf("got %q, %v; want 100 Continue", line, err)
	}
	if _, err := r.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	return conn, r
}

func TestShutdownWhenIdle(t *testing.T) {
	addr := freeAddr(t)
	h := start(t, addr, "1m")
	waitListening(t, addr, true)
	h.signal(t)
	if state := h.wait(t); state.ExitCode() != 0 {
		t.Errorf("got %v, want exit code 0", state)
	}
}

func TestShutdownAnswersRequestInProgress(t *testing.T) {
	addr := freeAddr(t)
	h := start(t, addr, "1m")
	waitListening(t, addr, true)
	conn, r := beginRequest(t, addr)
	h.signal(t)
	waitListening(t, addr, false)
	io.WriteString(conn, body)
	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(got), "alice") {
		t.Errorf("got %d %q, %v", resp.StatusCode, got, err)
	}
	if state := h.wait(t); state.ExitCode() != 0 {
		t.Errorf("got %v, want exit code 0", state)
	}
}

func TestShutdownTimeout(t *testing.T) {
	addr := freeAddr(t)
	h := start(t, addr, "100ms")
	waitListening(t, addr, true)
	beginRequest(t, addr)
	h.signal(t)
	if state := h.wait(t); state.ExitCode() != 1 {
		t.Errorf("got %v, want exit code 1", state)
	}
}

func TestSecondSignalExitsImmediately(t *testing.T) {
	addr := freeAddr(t)
	h := start(t, addr, "1m")
	waitListening(t, addr, true)
	beginRequest(t, addr)
	h.signal(t)
	waitListening(t, addr, false)
	h.signal(t)
	if status := h.wait(t).Sys().(syscall.WaitStatus); status.Signal() != syscall.SIGTERM {
		t.Errorf("got %v, want termination by SIGTERM", status)
	}
}

func TestListenFailure(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if state := start(t, l.Addr().String(), "1m").wait(t); state.ExitCode() != 1 {
		t.Errorf("got %v, want exit code 1", state)
	}
}
