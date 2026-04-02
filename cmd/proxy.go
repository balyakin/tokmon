package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/evgenybalyakin/tokmon/internal/budget"
	"github.com/evgenybalyakin/tokmon/internal/proxy"
	"github.com/evgenybalyakin/tokmon/internal/session"
	"github.com/evgenybalyakin/tokmon/internal/store"
	"github.com/spf13/cobra"
)

var (
	proxyPort         int
	proxyBudget       float64
	proxyBudgetScope  string
	proxyBudgetAction string
)

func newProxyCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "proxy",
		Short: "Run transparent proxy server",
		RunE:  runProxy,
	}
	bindProxyFlags(cmd)
	bindProxyFlags(rootCmd)
	return cmd
}

func bindProxyFlags(cmd *cobra.Command) {
	if cmd.Flags().Lookup("port") != nil {
		return
	}
	defaultPort := 4100
	if envPort := os.Getenv("TOKMON_PORT"); envPort != "" {
		if parsed, err := strconv.Atoi(envPort); err == nil {
			defaultPort = parsed
		}
	}
	cmd.Flags().IntVar(&proxyPort, "port", defaultPort, "proxy listen port")
	cmd.Flags().Float64Var(&proxyBudget, "budget", 0, "budget in USD (0 disables)")
	cmd.Flags().StringVar(&proxyBudgetScope, "budget-scope", "session", "budget accumulation scope: session|day")
	cmd.Flags().StringVar(&proxyBudgetAction, "budget-action", "warn", "budget action: warn|pause|stop")
}

func runProxy(_ *cobra.Command, _ []string) error {
	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	logger := store.NewAsyncLogger(st, 4096, func(msg string) {
		fmt.Fprintf(os.Stderr, "tokmon warning: %s\n", msg)
	})
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := logger.Shutdown(flushCtx); err != nil {
			fmt.Fprintf(os.Stderr, "tokmon warning: telemetry flush incomplete: %v\n", err)
		}
	}()

	processStart := time.Now().UTC()
	sessionID := session.Resolve(processStart)
	if err := writeActiveSession(dbPath, sessionID); err != nil {
		fmt.Fprintf(os.Stderr, "tokmon warning: failed to write active session marker: %v\n", err)
	}
	defer clearActiveSession(dbPath, sessionID)

	bChecker, bScope, err := prepareBudgetChecker()
	if err != nil {
		return err
	}

	srv, err := proxy.New(proxy.Config{
		Port:        proxyPort,
		SessionID:   sessionID,
		Store:       st,
		Logger:      logger,
		Budget:      bChecker,
		BudgetScope: bScope,
		Stderr:      os.Stderr,
		Stdin:       os.Stdin,
		Client: &http.Client{
			Timeout: 15 * time.Minute,
		},
	})
	if err != nil {
		return err
	}

	fmt.Fprintf(os.Stderr, "tokmon proxy listening on http://127.0.0.1:%d\n", proxyPort)
	fmt.Fprintf(os.Stderr, "session: %s\n", sessionID)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	err = srv.Run(ctx)
	var bErr *proxy.BudgetExitError
	if errors.As(err, &bErr) {
		return &ExitError{Code: bErr.Code, Message: bErr.Error()}
	}
	return err
}

func prepareBudgetChecker() (*budget.Checker, budget.Scope, error) {
	if proxyBudget <= 0 {
		return nil, budget.ScopeSession, nil
	}

	var scope budget.Scope
	switch proxyBudgetScope {
	case "session":
		scope = budget.ScopeSession
	case "day":
		scope = budget.ScopeDay
	default:
		return nil, "", fmt.Errorf("invalid --budget-scope: %s", proxyBudgetScope)
	}

	var action budget.Action
	switch proxyBudgetAction {
	case "warn":
		action = budget.ActionWarn
	case "pause":
		action = budget.ActionPause
	case "stop":
		action = budget.ActionStop
	default:
		return nil, "", fmt.Errorf("invalid --budget-action: %s", proxyBudgetAction)
	}

	checker := budget.NewChecker(budget.Config{
		Enabled: true,
		Limit:   proxyBudget,
		Scope:   scope,
		Action:  action,
	}, os.Stderr, os.Stdin)

	return checker, scope, nil
}
