package ipc

import (
	"bufio"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crittylabs/critty/v4/internal/review"
)

func TestReviewCycleRoundTrip(t *testing.T) {
	sock := shortSockPath(t)
	ln, err := Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() {
		closeTestSocket(t, ln)
		<-done
	})

	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			// Aliveness probes connect and close without a request;
			// keep accepting until a real review-cycle arrives.
			req, err := ReadRequest(bufio.NewReader(conn))
			if err != nil || req.Type != "review-cycle" {
				closeTestSocket(t, conn)
				continue
			}
			if err := WriteMessage(conn, FinishPayload{
				Type:     "finish",
				Approved: false,
				Prompt:   "fix things",
				Comments: []review.ListedComment{{Scope: "line", Comment: review.Comment{ID: "c_1"}}},
			}); err != nil {
				t.Errorf("writing finish payload: %v", err)
			}
			closeTestSocket(t, conn)
			return
		}
	}()

	if _, err := Listen(sock); err == nil {
		t.Fatal("replaced a live review socket")
	}
	if !Alive(sock) {
		t.Fatal("expected socket alive")
	}
	payload, err := ReviewCycle(sock)
	if err != nil {
		t.Fatalf("ReviewCycle: %v", err)
	}
	if payload.Approved || payload.Prompt != "fix things" || len(payload.Comments) != 1 {
		t.Errorf("unexpected payload: %+v", payload)
	}
}

func TestReviewCycleServerCloseWithoutFinish(t *testing.T) {
	sock := shortSockPath(t)
	ln, err := Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() {
		closeTestSocket(t, ln)
		<-done
	})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		closeTestSocket(t, conn)
	}()

	if _, err := ReviewCycle(sock); err == nil {
		t.Fatal("expected error when the session closes without finishing")
	}
}

func TestReviewCycleContinuesAfterReboot(t *testing.T) {
	sock := shortSockPath(t)
	ln, err := Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	done := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		req, err := ReadRequest(bufio.NewReader(conn))
		if err == nil && !req.CanReboot {
			t.Error("client did not advertise reboot support")
		}
		_ = ln.Close()
		if err == nil {
			err = WriteMessage(conn, FinishPayload{Type: "reboot"})
		}
		_ = conn.Close()
		if err != nil {
			done <- err
			return
		}
		restarted, err := Listen(sock)
		if err != nil {
			done <- err
			return
		}
		defer restarted.Close()
		for {
			conn, err := restarted.Accept()
			if err != nil {
				done <- err
				return
			}
			req, err := ReadRequest(bufio.NewReader(conn))
			if err != nil {
				_ = conn.Close() // aliveness probe
				continue
			}
			if req.Type != "review-cycle" || !req.CanReboot {
				t.Error("reboot did not reconnect the review client")
			}
			err = WriteMessage(conn, FinishPayload{Type: "finish", Approved: true})
			_ = conn.Close()
			done <- err
			return
		}
	}()
	payload, err := ReviewCycle(sock)
	if err != nil || payload.Type != "finish" || !payload.Approved {
		t.Fatalf("ReviewCycle: %+v, %v", payload, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestListenReplacesStaleSocket(t *testing.T) {
	sock := shortSockPath(t)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	closeTestSocket(t, ln)

	ln2, err := Listen(sock)
	if err != nil {
		t.Fatalf("expected stale socket replacement, got %v", err)
	}
	closeTestSocket(t, ln2)
}

func TestWaitAliveTimesOut(t *testing.T) {
	sock := shortSockPath(t)
	if err := WaitAlive(sock, 10*time.Millisecond); err == nil || !strings.Contains(err.Error(), "review session did not start") {
		t.Fatalf("expected startup timeout, got %v", err)
	}
}

// shortSockPath returns a socket path short enough for the platform's
// sun_path limit (t.TempDir embeds long test names).
func shortSockPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "critty-ipc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("removing socket directory: %v", err)
		}
	})
	return filepath.Join(dir, "s.sock")
}

func closeTestSocket(t *testing.T, socket io.Closer) {
	t.Helper()
	if err := socket.Close(); err != nil {
		t.Errorf("closing socket: %v", err)
	}
}
