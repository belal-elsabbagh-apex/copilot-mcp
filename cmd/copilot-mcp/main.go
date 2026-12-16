// Command copilot-mcp serves the Copilot MCP tools over stdio; `copilot-mcp login` signs a
// support account in through the browser (SSO).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/copilot"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/server"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// version is stamped by the Makefile (-X main.version=...) from the git tag.
var version = "dev"

func login(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	env := fs.String("env", string(config.Prod), "environment to sign in to (prod|pre_prod)")
	profile := fs.String("profile", "", "support-account profile whose clinic session to cache")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !slices.Contains(config.Envs, config.Env(*env)) {
		return fmt.Errorf("unknown --env %q (want prod or pre_prod)", *env)
	}
	info, err := copilot.SSOLogin(ctx, config.Env(*env), *profile, os.Stderr)
	if err != nil {
		return err
	}
	fmt.Printf("signed in to %s as user id %d (supportMfaSource %q)\n", *env, info.UserID, info.MFASource)
	fmt.Printf("access token expires %s; the session refreshes itself while in use\n", info.AccessExpiresAt.Local().Format(time.DateTime))
	if !info.SessionStartedAt.IsZero() {
		fmt.Printf("session started %s; the BE ends a session 12-24 h after that, then run login again\n", info.SessionStartedAt.Local().Format(time.DateTime))
	}
	return nil
}

func main() {
	// stdout is the JSON-RPC channel, so every diagnostic goes to stderr.
	server.InstallLogging()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if len(os.Args) > 1 && os.Args[1] == "login" {
		if err := login(ctx, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "login failed:", err)
			os.Exit(1)
		}
		return
	}
	slog.Debug("copilot MCP server ready (stdio)", "version", version)
	if err := server.New(version).Run(ctx, &mcp.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}
