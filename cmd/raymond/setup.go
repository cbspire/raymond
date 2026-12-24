package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/cbspire/raymond/internal/config"
	"github.com/cbspire/raymond/internal/control"
	"github.com/cbspire/raymond/internal/diagnostics"
	"github.com/cbspire/raymond/internal/install"
	"github.com/cbspire/raymond/internal/manager"
)

// preflight reports problems that need no privileges before asking for a password.
// The privileged side repeats every check.
func preflight(path string) (config.Config, error) {
	c, e := config.Load(path)
	if e != nil {
		return c, fmt.Errorf("%s: %w", path, e)
	}
	if e = diagnostics.CheckWildcardListeners(c); errors.Is(e, diagnostics.ErrWildcardConflict) {
		return c, e
	}
	return c, install.PlatformCheck(c.DNS.Zones...)
}

func setupCommand(args []string) error {
	path, e := userFileArg(args, "--config")
	if e != nil {
		return e
	}
	if os.Geteuid() != 0 {
		if client, err := control.OwnerClient(); err == nil {
			if client.Enrolled {
				if len(args) == 0 {
					path = ""
				}
				return setupManaged(client, path)
			}
			client.HTTP.CloseIdleConnections()
		} else if !os.IsNotExist(err) {
			return err
		}
		if len(args) == 0 {
			path, _, e = initializeUserConfig()
			if e != nil {
				return e
			}
		}
		c, e := preflight(path)
		if e != nil {
			return e
		}
		executable, e := ownerAdministrativeCLI()
		if e != nil {
			return e
		}
		fmt.Println("Raymond needs administrator access once to configure local DNS and start its service.")
		if e = elevate(executable, "setup", "--config", path); e != nil {
			return fmt.Errorf("setup did not complete: %w", e)
		}
		fmt.Printf("Raymond is ready at %s\n", c.DashboardOrigin())
		if e = dashboardCommand(nil); e != nil {
			fmt.Println(e)
		}
		return nil
	}
	if install.ManagementAvailable() && install.ManagementReady() {
		client, e := rootManagedClient()
		if e != nil {
			return e
		}
		if e = install.StartManagement(false); e != nil {
			return e
		}
		if len(args) == 0 {
			path = ""
		}
		if e = setupManaged(client, path); e != nil {
			return e
		}
		metadata, e := install.ManagementMetadata()
		if e != nil {
			return e
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		return manager.FinishEnrollment(ctx, metadata)
	}
	if len(args) == 0 {
		path, _, e = initializeUserConfig()
		if e != nil {
			return e
		}
	}
	if os.Getenv("SUDO_UID") != "" && os.Getenv("SUDO_UID") != "0" {
		if e = enrollSetup(path); e != nil {
			return e
		}
		fmt.Println("Raymond management enrolled. Future dashboard and CLI operations need no sudo.")
		return nil
	}
	// A deliberate root-only legacy installation has no ordinary account to enroll.
	if e = install.Setup(path); e != nil {
		return e
	}
	fmt.Println("Raymond service is ready. Run setup as the intended ordinary owner to enroll dashboard management.")
	return nil
}
