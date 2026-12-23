package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ehsan/em-wall/core/proxy"
)

func loopbackPair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	s, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(); s.Close() })
	return c, s
}

// A real TLS server that finishes is an ordinary close; the same server
// losing its socket mid-response is a cut.
func TestStreamEndOnRealTLS(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}

	for _, ver := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		for _, broken := range []bool{false, true} {
			client, a := loopbackPair(t)
			b, server := loopbackPair(t)
			go func() {
				s := tls.Server(server, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: ver, MaxVersion: ver})
				buf := make([]byte, 16)
				_, _ = s.Read(buf)
				_, _ = s.Write([]byte(strings.Repeat("x", 5000)))
				if broken {
					_ = server.Close()
				} else {
					_ = s.Close()
				}
			}()
			go func() {
				c := tls.Client(client, &tls.Config{InsecureSkipVerify: true})
				_, _ = c.Write([]byte("hi"))
				_, _ = io.Copy(io.Discard, c)
				_ = client.Close()
			}()

			var out strings.Builder
			pf := &proxyForwarder{stats: newConnStats(), sampler: newLogSampler(), logger: log.New(&out, "", 0)}
			up, done := newLiveConns(nil).track("_xray_x", a, b)
			start := time.Now()
			res := proxy.SpliceObserved(a, up, 0, nil)
			pf.noteStreamEnd("h", 443, "_xray_x", up, res, start)
			done()

			cut := 0
			for _, u := range pf.stats.snapshot().Upstreams {
				cut += u.Cut
			}
			if (cut == 1) != broken || strings.Contains(out.String(), "ended: cut") != broken {
				t.Fatalf("tls %x broken=%v: cut=%d res=%+v log=%q", ver, broken, cut, res, out.String())
			}
		}
	}
}

func TestClassifyEnd(t *testing.T) {
	reset := errors.New("connection reset by peer")
	tlsTail := &streamTail{}
	tlsTail.add([]byte{0x16, 3, 3, 0, 1, 0})
	plain := &streamTail{}
	plain.add([]byte("HTTP/1.1 200 OK"))
	for _, c := range []struct {
		name string
		e    streamEnd
		want string
	}{
		{"we closed it", streamEnd{byUs: true, err: net.ErrClosed, tail: tlsTail}, endEmWall},
		{"idle limit", streamEnd{err: os.ErrDeadlineExceeded, tail: tlsTail}, endIdleLimit},
		{"client done", streamEnd{byClient: true, tail: tlsTail, unanswered: time.Millisecond}, endClient},
		{"client gave up", streamEnd{byClient: true, tail: tlsTail, unanswered: streamStallMin}, endStalled},
		{"idle keep-alive dropped", streamEnd{tail: tlsTail, quiet: streamCutIdle}, endUpstream},
		{"tls eof mid-stream", streamEnd{tail: tlsTail}, endCut},
		{"plain eof", streamEnd{tail: plain}, endUpstream},
		{"plain reset", streamEnd{tail: plain, err: reset}, endCut},
	} {
		if got := classifyEnd(c.e); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// The goodbye must be found however the reads were split.
func TestStreamTailAcrossReads(t *testing.T) {
	data := append([]byte{0x16}, make([]byte, 200)...)
	data = append(data, 0x17, 3, 3, 0, 19)
	data = append(data, make([]byte, 19)...)
	for size := 1; size <= len(data); size++ {
		var s streamTail
		for i := 0; i < len(data); i += size {
			s.add(data[i:min(i+size, len(data))])
		}
		if !s.tls || !s.saidGoodbye() {
			t.Fatalf("read size %d: goodbye missed", size)
		}
	}
}
