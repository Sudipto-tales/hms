// Command hms is the server's command line: hms platform:create-owner, hms platform:reset-mfa.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"hms/internal/config"
	"hms/internal/platform"
	"hms/internal/platformauth"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: hms platform:create-owner -email E -name N | hms platform:reset-mfa -email E")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	email := flags.String("email", "", "email address")
	name := flags.String("name", "", "full name")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cfg := config.Load()
	deps, err := platform.Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer deps.Close()
	auth, err := platformauth.Open(cfg, deps)
	if err != nil {
		return err
	}
	var link string
	var sent bool
	switch args[0] {
	case "platform:create-owner":
		link, sent, err = auth.CreateOwner(ctx, *name, *email)
	case "platform:reset-mfa":
		link, sent, err = auth.ResetMFA(ctx, *email)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
	if err != nil {
		return err
	}
	fmt.Printf("Setup link (works once, for 24 hours):\n%s\n", link)
	if !sent {
		fmt.Println("The email could not be sent: pass the link on yourself.")
	}
	return nil
}
