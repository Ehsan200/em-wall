package proxy

import (
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// SpliceTimeout caps idle time on a TCP splice. If neither
// direction has traffic for this long we tear both sides down so a
// half-closed connection in either direction doesn't leak resources.
// Set to a value that's friendly to long-lived connections (chat,
// SSH) but short enough to reclaim dead sockets in a reasonable time.
const SpliceTimeout = 5 * time.Minute

// spliceState is what the two directions of one splice share.
type spliceState struct {
	idle time.Duration // how long both may be quiet
	last atomic.Int64  // unix nanos of the latest bytes, either direction
	stop atomic.Bool   // one side broke: stop reading, whatever last says
}

func (s *spliceState) touch() { s.last.Store(time.Now().UnixNano()) }

// deadline is when the splice counts as idle if nothing more moves.
func (s *spliceState) deadline() time.Time {
	return time.Unix(0, s.last.Load()).Add(s.idle)
}

// Splice copies bytes between two TCP-like conns in both directions
// until one side returns EOF or errors. Returns after both directions
// have finished. The caller is responsible for closing both conns
// (Splice closes neither — but it does call CloseWrite to half-close
// each side as its source EOFs, so the peer sees a clean FIN rather
// than a RST).
//
// A direction that EOFs cleanly leaves the other running (a half-closed
// download keeps streaming). A direction that hard-errors marks the whole
// session broken, so we force the other direction's read to expire now
// instead of waiting out its idle timeout — prompt, leak-free teardown.
//
// Returns the number of bytes copied in each direction (a->b, b->a)
// and the first non-nil error from either direction.
func Splice(a, b net.Conn) (atob, btoa int64, err error) {
	return SpliceCounted(a, b, 0, nil)
}

// SpliceCounted is Splice with live byte accounting. When onFlush is
// non-nil it is called every flushInterval with the *delta* bytes copied
// in each direction since the previous flush (a->b, b->a), and once more
// with the final delta after both directions finish. This lets long-lived
// connections report usage continuously instead of only at close. A zero
// flushInterval (or nil onFlush) disables periodic flushing — behaviour is
// then identical to plain Splice, with the total still returned.
func SpliceCounted(a, b net.Conn, flushInterval time.Duration, onFlush func(atob, btoa int64)) (atob, btoa int64, err error) {
	r := SpliceObserved(a, b, flushInterval, onFlush)
	return r.AtoB, r.BtoA, r.Err
}

// SpliceResult is what SpliceObserved reports about a finished splice.
type SpliceResult struct {
	AtoB, BtoA int64
	Err        error
	// AFirst is true when the a→b direction ended first: a stopped sending
	// (closed or reset) before b did. With a as the client, that tells a
	// client abandoning a connection apart from a path that went silent.
	AFirst bool
	// FirstEnd is how long after the splice began the first direction
	// ended. The other side may linger well past it (a proxy holding the
	// downlink open after the client's FIN), so the total splice time says
	// nothing about when the client gave up.
	FirstEnd time.Duration
	// EndedByA and FirstErr say whose connection ended the splice, and how
	// (nil = clean EOF). Unlike AFirst, a failed write is put on the side
	// that refused it: a client that reset shows up as a failed b→a copy.
	EndedByA bool
	FirstErr error
}

// spliceWriteErr marks a copy that ended because its destination failed.
type spliceWriteErr struct{ error }

func (e spliceWriteErr) Unwrap() error { return e.error }

// SpliceObserved is SpliceCounted that also reports which side ended first.
func SpliceObserved(a, b net.Conn, flushInterval time.Duration, onFlush func(atob, btoa int64)) SpliceResult {
	return spliceObserved(a, b, SpliceTimeout, flushInterval, onFlush)
}

func spliceObserved(a, b net.Conn, idle, flushInterval time.Duration, onFlush func(atob, btoa int64)) (res SpliceResult) {
	var atob, btoa int64
	var err error
	start := time.Now()
	defer func() { res.AtoB, res.BtoA, res.Err = atob, btoa, err }()
	type result struct {
		dir int // 0 = a->b, 1 = b->a
		n   int64
		err error
	}
	done := make(chan result, 2)

	// Live per-direction counters. Updated on every write inside idleCopy
	// so the flusher can sample mid-stream.
	var aToB, bToA atomic.Int64
	st := &spliceState{idle: idle}
	st.touch()

	go func() {
		n, e := copyAndCloseWrite(b, a, &aToB, st)
		done <- result{0, n, e}
	}()
	go func() {
		n, e := copyAndCloseWrite(a, b, &bToA, st)
		done <- result{1, n, e}
	}()

	// Periodic flusher: emit deltas since the last tick. Stopped once both
	// copy goroutines return; a final delta is flushed by the caller below.
	stopFlush := make(chan struct{})
	var flushWG sync.WaitGroup
	var lastA, lastB int64
	if onFlush != nil && flushInterval > 0 {
		flushWG.Add(1)
		go func() {
			defer flushWG.Done()
			t := time.NewTicker(flushInterval)
			defer t.Stop()
			for {
				select {
				case <-stopFlush:
					return
				case <-t.C:
					curA, curB := aToB.Load(), bToA.Load()
					dA, dB := curA-lastA, curB-lastB
					lastA, lastB = curA, curB
					if dA != 0 || dB != 0 {
						onFlush(dA, dB)
					}
				}
			}
		}()
	}

	for i := 0; i < 2; i++ {
		r := <-done
		if i == 0 {
			res.AFirst = r.dir == 0
			res.FirstEnd = time.Since(start)
			var werr spliceWriteErr
			onWrite := errors.As(r.err, &werr)
			res.EndedByA = (r.dir == 0) != onWrite
			res.FirstErr = r.err
		}
		if r.dir == 0 {
			atob = r.n
		} else {
			btoa = r.n
		}
		if err == nil && r.err != nil && r.err != io.EOF {
			err = r.err
			// Hard error: unblock the still-running direction immediately.
			// stop goes first, so a copy re-arming its deadline sees it.
			st.stop.Store(true)
			_ = a.SetReadDeadline(time.Now())
			_ = b.SetReadDeadline(time.Now())
		}
	}

	if onFlush != nil && flushInterval > 0 {
		close(stopFlush)
		flushWG.Wait()
		// Final delta: whatever wasn't captured by the last tick.
		if dA, dB := atob-lastA, btoa-lastB; dA != 0 || dB != 0 {
			onFlush(dA, dB)
		}
	}
	return
}

// copyAndCloseWrite copies src -> dst with an idle read deadline, then
// half-closes the write side of dst so the peer sees a clean FIN. Falls
// back to a write-deadline poke if the conn doesn't expose CloseWrite
// (e.g. a TLS wrapper).
func copyAndCloseWrite(dst, src net.Conn, counter *atomic.Int64, st *spliceState) (int64, error) {
	n, err := idleCopy(dst, src, counter, st)
	if cw, ok := dst.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	} else {
		_ = dst.SetWriteDeadline(time.Now())
	}
	return n, err
}

// spliceBufs recycles copy buffers. Every proxied connection needs two;
// allocating them fresh made a connection burst (thousands of short-lived
// dials) mostly garbage-collector work.
var spliceBufs = sync.Pool{New: func() any {
	b := make([]byte, 32*1024)
	return &b
}}

// idleCopy copies src -> dst until src ends or the whole splice has been
// idle for st.idle. A quiet src alone is no reason to stop: a client
// waiting on a long response sends nothing while it streams in. A clean EOF
// returns nil; an idle expiry returns the timeout error.
func idleCopy(dst, src net.Conn, counter *atomic.Int64, st *spliceState) (int64, error) {
	var total int64
	bp := spliceBufs.Get().(*[]byte)
	defer spliceBufs.Put(bp)
	buf := *bp
	for {
		_ = src.SetReadDeadline(st.deadline())
		if st.stop.Load() {
			return total, os.ErrDeadlineExceeded
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			st.touch()
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return total, spliceWriteErr{werr}
			}
			total += int64(n)
			if counter != nil {
				counter.Add(int64(n))
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				return total, nil
			}
			var ne net.Error
			if errors.As(rerr, &ne) && ne.Timeout() && !st.stop.Load() && time.Now().Before(st.deadline()) {
				continue // the other direction moved bytes meanwhile
			}
			return total, rerr
		}
	}
}

// FullCloseOnce closes a conn at most once. Useful because Splice's
// caller typically wants to ensure both ends are closed after the
// goroutine finishes, but a deferred Close can race with the splice.
type FullCloseOnce struct {
	once sync.Once
	c    net.Conn
}

func NewFullCloseOnce(c net.Conn) *FullCloseOnce { return &FullCloseOnce{c: c} }
func (f *FullCloseOnce) Close() error {
	var err error
	f.once.Do(func() { err = f.c.Close() })
	return err
}
