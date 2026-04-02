package proxy

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/evgenybalyakin/tokmon/internal/budget"
	"github.com/evgenybalyakin/tokmon/internal/store"
)

type BudgetExitError struct {
	Code int
}

func (e *BudgetExitError) Error() string {
	return fmt.Sprintf("proxy stopped by budget action (exit code %d)", e.Code)
}

type Config struct {
	Port        int
	SessionID   string
	Store       *store.Store
	Logger      *store.AsyncLogger
	Budget      *budget.Checker
	BudgetScope budget.Scope
	Stderr      io.Writer
	Stdin       io.Reader
	Client      *http.Client
}

type Server struct {
	cfg      Config
	http     *http.Server
	stopCh   chan int
	stopOnce sync.Once

	budgetMu      sync.Mutex
	budgetSession float64
	budgetDay     float64
	unknownSess   int64
	unknownDay    int64
	dayKey        string

	pauseMu sync.Mutex
	paused  bool
	pauseCh chan struct{}
}

func New(cfg Config) (*Server, error) {
	if cfg.Store == nil {
		return nil, fmt.Errorf("store is required")
	}
	if cfg.Logger == nil {
		return nil, fmt.Errorf("logger is required")
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 10 * time.Minute}
	}
	if cfg.Stderr == nil {
		cfg.Stderr = io.Discard
	}
	if cfg.Stdin == nil {
		cfg.Stdin = io.NopCloser(strings.NewReader(""))
	}

	s := &Server{
		cfg:     cfg,
		stopCh:  make(chan int, 1),
		pauseCh: make(chan struct{}),
	}
	if err := s.loadBudgetBaseline(); err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/anthropic/", s.handleAnthropic)
	mux.HandleFunc("/openai/", s.handleOpenAI)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	s.http = &http.Server{
		Addr:              fmt.Sprintf("127.0.0.1:%d", cfg.Port),
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
	}
	return s, nil
}

func (s *Server) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		err := s.http.ListenAndServe()
		if err != nil && err != http.ErrServerClosed {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case code := <-s.stopCh:
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.http.Shutdown(shutdownCtx)
		return &BudgetExitError{Code: code}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.http.Shutdown(shutdownCtx)
		if err := <-errCh; err != nil {
			return err
		}
		return nil
	}
}

func (s *Server) StopByBudget(code int) {
	if code <= 0 {
		return
	}
	s.stopOnce.Do(func() {
		s.stopCh <- code
	})
}

func (s *Server) loadBudgetBaseline() error {
	if s.cfg.Budget == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	known, unknown, err := s.cfg.Store.CostForSession(ctx, s.cfg.SessionID)
	if err != nil {
		return fmt.Errorf("load session budget baseline: %w", err)
	}
	s.budgetSession = known
	s.unknownSess = unknown

	now := time.Now()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	dayEnd := dayStart.Add(24*time.Hour - time.Nanosecond)
	knownDay, unknownDay, err := s.cfg.Store.CostForDay(ctx, dayStart, dayEnd)
	if err != nil {
		return fmt.Errorf("load day budget baseline: %w", err)
	}
	s.dayKey = dayStart.Format("2006-01-02")
	s.budgetDay = knownDay
	s.unknownDay = unknownDay
	return nil
}

func (s *Server) onRequestLogged(r store.RequestLog) {
	if s.cfg.Budget == nil {
		return
	}

	s.budgetMu.Lock()
	now := r.Timestamp.In(time.Local)
	dayKey := now.Format("2006-01-02")
	if dayKey != s.dayKey {
		s.dayKey = dayKey
		s.budgetDay = 0
		s.unknownDay = 0
		if s.cfg.BudgetScope == budget.ScopeDay {
			s.cfg.Budget.ResetWindow()
		}
	}
	if r.EstimatedCostUSD >= 0 {
		s.budgetSession += r.EstimatedCostUSD
		s.budgetDay += r.EstimatedCostUSD
	} else {
		s.unknownSess++
		s.unknownDay++
	}

	var total float64
	var unknown int64
	if s.cfg.BudgetScope == budget.ScopeDay {
		total = s.budgetDay
		unknown = s.unknownDay
	} else {
		total = s.budgetSession
		unknown = s.unknownSess
	}
	s.budgetMu.Unlock()

	res := s.cfg.Budget.Check(total, unknown)
	if res.StopCode > 0 {
		s.StopByBudget(res.StopCode)
		return
	}
	if res.Pause {
		s.pauseProxyUntilEnter()
	}
}

func (s *Server) pauseProxyUntilEnter() {
	s.pauseMu.Lock()
	if s.paused {
		s.pauseMu.Unlock()
		return
	}
	s.paused = true
	s.pauseCh = make(chan struct{})
	pauseCh := s.pauseCh
	s.pauseMu.Unlock()

	go func() {
		_, _ = bufio.NewReader(s.cfg.Stdin).ReadString('\n')
		s.pauseMu.Lock()
		if s.paused {
			s.paused = false
			close(pauseCh)
			s.cfg.Budget.ResumeAfterPause()
		}
		s.pauseMu.Unlock()
		fmt.Fprintln(s.cfg.Stderr, "tokmon budget pause released; proxy resumed")
	}()
}

func (s *Server) waitIfPaused(ctx context.Context) error {
	for {
		s.pauseMu.Lock()
		paused := s.paused
		pauseCh := s.pauseCh
		s.pauseMu.Unlock()
		if !paused {
			return nil
		}
		select {
		case <-pauseCh:
			continue
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
