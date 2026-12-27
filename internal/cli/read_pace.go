package cli

import (
	"math/rand/v2"
	"time"

	"github.com/LeonBerner/tsune/internal/jobclient"
)

const (
	// The stream can miss a change that the server could not check with the forge.
	regularRead     = time.Minute
	leastBetween    = time.Second
	firstReadWait   = time.Second
	longestReadWait = 30 * time.Second
)

// readPace says when to read what a watch follows, and plans no read while the watch has no connection.
type readPace struct {
	due       *time.Timer
	asked     time.Time
	connected bool
	reading   bool
	outdated  bool
	// wait is zero after a read that worked.
	wait time.Duration
}

func newReadPace() *readPace {
	p := &readPace{due: time.NewTimer(regularRead)}
	p.due.Stop()
	return p
}

func (p *readPace) starts() {
	p.reading, p.outdated, p.asked = true, false, time.Now()
}

func (p *readPace) hears(connection jobclient.Connection, readAgain, changed bool) {
	p.connected = connection.State == jobclient.Connected
	p.outdated = p.outdated || readAgain || changed
	if !p.connected {
		p.due.Stop()
		return
	}
	if readAgain {
		p.wait = 0
	}
	if p.outdated && !p.reading && p.wait == 0 {
		p.readAfter(leastBetween)
	}
}

// isLate is for a proxy that stops each stream. The read comes after a try, because the try finds out if this is another database.
func (p *readPace) isLate(connection jobclient.Connection) bool {
	return connection.State == jobclient.Lost && !p.reading && time.Since(p.asked) >= regularRead
}

func (p *readPace) ends(worked bool) {
	p.reading = false
	if !worked {
		p.outdated = true
		if p.connected {
			p.wait = min(max(2*p.wait, firstReadWait), longestReadWait)
			p.due.Reset(p.wait/2 + rand.N(p.wait))
		}
		return
	}
	p.wait = 0
	if p.connected {
		p.readAfter(regularRead)
		if p.outdated {
			p.readAfter(leastBetween)
		}
	}
}

func (p *readPace) readAfter(gap time.Duration) {
	p.due.Reset(max(gap-time.Since(p.asked), 0))
}
