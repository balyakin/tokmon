package budget

import (
	"fmt"
	"io"
	"sync"

	"golang.org/x/term"
)

type Scope string

const (
	ScopeSession Scope = "session"
	ScopeDay     Scope = "day"
)

type Action string

const (
	ActionWarn  Action = "warn"
	ActionPause Action = "pause"
	ActionStop  Action = "stop"
)

type Config struct {
	Enabled bool
	Limit   float64
	Scope   Scope
	Action  Action
}

type Result struct {
	StopCode int
	Pause    bool
}

type Checker struct {
	cfg               Config
	stderr            io.Writer
	stdin             io.Reader
	warned80          bool
	warnedUnknown     bool
	thresholdEnforced bool
	mu                sync.Mutex
}

func NewChecker(cfg Config, stderr io.Writer, stdin io.Reader) *Checker {
	return &Checker{
		cfg:    cfg,
		stderr: stderr,
		stdin:  stdin,
	}
}

func (c *Checker) Check(totalKnownCost float64, unknownCount int64) Result {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.cfg.Enabled || c.cfg.Limit <= 0 {
		return Result{}
	}

	if unknownCount > 0 && !c.warnedUnknown {
		c.warnedUnknown = true
		fmt.Fprintf(c.stderr, "tokmon warning: %d requests have unknown pricing and are excluded from budget totals\n", unknownCount)
	}

	if !c.warned80 && totalKnownCost >= c.cfg.Limit*0.8 {
		c.warned80 = true
		fmt.Fprintf(c.stderr, "tokmon warning: budget at %.1f%% (%.4f / %.4f USD)\n", (totalKnownCost/c.cfg.Limit)*100, totalKnownCost, c.cfg.Limit)
	}

	if c.thresholdEnforced || totalKnownCost < c.cfg.Limit {
		return Result{}
	}
	c.thresholdEnforced = true

	switch c.cfg.Action {
	case ActionWarn:
		fmt.Fprintf(c.stderr, "tokmon warning: budget exceeded (%.4f / %.4f USD)\n", totalKnownCost, c.cfg.Limit)
		return Result{}
	case ActionPause:
		if !isTTY(c.stdin) {
			fmt.Fprintln(c.stderr, "tokmon budget exceeded: pause requested in non-interactive mode, stopping proxy")
			return Result{StopCode: 2}
		}
		fmt.Fprintln(c.stderr, "tokmon budget exceeded: proxy paused. Press Enter to continue.")
		return Result{Pause: true}
	case ActionStop:
		fmt.Fprintln(c.stderr, "tokmon budget exceeded: stopping proxy")
		return Result{StopCode: 1}
	default:
		fmt.Fprintf(c.stderr, "tokmon warning: unsupported budget action %q; treating as warn\n", c.cfg.Action)
		return Result{}
	}
}

func (c *Checker) ResetWindow() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.warned80 = false
	c.warnedUnknown = false
	c.thresholdEnforced = false
}

func (c *Checker) ResumeAfterPause() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.thresholdEnforced = false
}

func isTTY(r io.Reader) bool {
	f, ok := r.(interface{ Fd() uintptr })
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}
