// Command gotreon runs the platform and its maintenance tasks.
//
//	gotreon [serve]                  start the web server
//	gotreon fakepay                  the same, with stand-ins for VNPay and MoMo
//	gotreon admin <email> <password> create or promote the platform owner
//	gotreon seed                     fill an empty database with demo content
//	gotreon demo                     start a server that shows the demo content to visitors
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/npbtruong/gotreon/internal/app"
	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/seed"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "gotreon:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	var handler slog.Handler = slog.NewTextHandler(os.Stdout, nil)
	if cfg.IsProduction() {
		handler = slog.NewJSONHandler(os.Stdout, nil)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(handler)
	command := "serve"
	if len(args) > 0 {
		command = args[0]
	}
	if command == "fakepay" {
		if err := app.FakePay(ctx, &cfg, log); err != nil {
			return err
		}
		command = "serve"
	}
	if command == "demo" {
		if cfg.IsProduction() {
			return errors.New("demo data is not allowed in production")
		}
		cfg.Demo = true
	}
	a, err := app.New(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer a.Close()

	if cfg.Demo {
		if err := seed.Demo(ctx, a.Deps, a.Services); err != nil {
			return err
		}
		command = "serve"
	}
	switch command {
	case "serve":
		if err := errors.Join(seed.Guard(ctx, a.Deps), a.Services.Checkouts.Guard(ctx)); err != nil {
			return err
		}
		if cfg.IsPublic() && len(cfg.TrustedProxies) == 0 {
			a.Log.Warn("TRUSTED_PROXIES is empty: behind a proxy or a tunnel all visitors share one address and one set of limits")
		}
		return a.Run(ctx)
	case "admin":
		if len(args) != 3 {
			return errors.New("usage: gotreon admin <email> <password>")
		}
		u, err := a.Services.Admin.EnsureOwner(ctx, args[1], args[2])
		if err != nil {
			return err
		}
		fmt.Println("Owner ready:", u.Email)
		return nil
	case "seed":
		return seed.Run(ctx, a.Deps, a.Services, seed.DefaultDays)
	}
	return fmt.Errorf("unknown command %q", command)
}
