package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/database"
	"github.com/Silo-Server/silo-server/internal/fallbackroots"
	"github.com/Silo-Server/silo-server/internal/fallbackroots/silohandover"
	"github.com/Silo-Server/silo-server/internal/tenancy"
)

// runSiloSwitchingCommand keeps a database switchable between Bloem and
// upstream Silo, or ends that. Account policy lives on users, where Silo reads
// it, so enabling only checks what Silo cannot honor and turns on the guards
// (one organization, no profile logins) and the placement of Silo's writes.
// prepare holds the logins of pooled households just before stock Silo serves
// the database (stock Silo does not enforce a household's shared pool), and
// withdraws the fallback roots and their files (stock Silo would list them as
// ordinary versions); resume releases the logins and adds the roots back, and
// Bloem runs it itself when it starts.
func runSiloSwitchingCommand(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: silo silo-switching {status|enable|disable|prepare|resume}")
	}
	command := args[0]
	flags := flag.NewFlagSet("silo-switching "+command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	envFile := flags.String("env", ".env", "path to .env bootstrap file")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	bc, err := config.LoadBootstrap(*envFile)
	if err != nil {
		return fmt.Errorf("bootstrap: %w", err)
	}
	pool, err := database.NewPool(ctx, config.DatabaseConfig{URL: bc.DatabaseURL, MaxConnections: 4})
	if err != nil {
		return fmt.Errorf("database pool: %w", err)
	}
	defer pool.Close()

	switch command {
	case "status":
	case "enable":
		report, err := tenancy.EnableSiloSwitching(ctx, pool)
		if err != nil {
			return err
		}
		fmt.Printf("silo switching enabled: memberships_created=%d roles_reconciled=%d already=%t\n",
			report.MembershipsCreated, report.RolesReconciled, report.AlreadyEnabled)
	case "disable":
		if err := tenancy.DisableSiloSwitching(ctx, pool); err != nil {
			return err
		}
	case "prepare":
		held, err := tenancy.PrepareForSilo(ctx, pool, silohandover.New(pool, printLinef))
		fmt.Printf("household logins held for Silo: %d\n", held)
		if err != nil {
			return err
		}
	case "resume":
		released, err := tenancy.ResumeAfterSilo(ctx, pool, silohandover.New(pool, printLinef))
		fmt.Printf("household logins released: %d\n", released)
		if err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown silo-switching command %q", command)
	}
	enabled, err := tenancy.SiloSwitchingEnabled(ctx, pool)
	if err != nil {
		return err
	}
	fmt.Printf("silo switching: %t\n", enabled)
	households, err := tenancy.SiloSwitchingHouseholds(ctx, pool)
	if err != nil {
		return err
	}
	fmt.Printf("households: %d with %d logins; pooled: %d with %d logins; held for Silo: %d\n",
		households.Households, households.Logins, households.Pooled, households.PooledLogins, households.Held)
	fallback, err := fallbackroots.ReadSiloStatus(ctx, pool)
	if err != nil {
		return err
	}
	fmt.Printf("fallback roots: %d library paths, %d withdrawn for Silo, %d an administrator's own paths; fallback files outside library paths: %d\n",
		fallback.Registered, fallback.Withdrawn, fallback.Admin, fallback.Files)
	if fallback.Admin > 0 {
		fmt.Println("an administrator's own fallback root stays a library path: Silo lists its files as ordinary versions")
	}
	if enabled && (households.PooledLogins > households.Held || fallback.Registered > 0 || fallback.Files > 0) {
		fmt.Println("before Silo serves this database, run: silo silo-switching prepare")
	}
	return nil
}

func printLinef(format string, args ...any) { fmt.Printf(format+"\n", args...) }
