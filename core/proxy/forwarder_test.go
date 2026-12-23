package proxy

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// tcpPair returns both ends of a loopback TCP connection.
func tcpPair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ch := make(chan net.Conn, 1)
	go func() { c, _ := ln.Accept(); ch <- c }()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return c, <-ch
}

func TestSpliceObservedReportsClientFirst(t *testing.T) {
	// client ↔ a  (splice)  b ↔ server
	client, a := tcpPair(t)
	b, server := tcpPair(t)
	go func() {
		_, _ = client.Write([]byte("hello"))
		_ = client.Close() // the client gives up; the server never answered
	}()
	// The server lingers after the client's FIN before closing, as xray
	// does (downlinkOnly), so the splice outlives the client side.
	go func() {
		buf := make([]byte, 16)
		for {
			if _, err := server.Read(buf); err != nil {
				time.Sleep(300 * time.Millisecond)
				_ = server.Close()
				return
			}
		}
	}()
	res := SpliceObserved(a, b, 0, nil)
	if res.FirstEnd >= 300*time.Millisecond {
		t.Fatalf("FirstEnd = %s, want the client side's end, not the splice's", res.FirstEnd)
	}
	if !res.AFirst || res.AtoB != 5 || res.BtoA != 0 {
		t.Fatalf("result = %+v, want client side first, 5 bytes out, none back", res)
	}
}

func TestSpliceObservedReportsServerFirst(t *testing.T) {
	client, a := tcpPair(t)
	b, server := tcpPair(t)
	defer client.Close()
	go func() {
		_, _ = server.Write([]byte("bye"))
		_ = server.Close()
	}()
	// Drain what the server sent so the client side doesn't hold it up.
	go func() {
		buf := make([]byte, 16)
		for {
			if _, err := client.Read(buf); err != nil {
				_ = client.Close()
				return
			}
		}
	}()
	res := SpliceObserved(a, b, 0, nil)
	if res.AFirst || res.BtoA != 3 {
		t.Fatalf("result = %+v, want server side first with 3 bytes back", res)
	}
}

// A client that resets is seen as a failed write toward it; that must not
// be put on the server.
func TestSpliceObservedBlamesFailedWriteOnItsDestination(t *testing.T) {
	_, a := tcpPair(t)
	b, server := tcpPair(t)
	defer server.Close()
	go func() {
		for {
			if _, err := server.Write(make([]byte, 1024)); err != nil {
				return
			}
		}
	}()
	res := SpliceObserved(failWrites{a}, b, 0, nil)
	if !res.EndedByA || res.FirstErr == nil {
		t.Fatalf("result = %+v, want ended by a with an error", res)
	}
}

type failWrites struct{ net.Conn }

func (failWrites) Write([]byte) (int, error) { return 0, net.ErrClosed }

const testIdle = 200 * time.Millisecond

// One side streaming while the other stays silent past the idle limit (a
// long response to a short request) must run to its end, either way round.
func TestSpliceKeepsOneWayStreamPastIdleLimit(t *testing.T) {
	for _, upload := range []bool{false, true} {
		client, a := tcpPair(t)
		b, server := tcpPair(t)
		from, to := server, client
		if upload {
			from, to = client, server
		}
		go func() {
			for i := 0; i < 20; i++ {
				_, _ = from.Write([]byte("x"))
				time.Sleep(40 * time.Millisecond)
			}
			_ = from.Close()
		}()
		go func() {
			_, _ = io.Copy(io.Discard, to)
			_ = to.Close()
		}()
		res := spliceObserved(a, b, testIdle, 0, nil)
		if res.AtoB+res.BtoA != 20 || res.Err != nil {
			t.Fatalf("upload=%v: result = %+v, want all 20 bytes and no error", upload, res)
		}
	}
}

func TestSpliceEndsWhenBothSidesIdle(t *testing.T) {
	client, a := tcpPair(t)
	b, server := tcpPair(t)
	defer client.Close()
	defer server.Close()
	start := time.Now()
	res := spliceObserved(a, b, testIdle, 0, nil)
	var ne net.Error
	if took := time.Since(start); took < testIdle || took > 2*time.Second || !errors.As(res.Err, &ne) || !ne.Timeout() {
		t.Fatalf("ended after %s with %+v, want an idle timeout", took, res)
	}
}

// A hard error on one side must still end the other at once, even though
// bytes moved a moment ago.
func TestSpliceHardErrorEndsBothSides(t *testing.T) {
	client, a := tcpPair(t)
	b, server := tcpPair(t)
	defer client.Close()
	defer server.Close()
	_, _ = server.Write([]byte("x"))
	done := make(chan SpliceResult, 1)
	go func() { done <- SpliceObserved(failWrites{a}, b, 0, nil) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("splice still running after a hard error")
	}
}
