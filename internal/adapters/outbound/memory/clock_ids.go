package memory

import (
	"fmt"
	"sync"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/domain/container"
	"github.com/claudioed/linehaul-transportation/internal/domain/load"
	"github.com/claudioed/linehaul-transportation/internal/domain/misroute"
)

// Clock is a settable ports.Clock.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// NewClock returns a clock reading t.
func NewClock(t time.Time) *Clock { return &Clock{now: t} }

// Now returns the current reading.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Set moves the clock to t.
func (c *Clock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

// Advance moves the clock forward by d.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// SequentialIDs is a ports.IDGenerator minting load-1, load-2, ...,
// container-1, ... and misroute-1, ...
type SequentialIDs struct {
	mu         sync.Mutex
	loads      int
	containers int
	misroutes  int
}

// NewLoadID returns the next load id.
func (g *SequentialIDs) NewLoadID() load.ID {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loads++
	return load.ID(fmt.Sprintf("load-%d", g.loads))
}

// NewContainerID returns the next container id.
func (g *SequentialIDs) NewContainerID() container.ID {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.containers++
	return container.ID(fmt.Sprintf("container-%d", g.containers))
}

// NewMisrouteID returns the next misroute id.
func (g *SequentialIDs) NewMisrouteID() misroute.ID {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.misroutes++
	return misroute.ID(fmt.Sprintf("misroute-%d", g.misroutes))
}
